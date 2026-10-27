package common

import (
	"fmt"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/relaykit/types"

	"github.com/stretchr/testify/assert"
)

func TestStreamStatus_SetEndReason_FirstWins(t *testing.T) {
	t.Parallel()
	s := NewStreamStatus()

	s.SetEndReason(StreamEndReasonDone, nil)
	s.SetEndReason(StreamEndReasonTimeout, nil)
	s.SetEndReason(StreamEndReasonClientGone, fmt.Errorf("context canceled"))

	assert.Equal(t, StreamEndReasonDone, s.EndReason)
	assert.Nil(t, s.EndError)
}

func TestStreamStatus_SetEndReason_WithError(t *testing.T) {
	t.Parallel()
	s := NewStreamStatus()

	expectedErr := fmt.Errorf("read: connection reset")
	s.SetEndReason(StreamEndReasonScannerErr, expectedErr)

	assert.Equal(t, StreamEndReasonScannerErr, s.EndReason)
	assert.Equal(t, expectedErr, s.EndError)
}

func TestStreamStatus_TerminalDoesNotHideWorkerFailure(t *testing.T) {
	t.Parallel()
	s := NewStreamStatusRequiringTerminal(types.RelayFormatOpenAI)
	s.ObserveDone()
	s.SetEndReason(StreamEndReasonDone, nil)
	err := fmt.Errorf("handler failed while draining queued events")
	s.SetEndReason(StreamEndReasonPanic, err)
	assert.Equal(t, StreamEndReasonDone, s.EndReason)
	assert.False(t, s.IsNormalEnd())
	reason, cause := s.TransportFailure()
	assert.Equal(t, StreamEndReasonPanic, reason)
	assert.ErrorIs(t, cause, err)
}

func TestStreamStatus_SetEndReason_NilSafe(t *testing.T) {
	t.Parallel()
	var s *StreamStatus
	s.SetEndReason(StreamEndReasonDone, nil)
}

func TestStreamStatus_SetEndReason_Concurrent(t *testing.T) {
	t.Parallel()
	s := NewStreamStatus()

	reasons := []StreamEndReason{
		StreamEndReasonDone,
		StreamEndReasonTimeout,
		StreamEndReasonClientGone,
		StreamEndReasonScannerErr,
		StreamEndReasonHandlerStop,
		StreamEndReasonEOF,
		StreamEndReasonPanic,
		StreamEndReasonPingFail,
	}

	var wg sync.WaitGroup
	for _, r := range reasons {
		wg.Add(1)
		go func(reason StreamEndReason) {
			defer wg.Done()
			s.SetEndReason(reason, nil)
		}(r)
	}
	wg.Wait()

	assert.NotEqual(t, StreamEndReasonNone, s.EndReason)
}

func TestStreamStatus_RecordError_Basic(t *testing.T) {
	t.Parallel()
	s := NewStreamStatus()

	s.RecordError("bad json")
	s.RecordError("another bad json")
	s.RecordError("client gone")

	assert.True(t, s.HasErrors())
	assert.Equal(t, 3, s.TotalErrorCount())
	assert.Len(t, s.Errors, 3)
}

func TestStreamStatus_RecordError_CapAtMax(t *testing.T) {
	t.Parallel()
	s := NewStreamStatus()

	for i := range 30 {
		s.RecordError(fmt.Sprintf("error_%d", i))
	}

	assert.Equal(t, maxStreamErrorEntries, len(s.Errors))
	assert.Equal(t, 30, s.TotalErrorCount())
}

func TestStreamStatus_RecordError_NilSafe(t *testing.T) {
	t.Parallel()
	var s *StreamStatus
	s.RecordError("should not panic")
}

func TestStreamStatus_RecordError_Concurrent(t *testing.T) {
	t.Parallel()
	s := NewStreamStatus()

	var wg sync.WaitGroup
	for i := range 100 {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			s.RecordError(fmt.Sprintf("error_%d", idx))
		}(i)
	}
	wg.Wait()

	assert.Equal(t, 100, s.TotalErrorCount())
	assert.LessOrEqual(t, len(s.Errors), maxStreamErrorEntries)
}

func TestStreamStatus_HasErrors_Empty(t *testing.T) {
	t.Parallel()
	s := NewStreamStatus()
	assert.False(t, s.HasErrors())
	assert.Equal(t, 0, s.TotalErrorCount())
}

func TestStreamStatus_HasErrors_NilSafe(t *testing.T) {
	t.Parallel()
	var s *StreamStatus
	assert.False(t, s.HasErrors())
	assert.Equal(t, 0, s.TotalErrorCount())
}

func TestStreamStatus_IsNormalEnd(t *testing.T) {
	t.Parallel()
	tests := []struct {
		reason StreamEndReason
		normal bool
	}{
		{StreamEndReasonDone, true},
		{StreamEndReasonEOF, true},
		{StreamEndReasonHandlerStop, true},
		{StreamEndReasonTimeout, false},
		{StreamEndReasonClientGone, false},
		{StreamEndReasonScannerErr, false},
		{StreamEndReasonPanic, false},
		{StreamEndReasonPingFail, false},
		{StreamEndReasonNone, false},
	}
	for _, tt := range tests {
		s := NewStreamStatus()
		s.SetEndReason(tt.reason, nil)
		assert.Equal(t, tt.normal, s.IsNormalEnd(), "reason=%s", tt.reason)
	}
}

