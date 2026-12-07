package claude

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/relayconvert"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func ClaudeResponsesStreamHandler(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) (*dto.Usage, *types.NewAPIError) {
	if writer, ok := helper.UnwrapWriterAs[interface{ TrackTextOutputWrites() }](c.Writer); ok {
		writer.TrackTextOutputWrites()
	}
	outputWriter, _ := helper.UnwrapWriterAs[interface {
		TextResponseDiagnostics() relaycommon.TextResponseDiagnostics
	}](c.Writer)
	mappedModelName := info.GetUpstreamModelName()
	responseID := helper.GetResponseID(c)
	created := common.GetTimestamp()
	state, err := relayconvert.NewResponseStreamState(types.RelayFormatClaude, types.RelayFormatOpenAIResponses, relayconvert.ResponseStreamOptions{
		ID:                 responseID,
		Model:              info.UpstreamModelName,
		Created:            created,
		EmitSequenceNumber: true,
	})
	if err != nil {
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	hostedBridge := relayconvert.NewClaudeHostedStreamBridge()

	claudeInfo := &ClaudeResponseInfo{
		ResponseId:   responseID,
		Created:      created,
		Model:        info.UpstreamModelName,
		ResponseText: strings.Builder{},
		Usage:        &dto.Usage{},
	}
	var streamErr *types.NewAPIError
	var streamFailure error
	var downstreamWriteErr *types.NewAPIError
	var deliveredOutput string
	// Continue consuming upstream events after a downstream write fails: its final
	// usage may still determine the charge, while deliveredOutput tracks sent text.
	downstreamWriteFailed := false
	// streamFailed means an upstream error was converted into a Responses-native
	// terminal failure. The caller still receives an interruption error so only
	// supported model families with delivered output can settle partial usage.
	streamFailed := false

	sendResponsesEvent := func(eventType string, payload dto.ResponsesStreamResponse) bool {
		payload.Type = eventType
		if downstreamWriteFailed || c.Request.Context().Err() != nil {
			return true
		}
		data, err := common.Marshal(payload)
		if err != nil {
			streamErr = types.NewOpenAIError(err, types.ErrorCodeJsonMarshalFailed, http.StatusInternalServerError)
			return false
		}
		outputWriteCount := 0
		if outputWriter != nil {
			outputWriteCount = outputWriter.TextResponseDiagnostics().OutputWriteCount
		}
		writeErr := helper.ResponseChunkData(c, dto.ResponsesStreamResponse{Type: eventType}, string(data))
		if outputWriter != nil && outputWriter.TextResponseDiagnostics().OutputWriteCount > outputWriteCount {
			deliveredOutput = claudeInfo.ResponseText.String()
		}
		if writeErr != nil {
			downstreamWriteErr = types.NewOpenAIError(writeErr, types.ErrorCodeBadResponse, http.StatusInternalServerError)
			streamErr = downstreamWriteErr
			downstreamWriteFailed = true
			return true
		}
		return true
	}
	sendResult := func(result relayconvert.ResponseResult) bool {
		event, ok := result.Value.(relayconvert.ChatToResponsesStreamEvent)
		if !ok {
			streamErr = types.NewOpenAIError(
				fmt.Errorf("expected OpenAI Responses stream event, got %T", result.Value),
				types.ErrorCodeBadResponse,
				http.StatusInternalServerError,
			)
			return false
		}
		return sendResponsesEvent(event.Type, event.Payload)
	}
	failResponsesStream := func(err error) bool {
		streamFailure = err
		failureResults, handled := state.FailResponsesStream("server_error", err.Error(), "")
		if !handled {
			return false
		}
		for _, result := range failureResults {
			if !sendResult(result) {
				return true
			}
		}
		info.StreamStatus.MarkFailed("server_error", "server_error", http.StatusInternalServerError)
		streamFailed = true
		return true
	}
	stopAfterHandledFailure := func(sr *helper.StreamResult) {
		if streamErr != nil {
			sr.Stop(streamErr)
			return
		}
		sr.Done()
	}

	// 必须在扫描开始前声明，提前断流才能被判为不完整。
	info.StreamStatus = relaycommon.NewStreamStatusRequiringTerminal(types.RelayFormatClaude)
	helper.StreamScannerHandler(c, resp, info, func(data string, sr *helper.StreamResult) {
		var claudeResponse dto.ClaudeResponse
		if err := common.UnmarshalJsonStr(data, &claudeResponse); err != nil {
			logger.LogError(c, "failed to unmarshal Claude stream event: "+err.Error())
			if failResponsesStream(err) {
				// The Responses failure event is the downstream error signal. Stop
				// scanning without adding a second transport error.
				stopAfterHandledFailure(sr)
				return
			}
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
			sr.Stop(streamErr)
			return
		}
		if claudeError := claudeResponse.GetClaudeError(); claudeError != nil && claudeError.Type != "" {
			if failResponsesStream(fmt.Errorf("%s", claudeError.Message)) {
				stopAfterHandledFailure(sr)
				return
			}
			streamErr = types.WithClaudeError(*claudeError, http.StatusInternalServerError)
			sr.Stop(streamErr)
			return
		}

		if claudeResponse.StopReason != "" {
			maybeMarkClaudeRefusal(c, info, claudeResponse.StopReason)
		}
		if claudeResponse.Delta != nil && claudeResponse.Delta.StopReason != nil {
			maybeMarkClaudeRefusal(c, info, *claudeResponse.Delta.StopReason)
		}
		if claudeResponse.Type == "message_stop" {
			info.StreamStatus.MarkCompleted()
		}
		if claudeResponse.Type == "message_start" && claudeResponse.Message != nil {
			info.ObserveResponseModel(claudeResponse.Message.Model)
			info.UpstreamModelName = claudeResponse.Message.Model
		}
		FormatClaudeResponseInfo(&claudeResponse, nil, claudeInfo)
		appendClaudeStructuredOutput(claudeInfo, &claudeResponse)
		countClaudeStreamBillableTools(c, info, &claudeResponse)
		hostedEvents, consumed, err := hostedBridge.Convert(&claudeResponse, state)
		if err != nil {
			if failResponsesStream(err) {
				stopAfterHandledFailure(sr)
				return
			}
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
			sr.Stop(streamErr)
			return
		}
		for _, event := range hostedEvents {
			if !sendResponsesEvent(event.Type, event.Payload) {
				sr.Stop(streamErr)
				return
			}
		}
		if consumed {
			return
		}

		results, err := service.ConvertStreamResponseChunk(c, info, state, &claudeResponse)
		if err != nil {
			if failResponsesStream(err) {
				stopAfterHandledFailure(sr)
				return
			}
			streamErr = types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
			sr.Stop(streamErr)
			return
		}
		for _, result := range results {
			if !sendResult(result) {
				sr.Stop(streamErr)
				return
			}
		}
	})
	diagnostics := info.StreamStatus.Diagnostics
	terminalEventSeen := diagnostics != nil && diagnostics.TerminalEventSeen
	if diagnostics.ClientDisconnectedBeforeTerminal() {
		estimateClaudeMissingOutputUsage(c, info, mappedModelName, claudeInfo.Usage, deliveredOutput)
		return claudeInfo.Usage, types.NewOpenAIError(
			fmt.Errorf("上游响应在完成前中断"),
			service.ErrorCodeStreamIncomplete,
			http.StatusBadGateway,
		)
	}
	if streamErr == downstreamWriteErr && !terminalEventSeen {
		if truncated := service.StreamResponseError(info); truncated != nil {
			estimateClaudeMissingOutputUsage(c, info, mappedModelName, claudeInfo.Usage, deliveredOutput)
			return claudeInfo.Usage, truncated
		}
	}
	if streamErr != nil && !(streamErr == downstreamWriteErr && terminalEventSeen) {
		return nil, streamErr
	}
	if streamFailed {
		estimateClaudeMissingOutputUsage(c, info, mappedModelName, claudeInfo.Usage, claudeInfo.ResponseText.String())
		if streamFailure != nil {
			return claudeInfo.Usage, types.NewOpenAIError(streamFailure, service.ErrorCodeStreamIncomplete, http.StatusBadGateway)
		}
		return claudeInfo.Usage, service.StreamResponseError(info)
	}
	// 断流检查必须早于终止事件，客户端不能先收到正常结束再收到错误。
	if truncated := service.StreamResponseError(info); truncated != nil {
		estimateClaudeMissingOutputUsage(c, info, mappedModelName, claudeInfo.Usage, claudeInfo.ResponseText.String())
		return claudeInfo.Usage, truncated
	}

	if err := HandleStreamFinalResponse(c, info, claudeInfo); err != nil {
		return nil, err
	}
	openAIUsage := buildOpenAIStyleUsageFromClaudeUsage(claudeInfo.Usage)
	state.SetUsage(&openAIUsage)
	finalResults, err := service.FinalizeStreamResponse(c, info, state)
	if err != nil {
		if failResponsesStream(err) {
			estimateClaudeMissingOutputUsage(c, info, mappedModelName, claudeInfo.Usage, claudeInfo.ResponseText.String())
			return claudeInfo.Usage, streamErr
		}
		return nil, types.NewOpenAIError(err, types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	for _, result := range finalResults {
		if !sendResult(result) {
			return nil, streamErr
		}
	}
	if streamErr != nil && !(streamErr == downstreamWriteErr && terminalEventSeen) {
		return nil, streamErr
	}
	return claudeInfo.Usage, nil
}
