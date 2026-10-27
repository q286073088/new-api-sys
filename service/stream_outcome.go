package service

import (
	"strings"

	"github.com/QuantumNous/new-api/constant"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

// ObserveChatStreamOutcome is shared by pass-through Chat and Chat-to-Responses
// conversion. Conversion state and billing/health must see the same terminal.
func ObserveChatStreamOutcome(info *relaycommon.RelayInfo, chunk *dto.ChatCompletionsStreamResponse) {
	if info == nil || info.StreamStatus == nil || chunk == nil {
		return
	}
	expected := 1
	if request, ok := info.Request.(*dto.GeneralOpenAIRequest); ok && request.N != nil {
		expected = max(expected, *request.N)
	}
	for _, choice := range chunk.Choices {
		finished := choice.FinishReason != nil && strings.TrimSpace(*choice.FinishReason) != ""
		if finished && *choice.FinishReason == constant.FinishReasonContentFilter {
			info.PerformanceBusinessRejection = true
		}
		info.StreamStatus.ObserveChoice(choice.Index, finished, expected)
	}
}
