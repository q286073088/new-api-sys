package service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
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
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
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
	for _, expected := range []string{"2026-10-12", "新增注册人数：5", "用户充值金额：25.00", "付费用户数：3", "总注册人数：50", "总付费人数：30", "总付费金额：250.00", "注册人数增速：+25.00%", "付费人数增速：+50.00%", "付费金额增速：+25.00%", "注册与付费人数不含禁用及已删除账号", "金额保留禁用及已删除账号的历史充值"} {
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
	_, err := model.SaveChannelAlertNotificationConfig(model.ChannelAlertNotificationPatch{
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
		assert.Contains(t, content, "首字异常（最近 11 分钟）")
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

func TestChannelAlertOnlyCountsChannelFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  *types.NewAPIError
		want bool
	}{
		{name: "upstream response", err: types.NewError(errors.New("upstream failed"), types.ErrorCodeBadResponse), want: true},
		{name: "invalid request", err: types.NewError(errors.New("invalid request"), types.ErrorCodeInvalidRequest), want: false},
		{name: "user quota", err: types.NewError(errors.New("quota exceeded"), types.ErrorCodeInsufficientUserQuota), want: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, isChannelAlertFailure(tc.err))
		})
	}
}

func TestChannelAlertCountsEachAttemptFailureOnce(t *testing.T) {
	for _, errorFirst := range []bool{true, false} {
		t.Run(fmt.Sprintf("error_first_%t", errorFirst), func(t *testing.T) {
			resetChannelAlertStateForTest(t)
			setting := operation_setting.GetMonitorSetting()
			previous := *setting
			setting.ChannelErrorAutoDisableEnabled = true
			t.Cleanup(func() { *setting = previous })
			channel := &model.Channel{Id: 303}
			c := &gin.Context{}
			c.Set("channel_id", channel.Id)
			state := RequestPolicy(c)
			stream := relaycommon.NewStreamStatus()
			stream.SetEndReason(relaycommon.StreamEndReasonScannerErr, errors.New("upstream disconnected"))
			info := &relaycommon.RelayInfo{StreamStatus: stream}
			apiErr := types.NewError(errors.New("upstream failed"), types.ErrorCodeBadResponse)
			for attempt := range 2 {
				state.BeginAttempt(channel, "default")
				if errorFirst {
					RecordChannelAlertError(c, types.ChannelError{ChannelId: channel.Id}, apiErr, info)
					MarkRequestPolicySuccess(c, info)
				} else {
					MarkRequestPolicySuccess(c, info)
					RecordChannelAlertError(c, types.ChannelError{ChannelId: channel.Id}, apiErr, info)
				}
				require.Eventually(t, func() bool { return channelAlertPending.Load() == 0 }, time.Second, time.Millisecond)
				snapshots := currentChannelErrorSnapshots(time.Now())
				require.Len(t, snapshots, 1)
				assert.EqualValues(t, attempt+1, snapshots[0].Consecutive)
			}
			state.BeginAttempt(channel, "default")
			MarkRequestPolicySuccess(c, &relaycommon.RelayInfo{PerformanceBusinessRejection: true})
			snapshots := currentChannelErrorSnapshots(time.Now())
			require.Len(t, snapshots, 1)
			assert.EqualValues(t, 2, snapshots[0].Consecutive, "content safety rejections are ignored, not successes")
			state.BeginAttempt(channel, "default")
			MarkRequestPolicySuccess(c, nil)
			RecordChannelAlertError(c, types.ChannelError{ChannelId: channel.Id}, apiErr, info)
			require.Eventually(t, func() bool { return channelAlertPending.Load() == 0 }, time.Second, time.Millisecond)
			snapshots = currentChannelErrorSnapshots(time.Now())
			require.Len(t, snapshots, 1)
			assert.EqualValues(t, 1, snapshots[0].Consecutive, "an earlier log outcome must not hide a later real failure")
		})
	}
}

