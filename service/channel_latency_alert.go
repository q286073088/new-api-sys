package service

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	channellatency "github.com/QuantumNous/new-api/pkg/channel_latency"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
)

const (
	channelLatencyHistoryRetention = 7 * 24 * time.Hour
	channelAlertResultLimit        = 100
)

type channelLatencyAlertChannel struct {
	ChannelID       int    `json:"channel_id"`
	ChannelName     string `json:"channel_name"`
	Requests        int64  `json:"requests"`
	Slow            int64  `json:"slow"`
	NoFirstByte     int64  `json:"no_first_byte"`
	AvgTtftMs       int64  `json:"avg_ttft_ms"`
	ConsecutiveSlow int64  `json:"consecutive_slow"`
	Alerted         bool   `json:"alerted"`
	Cooldown        bool   `json:"cooldown"`
}

type channelErrorAlert struct {
	ChannelID        int    `json:"channel_id"`
	ChannelName      string `json:"channel_name"`
	Consecutive      int64  `json:"consecutive"`
	Threshold        int    `json:"threshold"`
	ThresholdReached bool   `json:"threshold_reached"`
}

type channelDisableResult struct {
	ChannelID   int    `json:"channel_id"`
	ChannelName string `json:"channel_name"`
	Consecutive int64  `json:"consecutive"`
	Attempted   bool   `json:"attempted"`
	Succeeded   bool   `json:"succeeded"`
	Reason      string `json:"reason,omitempty"`
}

type userSpendAlert struct {
	UserID         int    `json:"user_id"`
	Username       string `json:"username"`
	Amount         string `json:"amount"`
	Threshold      string `json:"threshold"`
	Currency       string `json:"currency"`
	CurrencySymbol string `json:"currency_symbol"`
}

type channelLatencyAlertResult struct {
	WindowMinutes        int                          `json:"window_minutes"`
	ThresholdSeconds     int                          `json:"threshold_seconds"`
	ConsecutiveThreshold int                          `json:"consecutive_threshold"`
	Channels             []channelLatencyAlertChannel `json:"channels"`
	ErrorChannels        []channelErrorAlert          `json:"error_channels,omitempty"`
	AutoDisabledChannels []channelDisableResult       `json:"auto_disabled_channels,omitempty"`
	HighSpendUsers       []userSpendAlert             `json:"high_spend_users,omitempty"`
	TotalChannels        int                          `json:"total_channels"`
	TotalErrorChannels   int                          `json:"total_error_channels"`
	TotalDisableResults  int                          `json:"total_disable_results"`
	TotalHighSpendUsers  int                          `json:"total_high_spend_users"`
	ResultLimit          int                          `json:"result_limit"`
	Truncated            bool                         `json:"truncated"`
	AlertedCount         int                          `json:"alerted_count"`
	Notification         string                       `json:"notification"`
	NotificationError    string                       `json:"notification_error,omitempty"`
	MonitorWarning       string                       `json:"monitor_warning,omitempty"`
}

type channelLatencyAlertHandler struct{}

func (channelLatencyAlertHandler) Type() string { return model.SystemTaskTypeChannelLatency }

func (channelLatencyAlertHandler) Enabled() bool {
	setting := operation_setting.GetMonitorSetting()
	if !common.IsMasterNode {
		channelAlertResetNeeded.Store(true)
		channellatency.Configure(false, setting.ChannelLatencyThresholdSeconds)
		return false
	}
	if setting.ChannelErrorAutoDisableEnabled {
		channelAlertActive()
	} else {
		channelAlertResetNeeded.Store(true)
	}
	channellatency.Configure(setting.ChannelLatencyAlertEnabled, setting.ChannelLatencyThresholdSeconds)
	return setting.ChannelLatencyAlertEnabled || setting.ChannelErrorAutoDisableEnabled || setting.UserSpendAlertEnabled
}

func (channelLatencyAlertHandler) Interval() time.Duration { return 10 * time.Minute }
func (channelLatencyAlertHandler) NewPayload() any         { return nil }