func TestStreamStatus_IsNormalEnd_NilSafe(t *testing.T) {
	t.Parallel()
	var s *StreamStatus
	assert.True(t, s.IsNormalEnd())
}

func TestStreamStatus_ProtocolIncompleteRequiresTerminalEvent(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name         string
		prepare      func(*StreamStatus)
		normal       bool
		incomplete   bool
		wantFinalize bool
	}{
		{
			name:    "protocol without a terminal contract ends at EOF normally",
			prepare: func(s *StreamStatus) { s.SetEndReason(StreamEndReasonEOF, nil) },
			normal:  true,
		},
		{
			name: "contract without terminal event is truncated",
			prepare: func(s *StreamStatus) {
				s.RequireTerminal()
				s.SetEndReason(StreamEndReasonEOF, nil)
			},
			incomplete:   true,
			wantFinalize: true,
		},
		{
			name: "contract with terminal event seen is complete",
			prepare: func(s *StreamStatus) {
				s.RequireTerminal()
				s.MarkCompleted()
				s.SetEndReason(StreamEndReasonEOF, nil)
			},
			normal: true,
		},
		{
			name: "foreign DONE sentinel is not a protocol terminal",
			prepare: func(s *StreamStatus) {
				s.RequireTerminal()
				s.ObserveDone()
				s.SetEndReason(StreamEndReasonEOF, nil)
			},
			incomplete:   true,
			wantFinalize: true,
		},
		{
			name: "explicit upstream failure is not a truncation",
			prepare: func(s *StreamStatus) {
				s.RequireTerminal()
				s.MarkFailed("server_error", "server_error", 500)
				s.SetEndReason(StreamEndReasonEOF, nil)
			},
			normal: true,
		},
		{
			name: "legitimate output limit stays a valid incomplete response",
			prepare: func(s *StreamStatus) {
				s.RequireTerminal()
				s.MarkIncomplete("max_output_tokens")
				s.SetEndReason(StreamEndReasonEOF, nil)
			},
			normal: true,
		},
		{
			name: "timeout is handled by its own end reason",
			prepare: func(s *StreamStatus) {
				s.RequireTerminal()
				s.SetEndReason(StreamEndReasonTimeout, nil)
			},
		},
		{
			name: "client gone is handled by its own end reason",
			prepare: func(s *StreamStatus) {
				s.RequireTerminal()
				s.SetEndReason(StreamEndReasonClientGone, nil)
			},
		},
		{
			name: "transport done still needs a protocol terminal",
			prepare: func(s *StreamStatus) {
				s.RequireTerminal()
				s.SetEndReason(StreamEndReasonDone, nil)
			},
			incomplete:   true,
			wantFinalize: true,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := NewStreamStatus()
			tc.prepare(s)
			assert.Equal(t, tc.normal, s.IsNormalEnd())
			assert.Equal(t, tc.incomplete, s.ProtocolIncomplete())

			s.FinalizeProtocolOutcome()
			if tc.wantFinalize {
				assert.Equal(t, IncompleteReasonMissingTerminal, s.IncompleteReason())
				assert.True(t, s.ProtocolIncomplete())
				assert.False(t, s.IsNormalEnd())
				assert.Equal(t, string(ResponseOutcomeIncomplete), s.ResponseOutcome())
			} else {
				// An adaptor-provided reason (output limit, content filter) is never
				// overwritten by the transport-level verdict.
				assert.NotEqual(t, IncompleteReasonMissingTerminal, s.IncompleteReason())
			}
		})
	}
}

func TestStreamStatus_RequiresTerminalSurvivesScannerReset(t *testing.T) {
	t.Parallel()
	s := NewStreamStatusRequiringTerminal(types.RelayFormatOpenAI)
	assert.True(t, s.RequiresTerminal())
	s.MarkFailed("server_error", "", 500)
	freshAttempt := s.NewAttempt()
	freshAttempt.ObserveDone()
	assert.Equal(t, "completed", freshAttempt.ResponseOutcome())

	fresh := NewStreamStatus()
	assert.False(t, fresh.RequiresTerminal())

	var nilStatus *StreamStatus
	assert.False(t, nilStatus.RequiresTerminal())
	assert.False(t, nilStatus.ProtocolIncomplete())
	nilStatus.FinalizeProtocolOutcome()
}

func TestStreamStatus_Summary(t *testing.T) {
	t.Parallel()

	s := NewStreamStatus()
	s.SetEndReason(StreamEndReasonDone, nil)
	summary := s.Summary()
	assert.Contains(t, summary, "reason=done")
	assert.NotContains(t, summary, "soft_errors")

	s2 := NewStreamStatus()
	s2.SetEndReason(StreamEndReasonTimeout, nil)
	s2.RecordError("bad json")
	s2.RecordError("write failed")
	summary2 := s2.Summary()
	assert.Contains(t, summary2, "reason=timeout")
	assert.Contains(t, summary2, "soft_errors=2")
}

func TestStreamStatus_Summary_NilSafe(t *testing.T) {
	t.Parallel()
	var s *StreamStatus
	assert.Equal(t, "StreamStatus<nil>", s.Summary())
}
