package common

import (
	"fmt"
	"strings"
	"sync"
	"time"
)

type StreamEndReason string

const (
	StreamEndReasonNone        StreamEndReason = ""
	StreamEndReasonDone        StreamEndReason = "done"
	StreamEndReasonTimeout     StreamEndReason = "timeout"
	StreamEndReasonClientGone  StreamEndReason = "client_gone"
	StreamEndReasonScannerErr  StreamEndReason = "scanner_error"
	StreamEndReasonHandlerStop StreamEndReason = "handler_stop"
	StreamEndReasonEOF         StreamEndReason = "eof"
	StreamEndReasonPanic       StreamEndReason = "panic"
	StreamEndReasonPingFail    StreamEndReason = "ping_fail"
)

// ResponseOutcome is the protocol-level result of one response, independent of
// how the transport ended. Adaptors mark it from the events they already parse.
type ResponseOutcome string

const (
	ResponseOutcomeUnknown    ResponseOutcome = ""
	ResponseOutcomeCompleted  ResponseOutcome = "completed"
	ResponseOutcomeFailed     ResponseOutcome = "failed"
	ResponseOutcomeIncomplete ResponseOutcome = "incomplete"
	ResponseOutcomeCancelled  ResponseOutcome = "cancelled"
)

// IncompleteReasonMissingTerminal marks a stream whose upstream closed the
// connection before sending the terminal event its protocol always sends.
const IncompleteReasonMissingTerminal = "missing_terminal_event"

const maxStreamErrorEntries = 20

type StreamErrorEntry struct {
	Message   string
	Timestamp time.Time
}

// StreamDiagnostics is published after all stream workers have stopped.
type StreamEventDiagnostic struct {
	At    time.Time `json:"at"`
	Type  string    `json:"type"`
	Bytes int       `json:"bytes"`
}

type StreamDiagnostics struct {
	ClientGoneAt           time.Time
	DrainStartedAt         time.Time
	DrainEndedAt           time.Time
	DrainTimedOut          bool
	DrainedAfterClientGone bool
	ScannedLines           int
	CommentLines           int
	BlankLines             int
	OtherLines             int

	RecentEvents             []StreamEventDiagnostic
	UsageEventSeen           bool
	TerminalEventSeen        bool
	UpstreamBodyClosedAt     time.Time
	ScannerErrorAt           time.Time
	ScannerErrorAfterCleanup bool

	StartedAt           time.Time
	EndedAt             time.Time
	FirstDataAt         time.Time
	LastReadAt          time.Time
	ReceivedEvents      int
	UpstreamStatus      int
	UpstreamProtocol    string
	UpstreamReadError   error
	IdleTimeoutSeconds  int
	WriteTimeoutSeconds int
	PingEnabled         bool
	PingIntervalSeconds int
}

type StreamStatus struct {
	EndReason   StreamEndReason
	EndError    error
	endOnce     sync.Once
	Diagnostics *StreamDiagnostics

	mu         sync.Mutex
	Errors     []StreamErrorEntry
	ErrorCount int

	response         ResponseOutcome
	errorCode        string
	errorType        string
	errorStatus      int
	incompleteReason string
	expectsTerminal  bool
	terminalSeen     bool
}

// StreamOutcome holds classification facts only; upstream messages never
// enter it because they may contain credentials or request content.
type StreamOutcome struct {
	EndReason        StreamEndReason
	HasErrors        bool
	ExpectsTerminal  bool
	Response         ResponseOutcome
	ErrorCode        string
	ErrorType        string
	ErrorStatus      int
	IncompleteReason string
}

func NewStreamStatus() *StreamStatus {
	return &StreamStatus{}
}

// NewStreamStatusRequiringTerminal creates the status for a protocol whose
// streams always end with an explicit terminal event.
func NewStreamStatusRequiringTerminal() *StreamStatus {
	return &StreamStatus{expectsTerminal: true}
}

func (s *StreamStatus) SetEndReason(reason StreamEndReason, err error) {
	if s == nil {
		return
	}
	s.endOnce.Do(func() {
		s.EndReason = reason
		s.EndError = err
	})
}

func (s *StreamStatus) RecordError(msg string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.ErrorCount++
	if len(s.Errors) < maxStreamErrorEntries {
		s.Errors = append(s.Errors, StreamErrorEntry{
			Message:   msg,
			Timestamp: time.Now(),
		})
	}
}

// RequireTerminal declares that the protocol always ends with an explicit
// terminal event, so a stream that ends without one was cut short.
func (s *StreamStatus) RequireTerminal() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expectsTerminal = true
}

// RequiresTerminal reports the declaration made by RequireTerminal. adaptors
// check it because StreamScannerHandler replaces the published status object.
func (s *StreamStatus) RequiresTerminal() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.expectsTerminal
}

// SetTerminalEventSeen records that the protocol terminal event arrived, as
// recognised from raw wire data. Adaptors only parse what they convert, so the
// scanner reports this and completion never depends on adaptor coverage.
func (s *StreamStatus) SetTerminalEventSeen() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.terminalSeen = true
}

