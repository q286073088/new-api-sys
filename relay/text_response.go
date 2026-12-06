package relay

import (
	"bytes"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

const textResponseKeepaliveOnlyKey = "text_response_keepalive_only"

func settleInterruptedTextResponse(c *gin.Context, info *relaycommon.RelayInfo, mappedModelName string, usage *dto.Usage, apiErr *types.NewAPIError) {
	if apiErr == nil || apiErr.GetErrorCode() != service.ErrorCodeStreamIncomplete || usage == nil || info == nil || info.AudioUsage {
		return
	}
	if !service.IsInterruptedTextBillingModel(mappedModelName) || !textResponseHasDeliveredOutput(c) {
		return
	}
	if err := service.PostInterruptedTextConsumeQuota(c, info, mappedModelName, usage, nil); err != nil {
		logger.LogError(c, "partial text settlement failed: "+err.Error())
	}
}

func textResponseHasDeliveredOutput(c *gin.Context) bool {
	if c == nil || c.Writer == nil {
		return false
	}
	writer, ok := helper.UnwrapWriterAs[interface {
		TextResponseDiagnostics() relaycommon.TextResponseDiagnostics
	}](c.Writer)
	if !ok {
		return false
	}
	return !writer.TextResponseDiagnostics().FirstOutputWrittenAt.IsZero()
}

// textResponseWriter buffers the pre-output prelude, while SSE keepalives
// commit the transport and reach the client without releasing that prelude.
// Scanner keepalives may write concurrently with upstream frames.
type textResponseWriter struct {
	gin.ResponseWriter
	mu                 sync.Mutex
	pending            bytes.Buffer
	frame              bytes.Buffer
	status             int
	committed          bool
	released           bool
	keepaliveOnly      bool
	diagnosticState    relaycommon.TextResponseDiagnostics
	trackOutputWrites  bool
	diagnosticSnapshot atomic.Pointer[relaycommon.TextResponseDiagnostics]
}

func guardTextResponse(c *gin.Context) func(*types.NewAPIError) *types.NewAPIError {
	original := c.Writer
	headers := original.Header().Clone()
	writer := &textResponseWriter{
		ResponseWriter: original,
		status:         http.StatusOK,
		committed:      original.Written(),
		keepaliveOnly:  original.Written() && c.GetBool(textResponseKeepaliveOnlyKey),
	}
	c.Writer = writer
	return func(apiErr *types.NewAPIError) *types.NewAPIError {
		writer.mu.Lock()
		defer writer.mu.Unlock()
		defer func() {
			c.Set(relaycommon.TextResponseDiagnosticsContextKey, writer.TextResponseDiagnostics())
			c.Set(textResponseKeepaliveOnlyKey, original.Written() && writer.keepaliveOnly)
		}()
		c.Writer = original
		if apiErr == nil {
			if err := writer.release(); err != nil {
				common.SetContextKey(c, constant.ContextKeyResponseBodyWritten, false)
				return types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusBadGateway, types.ErrOptionWithSkipRetry())
			}
			original.Flush()
			return nil
		}
		if apiErr.GetErrorCode() == service.ErrorCodeEmptyResponse || apiErr.GetErrorCode() == service.ErrorCodeStreamIncomplete {
			apiErr.StatusCode = http.StatusBadGateway
		}
		if original.Written() && !writer.keepaliveOnly {
			common.SetContextKey(c, constant.ContextKeyRelayPayloadWritten, true)
			types.ErrOptionWithSkipRetry()(apiErr)
		}
		if !original.Written() {
			common.SetContextKey(c, constant.ContextKeyResponseBodyWritten, false)
			for key := range original.Header() {
				delete(original.Header(), key)
			}
			for key, values := range headers {
				original.Header()[key] = values
			}
			c.Set("event_stream_headers_set", false)
		}
		return apiErr
	}
}

// TrackTextOutputWrites enables successful output-write tracking for partial billing.
func (w *textResponseWriter) TrackTextOutputWrites() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.trackOutputWrites = true
}

// TextResponseDiagnostics does not wait for an in-progress downstream write.
func (w *textResponseWriter) TextResponseDiagnostics() relaycommon.TextResponseDiagnostics {
	var result relaycommon.TextResponseDiagnostics
	if snapshot := w.diagnosticSnapshot.Load(); snapshot != nil {
		result = *snapshot
	}
	result.SnapshotAt = time.Now()
	return result
}

// The caller holds mu; readers get an immutable snapshot without taking it.
func (w *textResponseWriter) publishDiagnostics() {
	snapshot := w.diagnosticState
	w.diagnosticSnapshot.Store(&snapshot)
}

func (w *textResponseWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (w *textResponseWriter) WriteHeader(code int) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.released && code > 0 {
		w.status = code
		return
	}
	if code > 0 {
		w.ResponseWriter.WriteHeader(code)
	}
}
func (w *textResponseWriter) WriteHeaderNow() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.released {
		w.ResponseWriter.WriteHeaderNow()
	}
}

