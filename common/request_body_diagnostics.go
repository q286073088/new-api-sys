package common

import (
	"context"
	"errors"
	"io"
	"time"
)

// RequestBodyRead describes when the application observed body data. It does not
// measure packet arrival at the network interface or time spent before the handler.
type RequestBodyRead struct {
	StartedAt                 string               `json:"started_at"`
	FinishedAt                string               `json:"finished_at"`
	FirstDataAt               string               `json:"first_data_at,omitempty"`
	LastDataAt                string               `json:"last_data_at,omitempty"`
	BytesRead                 int64                `json:"bytes_read"`
	ReadCalls                 int                  `json:"read_calls"`
	ElapsedMS                 int64                `json:"elapsed_ms"`
	ReadMS                    int64                `json:"read_ms"`
	FirstDataWaitMS           int64                `json:"first_data_wait_ms"`
	MaxReadWait               *RequestBodyReadWait `json:"max_read_wait,omitempty"`
	MaxReadWaitAfterFirstData *RequestBodyReadWait `json:"max_read_wait_after_first_data,omitempty"`
}

// RequestBodyReadWait times one underlying Read call, excluding cache writes and
// processing between calls. Result and BytesRead distinguish data, EOF and errors.
type RequestBodyReadWait struct {
	StartedAt  string `json:"started_at"`
	FinishedAt string `json:"finished_at"`
	DurationMS int64  `json:"duration_ms"`
	AfterBytes int64  `json:"after_bytes"`
	BytesRead  int    `json:"bytes_read"`
	Result     string `json:"result"`
}

type bodyReadWait struct {
	startedAt  time.Time
	finishedAt time.Time
	duration   time.Duration
	afterBytes int64
	bytesRead  int
	result     string
}

func (w bodyReadWait) snapshot() *RequestBodyReadWait {
	if w.startedAt.IsZero() {
		return nil
	}
	return &RequestBodyReadWait{
		StartedAt: DiagnosticTime(w.startedAt), FinishedAt: DiagnosticTime(w.finishedAt),
		DurationMS: max(0, w.duration.Milliseconds()), AfterBytes: w.afterBytes,
		BytesRead: w.bytesRead, Result: w.result,
	}
}

type requestBodyReadDiagnostics struct {
	startedAt, finishedAt, firstDataAt, lastDataAt time.Time
	bytesRead                                      int64
	readCalls                                      int
	readTime                                       time.Duration
	maxWait, maxWaitAfterFirstData                 bodyReadWait
}

type diagnosticBodyReader struct {
	reader io.Reader
	now    func() time.Time
	stats  requestBodyReadDiagnostics
}

func (r *diagnosticBodyReader) Read(p []byte) (int, error) {
	started := r.now()
	n, err := r.reader.Read(p)
	finished := r.now()
	wait := bodyReadWait{
		startedAt: started, finishedAt: finished, duration: finished.Sub(started),
		afterBytes: r.stats.bytesRead, bytesRead: n, result: "data",
	}
	switch {
	case errors.Is(err, io.EOF):
		wait.result = "eof"
	case err != nil:
		wait.result = "error"
	case n == 0:
		wait.result = "empty"
	}
	r.stats.readCalls++
	r.stats.readTime += wait.duration
	if r.stats.maxWait.startedAt.IsZero() || wait.duration > r.stats.maxWait.duration {
		r.stats.maxWait = wait
	}
	if r.stats.bytesRead > 0 && (r.stats.maxWaitAfterFirstData.startedAt.IsZero() || wait.duration > r.stats.maxWaitAfterFirstData.duration) {
		r.stats.maxWaitAfterFirstData = wait
	}
	if n > 0 {
		if r.stats.firstDataAt.IsZero() {
			r.stats.firstDataAt = finished
		}
		r.stats.lastDataAt = finished
		r.stats.bytesRead += int64(n)
	}
	return n, err
}

func (r *diagnosticBodyReader) finish(ctx context.Context) {
	r.stats.finishedAt = r.now()
	if timeline, ok := ctx.Value(requestTimelineKey{}).(*requestTimeline); ok {
		timeline.mu.Lock()
		stats := r.stats
		timeline.bodyRead = &stats
		timeline.mu.Unlock()
	}
}

func RequestBodyReadSnapshot(ctx context.Context) *RequestBodyRead {
	timeline, ok := ctx.Value(requestTimelineKey{}).(*requestTimeline)
	if !ok {
		return nil
	}
	timeline.mu.Lock()
	defer timeline.mu.Unlock()
	stats := timeline.bodyRead
	if stats == nil {
		return nil
	}
	result := &RequestBodyRead{
		StartedAt: DiagnosticTime(stats.startedAt), FinishedAt: DiagnosticTime(stats.finishedAt),
		BytesRead: stats.bytesRead, ReadCalls: stats.readCalls,
		ElapsedMS:   max(0, stats.finishedAt.Sub(stats.startedAt).Milliseconds()),
		ReadMS:      max(0, stats.readTime.Milliseconds()),
		MaxReadWait: stats.maxWait.snapshot(), MaxReadWaitAfterFirstData: stats.maxWaitAfterFirstData.snapshot(),
	}
	if !stats.firstDataAt.IsZero() {
		result.FirstDataAt = DiagnosticTime(stats.firstDataAt)
		result.LastDataAt = DiagnosticTime(stats.lastDataAt)
		result.FirstDataWaitMS = max(0, stats.firstDataAt.Sub(stats.startedAt).Milliseconds())
	}
	return result
}