func (channelLatencyAlertHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	now := time.Now()
	result, err := runChannelLatencyAlertCheck(ctx, task, runnerID, now, channellatency.Snapshot(now), GetSSRFProtectedHTTPClient())
	status := model.SystemTaskStatusSucceeded
	message := ""
	if err != nil {
		status, message = model.SystemTaskStatusFailed, err.Error()
	}
	_ = model.FinishSystemTask(task.TaskID, runnerID, status, result, message)
	pruneChannelLatencyHistory(now)
}

var channelLatencyCooldowns sync.Map // channel id -> time.Time

func resetChannelLatencyCooldowns() {
	channelLatencyCooldowns.Range(func(key, _ any) bool {
		channelLatencyCooldowns.Delete(key)
		return true
	})
}

func runChannelLatencyAlertCheck(ctx context.Context, task *model.SystemTask, runnerID string, now time.Time, snapshot channellatency.WindowSnapshot, client *http.Client) (channelLatencyAlertResult, error) {
	setting := operation_setting.GetMonitorSetting()
	window := max(channellatency.Window, snapshot.EndedAt.Sub(snapshot.StartedAt))
	thresholdSeconds := snapshot.ThresholdSeconds
	if thresholdSeconds == 0 {
		thresholdSeconds = setting.ChannelLatencyThresholdSeconds
	}
	result := channelLatencyAlertResult{
		WindowMinutes:        int((window + time.Minute - 1) / time.Minute),
		ThresholdSeconds:     thresholdSeconds,
		ConsecutiveThreshold: setting.ChannelLatencyAlertConsecutive,
		Channels:             []channelLatencyAlertChannel{},
		ResultLimit:          channelAlertResultLimit,
		Notification:         "none",
	}

	stats := snapshot.Channels
	result.TotalChannels = len(stats)
	alerted := make([]channelLatencyAlertChannel, 0, len(stats))
	if len(stats) > 0 {
		ids := make([]int, 0, len(stats))
		for _, stat := range stats {
			ids = append(ids, stat.ChannelID)
		}
		names, err := model.GetChannelNameMap(ids)
		if err != nil {
			result.MonitorWarning = "channel_names_unavailable"
		}
		cooldown := time.Duration(setting.ChannelLatencyAlertCooldownMinutes) * time.Minute
		for _, stat := range stats {
			channel := channelLatencyAlertChannel{
				ChannelID: stat.ChannelID, ChannelName: names[stat.ChannelID], Requests: stat.Requests,
				Slow: stat.Slow, NoFirstByte: stat.NoFirstByte, AvgTtftMs: stat.AvgTtftMs,
				ConsecutiveSlow: stat.ConsecutiveSlow,
			}
			if stat.ConsecutiveSlow < int64(setting.ChannelLatencyAlertConsecutive) {
				result.Channels = append(result.Channels, channel)
				continue
			}
			if last, ok := channelLatencyCooldowns.Load(stat.ChannelID); ok && now.Sub(last.(time.Time)) < cooldown {
				channel.Cooldown = true
				result.Channels = append(result.Channels, channel)
				continue
			}
			channel.Alerted = true
			alerted = append(alerted, channel)
			result.Channels = append(result.Channels, channel)
		}
		result.AlertedCount = len(alerted)
		if len(alerted) > channelAlertResultLimit {
			result.Truncated = true
			alerted = alerted[:channelAlertResultLimit]
		}
		result.Channels, result.Truncated = limitSlice(result.Channels, result.Truncated)

	}

	if setting.ChannelErrorAutoDisableEnabled && (now.UnixNano() < channelAlertUnreliableTo.Load() || channelAlertPending.Load() != 0) {
		result.MonitorWarning = strings.Trim(strings.Join([]string{result.MonitorWarning, "channel_error_samples_incomplete"}, ";"), ";")
	}
	var err error
	result.HighSpendUsers, result.TotalHighSpendUsers, err = userSpendResults(ctx, now, setting)
	if err != nil {
		result.MonitorWarning = appendChannelMonitorWarning(result.MonitorWarning, "user_spend_query_failed")
	}
	notificationConfig, notificationConfigErr := model.GetChannelAlertNotificationConfig()
	if notificationConfigErr != nil {
		result.MonitorWarning = appendChannelMonitorWarning(result.MonitorWarning, "notification_config_unavailable")
	}
	if setting.ChannelErrorAutoDisableEnabled && result.MonitorWarning == "" && ctx.Err() == nil && task != nil {
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, map[string]any{"checked_channels": result.TotalChannels}); err != nil {
			result.MonitorWarning = "task_lease_unavailable"
		}
	}
	if ctx.Err() != nil {
		result.MonitorWarning = appendChannelMonitorWarning(result.MonitorWarning, "task_cancelled")
	}
	var channelWarning string
	result.ErrorChannels, result.AutoDisabledChannels, channelWarning = channelErrorResults(ctx, task, runnerID, setting, now, result.MonitorWarning == "")
	if channelWarning != "" {
		result.MonitorWarning = appendChannelMonitorWarning(result.MonitorWarning, channelWarning)
	}
	result.TotalErrorChannels = len(result.ErrorChannels)
	result.TotalDisableResults = len(result.AutoDisabledChannels)
	result.ErrorChannels, result.Truncated = limitSlice(result.ErrorChannels, result.Truncated)
	result.AutoDisabledChannels, result.Truncated = limitSlice(result.AutoDisabledChannels, result.Truncated)
	result.HighSpendUsers, result.Truncated = limitSlice(result.HighSpendUsers, result.Truncated)
	return deliverChannelAlert(ctx, task, runnerID, client, now, result, alerted, notificationConfig, notificationConfigErr)
}

