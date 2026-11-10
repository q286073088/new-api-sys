package service

import (
	"context"
	"errors"
	"sort"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	perfmetrics "github.com/QuantumNous/new-api/pkg/perf_metrics"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/bytedance/gopkg/util/gopool"
	"github.com/gin-gonic/gin"
)

const (
	channelAlertEventQueueSize = 2048
	channelAlertStateTTL       = 10 * time.Minute
	channelAlertStateLimit     = 10000
)

type channelAlertEvent struct {
	ChannelID   int
	ChannelName string
	UsingKey    string
	AutoBan     bool
	IsMultiKey  bool
	Success     bool
	At          time.Time
	Generation  uint64
}

type channelAlertMemoryState struct {
	channelAlertEvent
	Count     int64
	Version   uint64
	MixedKeys bool
	Attempted bool
}

type channelErrorSnapshot struct {
	ChannelID   int
	ChannelName string
	Consecutive int64
	UsingKey    string
	AutoBan     bool
	IsMultiKey  bool
	MixedKeys   bool
	Attempted   bool
	Generation  uint64
	Version     uint64
}

var (
	channelAlertEvents       = make(chan channelAlertEvent, channelAlertEventQueueSize)
	channelAlertWorker       sync.Once
	channelAlertStateMu      sync.Mutex
	channelAlertStates       = make(map[int]channelAlertMemoryState)
	channelAlertGeneration   atomic.Uint64
	channelAlertVersion      atomic.Uint64
	channelAlertUnreliableTo atomic.Int64
	channelAlertResetNeeded  atomic.Bool
	channelAlertPending      atomic.Int64
)

func channelAlertActive() bool {
	if !common.IsMasterNode || !operation_setting.GetMonitorSetting().ChannelErrorAutoDisableEnabled {
		channelAlertResetNeeded.Store(true)
		return false
	}
	if channelAlertResetNeeded.Swap(false) {
		markChannelAlertUnreliable(time.Now())
	}
	return true
}

// A missing event can hide a success. In that case only alert until the
// incomplete history has expired; never infer a disable from it.
func markChannelAlertUnreliable(now time.Time) {
	until := now.Add(channelAlertStateTTL).UnixNano()
	for old := channelAlertUnreliableTo.Load(); until > old; old = channelAlertUnreliableTo.Load() {
		if channelAlertUnreliableTo.CompareAndSwap(old, until) {
			break
		}
	}
	channelAlertGeneration.Add(1)
}

func enqueueChannelAlertEvent(event channelAlertEvent) {
	if event.ChannelID <= 0 || !channelAlertActive() {
		return
	}
	channelAlertWorker.Do(func() {
		gopool.Go(func() {
			for event := range channelAlertEvents {
				processChannelAlertEvent(event)
				channelAlertPending.Add(-1)
			}
		})
	})
	event.At = time.Now()
	event.Generation = channelAlertGeneration.Load()
	channelAlertPending.Add(1)
	select {
	case channelAlertEvents <- event:
	default:
		markChannelAlertUnreliable(event.At)
		channelAlertPending.Add(-1)
	}
}

// Request handling only classifies and enqueues; it performs no network or DB IO.
func RecordChannelAlertError(c *gin.Context, channelError types.ChannelError, err *types.NewAPIError, info *relaycommon.RelayInfo) {
	if err == nil || info == nil || info.IsChannelTest {
		return
	}
	ctx := context.Background()
	if c != nil && c.Request != nil {
		ctx = c.Request.Context()
	}
	if perfmetrics.ClassifyRelayOutcome(ctx, info, err) != perfmetrics.OutcomeFailure || !isChannelAlertFailure(err) {
		return
	}
	if c != nil && RequestPolicy(c).channelAlertFailureRecorded.Swap(true) {
		return
	}
	enqueueChannelAlertEvent(channelAlertEvent{
		ChannelID: channelError.ChannelId, ChannelName: channelError.ChannelName,
		UsingKey: channelError.UsingKey, AutoBan: channelError.AutoBan, IsMultiKey: channelError.IsMultiKey,
	})
}

func isChannelAlertFailure(err *types.NewAPIError) bool {
	for err != nil {
		var inner *types.NewAPIError
		if !errors.As(err.Unwrap(), &inner) || inner == err {
			break
		}
		err = inner
	}
	if err == nil {
		return false
	}
	switch err.GetErrorCode() {
	case types.ErrorCodeInsufficientUserQuota, types.ErrorCodePreConsumeTokenQuotaFailed:
		return false
	}
	if err.GetErrorType() != types.ErrorTypeNewAPIError {
		return true
	}
	switch err.GetErrorCode() {
	case types.ErrorCodeDoRequestFailed, types.ErrorCodeGetChannelFailed,
		types.ErrorCodeChannelNoAvailableKey, types.ErrorCodeChannelAwsClientError,
		types.ErrorCodeChannelInvalidKey, types.ErrorCodeChannelResponseTimeExceeded,
		types.ErrorCodeReadResponseBodyFailed, types.ErrorCodeBadResponseStatusCode,
		types.ErrorCodeBadResponse, types.ErrorCodeBadResponseBody, types.ErrorCodeEmptyResponse,
		types.ErrorCodeMissingUsage, types.ErrorCodeAwsInvokeError, types.ErrorCodeModelNotFound:
		return true
	default:
		return false
	}
}

