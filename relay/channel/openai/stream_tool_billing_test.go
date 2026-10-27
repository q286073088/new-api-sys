package openai

import (
	"fmt"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestObserveStreamChoicesDedupesFunctionCallNames(t *testing.T) {
	info := &relaycommon.RelayInfo{StreamStatus: relaycommon.NewStreamStatus()}
	seen := make(map[string]struct{})
	var names []string

	chunks := []string{
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"get_weather","arguments":""}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"q\":"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"x\"}"}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"c2","type":"function","function":{"name":"get_time","arguments":""}}]}}]}`,
		`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"function":{"arguments":"{}"}}]}}]}`,
	}
	for _, chunk := range chunks {
		observeStreamChoices(info, chunk, seen, &names)
	}

	require.Len(t, names, 2)
	assert.Equal(t, []string{"get_weather", "get_time"}, names)
	assert.Empty(t, info.StreamStatus.ResponseOutcome(), "tool call deltas carry no finish reason")

	observeStreamChoices(info, `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`, seen, &names)
	info.StreamStatus.FinalizeProtocolOutcome()
	assert.Equal(t, "completed", info.StreamStatus.ResponseOutcome())
	assert.False(t, info.PerformanceBusinessRejection)

	filtered := &relaycommon.RelayInfo{StreamStatus: relaycommon.NewStreamStatus()}
	observeStreamChoices(filtered, `{"choices":[{"index":0,"delta":{},"finish_reason":"content_filter"}]}`, map[string]struct{}{}, &names)
	assert.True(t, filtered.PerformanceBusinessRejection)
}

func TestOaiStreamHandlerOmitsEmptyToolCallIdentity(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	// Some OpenAI-compatible upstreams repeat an empty id/name on continuation
	// deltas; clients merging with `delta.name ?? previous.name` then lose the call.
	start := `{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"diagnostic_echo","arguments":""}}]}}]}`
	body := strings.Join([]string{
		"data: " + start,
		`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"","function":{"name":"","arguments":"{\"text\":"}},{"index":1,"id":"call_2","type":"function","function":{"name":"get_time","arguments":""}}]}}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"name":"","arguments":"\"hi\"}"}},{"index":1,"function":{"name":"","arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":5,"total_tokens":8}}`,
		`data: [DONE]`,
		``,
	}, "\n")

	c, recorder, resp, info := newResponsesChatTestContext(t, body, true)
	info.RelayMode = relayconstant.RelayModeChatCompletions

	usage, err := OaiStreamHandler(c, info, resp)
	require.Nil(t, err)
	require.NotNil(t, usage)
	assert.Equal(t, 3, usage.PromptTokens)
	assert.Equal(t, 5, usage.CompletionTokens)
	assert.Equal(t, 8, usage.TotalTokens)

	assert.Equal(t, strings.Join([]string{
		"data: " + start,
		`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"{\"text\":"}},{"index":1,"id":"call_2","type":"function","function":{"name":"get_time","arguments":""}}]}}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"hi\"}"}},{"index":1,"function":{"arguments":"{}"}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":5,"total_tokens":8}}`,
		`data: [DONE]`,
		``,
	}, "\n\n"), recorder.Body.String())
}