func appendChannelMonitorWarning(current, next string) string {
	if next == "" {
		return current
	}
	for _, warning := range strings.Split(current, ";") {
		if warning == next {
			return current
		}
	}
	if current == "" {
		return next
	}
	return current + ";" + next
}

func limitSlice[T any](items []T, truncated bool) ([]T, bool) {
	if len(items) <= channelAlertResultLimit {
		return items, truncated
	}
	return items[:channelAlertResultLimit], true
}

func channelErrorResults(ctx context.Context, task *model.SystemTask, runnerID string, setting *operation_setting.MonitorSetting, now time.Time, allowDisable bool) ([]channelErrorAlert, []channelDisableResult, string) {
	snapshots := currentChannelErrorSnapshots(now)
	ids := make([]int, 0, len(snapshots))
	disabled := make([]channelDisableResult, 0)
	for _, snapshot := range snapshots {
		ids = append(ids, snapshot.ChannelID)
	}
	names, err := model.GetChannelNameMap(ids)
	warning := ""
	if err != nil {
		warning = "channel_names_unavailable"
		allowDisable = false
	}
	errors := make([]channelErrorAlert, 0, len(snapshots))
	type disableCandidate struct {
		snapshot channelErrorSnapshot
		result   int
	}
	candidates := make([]disableCandidate, 0)
	for _, snapshot := range snapshots {
		name := snapshot.ChannelName
		if name == "" {
			name = names[snapshot.ChannelID]
		}
		errors = append(errors, channelErrorAlert{
			ChannelID: snapshot.ChannelID, ChannelName: name, Consecutive: snapshot.Consecutive,
			Threshold:        setting.ChannelErrorAutoDisableConsecutive,
			ThresholdReached: snapshot.Consecutive >= int64(setting.ChannelErrorAutoDisableConsecutive),
		})
		if snapshot.Consecutive < int64(setting.ChannelErrorAutoDisableConsecutive) || snapshot.Attempted {
			continue
		}
		record := channelDisableResult{ChannelID: snapshot.ChannelID, ChannelName: name, Consecutive: snapshot.Consecutive}
		disabled = append(disabled, record)
		resultIndex := len(disabled) - 1
		switch {
		case !allowDisable || ctx.Err() != nil:
			record.Reason = "monitor_error"
		case !common.AutomaticDisableChannelEnabled || !snapshot.AutoBan:
			record.Reason = "auto_disable_not_enabled"
		case snapshot.MixedKeys:
			record.Reason = "mixed_keys"
			warning = appendChannelMonitorWarning(warning, "channel_error_samples_incomplete")
		case snapshot.IsMultiKey && snapshot.UsingKey == "":
			record.Reason = "missing_key"
			warning = appendChannelMonitorWarning(warning, "channel_error_samples_incomplete")
		default:
			candidates = append(candidates, disableCandidate{snapshot: snapshot, result: resultIndex})
		}
		disabled[resultIndex] = record
	}
	if warning != "" || !allowDisable || ctx.Err() != nil || len(candidates) == 0 {
		for _, candidate := range candidates {
			disabled[candidate.result].Reason = "monitor_error"
		}
		if ctx.Err() != nil {
			warning = appendChannelMonitorWarning(warning, "task_cancelled")
		}
		return errors, disabled, warning
	}

	candidateIDs := make([]int, 0, len(candidates))
	for _, candidate := range candidates {
		candidateIDs = append(candidateIDs, candidate.snapshot.ChannelID)
	}
	states, err := model.LoadChannelAlertDisableStates(ctx, candidateIDs)
	if err != nil {
		for _, candidate := range candidates {
			disabled[candidate.result].Reason = "channel_lookup_failed"
		}
		return errors, disabled, "channel_lookup_failed"
	}
	preflightFailed := false
	for _, candidate := range candidates {
		snapshot := candidate.snapshot
		state, ok := states[snapshot.ChannelID]
		if !ok {
			disabled[candidate.result].Reason = "channel_lookup_failed"
			warning = appendChannelMonitorWarning(warning, "channel_lookup_failed")
			preflightFailed = true
			continue
		}
		if state.Name != "" {
			disabled[candidate.result].ChannelName = state.Name
		}
		autoBanEnabled := state.AutoBan != nil && *state.AutoBan == 1
		if !autoBanEnabled {
			disabled[candidate.result].Reason = "auto_disable_not_enabled"
			continue
		}
		if state.Status != common.ChannelStatusEnabled || state.ChannelInfo.IsMultiKey != snapshot.IsMultiKey ||
			!snapshot.IsMultiKey && state.Key != snapshot.UsingKey {
			disabled[candidate.result].Reason = "channel_state_changed"
			warning = appendChannelMonitorWarning(warning, "channel_state_changed")
			preflightFailed = true
			continue
		}
		if snapshot.IsMultiKey {
			keys := (&model.Channel{Key: state.Key}).GetKeys()
			keyIndex := -1
			for i, key := range keys {
				if key == snapshot.UsingKey {
					keyIndex = i
					break
				}
			}
			if keyIndex < 0 {
				disabled[candidate.result].Reason = "missing_key"
				warning = appendChannelMonitorWarning(warning, "channel_state_changed")
				preflightFailed = true
				continue
			}
			if keyStatus := state.ChannelInfo.MultiKeyStatusList[keyIndex]; keyStatus != 0 && keyStatus != common.ChannelStatusEnabled {
				disabled[candidate.result].Reason = "channel_state_changed"
				continue
			}
		}
	}
	if preflightFailed {
		for _, candidate := range candidates {
			if disabled[candidate.result].Reason == "" {
				disabled[candidate.result].Reason = "monitor_error"
			}
		}
		return errors, disabled, warning
	}
	if task == nil {
		for _, candidate := range candidates {
			disabled[candidate.result].Reason = "monitor_error"
		}
		return errors, disabled, "task_lease_unavailable"
	}
	if err := model.UpdateSystemTaskState(task.TaskID, runnerID, map[string]any{"checked_channels": len(snapshots)}); err != nil {
		for _, candidate := range candidates {
			disabled[candidate.result].Reason = "monitor_error"
		}
		return errors, disabled, "task_lease_unavailable"
	}
	for _, candidate := range candidates {
		snapshot := candidate.snapshot
		record := &disabled[candidate.result]
		if record.Reason != "" {
			continue
		}
		if ctx.Err() != nil {
			record.Reason = "monitor_error"
			warning = appendChannelMonitorWarning(warning, "task_cancelled")
			break
		}
		record.Succeeded = model.AutoDisableChannelForAlert(ctx, states[snapshot.ChannelID], snapshot.UsingKey,
			fmt.Sprintf("连续 %d 次渠道错误", snapshot.Consecutive), func() bool {
				if !common.IsMasterNode || !common.AutomaticDisableChannelEnabled || !markChannelAlertDisableAttempted(snapshot, time.Now()) {
					return false
				}
				record.Attempted = true
				return true
			})
		if !record.Succeeded {
			record.Reason = "unreliable_or_changed"
			if record.Attempted {
				record.Reason = "disable_failed"
			}
			warning = appendChannelMonitorWarning(warning, "disable_failed")
			break
		}
		if shouldCloseActiveWebSocketsAfterDisable(snapshot.ChannelID) {
			CloseActiveWebSocketsForChannel(snapshot.ChannelID, ChannelDisabledCloseReason)
		}
	}
	if warning != "" {
		for i := range disabled {
			if !disabled[i].Attempted && disabled[i].Reason == "" {
				disabled[i].Reason = "monitor_error"
			}
		}
	}
	return errors, disabled, warning
}