func TestChannelAlertMonitorResetsSuccessAndExpiresIdleState(t *testing.T) {
	resetChannelAlertStateForTest(t)
	setting := operation_setting.GetMonitorSetting()
	previous := *setting
	setting.ChannelErrorAutoDisableEnabled = true
	t.Cleanup(func() { *setting = previous })
	now := time.Now()
	generation := channelAlertGeneration.Load()
	channelAlertStateMu.Lock()
	for _, id := range []int{301, 302} {
		channelAlertStates[id] = channelAlertMemoryState{
			channelAlertEvent: channelAlertEvent{ChannelID: id, ChannelName: fmt.Sprintf("channel-%d", id), At: now, Generation: generation},
			Count:             2,
		}
	}
	channelAlertStateMu.Unlock()
	processChannelAlertEvent(channelAlertEvent{ChannelID: 301, Success: true, At: now, Generation: generation})

	snapshots := currentChannelErrorSnapshots(now)
	require.Len(t, snapshots, 1)
	assert.Equal(t, 302, snapshots[0].ChannelID, "a success clears only that channel's streak")

	processChannelAlertEvent(channelAlertEvent{ChannelID: 302, UsingKey: "rotated-key", At: now, Generation: generation})
	snapshots = currentChannelErrorSnapshots(now)
	require.Len(t, snapshots, 1)
	assert.EqualValues(t, 1, snapshots[0].Consecutive, "single-key rotation starts a new error streak")

	channelAlertStateMu.Lock()
	state := channelAlertStates[302]
	state.At = now.Add(-channelAlertStateTTL - time.Second)
	channelAlertStates[302] = state
	channelAlertStateMu.Unlock()
	assert.Empty(t, currentChannelErrorSnapshots(now), "an idle channel's error streak expires")
}

func TestChannelAlertMonitorDropsStaleGenerationStateAndEvents(t *testing.T) {
	resetChannelAlertStateForTest(t)
	setting := operation_setting.GetMonitorSetting()
	previous := *setting
	setting.ChannelErrorAutoDisableEnabled = true
	t.Cleanup(func() { *setting = previous })

	now := time.Now()
	staleGeneration := channelAlertGeneration.Load()
	channelAlertStateMu.Lock()
	channelAlertStates[303] = channelAlertMemoryState{
		channelAlertEvent: channelAlertEvent{
			ChannelID: 303, ChannelName: "stale-channel", At: now, Generation: staleGeneration,
		},
		Count: 3,
	}
	channelAlertStateMu.Unlock()

	channelAlertGeneration.Add(1)
	assert.Empty(t, currentChannelErrorSnapshots(now), "states from an unreliable sample generation are ignored")
	channelAlertStateMu.Lock()
	_, staleStateRetained := channelAlertStates[303]
	channelAlertStateMu.Unlock()
	assert.False(t, staleStateRetained, "stale generation state is pruned")

	processChannelAlertEvent(channelAlertEvent{
		ChannelID: 303, ChannelName: "stale-channel", At: now, Generation: staleGeneration,
	})
	channelAlertStateMu.Lock()
	_, staleEventRetained := channelAlertStates[303]
	channelAlertStateMu.Unlock()
	assert.False(t, staleEventRetained, "late events from an earlier generation cannot restore state")
	assert.Empty(t, currentChannelErrorSnapshots(now), "late events from an earlier generation cannot restore stale state")
}

func TestChannelAlertAutoDisableIsSkippedWhenMonitoringIsUnreliable(t *testing.T) {
	truncate(t)
	resetChannelAlertStateForTest(t)
	setting := operation_setting.GetMonitorSetting()
	previousSetting := *setting
	setting.ChannelErrorAutoDisableEnabled = true
	setting.ChannelErrorAutoDisableConsecutive = 3
	t.Cleanup(func() { *setting = previousSetting })
	previousAutoDisable := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = previousAutoDisable })

	autoBan := 1
	channel := model.Channel{Id: 401, Name: "healthy-state", Key: "test-key", Status: common.ChannelStatusEnabled, AutoBan: &autoBan}
	require.NoError(t, model.DB.Create(&channel).Error)
	now := time.Now()
	generation := channelAlertGeneration.Load()
	channelAlertStateMu.Lock()
	channelAlertStates[channel.Id] = channelAlertMemoryState{
		channelAlertEvent: channelAlertEvent{ChannelID: channel.Id, ChannelName: channel.Name, UsingKey: channel.Key, AutoBan: true, At: now, Generation: generation},
		Count:             3,
		Version:           1,
	}
	channelAlertStateMu.Unlock()

	channelErrors, disableResults, warning := channelErrorResults(context.Background(), nil, "", setting, now, false)
	require.Empty(t, warning)
	require.Len(t, channelErrors, 1)
	require.Len(t, disableResults, 1)
	assert.True(t, channelErrors[0].ThresholdReached)
	assert.False(t, disableResults[0].Attempted)
	assert.Equal(t, "monitor_error", disableResults[0].Reason)

	unchanged, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, common.ChannelStatusEnabled, unchanged.Status)
}

