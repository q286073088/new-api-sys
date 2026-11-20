package common

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConnectionDiagnosticsCancellationOrigin(t *testing.T) {
	for _, localWriteTimeout := range []bool{false, true} {
		name := "peer_closed"
		if localWriteTimeout {
			name = "gateway_write_timeout"
		}
		t.Run(name, func(t *testing.T) {
			type observation struct {
				contextErr  error
				flushErr    error
				diagnostics ConnectionDiagnostics
				tracked     bool
			}
			entered := make(chan struct{})
			completed := make(chan observation, 1)
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				close(entered)
				var flushErr error
				if localWriteTimeout {
					controller := http.NewResponseController(w)
					flushErr = controller.SetWriteDeadline(time.Now().Add(-time.Second))
					if flushErr == nil {
						flushErr = controller.Flush()
					}
				}
				select {
				case <-r.Context().Done():
				case <-time.After(3 * time.Second):
				}
				diagnostics, tracked := GetConnectionDiagnostics(r.Context())
				completed <- observation{r.Context().Err(), flushErr, diagnostics, tracked}
			}))
			server.Listener = WithConnectionDiagnostics(server.Listener)
			server.Config.ConnContext = ConnectionDiagnosticsContext
			server.Start()
			t.Cleanup(server.Close)
			client, err := net.DialTimeout("tcp", server.Listener.Addr().String(), time.Second)
			require.NoError(t, err)
			defer client.Close()
			_, err = fmt.Fprint(client, "GET / HTTP/1.1\r\nHost: test\r\n\r\n")
			require.NoError(t, err)
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("request did not reach server")
			}
			if !localWriteTimeout {
				require.NoError(t, client.Close())
			}
			var result observation
			select {
			case result = <-completed:
			case <-time.After(5 * time.Second):
				t.Fatal("cancellation was not observed")
			}
			require.True(t, result.tracked)
			assert.ErrorIs(t, result.contextErr, context.Canceled, "both causes produce the same request context error")
			if localWriteTimeout {
				require.Error(t, result.flushErr)
				assert.Equal(t, "timeout", result.diagnostics.WriteFailure.Kind)
				assert.False(t, result.diagnostics.WriteFailure.Deadline.IsZero())
				assert.NotContains(t, result.diagnostics.WriteFailure.Error, "127.0.0.1")
			} else {
				assert.Equal(t, "peer_eof", result.diagnostics.ReadFailure.Kind)
				assert.True(t, result.diagnostics.WriteFailure.At.IsZero())
			}
		})
	}
}

func TestRequestTimelineIncludesBodyReadAndBeijingTime(t *testing.T) {
	ctx := WithRequestTimeline(context.Background())
	RecordDownstreamKeepalive(ctx)
	RecordDownstreamKeepalive(ctx)
	keepalive := RequestKeepaliveSnapshot(ctx)
	assert.Equal(t, 2, keepalive.WrittenCount)
	assert.NotEmpty(t, keepalive.FirstWrittenAt)
	assert.NotEmpty(t, keepalive.LastWrittenAt)
	MarkRequestPhase(ctx, "authentication_started")
	MarkRequestPhase(ctx, "authentication_finished")
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/responses", strings.NewReader(`{"model":"test"}`)).WithContext(ctx)
	_, err := GetRequestBody(c)
	require.NoError(t, err)
	defer CleanupBodyStorage(c)
	bodyRead := RequestBodyReadSnapshot(ctx)
	require.NotNil(t, bodyRead)
	assert.EqualValues(t, c.Request.ContentLength, bodyRead.BytesRead)
	assert.NotEmpty(t, bodyRead.FirstDataAt)
	assert.NotEmpty(t, bodyRead.LastDataAt)
	_, err = GetRequestBody(c)
	require.NoError(t, err)
	assert.Equal(t, bodyRead, RequestBodyReadSnapshot(ctx), "replaying the cache must preserve the original upload measurements")
	started, phases, truncated := RequestTimelineSnapshot(ctx)
	require.False(t, started.IsZero())
	require.False(t, truncated)
	require.Len(t, phases, 5, "reusing the body must not create a second read interval")
	assert.Equal(t, "request_body_read_started", phases[3].Name)
	assert.Equal(t, "request_body_read_finished", phases[4].Name)
	for i, phase := range phases {
		assert.NotContains(t, phase.At, "T")
		assert.NotContains(t, phase.At, "Z")
		if i > 0 {
			assert.GreaterOrEqual(t, phase.ElapsedMS, phases[i-1].ElapsedMS)
		}
	}
	phases[0].Name = "modified"
	_, snapshot, _ := RequestTimelineSnapshot(ctx)
	assert.Equal(t, "request_received", snapshot[0].Name)
	for range 70 {
		MarkRequestPhase(ctx, "retry")
	}
	_, snapshot, truncated = RequestTimelineSnapshot(ctx)
	assert.Len(t, snapshot, 64)
	assert.True(t, truncated)
	at, err := time.Parse(time.RFC3339Nano, "2026-09-20T02:04:50.502152115Z")
	require.NoError(t, err)
	assert.Equal(t, "2026-09-20 10:04:50.502", DiagnosticTime(at))
}