func userSpendResults(ctx context.Context, now time.Time, setting *operation_setting.MonitorSetting) ([]userSpendAlert, int, error) {
	if !setting.UserSpendAlertEnabled {
		return nil, 0, nil
	}
	window := time.Duration(setting.UserSpendAlertWindowMinutes) * time.Minute
	end := now.Unix() + 1
	start := now.Add(-window).Unix()
	currency := operation_setting.GetQuotaDisplayType()
	threshold := decimal.NewFromFloat(setting.UserSpendAlertThreshold)
	minimumQuotaExclusive := threshold
	if currency != operation_setting.QuotaDisplayTypeTokens {
		if common.QuotaPerUnit <= 0 || math.IsNaN(common.QuotaPerUnit) || math.IsInf(common.QuotaPerUnit, 0) ||
			operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate) <= 0 || math.IsNaN(operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)) || math.IsInf(operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate), 0) {
			return nil, 0, fmt.Errorf("invalid quota display conversion")
		}
		minimumQuotaExclusive = threshold.Mul(decimal.NewFromFloat(common.QuotaPerUnit)).Div(
			decimal.NewFromFloat(operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)),
		)
	}
	minimumQuota := minimumQuotaExclusive.Floor().BigInt()
	if !minimumQuota.IsInt64() {
		return nil, 0, fmt.Errorf("user spend alert threshold is out of range")
	}
	queryCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	aggregates, err := model.QueryUserSpendAggregates(queryCtx, start, end, minimumQuota.Int64())
	if err != nil || len(aggregates) == 0 {
		return nil, 0, err
	}
	ids := make([]int, 0, len(aggregates))
	for _, aggregate := range aggregates {
		ids = append(ids, aggregate.UserID)
	}
	usernames, err := model.LoadUsernamesByID(queryCtx, ids)
	if err != nil {
		return nil, 0, err
	}
	result := make([]userSpendAlert, 0, len(aggregates))
	for _, aggregate := range aggregates {
		amount := quotaToDisplayAmount(aggregate.Quota, currency)
		if amount.LessThanOrEqual(threshold) {
			continue
		}
		result = append(result, userSpendAlert{
			UserID: aggregate.UserID, Username: usernames[aggregate.UserID], Amount: formatDisplayAmount(amount, currency),
			Threshold: formatDisplayAmount(threshold, currency), Currency: currency, CurrencySymbol: operation_setting.GetCurrencySymbol(),
		})
	}
	return result, len(result), nil
}