func TestChannelAlertPreflightsAllChannelsBeforeDisabling(t *testing.T) {
	truncate(t)
	resetChannelAlertStateForTest(t)
	setting := operation_setting.GetMonitorSetting()
	previousSetting := *setting
	setting.ChannelErrorAutoDisableEnabled = true
	setting.ChannelErrorAutoDisableConsecutive = 3
	t.Cleanup(func() { *setting = previousSetting })
	previousAutoDisable := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = previousAutoDisable })

	autoBan := 1
	channel := model.Channel{Id: 402, Name: "preflight-channel", Key: "test-key", Status: common.ChannelStatusEnabled, AutoBan: &autoBan}
	require.NoError(t, model.DB.Create(&channel).Error)
	now := time.Now()
	generation := channelAlertGeneration.Load()
	channelAlertStateMu.Lock()
	for _, id := range []int{channel.Id, 403} {
		channelAlertStates[id] = channelAlertMemoryState{
			channelAlertEvent: channelAlertEvent{ChannelID: id, ChannelName: fmt.Sprintf("channel-%d", id), UsingKey: channel.Key, AutoBan: true, At: now, Generation: generation},
			Count:             3,
			Version:           1,
		}
	}
	channelAlertStateMu.Unlock()

	_, disableResults, warning := channelErrorResults(context.Background(), nil, "", setting, now, true)
	assert.Equal(t, "channel_lookup_failed", warning)
	require.Len(t, disableResults, 2)
	for _, result := range disableResults {
		assert.False(t, result.Attempted, "no channel is disabled when any candidate cannot be verified")
	}

	unchanged, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, common.ChannelStatusEnabled, unchanged.Status)
}

func TestChannelAlertDisablesAfterVerifiedConsecutiveErrors(t *testing.T) {
	truncate(t)
	require.NoError(t, model.DB.AutoMigrate(&model.Ability{}))
	resetChannelAlertStateForTest(t)
	setting := operation_setting.GetMonitorSetting()
	previousSetting := *setting
	setting.ChannelErrorAutoDisableEnabled = true
	setting.ChannelErrorAutoDisableConsecutive = 3
	t.Cleanup(func() { *setting = previousSetting })
	previousAutoDisable := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = previousAutoDisable })

	autoBan := 1
	channel := model.Channel{Id: 404, Name: "verified-channel", Key: "test-key", Status: common.ChannelStatusEnabled, AutoBan: &autoBan}
	require.NoError(t, model.DB.Create(&channel).Error)
	now := time.Now()
	generation := channelAlertGeneration.Load()
	channelAlertStateMu.Lock()
	channelAlertStates[channel.Id] = channelAlertMemoryState{
		channelAlertEvent: channelAlertEvent{ChannelID: channel.Id, ChannelName: channel.Name, UsingKey: channel.Key, AutoBan: true, At: now, Generation: generation},
		Count:             3,
		Version:           1,
	}
	channelAlertStateMu.Unlock()

	task := newChannelAlertTaskForTest(t)
	_, disableResults, warning := channelErrorResults(context.Background(), task, "channel-alert-test", setting, now, true)
	require.Empty(t, warning)
	require.Len(t, disableResults, 1)
	assert.True(t, disableResults[0].Attempted)
	assert.True(t, disableResults[0].Succeeded)

	updated, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, common.ChannelStatusAutoDisabled, updated.Status)

	require.NoError(t, model.DB.Model(&model.Channel{}).Where("id = ?", channel.Id).Updates(map[string]any{"status": common.ChannelStatusEnabled, "key": "rotated-key"}).Error)
	channelAlertStateMu.Lock()
	state := channelAlertStates[channel.Id]
	state.Attempted = false
	channelAlertStates[channel.Id] = state
	channelAlertStateMu.Unlock()
	_, disableResults, warning = channelErrorResults(context.Background(), task, "channel-alert-test", setting, now, true)
	assert.Equal(t, "channel_state_changed", warning)
	require.Len(t, disableResults, 1)
	assert.False(t, disableResults[0].Attempted, "old credential failures cannot disable a channel after key rotation")
	updated, err = model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, common.ChannelStatusEnabled, updated.Status)
}

