package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	channellatency "github.com/QuantumNous/new-api/pkg/channel_latency"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type reportRobotRoundTripper func(*http.Request) (*http.Response, error)

func (roundTripper reportRobotRoundTripper) RoundTrip(request *http.Request) (*http.Response, error) {
	return roundTripper(request)
}

func TestBusinessReportNotificationScheduleAndRobotContracts(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	require.NoError(t, err)
	monday := time.Date(2026, 10, 19, 9, 0, 0, 0, loc)
	week, due := businessReportDueWeek(monday)
	assert.True(t, due)
	assert.Equal(t, "2026-10-19", week.Format("2006-01-02"))
	_, due = businessReportDueWeek(monday.Add(-time.Nanosecond))
	assert.False(t, due, "the scheduler must not send before Monday 09:00 Shanghai time")
	assert.Equal(t, "新增（基期为 0）", businessReportGrowth(decimal.NewFromInt(1), decimal.Zero))
	assert.Equal(t, "0.00%", businessReportGrowth(decimal.Zero, decimal.Zero))
	assert.Equal(t, "+25.00%", businessReportGrowth(decimal.NewFromInt(5), decimal.NewFromInt(4)))
	content := formatWeeklyBusinessReport(model.WeeklyBusinessReport{
		WeekStart:    time.Date(2026, 10, 12, 0, 0, 0, 0, loc),
		WeekEnd:      monday,
		TotalAt:      monday,
		LastWeek:     model.BusinessReportPeriodMetrics{Registered: 5, PaidUsers: 3, Revenue: decimal.NewFromInt(25)},
		PreviousWeek: model.BusinessReportPeriodMetrics{Registered: 4, PaidUsers: 2, Revenue: decimal.NewFromInt(20)},
		Total:        model.BusinessReportPeriodMetrics{Registered: 50, PaidUsers: 30, Revenue: decimal.NewFromInt(250)},
	})
	for _, expected := range []string{"2026-10-12", "新增注册人数：5", "用户充值金额：25.00", "付费用户数：3", "总注册人数：50", "总付费人数：30", "总付费金额：250.00", "注册人数增速：+25.00%", "付费人数增速：+50.00%", "付费金额增速：+25.00%"} {
		assert.Contains(t, content, expected)
	}

	secret := "SECtest-signing-secret"
	now := time.Date(2026, 10, 19, 1, 0, 0, 0, time.UTC)
	client := &http.Client{Transport: reportRobotRoundTripper(func(request *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://oapi.dingtalk.com/robot/send", request.URL.Scheme+"://"+request.URL.Host+request.URL.Path)
		timestamp := request.URL.Query().Get("timestamp")
		assert.Equal(t, fmt.Sprint(now.UnixMilli()), timestamp)
		mac := hmac.New(sha256.New, []byte(secret))
		_, err := mac.Write([]byte(timestamp + "\n" + secret))
		require.NoError(t, err)
		assert.Equal(t, base64.StdEncoding.EncodeToString(mac.Sum(nil)), request.URL.Query().Get("sign"))
		body, err := io.ReadAll(request.Body)
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, common.Unmarshal(body, &payload))
		assert.Equal(t, "markdown", payload["msgtype"])
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"errcode":0}`)), Header: make(http.Header)}, nil
	})}
	dingTalkURL := "https://oapi.dingtalk.com/robot/send?access_token=test-token"
	require.NoError(t, SendBusinessReportRobot(context.Background(), client, "dingtalk", dingTalkURL, secret, "weekly", now))

	badResponseClient := &http.Client{Transport: reportRobotRoundTripper(func(request *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"errcode":93000}`)), Header: make(http.Header)}, nil
	})}
	err = SendBusinessReportRobot(context.Background(), badResponseClient, "dingtalk", dingTalkURL, secret, "weekly", now)
	require.Error(t, err)
	assert.NotContains(t, err.Error(), "test-token")
	weComClient := &http.Client{Transport: reportRobotRoundTripper(func(request *http.Request) (*http.Response, error) {
		assert.Equal(t, "https://qyapi.weixin.qq.com/cgi-bin/webhook/send", request.URL.Scheme+"://"+request.URL.Host+request.URL.Path)
		body, err := io.ReadAll(request.Body)
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, common.Unmarshal(body, &payload))
		assert.Equal(t, "markdown", payload["msgtype"])
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"errcode":0}`)), Header: make(http.Header)}, nil
	})}
	weComURL := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=wecom-test-key"
	require.NoError(t, SendBusinessReportRobot(context.Background(), weComClient, "wecom", weComURL, "", "weekly", now))
}

// withSystemTaskRegistry swaps the package registry for the given handlers for
// the duration of a test and restores the original registry afterward.
func withSystemTaskRegistry(t *testing.T, handlers ...SystemTaskHandler) {
	t.Helper()
	systemTaskHandlersMu.Lock()
	saved := systemTaskHandlers
	systemTaskHandlers = map[string]SystemTaskHandler{}
	for _, h := range handlers {
		systemTaskHandlers[h.Type()] = h
	}
	systemTaskHandlersMu.Unlock()
	t.Cleanup(func() {
		systemTaskHandlersMu.Lock()
		systemTaskHandlers = saved
		systemTaskHandlersMu.Unlock()
	})
}

type stubScheduledHandler struct {
	taskType string
	enabled  bool
	interval time.Duration
	onRun    func(ctx context.Context, task *model.SystemTask, runnerID string)
}

type stubSystemTaskRunResult struct {
	taskID   string
	taskType string
	err      error
}

func (h *stubScheduledHandler) Type() string { return h.taskType }

func (h *stubScheduledHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	if h.onRun != nil {
		h.onRun(ctx, task, runnerID)
	}
}

func (h *stubScheduledHandler) Enabled() bool           { return h.enabled }
func (h *stubScheduledHandler) Interval() time.Duration { return h.interval }
func (h *stubScheduledHandler) NewPayload() any         { return nil }

func countSystemTasks(t *testing.T, taskType string) int64 {
	t.Helper()
	var count int64
	require.NoError(t, model.DB.Model(&model.SystemTask{}).Where("type = ?", taskType).Count(&count).Error)
	return count
}

func TestSystemTaskSchedulerCreatesWhenDueAndDedups(t *testing.T) {
	truncate(t)

	handler := &stubScheduledHandler{taskType: "test_scheduled", enabled: true, interval: time.Minute}
	withSystemTaskRegistry(t, handler)

	runSystemTaskScheduler()
	require.Equal(t, int64(1), countSystemTasks(t, handler.taskType))

	// An active (pending) row already exists, so a second pass must not create
	// another row.
	runSystemTaskScheduler()
	require.Equal(t, int64(1), countSystemTasks(t, handler.taskType))

	// Finish the run; with a fresh updated_at the next run is not due yet.
	latest, err := model.GetLatestSystemTask(handler.taskType)
	require.NoError(t, err)
	require.NotNil(t, latest)
	_, claimed, err := model.ClaimSystemTask(latest.ID, handler.taskType, "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, model.FinishSystemTask(latest.TaskID, "runner-a", model.SystemTaskStatusSucceeded, nil, ""))

	runSystemTaskScheduler()
	require.Equal(t, int64(1), countSystemTasks(t, handler.taskType))

	// Backdate the finished row beyond the interval -> the job becomes due again.
	require.NoError(t, model.DB.Model(&model.SystemTask{}).
		Where("task_id = ?", latest.TaskID).
		Update("updated_at", common.GetTimestamp()-120).Error)

	runSystemTaskScheduler()
	require.Equal(t, int64(2), countSystemTasks(t, handler.taskType))
}

func TestSystemTaskSchedulerSkipsDisabled(t *testing.T) {
	truncate(t)

	handler := &stubScheduledHandler{taskType: "test_disabled", enabled: false, interval: time.Minute}
	withSystemTaskRegistry(t, handler)

	runSystemTaskScheduler()
	assert.Equal(t, int64(0), countSystemTasks(t, handler.taskType))
}

func TestSystemTaskClaimPassDispatchesByType(t *testing.T) {
	truncate(t)

	ran := make(chan stubSystemTaskRunResult, 1)
	handler := &stubScheduledHandler{
		taskType: "test_dispatch",
		enabled:  true,
		interval: time.Minute,
		onRun: func(_ context.Context, task *model.SystemTask, runnerID string) {
			ran <- stubSystemTaskRunResult{
				taskType: task.Type,
				err:      model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, nil, ""),
			}
		},
	}
	withSystemTaskRegistry(t, handler)

	_, err := model.CreateSystemTask(handler.taskType, nil, nil)
	require.NoError(t, err)

	runSystemTaskClaimPass("runner-dispatch")

	select {
	case got := <-ran:
		require.NoError(t, got.err)
		assert.Equal(t, handler.taskType, got.taskType)
	case <-time.After(2 * time.Second):
		t.Fatal("claimed task was not dispatched to its handler")
	}

	require.Eventually(t, func() bool {
		latest, err := model.GetLatestSystemTask(handler.taskType)
		return err == nil && latest != nil && latest.Status == model.SystemTaskStatusSucceeded
	}, 2*time.Second, 20*time.Millisecond)
}

func TestSystemTaskClaimPassDispatchesEarliestPendingByType(t *testing.T) {
	truncate(t)

	ran := make(chan stubSystemTaskRunResult, 2)
	handlerA := &stubScheduledHandler{
		taskType: "test_dispatch_a",
		enabled:  true,
		interval: time.Minute,
		onRun: func(_ context.Context, task *model.SystemTask, runnerID string) {
			ran <- stubSystemTaskRunResult{
				taskID: task.TaskID,
				err:    model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, nil, ""),
			}
		},
	}
	handlerB := &stubScheduledHandler{
		taskType: "test_dispatch_b",
		enabled:  true,
		interval: time.Minute,
		onRun: func(_ context.Context, task *model.SystemTask, runnerID string) {
			ran <- stubSystemTaskRunResult{
				taskID: task.TaskID,
				err:    model.FinishSystemTask(task.TaskID, runnerID, model.SystemTaskStatusSucceeded, nil, ""),
			}
		},
	}
	withSystemTaskRegistry(t, handlerA, handlerB)

	firstA, err := model.CreateSystemTask(handlerA.taskType, nil, nil)
	require.NoError(t, err)
	secondTaskID, err := model.GenerateSystemTaskID()
	require.NoError(t, err)
	secondA := &model.SystemTask{
		TaskID: secondTaskID,
		Type:   handlerA.taskType,
		Status: model.SystemTaskStatusPending,
	}
	require.NoError(t, model.DB.Create(secondA).Error)
	firstB, err := model.CreateSystemTask(handlerB.taskType, nil, nil)
	require.NoError(t, err)

	runSystemTaskClaimPass("runner-dispatch")

	got := map[string]bool{}
	for range 2 {
		select {
		case result := <-ran:
			require.NoError(t, result.err)
			got[result.taskID] = true
		case <-time.After(2 * time.Second):
			t.Fatal("claimed tasks were not dispatched to their handlers")
		}
	}

	assert.True(t, got[firstA.TaskID])
	assert.True(t, got[firstB.TaskID])
	assert.False(t, got[secondA.TaskID])

	require.Eventually(t, func() bool {
		reloaded, err := model.GetSystemTaskByTaskID(secondA.TaskID)
		return err == nil && reloaded != nil && reloaded.Status == model.SystemTaskStatusPending
	}, 2*time.Second, 20*time.Millisecond)
}

func TestEnqueueSystemTaskReportsCreatedAndExistingActive(t *testing.T) {
	truncate(t)

	first, created, err := EnqueueSystemTask("test_enqueue", map[string]bool{"manual": true})
	require.NoError(t, err)
	require.True(t, created)
	require.NotNil(t, first)

	existing, created, err := EnqueueSystemTask("test_enqueue", nil)
	require.NoError(t, err)
	require.False(t, created)
	require.NotNil(t, existing)
	assert.Equal(t, first.TaskID, existing.TaskID)

	_, claimed, err := model.ClaimSystemTask(first.ID, first.Type, "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, model.FinishSystemTask(first.TaskID, "runner-a", model.SystemTaskStatusSucceeded, nil, ""))

	second, created, err := EnqueueSystemTask("test_enqueue", nil)
	require.NoError(t, err)
	require.True(t, created)
	require.NotNil(t, second)
	assert.NotEqual(t, first.TaskID, second.TaskID)
}

func TestChannelLatencyCheckIntervalCoversTheWholeSamplingWindow(t *testing.T) {
	// Normal runs cover ten minutes; delayed runs extend their snapshot back to
	// the previous check to include the notification and scheduling gap.
	assert.Equal(t, channellatency.Window, channellatency.CheckInterval)
	assert.Equal(t, channellatency.CheckInterval, channelLatencyAlertHandler{}.Interval())
}

func TestChannelLatencyAlertCheckOnlyReportsChannelsWithRequests(t *testing.T) {
	truncate(t)
	resetChannelLatencyCooldowns()
	t.Cleanup(resetChannelLatencyCooldowns)

	setting := operation_setting.GetMonitorSetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	setting.ChannelLatencyAlertConsecutive = 2
	setting.ChannelLatencyThresholdSeconds = 10
	setting.ChannelLatencyAlertCooldownMinutes = 30

	enabled := true
	weComURL := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=wecom-test-key"
	_, err := model.SaveBusinessReportNotificationConfig(model.BusinessReportNotificationPatch{
		WeComEnabled: &enabled, WeComWebhook: &weComURL,
	})
	require.NoError(t, err)
	require.NoError(t, model.DB.Create(&model.Channel{Id: 11, Name: "slow-channel"}).Error)

	task, err := model.CreateSystemTask(model.SystemTaskTypeChannelLatency, nil, nil)
	require.NoError(t, err)
	_, claimed, err := model.ClaimSystemTask(task.ID, task.Type, "runner-latency", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	now := time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC)
	var delivered atomic.Int32
	client := &http.Client{Transport: reportRobotRoundTripper(func(request *http.Request) (*http.Response, error) {
		delivered.Add(1)
		assert.Equal(t, "https://qyapi.weixin.qq.com/cgi-bin/webhook/send", request.URL.Scheme+"://"+request.URL.Host+request.URL.Path)
		body, err := io.ReadAll(request.Body)
		require.NoError(t, err)
		var payload map[string]any
		require.NoError(t, common.Unmarshal(body, &payload))
		markdown, ok := payload["markdown"].(map[string]any)
		require.True(t, ok)
		content, _ := markdown["content"].(string)
		assert.Contains(t, content, "#11")
		assert.Contains(t, content, "slow-channel")
		assert.Contains(t, content, "最近 11 分钟 · 首字阈值 10 秒")
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"errcode":0}`)), Header: make(http.Header)}, nil
	})}

	snapshot := channellatency.WindowSnapshot{
		StartedAt:        now.Add(-channellatency.Window - 32*time.Second),
		EndedAt:          now,
		ThresholdSeconds: 10,
	}
	// A settings change after sampling must not relabel the previous samples.
	setting.ChannelLatencyThresholdSeconds = 60
	// No samples yet: nothing to report and no message sent.
	result, err := runChannelLatencyAlertCheck(context.Background(), task, "runner-latency", now, snapshot, client)
	require.NoError(t, err)
	assert.NotNil(t, result.Channels, "the panel expects an empty array, not null")
	assert.Empty(t, result.Channels)
	assert.Equal(t, "none", result.Notification)
	assert.Equal(t, 11, result.WindowMinutes, "a delayed run reports the extended window")
	assert.Equal(t, 10, result.ThresholdSeconds, "the report uses the sampling threshold")
	assert.Equal(t, int32(0), delivered.Load())

	// A single slow sample is below the configured streak of two.
	snapshot.Channels = []channellatency.ChannelStat{
		{ChannelID: 11, Requests: 1, Slow: 1, AvgTtftMs: 15_000, ConsecutiveSlow: 1},
	}
	result, err = runChannelLatencyAlertCheck(context.Background(), task, "runner-latency", now, snapshot, client)
	require.NoError(t, err)
	require.Len(t, result.Channels, 1)
	assert.False(t, result.Channels[0].Alerted)
	assert.Equal(t, "none", result.Notification)
	assert.Equal(t, int32(0), delivered.Load())

	// The second consecutive slow sample trips the alert.
	snapshot.Channels = []channellatency.ChannelStat{
		{ChannelID: 11, Requests: 2, Slow: 2, AvgTtftMs: 13_500, ConsecutiveSlow: 2},
	}
	result, err = runChannelLatencyAlertCheck(context.Background(), task, "runner-latency", now, snapshot, client)
	require.NoError(t, err)
	require.Len(t, result.Channels, 1)
	assert.True(t, result.Channels[0].Alerted)
	assert.EqualValues(t, 2, result.Channels[0].ConsecutiveSlow)
	assert.EqualValues(t, 2, result.Channels[0].Requests)
	assert.Equal(t, "sent", result.Notification)
	assert.Equal(t, 1, result.AlertedCount)
	assert.Equal(t, int32(1), delivered.Load())

	// A third slow sample stays inside the cooldown, so no second message is sent.
	snapshot.Channels = []channellatency.ChannelStat{
		{ChannelID: 11, Requests: 3, Slow: 3, AvgTtftMs: 15_500, ConsecutiveSlow: 3},
	}
	result, err = runChannelLatencyAlertCheck(context.Background(), task, "runner-latency", now.Add(time.Minute), snapshot, client)
	require.NoError(t, err)
	assert.True(t, result.Channels[0].Cooldown)
	assert.Equal(t, "none", result.Notification)
	assert.Equal(t, int32(1), delivered.Load())

	// A healthy channel that had requests is listed but never alerted.
	snapshot.Channels = []channellatency.ChannelStat{
		{ChannelID: 11, Requests: 3, Slow: 3, AvgTtftMs: 15_500, ConsecutiveSlow: 3},
		{ChannelID: 12, Requests: 1, AvgTtftMs: 500},
	}
	result, err = runChannelLatencyAlertCheck(context.Background(), task, "runner-latency", now, snapshot, client)
	require.NoError(t, err)
	require.Len(t, result.Channels, 2)
	assert.Equal(t, 12, result.Channels[1].ChannelID)
	assert.False(t, result.Channels[1].Alerted)
	assert.Equal(t, int32(1), delivered.Load())

	require.NoError(t, model.FinishSystemTask(task.TaskID, "runner-latency", model.SystemTaskStatusSucceeded, result, ""))
}