func TestOaiStreamHandlerPreservesFinalChoicesWithUsage(t *testing.T) {
	oldMode := gin.Mode()
	gin.SetMode(gin.TestMode)
	t.Cleanup(func() { gin.SetMode(oldMode) })

	oldTimeout := constant.StreamingTimeout
	constant.StreamingTimeout = 30
	t.Cleanup(func() { constant.StreamingTimeout = oldTimeout })

	tests := []struct {
		name                 string
		firstChoices         string
		lastChoices          string
		wantArguments        string
		wantContent          string
		wantReasoning        string
		wantFinish           string
		wantInvalidArguments bool
	}{
		{
			name:          "final tool arguments",
			firstChoices:  `[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"bash_process","arguments":"{\"action\":\"poll\",\"processId\":\"dbe32e3c-f142-f233-ac67-b4878facd1b4"}}]}}]`,
			lastChoices:   `[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"}"}}]},"finish_reason":"tool_calls"}]`,
			wantArguments: `{"action":"poll","processId":"dbe32e3c-f142-f233-ac67-b4878facd1b4"}`,
			wantFinish:    "tool_calls",
		},
		{
			name:          "tool tail after finish reason",
			firstChoices:  `[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"bash_process","arguments":"{\"action\":\"poll\",\"processId\":\"dbe32e3c-f142-f233-ac67-b4878facd1b4"}}]},"finish_reason":"tool_calls"}]`,
			lastChoices:   `[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"}"}}]}}]`,
			wantArguments: `{"action":"poll","processId":"dbe32e3c-f142-f233-ac67-b4878facd1b4"}`,
			wantFinish:    "tool_calls",
		},
		{
			name:                 "upstream never sends argument tail",
			firstChoices:         `[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"bash_process","arguments":"{\"action\":\"poll\",\"processId\":\"dbe32e3c-f142-f233-ac67-b4878facd1b4"}}]},"finish_reason":"tool_calls"}]`,
			lastChoices:          `[]`,
			wantArguments:        `{"action":"poll","processId":"dbe32e3c-f142-f233-ac67-b4878facd1b4`,
			wantFinish:           "tool_calls",
			wantInvalidArguments: true,
		},
		{
			name:          "terminal tool choice",
			firstChoices:  `[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_1","type":"function","function":{"name":"bash_process","arguments":"{\"action\":\"poll\"}"}}]}}]`,
			lastChoices:   `[{"index":0,"delta":{},"finish_reason":"tool_calls"}]`,
			wantArguments: `{"action":"poll"}`,
			wantFinish:    "tool_calls",
		},
		{
			name:         "usage-only choice list",
			firstChoices: `[{"index":0,"delta":{"content":"hello"},"finish_reason":"stop"}]`,
			lastChoices:  `[]`,
			wantContent:  "hello",
			wantFinish:   "stop",
		},
		{
			name:         "final text",
			firstChoices: `[{"index":0,"delta":{"role":"assistant","content":"hel"}}]`,
			lastChoices:  `[{"index":0,"delta":{"content":"lo"},"finish_reason":"stop"}]`,
			wantContent:  "hello",
			wantFinish:   "stop",
		},
		{
			name:          "final reasoning",
			firstChoices:  `[{"index":0,"delta":{"role":"assistant","reasoning_content":"rea"}}]`,
			lastChoices:   `[{"index":0,"delta":{"reasoning_content":"son"},"finish_reason":"stop"}]`,
			wantReasoning: "reason",
			wantFinish:    "stop",
		},
	}
	for _, tt := range tests {
		for _, includeUsage := range []bool{false, true} {
			for _, forceFormat := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/include_usage=%t/force_format=%t", tt.name, includeUsage, forceFormat), func(t *testing.T) {
					first := fmt.Sprintf(`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":%s}`, tt.firstChoices)
					last := fmt.Sprintf(`{"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":%s,"usage":{"prompt_tokens":3,"completion_tokens":5,"total_tokens":8}}`, tt.lastChoices)
					body := "data: " + first + "\n\ndata: " + last + "\n\ndata: [DONE]\n\n"
					c, recorder, resp, info := newResponsesChatTestContext(t, body, true)
					info.RelayMode = relayconstant.RelayModeChatCompletions
					info.ShouldIncludeUsage = includeUsage
					info.ChannelSetting.ForceFormat = forceFormat

					usage, err := OaiStreamHandler(c, info, resp)
					require.Nil(t, err)
					require.NotNil(t, usage)
					assert.Equal(t, 3, usage.PromptTokens)
					assert.Equal(t, 5, usage.CompletionTokens)
					assert.Equal(t, 8, usage.TotalTokens)
					assert.Equal(t, 200, recorder.Code)
					assert.True(t, strings.HasSuffix(recorder.Body.String(), "data: [DONE]\n\n"))

					var arguments, content, reasoning, finish string
					var usageFrames int
					for line := range strings.SplitSeq(recorder.Body.String(), "\n") {
						data, ok := strings.CutPrefix(line, "data: ")
						if !ok || data == "[DONE]" {
							continue
						}
						var chunk dto.ChatCompletionsStreamResponse
						require.NoError(t, common.UnmarshalJsonStr(data, &chunk))
						if chunk.Usage != nil {
							usageFrames++
						}
						for _, choice := range chunk.Choices {
							content += choice.Delta.GetContentString()
							reasoning += choice.Delta.GetReasoningContent()
							for _, tool := range choice.Delta.ToolCalls {
								arguments += tool.Function.Arguments
							}
							if choice.FinishReason != nil {
								finish = *choice.FinishReason
							}
						}
					}
					if tt.wantArguments != "" {
						var parsed map[string]any
						err := common.UnmarshalJsonStr(arguments, &parsed)
						if tt.wantInvalidArguments {
							assert.Error(t, err, "the relay must not invent a tail missing from upstream")
						} else {
							assert.NoError(t, err, "tool arguments must remain complete JSON")
						}
					}
					assert.Equal(t, tt.wantArguments, arguments)
					assert.Equal(t, tt.wantContent, content)
					assert.Equal(t, tt.wantReasoning, reasoning)
					assert.Equal(t, tt.wantFinish, finish)
					if tt.lastChoices == "[]" && !includeUsage {
						assert.Zero(t, usageFrames, "usage-only frames should still be omitted")
					} else {
						assert.Equal(t, 1, usageFrames)
					}
				})
			}
		}
	}
}