func TestChannelAlertDoesNotDisableWithoutTaskLease(t *testing.T) {
	truncate(t)
	resetChannelAlertStateForTest(t)
	setting := operation_setting.GetMonitorSetting()
	previousSetting := *setting
	setting.ChannelErrorAutoDisableEnabled = true
	setting.ChannelErrorAutoDisableConsecutive = 3
	t.Cleanup(func() { *setting = previousSetting })
	previousAutoDisable := common.AutomaticDisableChannelEnabled
	common.AutomaticDisableChannelEnabled = true
	t.Cleanup(func() { common.AutomaticDisableChannelEnabled = previousAutoDisable })

	autoBan := 1
	channel := model.Channel{Id: 405, Name: "lease-channel", Key: "test-key", Status: common.ChannelStatusEnabled, AutoBan: &autoBan}
	require.NoError(t, model.DB.Create(&channel).Error)
	task, err := model.CreateSystemTask(model.SystemTaskTypeChannelLatency, nil, nil)
	require.NoError(t, err)
	now := time.Now()
	generation := channelAlertGeneration.Load()
	channelAlertStateMu.Lock()
	channelAlertStates[channel.Id] = channelAlertMemoryState{
		channelAlertEvent: channelAlertEvent{ChannelID: channel.Id, ChannelName: channel.Name, UsingKey: channel.Key, AutoBan: true, At: now, Generation: generation},
		Count:             3,
		Version:           1,
	}
	channelAlertStateMu.Unlock()

	_, disableResults, warning := channelErrorResults(context.Background(), task, "runner-without-lease", setting, now, true)
	assert.Equal(t, "task_lease_unavailable", warning)
	require.Len(t, disableResults, 1)
	assert.False(t, disableResults[0].Attempted)
	assert.Equal(t, "monitor_error", disableResults[0].Reason)

	unchanged, err := model.GetChannelById(channel.Id, true)
	require.NoError(t, err)
	assert.Equal(t, common.ChannelStatusEnabled, unchanged.Status)
}

func resetChannelAlertStateForTest(t *testing.T) {
	t.Helper()
	previousResetNeeded := channelAlertResetNeeded.Swap(false)
	previousMaster := common.IsMasterNode
	common.IsMasterNode = true
	channelAlertStateMu.Lock()
	previousStates := channelAlertStates
	previousUnreliableTo := channelAlertUnreliableTo.Load()
	previousPending := channelAlertPending.Load()
	channelAlertStates = make(map[int]channelAlertMemoryState)
	channelAlertUnreliableTo.Store(0)
	channelAlertPending.Store(0)
	channelAlertGeneration.Add(1)
	channelAlertStateMu.Unlock()
	channelErrorAlertDedupe.Lock()
	previousErrorDedupe := channelErrorAlertDedupe.entries
	channelErrorAlertDedupe.entries = make(map[string]userSpendAlertReservation)
	channelErrorAlertDedupe.Unlock()
	userSpendAlertDedupe.Lock()
	previousSpendDedupe := userSpendAlertDedupe.entries
	userSpendAlertDedupe.entries = make(map[string]userSpendAlertReservation)
	userSpendAlertDedupe.Unlock()
	t.Cleanup(func() {
		common.IsMasterNode = previousMaster
		channelAlertResetNeeded.Store(previousResetNeeded)
		channelAlertStateMu.Lock()
		channelAlertStates = previousStates
		channelAlertUnreliableTo.Store(previousUnreliableTo)
		channelAlertPending.Store(previousPending)
		channelAlertGeneration.Add(1)
		channelAlertStateMu.Unlock()
		channelErrorAlertDedupe.Lock()
		channelErrorAlertDedupe.entries = previousErrorDedupe
		channelErrorAlertDedupe.Unlock()
		userSpendAlertDedupe.Lock()
		userSpendAlertDedupe.entries = previousSpendDedupe
		userSpendAlertDedupe.Unlock()
	})
}