func quotaToDisplayAmount(quota int64, currency string) decimal.Decimal {
	amount := decimal.NewFromInt(quota)
	if currency == operation_setting.QuotaDisplayTypeTokens {
		return amount
	}
	amount = amount.Div(decimal.NewFromFloat(common.QuotaPerUnit))
	return amount.Mul(decimal.NewFromFloat(operation_setting.GetUsdToCurrencyRate(operation_setting.USDExchangeRate)))
}

func formatDisplayAmount(amount decimal.Decimal, currency string) string {
	if currency == operation_setting.QuotaDisplayTypeTokens {
		return amount.StringFixed(0)
	}
	if amount.Equal(amount.Round(2)) {
		return amount.StringFixed(2)
	}
	return amount.String()
}

func deliverChannelAlert(ctx context.Context, task *model.SystemTask, runnerID string, client *http.Client, now time.Time, result channelLatencyAlertResult, alerted []channelLatencyAlertChannel, cfg model.ChannelAlertNotificationConfig, configErr error) (channelLatencyAlertResult, error) {
	thresholdErrors := make([]channelErrorAlert, 0, len(result.ErrorChannels))
	for _, channel := range result.ErrorChannels {
		if channel.ThresholdReached {
			thresholdErrors = append(thresholdErrors, channel)
		}
	}
	hasAlert := len(alerted) > 0 || len(thresholdErrors) > 0 || len(result.HighSpendUsers) > 0 || result.MonitorWarning != ""
	if !hasAlert {
		return result, nil
	}
	if configErr != nil {
		result.Notification, result.NotificationError = "failed", "could not read alert destination"
		return result, nil
	}
	if !cfg.WeComEnabled || cfg.WeComWebhook == "" {
		result.Notification = "skipped"
		return result, nil
	}
	newErrors, errorReservations := reserveChannelErrorAlerts(now, thresholdErrors)
	newSpend, reservations := reserveUserSpendAlerts(now, result.HighSpendUsers)
	disableAttempted := false
	for _, channel := range result.AutoDisabledChannels {
		disableAttempted = disableAttempted || channel.Attempted
	}
	if len(alerted) == 0 && len(newErrors) == 0 && len(newSpend) == 0 && result.MonitorWarning == "" && !disableAttempted {
		return result, nil
	}
	if task != nil {
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, map[string]any{"checked_channels": len(result.Channels)}); err != nil {
			result.Notification, result.NotificationError = "failed", "alert delivery lease unavailable"
			releaseChannelErrorAlerts(errorReservations)
			releaseUserSpendAlerts(reservations)
			return result, nil
		}
	}
	notificationResult := result
	notificationResult.ErrorChannels = newErrors
	content := formatChannelAlert(now, notificationResult, alerted, newSpend)
	if err := SendRobotMarkdown(ctx, client, "wecom", cfg.WeComWebhook, "", "渠道告警监控", content, now); err != nil {
		result.Notification, result.NotificationError = "failed", err.Error()
		releaseChannelErrorAlerts(errorReservations)
		releaseUserSpendAlerts(reservations)
		return result, nil
	}
	result.Notification = "sent"
	for _, channel := range alerted {
		channelLatencyCooldowns.Store(channel.ChannelID, now)
	}
	return result, nil
}