// This reader advances a private clock instead of sleeping, so timing assertions
// exercise the real Read wrapper without depending on scheduler or network timing.
type timedBodyReadStep struct {
	data string
	wait time.Duration
	err  error
}

type timedBodyReader struct {
	now   *time.Time
	steps []timedBodyReadStep
}

func (r *timedBodyReader) Read(p []byte) (int, error) {
	if len(r.steps) == 0 {
		return 0, io.EOF
	}
	step := &r.steps[0]
	*r.now = r.now.Add(step.wait)
	step.wait = 0
	n := copy(p, step.data)
	step.data = step.data[n:]
	if step.data != "" {
		return n, nil
	}
	err := step.err
	r.steps = r.steps[1:]
	return n, err
}

func TestRequestBodyReadDiagnosticsSeparateReadWaitFromProcessing(t *testing.T) {
	for _, tc := range []struct {
		name              string
		steps             []timedBodyReadStep
		bytes             int64
		readMS            int64
		elapsedMS         int64
		firstAtMS         int64
		lastAtMS          int64
		longestMS         int64
		longestAfterBytes int64
		longestBytes      int
		longestResult     string
		afterFirstMS      int64
	}{
		{
			name: "initial_wait", steps: []timedBodyReadStep{{"abc", 6 * time.Second, nil}, {"de", 2 * time.Second, io.EOF}},
			bytes: 5, readMS: 8000, elapsedMS: 15000, firstAtMS: 6000, lastAtMS: 15000,
			longestMS: 6000, longestBytes: 3, longestResult: "data", afterFirstMS: 2000,
		},
		{
			name: "later_wait_with_final_data_and_eof", steps: []timedBodyReadStep{{"abc", 2 * time.Second, nil}, {"", 500 * time.Millisecond, nil}, {"de", 3 * time.Second, io.EOF}},
			bytes: 5, readMS: 5500, elapsedMS: 12500, firstAtMS: 2000, lastAtMS: 12500,
			longestMS: 3000, longestAfterBytes: 3, longestBytes: 2, longestResult: "eof", afterFirstMS: 3000,
		},
		{
			name: "trailing_eof_wait", steps: []timedBodyReadStep{{"abc", time.Second, nil}, {"", 8 * time.Second, io.EOF}},
			bytes: 3, readMS: 9000, elapsedMS: 16000, firstAtMS: 1000, lastAtMS: 1000,
			longestMS: 8000, longestAfterBytes: 3, longestResult: "eof", afterFirstMS: 8000,
		},
		{
			name: "partial_data_with_error", steps: []timedBodyReadStep{{"abc", time.Second, nil}, {"d", 8 * time.Second, io.ErrUnexpectedEOF}},
			bytes: 4, readMS: 9000, elapsedMS: 16000, firstAtMS: 1000, lastAtMS: 16000,
			longestMS: 8000, longestAfterBytes: 3, longestBytes: 1, longestResult: "error", afterFirstMS: 8000,
		},
		{
			name: "empty_body", steps: []timedBodyReadStep{{"", 2 * time.Second, io.EOF}},
			readMS: 2000, elapsedMS: 2000, longestMS: 2000, longestResult: "eof",
		},
		{
			name: "zero_reads_before_first_data", steps: []timedBodyReadStep{{"", time.Second, nil}, {"abc", 2 * time.Second, io.EOF}},
			bytes: 3, readMS: 3000, elapsedMS: 10000, firstAtMS: 10000, lastAtMS: 10000,
			longestMS: 2000, longestBytes: 3, longestResult: "eof",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := WithRequestTimeline(context.Background())
			started := time.Date(2026, 11, 20, 11, 44, 42, 0, time.UTC)
			now := started
			reader := &diagnosticBodyReader{
				reader: &timedBodyReader{now: &now, steps: append([]timedBodyReadStep(nil), tc.steps...)},
				now:    func() time.Time { return now }, stats: requestBodyReadDiagnostics{startedAt: started},
			}
			for i, step := range tc.steps {
				if i == 1 {
					now = now.Add(7 * time.Second) // Cache/processing time between Read calls.
				}
				buf := make([]byte, 8)
				n, err := reader.Read(buf)
				assert.Equal(t, step.data, string(buf[:n]))
				assert.ErrorIs(t, err, step.err)
			}
			reader.finish(ctx)
			snapshot := RequestBodyReadSnapshot(ctx)
			require.NotNil(t, snapshot)
			assert.Equal(t, DiagnosticTime(started), snapshot.StartedAt)
			assert.Equal(t, DiagnosticTime(now), snapshot.FinishedAt)
			assert.Equal(t, tc.bytes, snapshot.BytesRead)
			assert.Equal(t, len(tc.steps), snapshot.ReadCalls)
			assert.Equal(t, tc.readMS, snapshot.ReadMS, "processing between reads is not upload wait")
			assert.Equal(t, tc.elapsedMS, snapshot.ElapsedMS)
			assert.Equal(t, tc.firstAtMS, snapshot.FirstDataWaitMS)
			if tc.bytes > 0 {
				assert.Equal(t, DiagnosticTime(started.Add(time.Duration(tc.firstAtMS)*time.Millisecond)), snapshot.FirstDataAt)
				assert.Equal(t, DiagnosticTime(started.Add(time.Duration(tc.lastAtMS)*time.Millisecond)), snapshot.LastDataAt)
			} else {
				assert.Empty(t, snapshot.FirstDataAt)
				assert.Empty(t, snapshot.LastDataAt)
			}
			require.NotNil(t, snapshot.MaxReadWait)
			assert.Equal(t, tc.longestMS, snapshot.MaxReadWait.DurationMS)
			assert.Equal(t, tc.longestAfterBytes, snapshot.MaxReadWait.AfterBytes)
			assert.Equal(t, tc.longestBytes, snapshot.MaxReadWait.BytesRead)
			assert.Equal(t, tc.longestResult, snapshot.MaxReadWait.Result)
			if tc.afterFirstMS > 0 {
				require.NotNil(t, snapshot.MaxReadWaitAfterFirstData)
				assert.Equal(t, tc.afterFirstMS, snapshot.MaxReadWaitAfterFirstData.DurationMS)
			} else {
				assert.Nil(t, snapshot.MaxReadWaitAfterFirstData)
			}
			snapshot.MaxReadWait.DurationMS = -1
			assert.Equal(t, tc.longestMS, RequestBodyReadSnapshot(ctx).MaxReadWait.DurationMS)
		})
	}
	assert.Nil(t, RequestBodyReadSnapshot(context.Background()))
	assert.Nil(t, RequestBodyReadSnapshot(WithRequestTimeline(context.Background())))
}