func newChannelAlertTaskForTest(t *testing.T) *model.SystemTask {
	t.Helper()
	task, err := model.CreateSystemTask(model.SystemTaskTypeChannelLatency, nil, nil)
	require.NoError(t, err)
	_, claimed, err := model.ClaimSystemTask(task.ID, task.Type, "channel-alert-test", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	return task
}

func TestChannelAlertCombinedNotificationAndFallback(t *testing.T) {
	for _, tc := range []struct {
		name         string
		webhook      bool
		incomplete   bool
		logDBFailed  bool
		configFailed bool
		wantDisabled bool
		wantNotice   string
	}{
		{name: "combined", webhook: true, wantDisabled: true, wantNotice: "sent"},
		{name: "no webhook", wantDisabled: true, wantNotice: "skipped"},
		{name: "incomplete samples", webhook: true, incomplete: true, wantNotice: "sent"},
		{name: "log query failed", webhook: true, logDBFailed: true, wantNotice: "sent"},
		{name: "notification config failed", webhook: true, configFailed: true, wantNotice: "failed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			truncate(t)
			resetChannelAlertStateForTest(t)
			resetChannelLatencyCooldowns()
			t.Cleanup(resetChannelLatencyCooldowns)
			require.NoError(t, model.DB.AutoMigrate(&model.Ability{}))
			previousSetting := *operation_setting.GetMonitorSetting()
			setting := operation_setting.GetMonitorSetting()
			setting.ChannelLatencyAlertEnabled = true
			setting.ChannelLatencyAlertConsecutive = 3
			setting.ChannelErrorAutoDisableEnabled = true
			setting.ChannelErrorAutoDisableConsecutive = 3
			setting.UserSpendAlertEnabled = true
			setting.UserSpendAlertWindowMinutes = 10
			setting.UserSpendAlertThreshold = 100
			previousAutoDisable, previousQuotaUnit := common.AutomaticDisableChannelEnabled, common.QuotaPerUnit
			previousGeneral := *operation_setting.GetGeneralSetting()
			common.AutomaticDisableChannelEnabled, common.QuotaPerUnit = true, 1000
			operation_setting.GetGeneralSetting().QuotaDisplayType = operation_setting.QuotaDisplayTypeUSD
			t.Cleanup(func() {
				*operation_setting.GetMonitorSetting() = previousSetting
				*operation_setting.GetGeneralSetting() = previousGeneral
				common.AutomaticDisableChannelEnabled, common.QuotaPerUnit = previousAutoDisable, previousQuotaUnit
			})
			autoBan := 1
			channel := model.Channel{Id: 601, Name: "combined-channel", Key: "private-channel-key", Status: common.ChannelStatusEnabled, AutoBan: &autoBan}
			require.NoError(t, model.DB.Create(&channel).Error)
			now := time.Now()
			require.NoError(t, model.DB.Create(&model.User{Id: 602, Username: "top-spender"}).Error)
			require.NoError(t, model.LOG_DB.Create(&model.Log{UserId: 602, CreatedAt: now.Add(-time.Minute).Unix(), Type: model.LogTypeConsume, Quota: 101000}).Error)
			channelAlertStateMu.Lock()
			channelAlertStates[channel.Id] = channelAlertMemoryState{
				channelAlertEvent: channelAlertEvent{ChannelID: channel.Id, ChannelName: channel.Name, UsingKey: channel.Key, AutoBan: true, At: now, Generation: channelAlertGeneration.Load()},
				Count:             3, Version: 1,
			}
			channelAlertStateMu.Unlock()
			enabled := true
			webhook := ""
			if tc.webhook {
				webhook = "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=combined-fixture"
			}
			_, err := model.SaveChannelAlertNotificationConfig(model.ChannelAlertNotificationPatch{WeComEnabled: &enabled, WeComWebhook: &webhook})
			require.NoError(t, err)
			t.Cleanup(func() {
				require.NoError(t, model.DB.Where("key = ?", model.ChannelAlertNotificationConfigKey).Delete(&model.Option{}).Error)
			})
			if tc.configFailed {
				require.NoError(t, model.DB.Model(&model.Option{}).Where("key = ?", model.ChannelAlertNotificationConfigKey).Update("value", "invalid").Error)
			}
			if tc.incomplete {
				markChannelAlertUnreliable(now)
			}
			if tc.logDBFailed {
				previousLogDB := model.LOG_DB
				model.LOG_DB = nil
				t.Cleanup(func() { model.LOG_DB = previousLogDB })
			}
			sent := 0
			client := &http.Client{Transport: reportRobotRoundTripper(func(request *http.Request) (*http.Response, error) {
				sent++
				body, err := io.ReadAll(request.Body)
				require.NoError(t, err)
				assert.Contains(t, string(body), "首字异常")
				if tc.incomplete {
					assert.NotContains(t, string(body), "连续报错")
				} else {
					assert.Contains(t, string(body), "连续报错")
				}
				assert.NotContains(t, string(body), "private-channel-key")
				if !tc.logDBFailed {
					assert.Contains(t, string(body), "top-spender")
					assert.Contains(t, string(body), "101.00")
				}
				return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(`{"errcode":0}`)), Header: make(http.Header)}, nil
			})}
			snapshot := channellatency.WindowSnapshot{Channels: []channellatency.ChannelStat{{ChannelID: channel.Id, Requests: 3, Slow: 3, ConsecutiveSlow: 3}}}
			task := newChannelAlertTaskForTest(t)
			result, err := runChannelLatencyAlertCheck(context.Background(), task, "channel-alert-test", now, snapshot, client)
			require.NoError(t, err)
			assert.Equal(t, tc.wantNotice, result.Notification)
			if tc.incomplete {
				assert.Empty(t, result.ErrorChannels, "stale streaks are excluded after samples become incomplete")
				assert.Empty(t, result.AutoDisabledChannels)
			} else {
				require.Len(t, result.AutoDisabledChannels, 1)
				assert.Equal(t, tc.wantDisabled, result.AutoDisabledChannels[0].Succeeded)
			}
			reloaded, err := model.GetChannelById(channel.Id, true)
			require.NoError(t, err)
			wantStatus := common.ChannelStatusEnabled
			if tc.wantDisabled {
				wantStatus = common.ChannelStatusAutoDisabled
			}
			assert.Equal(t, wantStatus, reloaded.Status)
			if tc.wantNotice == "sent" {
				assert.Equal(t, 1, sent, "all alert categories use one merged message")
			}
		})
	}
}