func RecordChannelAlertOutcome(c *gin.Context, info *relaycommon.RelayInfo) {
	if c == nil {
		return
	}
	ctx := context.Background()
	if c.Request != nil {
		ctx = c.Request.Context()
	}
	if info == nil {
		info = &relaycommon.RelayInfo{}
	}
	if info.IsChannelTest {
		return
	}
	outcome := perfmetrics.ClassifyRelayOutcome(ctx, info, nil)
	if outcome == perfmetrics.OutcomeIgnored || outcome == perfmetrics.OutcomeFailure && RequestPolicy(c).channelAlertFailureRecorded.Swap(true) {
		return
	}
	enqueueChannelAlertEvent(channelAlertEvent{
		ChannelID: c.GetInt("channel_id"), ChannelName: c.GetString("channel_name"),
		UsingKey: common.GetContextKeyString(c, constant.ContextKeyChannelKey),
		AutoBan:  c.GetBool("auto_ban"), IsMultiKey: common.GetContextKeyBool(c, constant.ContextKeyChannelIsMultiKey),
		Success: outcome == perfmetrics.OutcomeSuccess,
	})
}

func processChannelAlertEvent(event channelAlertEvent) {
	if event.Generation != channelAlertGeneration.Load() {
		return
	}
	channelAlertStateMu.Lock()
	defer channelAlertStateMu.Unlock()
	if event.Generation != channelAlertGeneration.Load() {
		return
	}
	if event.Success {
		delete(channelAlertStates, event.ChannelID)
		deleteChannelErrorAlertDedupe(event.ChannelID)
		return
	}
	state, exists := channelAlertStates[event.ChannelID]
	if !exists && len(channelAlertStates) >= channelAlertStateLimit {
		pruneChannelAlertMemoryLocked(event.At)
		if len(channelAlertStates) >= channelAlertStateLimit {
			markChannelAlertUnreliable(event.At)
			return
		}
	}
	if !exists || state.Generation != event.Generation || event.At.Sub(state.At) >= channelAlertStateTTL {
		state = channelAlertMemoryState{}
	}
	if state.Count > 0 && !state.IsMultiKey && !event.IsMultiKey && state.UsingKey != event.UsingKey {
		state = channelAlertMemoryState{}
	}
	if state.Count > 0 && (state.IsMultiKey != event.IsMultiKey || event.IsMultiKey && state.UsingKey != event.UsingKey) {
		state.MixedKeys = true
	}
	state.channelAlertEvent = event
	state.Count++
	state.Version = channelAlertVersion.Add(1)
	channelAlertStates[event.ChannelID] = state
}

func pruneChannelAlertMemoryLocked(now time.Time) {
	generation := channelAlertGeneration.Load()
	for id, state := range channelAlertStates {
		if state.Generation != generation || now.Sub(state.At) >= channelAlertStateTTL {
			delete(channelAlertStates, id)
		}
	}
}

func currentChannelErrorSnapshots(now time.Time) []channelErrorSnapshot {
	if !operation_setting.GetMonitorSetting().ChannelErrorAutoDisableEnabled {
		return nil
	}
	channelAlertStateMu.Lock()
	defer channelAlertStateMu.Unlock()
	generation := channelAlertGeneration.Load()
	pruneChannelAlertMemoryLocked(now)
	if generation != channelAlertGeneration.Load() {
		generation = channelAlertGeneration.Load()
		pruneChannelAlertMemoryLocked(now)
	}
	result := make([]channelErrorSnapshot, 0, len(channelAlertStates))
	for id, state := range channelAlertStates {
		if state.Generation != generation {
			continue
		}
		result = append(result, channelErrorSnapshot{
			ChannelID: id, ChannelName: state.ChannelName, Consecutive: state.Count,
			UsingKey: state.UsingKey, AutoBan: state.AutoBan, IsMultiKey: state.IsMultiKey,
			MixedKeys: state.MixedKeys, Attempted: state.Attempted, Generation: state.Generation, Version: state.Version,
		})
	}
	if generation != channelAlertGeneration.Load() {
		return nil
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].Consecutive != result[j].Consecutive {
			return result[i].Consecutive > result[j].Consecutive
		}
		return result[i].ChannelID < result[j].ChannelID
	})
	return result
}

func markChannelAlertDisableAttempted(snapshot channelErrorSnapshot, now time.Time) bool {
	channelAlertStateMu.Lock()
	defer channelAlertStateMu.Unlock()
	state, ok := channelAlertStates[snapshot.ChannelID]
	if !ok || state.Attempted || state.Version != snapshot.Version || state.Generation != channelAlertGeneration.Load() ||
		now.UnixNano() < channelAlertUnreliableTo.Load() || channelAlertPending.Load() != 0 ||
		state.MixedKeys || state.IsMultiKey && state.UsingKey == "" || now.Sub(state.At) >= channelAlertStateTTL ||
		!operation_setting.GetMonitorSetting().ChannelErrorAutoDisableEnabled {
		return false
	}
	state.Attempted = true
	channelAlertStates[snapshot.ChannelID] = state
	return true
}
