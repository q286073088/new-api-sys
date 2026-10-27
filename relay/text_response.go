package relay

import (
	"bytes"
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/gjson"
)

// textResponseWriter holds only the pre-output prelude, not the generated
// stream. Role/start/usage-only frames and keepalives must not commit HTTP 200.
// Scanner keepalives may write concurrently with upstream frames.
type textResponseWriter struct {
	gin.ResponseWriter
	mu       sync.Mutex
	pending  bytes.Buffer
	frame    bytes.Buffer
	status   int
	released bool
}

func guardTextResponse(c *gin.Context) func(*types.NewAPIError) *types.NewAPIError {
	original := c.Writer
	headers := original.Header().Clone()
	writer := &textResponseWriter{ResponseWriter: original, status: http.StatusOK}
	c.Writer = writer
	return func(apiErr *types.NewAPIError) *types.NewAPIError {
		writer.mu.Lock()
		defer writer.mu.Unlock()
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
		if original.Written() {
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
func (w *textResponseWriter) WriteString(s string) (int, error) { return w.Write([]byte(s)) }
func (w *textResponseWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.released {
		return w.ResponseWriter.Write(p)
	}
	w.pending.Write(p)
	if strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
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
		return 0, errors.New("upstream response prelude exceeds limit without output")
	}

	return len(p), nil
}
func (w *textResponseWriter) Flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.released {
		w.ResponseWriter.Flush()
	}
}
func (w *textResponseWriter) release() error {
	if w.released {
		return nil
	}
	w.released = true
	w.ResponseWriter.WriteHeader(w.status)
	_, err := w.ResponseWriter.Write(w.pending.Bytes())
	w.pending.Reset()
	w.frame.Reset()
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