type userSpendAlertReservation struct {
	key       string
	token     string
	expiresAt time.Time
}

var channelErrorAlertDedupe = struct {
	sync.Mutex
	entries map[string]userSpendAlertReservation
}{entries: make(map[string]userSpendAlertReservation)}

func channelErrorAlertKey(channelID int) string {
	return fmt.Sprintf("new-api:channel-alert:error-notification:%d", channelID)
}

func reserveChannelErrorAlerts(now time.Time, errors []channelErrorAlert) ([]channelErrorAlert, []userSpendAlertReservation) {
	result := make([]channelErrorAlert, 0, len(errors))
	reservations := make([]userSpendAlertReservation, 0, len(errors))
	token := common.NewRequestId()
	for _, channel := range errors {
		key := channelErrorAlertKey(channel.ChannelID)
		if reserveChannelErrorAlertInMemory(key, token, now) {
			reservations = append(reservations, userSpendAlertReservation{key: key, token: token, expiresAt: now.Add(channelAlertStateTTL)})
			result = append(result, channel)
		}
	}
	return result, reservations
}

func reserveChannelErrorAlertInMemory(key, token string, now time.Time) bool {
	channelErrorAlertDedupe.Lock()
	defer channelErrorAlertDedupe.Unlock()
	for cachedKey, reservation := range channelErrorAlertDedupe.entries {
		if !now.Before(reservation.expiresAt) {
			delete(channelErrorAlertDedupe.entries, cachedKey)
		}
	}
	if reservation, ok := channelErrorAlertDedupe.entries[key]; ok && now.Before(reservation.expiresAt) {
		reservation.expiresAt = now.Add(channelAlertStateTTL)
		channelErrorAlertDedupe.entries[key] = reservation
		return false
	}
	channelErrorAlertDedupe.entries[key] = userSpendAlertReservation{key: key, token: token, expiresAt: now.Add(channelAlertStateTTL)}
	return true
}

