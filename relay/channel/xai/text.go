package xai

import (
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"

	"github.com/gin-gonic/gin"
)

func streamResponseXAI2OpenAI(xAIResp *dto.ChatCompletionsStreamResponse, usage *dto.Usage) *dto.ChatCompletionsStreamResponse {
	if xAIResp == nil {
		return nil
	}
	if xAIResp.Usage != nil {
		xAIResp.Usage.CompletionTokens = usage.CompletionTokens
	}
	openAIResp := &dto.ChatCompletionsStreamResponse{
		Id:      xAIResp.Id,
		Object:  xAIResp.Object,
		Created: xAIResp.Created,
		Model:   xAIResp.Model,
		Choices: xAIResp.Choices,
		Usage:   xAIResp.Usage,
	}

	return openAIResp
}

func xAIStreamHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)
	usage := &dto.Usage{}
	var deliveredOutput strings.Builder
	var deliveredToolCount int
	var containStreamUsage bool

	info.StreamStatus = relaycommon.NewStreamStatusRequiringTerminal(types.RelayFormatOpenAI)
	helper.SetEventStreamHeaders(c)

	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		var xAIResp *dto.ChatCompletionsStreamResponse
		if err := common.UnmarshalJsonStr(data, &xAIResp); err != nil {
			common.SysLog("error unmarshalling stream response: " + err.Error())
			sr.Error(err)
			return
		}

		if xAIResp.Usage != nil {
			containStreamUsage = true
			usage.PromptTokens = xAIResp.Usage.PromptTokens
			usage.TotalTokens = xAIResp.Usage.TotalTokens
			usage.CompletionTokens = max(usage.TotalTokens-usage.PromptTokens, 0)
		}

		openaiResponse := streamResponseXAI2OpenAI(xAIResp, usage)
		var frameOutput strings.Builder
		var frameToolCount int
		if openaiResponse != nil {
			_ = openai.ProcessStreamResponse(*openaiResponse, &frameOutput, &frameToolCount)
		}
		if err := helper.ObjectData(c, openaiResponse); err != nil {
			common.SysLog(err.Error())
			sr.Error(err)
			return
		}
		deliveredOutput.WriteString(frameOutput.String())
		deliveredToolCount = max(deliveredToolCount, frameToolCount)
	})

	truncated := service.StreamResponseError(info)
	if !containStreamUsage {
		usage = service.ResponseText2Usage(c, deliveredOutput.String(), info.GetUpstreamModelName(), info.GetEstimatePromptTokens())
		usage.CompletionTokens += deliveredToolCount * 7
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	} else if usage.CompletionTokens == 0 && deliveredOutput.Len() > 0 {
		service.EstimateMissingTextCompletionUsage(c, info, info.GetUpstreamModelName(), usage, deliveredOutput.String())
		usage.CompletionTokenDetails.TextTokens = max(usage.CompletionTokens-usage.CompletionTokenDetails.ReasoningTokens, 0)
	}
	if truncated != nil {
		return usage, truncated
	}

	helper.Done(c)
	return usage, nil
}

func xAIHandler(c *gin.Context, info *relaycommon.RelayInfo, resp *http.Response) (*dto.Usage, *types.NewAPIError) {
	defer service.CloseResponseBodyGracefully(resp)

	responseBody, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	var xaiResponse ChatCompletionResponse
	err = common.Unmarshal(responseBody, &xaiResponse)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	if xaiResponse.Usage == nil {
		xaiResponse.Usage = &dto.Usage{}
	} else {
		xaiResponse.Usage.CompletionTokens = max(xaiResponse.Usage.TotalTokens-xaiResponse.Usage.PromptTokens, 0)
		xaiResponse.Usage.CompletionTokenDetails.TextTokens = max(xaiResponse.Usage.CompletionTokens-xaiResponse.Usage.CompletionTokenDetails.ReasoningTokens, 0)
	}
	var responseText strings.Builder
	for _, choice := range xaiResponse.Choices {
		responseText.WriteString(choice.Message.StringContent())
		responseText.WriteString(choice.Message.GetReasoningContent())
		for _, toolCall := range choice.Message.ParseToolCalls() {
			responseText.WriteString(toolCall.Function.Name)
			responseText.WriteString(toolCall.Function.Arguments)
		}
	}
	if service.EstimateMissingTextCompletionUsage(c, info, info.GetUpstreamModelName(), xaiResponse.Usage, responseText.String()) {
		xaiResponse.Usage.CompletionTokenDetails.TextTokens = max(xaiResponse.Usage.CompletionTokens-xaiResponse.Usage.CompletionTokenDetails.ReasoningTokens, 0)
	}

	// new body
	encodeJson, err := common.Marshal(xaiResponse)
	if err != nil {
		return nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}

	service.IOCopyBytesGracefully(c, resp, encodeJson)

	return xaiResponse.Usage, nil
}
