package service

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	channellatency "github.com/QuantumNous/new-api/pkg/channel_latency"
	"github.com/QuantumNous/new-api/setting/operation_setting"
)

// channelLatencyHistoryRetention keeps about a week of check results so the
// System Info page can show recent runs without unbounded growth.
const channelLatencyHistoryRetention = 7 * 24 * time.Hour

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

type channelLatencyAlertResult struct {
	WindowMinutes        int                          `json:"window_minutes"`
	ThresholdSeconds     int                          `json:"threshold_seconds"`
	ConsecutiveThreshold int                          `json:"consecutive_threshold"`
	Channels             []channelLatencyAlertChannel `json:"channels"`
	// AlertedCount counts channels that met the alert condition on this run,
	// regardless of whether the message could be delivered.
	AlertedCount      int    `json:"alerted_count"`
	Notification      string `json:"notification"`
	NotificationError string `json:"notification_error,omitempty"`
}

type channelLatencyAlertHandler struct{}

func (channelLatencyAlertHandler) Type() string { return model.SystemTaskTypeChannelLatency }

// Enabled also publishes the sampling configuration, because the scheduler is
// the only place that keeps running when the feature is switched off. Without
// that publish, turning alerts off would leave the relay path sampling forever.
func (channelLatencyAlertHandler) Enabled() bool {
	setting := operation_setting.GetMonitorSetting()
	channellatency.Configure(setting.ChannelLatencyAlertEnabled, setting.ChannelLatencyThresholdSeconds)
	return setting.ChannelLatencyAlertEnabled
}

func (channelLatencyAlertHandler) Interval() time.Duration { return channellatency.CheckInterval }

func (channelLatencyAlertHandler) NewPayload() any { return nil }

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

// channelLatencyCooldowns remembers the last alert time per channel so a
// permanently slow channel cannot page on every check. It lives in the master
// process, which is the only node running scheduled system tasks.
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
	stats := snapshot.Channels
	result := channelLatencyAlertResult{
		WindowMinutes:        int((window + time.Minute - 1) / time.Minute),
		ThresholdSeconds:     thresholdSeconds,
		ConsecutiveThreshold: setting.ChannelLatencyAlertConsecutive,
		Channels:             []channelLatencyAlertChannel{},
		Notification:         "none",
	}
	if len(stats) == 0 {
		return result, nil
	}
	ids := make([]int, 0, len(stats))
	for _, stat := range stats {
		ids = append(ids, stat.ChannelID)
	}
	names, err := model.GetChannelNameMap(ids)
	if err != nil {
		return result, fmt.Errorf("could not read channel names: %w", err)
	}
	cooldown := time.Duration(setting.ChannelLatencyAlertCooldownMinutes) * time.Minute
	alerted := make([]channelLatencyAlertChannel, 0, len(stats))
	for _, stat := range stats {
		channel := channelLatencyAlertChannel{
			ChannelID:       stat.ChannelID,
			ChannelName:     names[stat.ChannelID],
			Requests:        stat.Requests,
			Slow:            stat.Slow,
			NoFirstByte:     stat.NoFirstByte,
			AvgTtftMs:       stat.AvgTtftMs,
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
	if len(alerted) == 0 {
		return result, nil
	}

	cfg, err := model.GetBusinessReportNotificationConfig()
	if err != nil {
		result.Notification = "failed"
		result.NotificationError = "could not read alert destination"
		return result, nil
	}
	content := formatChannelLatencyAlert(now, result, alerted)
	sent := 0
	var failures []string
	destinations := []struct {
		platform, webhook, secret string
		enabled                   bool
	}{
		{"wecom", cfg.WeComWebhook, "", cfg.WeComEnabled},
		{"dingtalk", cfg.DingTalkWebhook, cfg.DingTalkSecret, cfg.DingTalkEnabled},
	}
	for _, destination := range destinations {
		if !destination.enabled {
			continue
		}
		if err := ctx.Err(); err != nil {
			failures = append(failures, "alert delivery cancelled")
			break
		}
		// Confirm the shared runner lease before every external side effect.
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, map[string]any{"checked_channels": len(stats)}); err != nil {
			failures = append(failures, "alert delivery lease unavailable")
			break
		}
		if err := SendRobotMarkdown(ctx, client, destination.platform, destination.webhook, destination.secret, "渠道首字告警", content, now); err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", destination.platform, err))
			continue
		}
		sent++
	}
	switch {
	case sent > 0:
		result.Notification = "sent"
		for _, channel := range alerted {
			channelLatencyCooldowns.Store(channel.ChannelID, now)
		}
	case len(failures) > 0:
		result.Notification = "failed"
	default:
		result.Notification = "skipped"
	}
	if len(failures) > 0 {
		result.NotificationError = strings.Join(failures, "; ")
	}
	return result, nil
}

func formatChannelLatencyAlert(now time.Time, result channelLatencyAlertResult, channels []channelLatencyAlertChannel) string {
	sort.Slice(channels, func(i, j int) bool { return channels[i].ConsecutiveSlow > channels[j].ConsecutiveSlow })
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		loc = time.FixedZone("CST", 8*3600)
	}
	b := &strings.Builder{}
	b.WriteString("## 渠道首字告警\n\n")
	fmt.Fprintf(b, "检测时间：%s（北京时间）\n\n", now.In(loc).Format("2006-01-02 15:04"))
	fmt.Fprintf(b, "窗口：最近 %d 分钟 · 首字阈值 %d 秒 · 连续 %d 次异常\n\n", result.WindowMinutes, result.ThresholdSeconds, result.ConsecutiveThreshold)
	for _, channel := range channels {
		name := channel.ChannelName
		if name == "" {
			name = "已删除渠道"
		}
		fmt.Fprintf(b, "- #%d %s：连续异常 %d 次，窗口内请求 %d，首字超时 %d，平均首字 %.1f 秒\n",
			channel.ChannelID, name, channel.ConsecutiveSlow, channel.Requests, channel.Slow, float64(channel.AvgTtftMs)/1000)
	}
	b.WriteString("\n仅统计最近窗口内存在请求的流式渠道。")
	return b.String()
}

func init() { RegisterSystemTaskHandler(channelLatencyAlertHandler{}) }

// channelLatencyLastPrune throttles retention work to once per hour instead of
// running it on every check.
var channelLatencyLastPrune time.Time

// pruneChannelLatencyHistory keeps the alert history bounded. It runs at most
// once per hour from the check handler, not on every check.
func pruneChannelLatencyHistory(now time.Time) {
	if now.Sub(channelLatencyLastPrune) < time.Hour {
		return
	}
	channelLatencyLastPrune = now
	if _, err := model.DeleteSystemTaskHistoryBefore(model.SystemTaskTypeChannelLatency, now.Add(-channelLatencyHistoryRetention).Unix()); err != nil {
		common.SysError("failed to prune channel latency alert history: " + err.Error())
	}
}