func releaseChannelErrorAlerts(reservations []userSpendAlertReservation) {
	for _, reservation := range reservations {
		channelErrorAlertDedupe.Lock()
		if current, ok := channelErrorAlertDedupe.entries[reservation.key]; ok && current.token == reservation.token {
			delete(channelErrorAlertDedupe.entries, reservation.key)
		}
		channelErrorAlertDedupe.Unlock()
	}
}

func deleteChannelErrorAlertDedupe(channelID int) {
	key := channelErrorAlertKey(channelID)
	channelErrorAlertDedupe.Lock()
	delete(channelErrorAlertDedupe.entries, key)
	channelErrorAlertDedupe.Unlock()
}

var userSpendAlertDedupe = struct {
	sync.Mutex
	entries map[string]userSpendAlertReservation
}{entries: make(map[string]userSpendAlertReservation)}

func userSpendAlertKey(now time.Time, userID int, windowMinutes int) string {
	windowSeconds := int64(windowMinutes) * 60
	return fmt.Sprintf("new-api:channel-alert:user-spend:%d:%d", now.Unix()/windowSeconds, userID)
}

func reserveUserSpendAlerts(now time.Time, users []userSpendAlert) ([]userSpendAlert, []userSpendAlertReservation) {
	result := make([]userSpendAlert, 0, len(users))
	reservations := make([]userSpendAlertReservation, 0, len(users))
	windowMinutes := operation_setting.GetMonitorSetting().UserSpendAlertWindowMinutes
	windowSeconds := int64(windowMinutes) * 60
	windowEnd := (now.Unix()/windowSeconds + 1) * windowSeconds
	ttl := time.Duration(windowEnd-now.Unix()+60) * time.Second
	token := common.NewRequestId()
	for _, user := range users {
		key := userSpendAlertKey(now, user.UserID, windowMinutes)
		if !reserveUserSpendAlertInMemory(key, token, now, ttl) {
			continue
		}
		reservations = append(reservations, userSpendAlertReservation{key: key, token: token, expiresAt: now.Add(ttl)})
		result = append(result, user)
	}
	return result, reservations
}

func reserveUserSpendAlertInMemory(key, token string, now time.Time, ttl time.Duration) bool {
	userSpendAlertDedupe.Lock()
	defer userSpendAlertDedupe.Unlock()
	for cachedKey, reservation := range userSpendAlertDedupe.entries {
		if !now.Before(reservation.expiresAt) {
			delete(userSpendAlertDedupe.entries, cachedKey)
		}
	}
	if reservation, ok := userSpendAlertDedupe.entries[key]; ok && now.Before(reservation.expiresAt) {
		return false
	}
	userSpendAlertDedupe.entries[key] = userSpendAlertReservation{key: key, token: token, expiresAt: now.Add(ttl)}
	return true
}

func releaseUserSpendAlerts(reservations []userSpendAlertReservation) {
	for _, reservation := range reservations {
		userSpendAlertDedupe.Lock()
		if current, ok := userSpendAlertDedupe.entries[reservation.key]; ok && current.token == reservation.token {
			delete(userSpendAlertDedupe.entries, reservation.key)
		}
		userSpendAlertDedupe.Unlock()
	}
}