func TestRequestBodyReadDiagnosticsPreserveStorageBehavior(t *testing.T) {
	previousConfig, previousLimit := GetDiskCacheConfig(), constant.MaxRequestBodyMB
	t.Cleanup(func() {
		SetDiskCacheConfig(previousConfig)
		constant.MaxRequestBodyMB = previousLimit
	})
	constant.MaxRequestBodyMB = 1
	for _, tc := range []struct {
		name    string
		disk    bool
		unknown bool
		payload string
		err     error
	}{
		{name: "memory", payload: "body"},
		{name: "disk_streaming", disk: true, payload: "body"},
		{name: "unknown_length", unknown: true, payload: "body"},
		{name: "body_limit", payload: strings.Repeat("x", (1<<20)+1), err: ErrRequestBodyTooLarge},
		{name: "disk_body_limit", disk: true, payload: strings.Repeat("x", (1<<20)+1), err: ErrRequestBodyTooLarge},
		{name: "read_failure", payload: "partial", err: io.ErrUnexpectedEOF},
	} {
		t.Run(tc.name, func(t *testing.T) {
			SetDiskCacheConfig(DiskCacheConfig{Enabled: tc.disk, ThresholdMB: 0, MaxSizeMB: 16, Path: t.TempDir()})
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(tc.payload)).WithContext(WithRequestTimeline(context.Background()))
			if tc.unknown {
				c.Request.ContentLength = -1
			}
			if tc.err == io.ErrUnexpectedEOF {
				now := time.Now()
				c.Request.Body = io.NopCloser(&timedBodyReader{now: &now, steps: []timedBodyReadStep{{data: tc.payload, err: tc.err}}})
			}
			t.Cleanup(func() { CleanupBodyStorage(c) })
			storage, err := GetBodyStorage(c)
			require.ErrorIs(t, err, tc.err)
			diagnostics := RequestBodyReadSnapshot(c.Request.Context())
			require.NotNil(t, diagnostics, "retain upload measurements even when body caching fails")
			assert.EqualValues(t, len(tc.payload), diagnostics.BytesRead)
			assert.NotEmpty(t, diagnostics.FinishedAt)
			if tc.err != nil {
				return
			}
			assert.Equal(t, tc.disk, storage.IsDisk())
			body, err := io.ReadAll(storage)
			require.NoError(t, err)
			assert.Equal(t, tc.payload, string(body))
			_, err = GetRequestBody(c)
			require.NoError(t, err)
			assert.Equal(t, diagnostics, RequestBodyReadSnapshot(c.Request.Context()))
		})
	}
}