func TestChannelAlertSpendDisplayUnitsAndWindowDedupe(t *testing.T) {
	previousGeneral := *operation_setting.GetGeneralSetting()
	previousUnit, previousRate := common.QuotaPerUnit, operation_setting.USDExchangeRate
	t.Cleanup(func() {
		*operation_setting.GetGeneralSetting() = previousGeneral
		common.QuotaPerUnit, operation_setting.USDExchangeRate = previousUnit, previousRate
	})
	common.QuotaPerUnit, operation_setting.USDExchangeRate = 1000, 7
	for _, tc := range []struct{ currency, want string }{
		{operation_setting.QuotaDisplayTypeUSD, "1"},
		{operation_setting.QuotaDisplayTypeCNY, "7"},
		{operation_setting.QuotaDisplayTypeCustom, "2.5"},
		{operation_setting.QuotaDisplayTypeTokens, "1000"},
	} {
		operation_setting.GetGeneralSetting().QuotaDisplayType = tc.currency
		operation_setting.GetGeneralSetting().CustomCurrencyExchangeRate = 2.5
		assert.Equal(t, tc.want, quotaToDisplayAmount(1000, tc.currency).String())
	}
	now := time.Unix(6000, 0)
	key := userSpendAlertKey(now, 991, 10)
	assert.True(t, reserveUserSpendAlertInMemory(key, "fixture", now, 10*time.Minute))
	assert.False(t, reserveUserSpendAlertInMemory(key, "fixture2", now.Add(time.Minute), 10*time.Minute))
	releaseUserSpendAlerts([]userSpendAlertReservation{{key: key, token: "fixture"}})
	assert.True(t, reserveUserSpendAlertInMemory(key, "retry", now, 10*time.Minute), "failed delivery can retry")
	releaseUserSpendAlerts([]userSpendAlertReservation{{key: key, token: "retry"}})
}
