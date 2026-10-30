package codex

import (
	"encoding/json"
	"testing"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/samber/lo"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetRequestURLAlphaSearch(t *testing.T) {
	adaptor := &Adaptor{}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{
			ChannelType:    constant.ChannelTypeCodex,
			ChannelBaseUrl: "https://chatgpt.com",
		},
		RelayMode: relayconstant.RelayModeAlphaSearch,
	}

	url, err := adaptor.GetRequestURL(info)
	require.NoError(t, err)
	assert.Equal(t, "https://chatgpt.com/backend-api/codex/alpha/search", url)
}

// The Codex backend rejects these fields, so the adaptor clears them rather
// than forwarding what the client sent.
func TestConvertOpenAIResponsesRequestDropsPenalties(t *testing.T) {
	adaptor := &Adaptor{}
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{ChannelType: constant.ChannelTypeCodex},
		RelayMode:   relayconstant.RelayModeResponses,
	}

	converted, err := adaptor.ConvertOpenAIResponsesRequest(nil, info, dto.OpenAIResponsesRequest{
		Model:            "gpt-5-codex",
		Input:            json.RawMessage(`"hello"`),
		MaxOutputTokens:  lo.ToPtr(uint(128)),
		Temperature:      lo.ToPtr(1.0),
		FrequencyPenalty: json.RawMessage(`1.5`),
		PresencePenalty:  json.RawMessage(`1.5`),
	})
	require.NoError(t, err)

	request, ok := converted.(dto.OpenAIResponsesRequest)
	require.True(t, ok)
	assert.Nil(t, request.MaxOutputTokens)
	assert.Nil(t, request.Temperature)
	assert.Nil(t, request.FrequencyPenalty)
	assert.Nil(t, request.PresencePenalty)
}