// MarkCompleted, MarkIncomplete and MarkCancelled keep the first terminal seen;
// MarkFailed always wins because an error after completion is still a failure.
func (s *StreamStatus) MarkCompleted() {
	s.markTerminal(ResponseOutcomeCompleted, "")
}

func (s *StreamStatus) MarkIncomplete(reason string) {
	s.markTerminal(ResponseOutcomeIncomplete, reason)
}

func (s *StreamStatus) MarkCancelled() {
	s.markTerminal(ResponseOutcomeCancelled, "")
}

func (s *StreamStatus) markTerminal(outcome ResponseOutcome, incompleteReason string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.response != ResponseOutcomeUnknown {
		return
	}
	s.response = outcome
	s.incompleteReason = incompleteReason
}

// MarkFailed records a protocol failure. Empty details never erase details
// recorded earlier, so a bare error envelope keeps the structured error.
func (s *StreamStatus) MarkFailed(code, errorType string, status int) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.response = ResponseOutcomeFailed
	if code != "" {
		s.errorCode = code
	}
	if errorType != "" {
		s.errorType = errorType
	}
	if status != 0 {
		s.errorStatus = status
	}
}

func (s *StreamStatus) ResponseOutcome() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.response)
}

func (s *StreamStatus) ResponseFailed() bool {
	return s.ResponseOutcome() == string(ResponseOutcomeFailed)
}

func (s *StreamStatus) OutcomeSnapshot() StreamOutcome {
	if s == nil {
		return StreamOutcome{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return StreamOutcome{
		EndReason:        s.EndReason,
		HasErrors:        s.ErrorCount > 0,
		ExpectsTerminal:  s.expectsTerminal,
		Response:         s.response,
		ErrorCode:        s.errorCode,
		ErrorType:        s.errorType,
		ErrorStatus:      s.errorStatus,
		IncompleteReason: s.incompleteReason,
	}
}

func (s *StreamStatus) HasErrors() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ErrorCount > 0
}

func (s *StreamStatus) TotalErrorCount() int {
	if s == nil {
		return 0
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.ErrorCount
}

// IsNormalEnd reports a clean end. A protocol that always sends a terminal event
// only ends cleanly at EOF when it actually reached one.
func (s *StreamStatus) IsNormalEnd() bool {
	if s == nil {
		return true
	}
	switch s.EndReason {
	case StreamEndReasonDone, StreamEndReasonHandlerStop:
		return true
	case StreamEndReasonEOF:
		s.mu.Lock()
		defer s.mu.Unlock()
		return !s.protocolIncompleteLocked()
	}
	return false
}

// FinalizeProtocolOutcome records what the transport alone cannot say: a
// protocol that always ends with an explicit terminal event did not finish when
// upstream closed the connection first. Call it once every stream worker has
// stopped, so parsed events have had their chance to mark a terminal outcome.
func (s *StreamStatus) FinalizeProtocolOutcome() {
	if s == nil || !s.ProtocolIncomplete() {
		return
	}
	s.MarkIncomplete(IncompleteReasonMissingTerminal)
}

// ProtocolIncomplete reports a stream that never reached the terminal event its
// protocol always sends, so the client only received a truncated response.
func (s *StreamStatus) ProtocolIncomplete() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.protocolIncompleteLocked()
}

// protocolIncompleteLocked keeps the rule in one place for IsNormalEnd and
// ProtocolIncomplete. Legitimate incomplete reasons (output limit, content
// filter) are produced by the adaptor itself and stay valid.
func (s *StreamStatus) protocolIncompleteLocked() bool {
	if !s.expectsTerminal {
		return false
	}
	switch s.response {
	case ResponseOutcomeCompleted, ResponseOutcomeFailed, ResponseOutcomeCancelled:
		return false
	case ResponseOutcomeIncomplete:
		return s.incompleteReason == IncompleteReasonMissingTerminal
	}
	// A transport end could still be clean: every handler that owns a stream runs
	// the scanner, and each one reports the terminal event it saw on the wire.
	switch s.EndReason {
	case StreamEndReasonEOF, StreamEndReasonNone:
		return !s.terminalSeen
	}
	// timeout, panic, scanner errors and client disconnects already fail alone.
	return false
}

// IncompleteReason reports why a protocol announced an incomplete response.
func (s *StreamStatus) IncompleteReason() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.incompleteReason
}

func (s *StreamStatus) Summary() string {
	if s == nil {
		return "StreamStatus<nil>"
	}
	b := &strings.Builder{}
	fmt.Fprintf(b, "reason=%s", s.EndReason)
	if s.EndError != nil {
		fmt.Fprintf(b, " end_error=%q", s.EndError.Error())
	}
	s.mu.Lock()
	if s.ErrorCount > 0 {
		fmt.Fprintf(b, " soft_errors=%d", s.ErrorCount)
	}
	s.mu.Unlock()
	return b.String()
}