// WriteKeepalive commits only the SSE transport and writes a keepalive directly
// to the downstream connection. The response body remains buffered so an
// attempt that fails before business output can still be retried.
func (w *textResponseWriter) WriteKeepalive(keepalive []byte) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if !w.committed {
		w.ResponseWriter.WriteHeader(w.status)
		w.committed = true
		w.keepaliveOnly = true
	}
	written, err := w.ResponseWriter.Write(keepalive)
	if err != nil {
		w.keepaliveOnly = false
		return err
	}
	if written != len(keepalive) {
		w.keepaliveOnly = false
		return io.ErrShortWrite
	}
	return nil
}

func (w *textResponseWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }
func (w *textResponseWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.released {
		written, err := w.ResponseWriter.Write(p)
		if w.trackOutputWrites && err == nil && written == len(p) && containsTextOutputData(p) {
			w.diagnosticState.OutputWriteCount++
			w.publishDiagnostics()
		}
		return written, err
	}
	w.pending.Write(p)
	if strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
		w.diagnosticState.BufferedBytes = w.pending.Len()
		w.publishDiagnostics()
		w.frame.Write(p)
		for {
			line, err := w.frame.ReadString('\n')
			if err != nil {
				w.frame.Reset()
				w.frame.WriteString(line)
				break
			}
			data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
			if ok && textStreamHasOutput(strings.TrimSpace(data)) {
				if w.diagnosticState.FirstOutputObservedAt.IsZero() {
					w.diagnosticState.FirstOutputObservedAt = time.Now()
					w.publishDiagnostics()
				}
				if err := w.release(); err != nil {
					return 0, err
				}
				break
			}
		}
	}
	if !w.released && strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") && w.pending.Len() > 256<<10 {
		w.pending.Reset()
		w.frame.Reset()
		w.diagnosticState.BufferedBytes = 0
		w.publishDiagnostics()
		return 0, errors.New("upstream response prelude exceeds limit without output")
	}

	return len(p), nil
}
func containsTextOutputData(data []byte) bool {
	for line := range strings.SplitSeq(string(data), "\n") {
		data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
		if ok && textStreamHasOutput(strings.TrimSpace(data)) {
			return true
		}
	}
	return false
}

func (w *textResponseWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.released || w.committed {
		w.ResponseWriter.Flush()
	}
}
func (w *textResponseWriter) release() error {
	if w.released {
		return nil
	}
	w.released = true
	w.keepaliveOnly = false
	if !w.committed {
		w.ResponseWriter.WriteHeader(w.status)
		w.committed = true
	}
	outputWritten := w.trackOutputWrites && containsTextOutputData(w.pending.Bytes())
	written, err := w.ResponseWriter.Write(w.pending.Bytes())
	if err == nil && written != w.pending.Len() {
		err = io.ErrShortWrite
	}
	w.pending.Reset()
	w.frame.Reset()
	w.diagnosticState.BufferedBytes = 0
	if err == nil && !w.diagnosticState.FirstOutputObservedAt.IsZero() && w.diagnosticState.FirstOutputWrittenAt.IsZero() {
		w.diagnosticState.FirstOutputWrittenAt = time.Now()
	}
	if err == nil && outputWritten {
		w.diagnosticState.OutputWriteCount++
	}
	w.publishDiagnostics()
	return err
}

// Inspect protocol output fields, never ids, roles, finish reasons or input
// usage. Tool calls, reasoning, refusals and multimodal payloads are output too.
func textStreamHasOutput(data string) bool {
	root := gjson.Parse(data)
	if root.IsArray() {
		for _, event := range root.Array() {
			if textStreamHasOutput(event.Raw) {
				return true
			}
		}
		return false
	}
	for _, choice := range root.Get("choices").Array() {
		for _, path := range []string{"text", "delta.content", "delta.reasoning_content", "delta.reasoning", "delta.refusal", "delta.audio.data", "delta.function_call.name", "delta.function_call.arguments"} {
			if value := choice.Get(path); value.Type == gjson.String && value.Str != "" {
				return true
			}
		}
		for _, part := range choice.Get("delta.content").Array() {
			if part.Get("text").String() != "" || part.Get("image_url.url").String() != "" {
				return true
			}
		}
		for _, call := range choice.Get("delta.tool_calls").Array() {
			if call.Get("function.name").String() != "" || call.Get("function.arguments").String() != "" {
				return true
			}
		}
	}
	for _, candidate := range root.Get("candidates").Array() {
		for _, part := range candidate.Get("content.parts").Array() {
			if part.Get("text").String() != "" || part.Get("inlineData.data").String() != "" || part.Get("functionCall.name").String() != "" {
				return true
			}
		}
	}
	eventType := root.Get("type").String()
	switch eventType {
	case "content_block_delta":
		for _, path := range []string{"delta.text", "delta.thinking", "delta.partial_json", "delta.signature"} {
			if root.Get(path).String() != "" {
				return true
			}
		}
	case "content_block_start":
		for _, path := range []string{"content_block.text", "content_block.thinking", "content_block.name"} {
			if root.Get(path).String() != "" {
				return true
			}
		}
	case "response.output_text.delta", "response.function_call_arguments.delta", "response.reasoning_summary_text.delta", "response.reasoning_text.delta", "response.refusal.delta", "response.audio.delta":
		return root.Get("delta").String() != ""
	case "response.output_item.added", "response.output_item.done":
		item := root.Get("item")
		if item.Get("name").String() != "" || item.Get("arguments").String() != "" || item.Get("result").String() != "" {
			return true
		}
	}
	return false
}