func formatChannelAlert(now time.Time, result channelLatencyAlertResult, channels []channelLatencyAlertChannel, spendUsers []userSpendAlert) string {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	b := &strings.Builder{}
	b.WriteString("## 渠道告警监控\n\n")
	fmt.Fprintf(b, "检测时间：%s（北京时间）\n\n", now.In(loc).Format("2006-01-02 15:04"))
	if len(channels) > 0 {
		fmt.Fprintf(b, "### 首字异常（最近 %d 分钟）\n", result.WindowMinutes)
		for _, channel := range channels {
			name := channel.ChannelName
			if name == "" {
				name = "已删除渠道"
			}
			fmt.Fprintf(b, "- #%d %s：连续异常 %d 次，平均首字 %.1f 秒\n", channel.ChannelID, name, channel.ConsecutiveSlow, float64(channel.AvgTtftMs)/1000)
		}
	}
	if len(result.ErrorChannels) > 0 {
		b.WriteString("\n### 连续报错\n")
		for _, channel := range result.ErrorChannels {
			fmt.Fprintf(b, "- #%d %s：连续报错 %d 次，阈值 %d 次\n", channel.ChannelID, channel.ChannelName, channel.Consecutive, channel.Threshold)
		}
	}
	if len(result.AutoDisabledChannels) > 0 {
		b.WriteString("\n### 自动禁用\n")
		for _, channel := range result.AutoDisabledChannels {
			status := "未执行（仅告警）"
			if channel.Attempted {
				status = "失败（仅告警）"
			}
			if channel.Succeeded {
				status = "成功"
			}
			if channel.Reason != "" {
				status += "，原因：" + channelAlertReasonText(channel.Reason)
			}
			fmt.Fprintf(b, "- #%d %s：%s\n", channel.ChannelID, channel.ChannelName, status)
		}
	}
	if result.MonitorWarning != "" {
		b.WriteString("\n### 监控异常（仅告警，不禁用）\n")
		for _, warning := range strings.Split(result.MonitorWarning, ";") {
			fmt.Fprintf(b, "- %s\n", channelAlertReasonText(warning))
		}
	}
	if len(spendUsers) > 0 {
		b.WriteString("\n### 用户短时高消费\n")
		for _, user := range spendUsers {
			unit := ""
			if user.Currency == operation_setting.QuotaDisplayTypeTokens {
				unit = " 额度"
			}
			fmt.Fprintf(b, "- 用户 #%d %s：%s%s%s（阈值 %s%s%s）\n", user.UserID, user.Username, user.CurrencySymbol, user.Amount, unit, user.CurrencySymbol, user.Threshold, unit)
		}
	}
	content := b.String()
	if len(content) > 3500 {
		content = strings.ToValidUTF8(content[:3500], "") + "\n\n结果过多，完整信息请查看系统任务历史。"
	}
	return content
}

func channelAlertReasonText(reason string) string {
	switch reason {
	case "channel_names_unavailable":
		return "无法读取渠道名称"
	case "channel_error_samples_incomplete":
		return "渠道错误采样不完整或仍在处理"
	case "user_spend_query_failed":
		return "用户消费查询失败"
	case "task_lease_unavailable":
		return "无法确认监控任务状态"
	case "task_cancelled":
		return "监控任务已取消"
	case "notification_config_unavailable":
		return "无法读取告警通知配置"
	case "monitor_error":
		return "监控状态异常"
	case "auto_disable_not_enabled":
		return "全局或渠道自动禁用未开启"
	case "mixed_keys":
		return "连续错误涉及多个密钥"
	case "missing_key":
		return "无法确认多密钥渠道的密钥"
	case "unreliable_or_changed":
		return "采样不完整或渠道状态已变化"
	case "channel_lookup_failed":
		return "无法读取渠道状态"
	case "channel_state_changed":
		return "渠道状态或设置已变化"
	case "disable_failed":
		return "渠道状态更新失败"
	default:
		return reason
	}
}

func init() { RegisterSystemTaskHandler(channelLatencyAlertHandler{}) }

var channelLatencyLastPrune time.Time

func pruneChannelLatencyHistory(now time.Time) {
	if now.Sub(channelLatencyLastPrune) < time.Hour {
		return
	}
	channelLatencyLastPrune = now
	if _, err := model.DeleteSystemTaskHistoryBefore(model.SystemTaskTypeChannelLatency, now.Add(-channelLatencyHistoryRetention).Unix()); err != nil {
		common.SysError("failed to prune channel latency alert history: " + err.Error())
	}
}