func TestConvertOpenAIResponsesRequestNormalizesResponsesLite(t *testing.T) {
	const liteHeader = "X-OpenAI-Internal-Codex-Responses-Lite"
	tests := []struct {
		name             string
		headers          map[string]string
		headerOverride   map[string]any
		relayMode        int
		reasoning        *dto.Reasoning
		compactReasoning *dto.Reasoning
		wantReasoning    *dto.Reasoning
		wantParallelRaw  string
	}{
		{
			name:            "lite header adds reasoning context and disables parallel tool calls",
			headers:         map[string]string{"x-openai-internal-codex-responses-lite": "true"},
			wantReasoning:   &dto.Reasoning{Context: json.RawMessage(`"all_turns"`)},
			wantParallelRaw: "false",
		},
		{
			name:    "lite header preserves existing reasoning fields and fixes context",
			headers: map[string]string{liteHeader: "1"},
			reasoning: &dto.Reasoning{
				Effort:  "high",
				Summary: "detailed",
				Mode:    json.RawMessage(`"auto"`),
				Context: json.RawMessage(`"current_turn"`),
			},
			wantReasoning: &dto.Reasoning{
				Effort:  "high",
				Summary: "detailed",
				Mode:    json.RawMessage(`"auto"`),
				Context: json.RawMessage(`"all_turns"`),
			},
			wantParallelRaw: "false",
		},
		{
			name:            "channel header override enables lite normalization",
			headerOverride:  map[string]any{liteHeader: "true"},
			wantReasoning:   &dto.Reasoning{Context: json.RawMessage(`"all_turns"`)},
			wantParallelRaw: "false",
		},
		{
			name:           "channel header override disabling lite wins over incoming header",
			headers:        map[string]string{liteHeader: "true"},
			headerOverride: map[string]any{liteHeader: "false"},
			reasoning:      &dto.Reasoning{Context: json.RawMessage(`"current_turn"`)},
			wantReasoning:  &dto.Reasoning{Context: json.RawMessage(`"current_turn"`)},
		},
		{
			name: "requests without the lite header stay unchanged",
		},
		{
			name:          "disabled lite values leave the request unchanged",
			headers:       map[string]string{liteHeader: "false"},
			reasoning:     &dto.Reasoning{Context: json.RawMessage(`"current_turn"`)},
			wantReasoning: &dto.Reasoning{Context: json.RawMessage(`"current_turn"`)},
		},
		{
			name:            "client header placeholder resolves from the incoming request",
			headers:         map[string]string{liteHeader: "true"},
			headerOverride:  map[string]any{liteHeader: "{client_header:X-OpenAI-Internal-Codex-Responses-Lite}"},
			wantReasoning:   &dto.Reasoning{Context: json.RawMessage(`"all_turns"`)},
			wantParallelRaw: "false",
		},
		{
			name:            "compact requests receive the same normalization",
			headers:         map[string]string{liteHeader: "true"},
			relayMode:       relayconstant.RelayModeResponsesCompact,
			wantReasoning:   &dto.Reasoning{Context: json.RawMessage(`"all_turns"`)},
			wantParallelRaw: "false",
		},
		{
			name:      "compact requests keep reasoning fields from the compaction request",
			headers:   map[string]string{liteHeader: "true"},
			relayMode: relayconstant.RelayModeResponsesCompact,
			compactReasoning: &dto.Reasoning{
				Effort:  "high",
				Summary: "detailed",
				Context: json.RawMessage(`"current_turn"`),
			},
			wantReasoning: &dto.Reasoning{
				Effort:  "high",
				Summary: "detailed",
				Context: json.RawMessage(`"all_turns"`),
			},
			wantParallelRaw: "false",
		},
		{
			name:      "compact request reasoning is merged with the converted request",
			headers:   map[string]string{liteHeader: "true"},
			relayMode: relayconstant.RelayModeResponsesCompact,
			reasoning: &dto.Reasoning{Effort: "medium"},
			compactReasoning: &dto.Reasoning{
				Effort:  "high",
				Summary: "detailed",
				Mode:    json.RawMessage(`"auto"`),
				Context: json.RawMessage(`"current_turn"`),
			},
			wantReasoning: &dto.Reasoning{
				Effort:  "medium",
				Summary: "detailed",
				Mode:    json.RawMessage(`"auto"`),
				Context: json.RawMessage(`"all_turns"`),
			},
			wantParallelRaw: "false",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			info := &relaycommon.RelayInfo{
				ChannelMeta: &relaycommon.ChannelMeta{
					ChannelType:     constant.ChannelTypeCodex,
					HeadersOverride: tt.headerOverride,
				},
				RelayMode:      tt.relayMode,
				RequestHeaders: tt.headers,
			}
			if tt.compactReasoning != nil {
				info.Request = &dto.OpenAIResponsesCompactionRequest{
					Model:     "gpt-5.6-luna",
					Reasoning: tt.compactReasoning,
				}
			}
			parallelToolCalls := json.RawMessage(`true`)
			converted, err := (&Adaptor{}).ConvertOpenAIResponsesRequest(nil, info, dto.OpenAIResponsesRequest{
				Model:             "gpt-5.6-luna",
				Input:             json.RawMessage(`"hello"`),
				ParallelToolCalls: parallelToolCalls,
				Reasoning:         tt.reasoning,
			})
			require.NoError(t, err)

			request, ok := converted.(dto.OpenAIResponsesRequest)
			require.True(t, ok)
			if tt.wantReasoning == nil {
				assert.Nil(t, request.Reasoning)
			} else {
				require.NotNil(t, request.Reasoning)
				assert.Equal(t, tt.wantReasoning.Effort, request.Reasoning.Effort)
				assert.Equal(t, tt.wantReasoning.Summary, request.Reasoning.Summary)
				if len(tt.wantReasoning.Mode) == 0 {
					assert.Empty(t, request.Reasoning.Mode)
				} else {
					assert.JSONEq(t, string(tt.wantReasoning.Mode), string(request.Reasoning.Mode))
				}
				assert.JSONEq(t, string(tt.wantReasoning.Context), string(request.Reasoning.Context))
			}
			if tt.wantParallelRaw == "" {
				assert.JSONEq(t, string(parallelToolCalls), string(request.ParallelToolCalls))
			} else {
				assert.JSONEq(t, tt.wantParallelRaw, string(request.ParallelToolCalls))
			}
		})
	}
}
