package common

import (
	"crypto/tls"
	"maps"
	"net/http/httptrace"
	"sync"
	"time"
)

// UpstreamTransportDiagnostics records bounded metadata for one Client.Do.
// Hooks may run concurrently, outlive Do, or repeat during transparent retries.
// No request/response content, headers, URLs or raw errors are captured.
type UpstreamTransportDiagnostics struct {
	mu        sync.Mutex
	startedAt time.Time
	events    []upstreamTransportEvent
	counts    map[string]int
	truncated bool
}

type upstreamTransportEvent struct {
	Name          string `json:"name"`
	ElapsedMS     int64  `json:"elapsed_ms"`
	Failed        bool   `json:"failed,omitempty"`
	RemoteAddress string `json:"remote_address,omitempty"`
	Reused        bool   `json:"reused,omitempty"`
	WasIdle       bool   `json:"was_idle,omitempty"`
	IdleMS        int64  `json:"idle_ms,omitempty"`
}

func NewUpstreamTransportDiagnostics(startedAt time.Time) *UpstreamTransportDiagnostics {
	return &UpstreamTransportDiagnostics{startedAt: startedAt, counts: make(map[string]int)}
}

func (d *UpstreamTransportDiagnostics) record(event upstreamTransportEvent) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.counts[event.Name]++
	if len(d.events) >= 40 {
		d.truncated = true
		return
	}
	event.ElapsedMS = max(0, time.Since(d.startedAt).Milliseconds())
	d.events = append(d.events, event)
}

func (d *UpstreamTransportDiagnostics) Trace() *httptrace.ClientTrace {
	return &httptrace.ClientTrace{
		GetConn: func(string) { d.record(upstreamTransportEvent{Name: "get_connection"}) },
		GotConn: func(info httptrace.GotConnInfo) {
			event := upstreamTransportEvent{Name: "connection_acquired", Reused: info.Reused, WasIdle: info.WasIdle, IdleMS: max(0, info.IdleTime.Milliseconds())}
			if info.Conn != nil && info.Conn.RemoteAddr() != nil {
				event.RemoteAddress = info.Conn.RemoteAddr().String()
			}
			d.record(event)
		},
		DNSStart: func(httptrace.DNSStartInfo) { d.record(upstreamTransportEvent{Name: "dns_started"}) },
		DNSDone: func(info httptrace.DNSDoneInfo) {
			d.record(upstreamTransportEvent{Name: "dns_finished", Failed: info.Err != nil})
		},
		ConnectStart: func(string, string) { d.record(upstreamTransportEvent{Name: "tcp_started"}) },
		ConnectDone: func(_, _ string, err error) {
			d.record(upstreamTransportEvent{Name: "tcp_finished", Failed: err != nil})
		},
		TLSHandshakeStart: func() { d.record(upstreamTransportEvent{Name: "tls_started"}) },
		TLSHandshakeDone: func(_ tls.ConnectionState, err error) {
			d.record(upstreamTransportEvent{Name: "tls_finished", Failed: err != nil})
		},
		WroteHeaders: func() { d.record(upstreamTransportEvent{Name: "headers_written"}) },
		WroteRequest: func(info httptrace.WroteRequestInfo) {
			d.record(upstreamTransportEvent{Name: "request_written", Failed: info.Err != nil})
		},
		GotFirstResponseByte: func() { d.record(upstreamTransportEvent{Name: "first_response_byte"}) },
	}
}

func (d *UpstreamTransportDiagnostics) Snapshot() map[string]any {
	d.mu.Lock()
	events := append([]upstreamTransportEvent(nil), d.events...)
	counts := maps.Clone(d.counts)
	truncated := d.truncated
	d.mu.Unlock()

	snapshot := map[string]any{"events": events, "event_counts": counts, "truncated": truncated}
	// Never pair callbacks from different transport attempts (or Happy Eyeballs
	// dials). Keep their raw events, but omit ambiguous derived durations.
	if truncated || counts["get_connection"] != 1 || counts["connection_acquired"] != 1 || counts["request_written"] > 1 {
		return snapshot
	}
	byName := make(map[string]upstreamTransportEvent, len(events))
	for _, event := range events {
		byName[event.Name] = event
	}
	for _, phase := range []struct{ name, start, end string }{
		{"connection_acquire_ms", "get_connection", "connection_acquired"},
		{"dns_ms", "dns_started", "dns_finished"},
		{"tcp_connect_ms", "tcp_started", "tcp_finished"},
		{"tls_handshake_ms", "tls_started", "tls_finished"},
		{"request_write_ms", "connection_acquired", "request_written"},
		{"body_write_ms", "headers_written", "request_written"},
		{"response_wait_ms", "request_written", "first_response_byte"},
	} {
		start, end := byName[phase.start], byName[phase.end]
		if counts[phase.start] == 1 && counts[phase.end] == 1 && !start.Failed && !end.Failed && end.ElapsedMS >= start.ElapsedMS {
			snapshot[phase.name] = end.ElapsedMS - start.ElapsedMS
		}
	}
	return snapshot
}
