package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/shopspring/decimal"
)

const businessReportNotificationTaskType = "business_report_notification"

// Only the current week's Monday run is eligible. Restarts later in that week
// catch up, but never replay a backlog of old weekly reports.
func businessReportDueWeek(now time.Time) (time.Time, bool) {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.Time{}, false
	}
	now = now.In(loc)
	midnight := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, loc)
	monday := midnight.AddDate(0, 0, -(int(now.Weekday())+6)%7)
	return monday, !now.Before(monday.Add(9 * time.Hour))
}

func businessReportGrowth(current, previous decimal.Decimal) string {
	if previous.IsZero() {
		if current.IsZero() {
			return "0.00%"
		}
		return "新增（基期为 0）"
	}
	growth := current.Sub(previous).Div(previous).Mul(decimal.NewFromInt(100))
	prefix := ""
	if growth.IsPositive() {
		prefix = "+"
	}
	return prefix + growth.StringFixed(2) + "%"
}

func formatWeeklyBusinessReport(r model.WeeklyBusinessReport) string {
	return fmt.Sprintf("## 经营周报\n\n统计周期：%s 至 %s（北京时间）\n\n### 上周经营\n- 新增注册人数：%d\n- 用户充值金额：%s\n- 付费用户数：%d\n\n### 累计（截至 %s 北京时间）\n- 总注册人数：%d\n- 总付费人数：%d\n- 总付费金额：%s\n\n### 环比上上周\n- 注册人数增速：%s\n- 付费人数增速：%s\n- 付费金额增速：%s\n\n口径：成功非赠送充值；付费用户按账号去重，注册与付费人数不含禁用及已删除账号，金额保留禁用及已删除账号的历史充值。金额单位与后台经营报表一致。",
		r.WeekStart.Format("2006-01-02"), r.WeekEnd.Add(-time.Second).Format("2006-01-02"), r.LastWeek.Registered, r.LastWeek.Revenue.StringFixed(2), r.LastWeek.PaidUsers,
		r.TotalAt.Format("2006-01-02 15:04"), r.Total.Registered, r.Total.PaidUsers, r.Total.Revenue.StringFixed(2),
		businessReportGrowth(decimal.NewFromInt(r.LastWeek.Registered), decimal.NewFromInt(r.PreviousWeek.Registered)), businessReportGrowth(decimal.NewFromInt(r.LastWeek.PaidUsers), decimal.NewFromInt(r.PreviousWeek.PaidUsers)), businessReportGrowth(r.LastWeek.Revenue, r.PreviousWeek.Revenue))
}

// SendBusinessReportRobot posts the weekly business report through the same
// robot contract used by ops alerts.
func SendBusinessReportRobot(ctx context.Context, client *http.Client, platform, webhook, secret, content string, now time.Time) error {
	return SendRobotMarkdown(ctx, client, platform, webhook, secret, "经营周报", content, now)
}

// SendRobotMarkdown uses each provider's native markdown/signature contract.
// The allowlist plus disabled redirects prevent leaking tokens to a redirect
// target; request/response errors deliberately exclude secret URLs.
func SendRobotMarkdown(ctx context.Context, client *http.Client, platform, webhook, secret, title, content string, now time.Time) error {
	if err := model.ValidateBusinessReportRobotURL(platform, webhook); err != nil {
		return err
	}
	payload := map[string]any{"msgtype": "markdown", "markdown": map[string]string{"content": content}}
	if platform == "dingtalk" {
		payload["markdown"] = map[string]string{"title": title, "text": content}
		if secret != "" {
			timestamp := strconv.FormatInt(now.UnixMilli(), 10)
			mac := hmac.New(sha256.New, []byte(secret))
			_, _ = mac.Write([]byte(timestamp + "\n" + secret))
			u, _ := url.Parse(webhook)
			q := u.Query()
			q.Set("timestamp", timestamp)
			q.Set("sign", base64.StdEncoding.EncodeToString(mac.Sum(nil)))
			u.RawQuery = q.Encode()
			webhook = u.String()
		}
	}
	body, err := common.Marshal(payload)
	if err != nil {
		return errors.New("could not encode report notification")
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, webhook, bytes.NewReader(body))
	if err != nil {
		return errors.New("could not create robot request")
	}
	request.Header.Set("Content-Type", "application/json")
	if client == nil {
		return errors.New("robot HTTP client unavailable")
	}
	protected := *client
	protected.CheckRedirect = func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := protected.Do(request)
	if err != nil {
		return errors.New("robot request failed")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("robot returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil || len(data) > 65536 {
		return errors.New("invalid robot response")
	}
	var result struct {
		ErrorCode *int `json:"errcode"`
	}
	if common.Unmarshal(data, &result) != nil || result.ErrorCode == nil {
		return errors.New("invalid robot response")
	}
	if *result.ErrorCode != 0 {
		return fmt.Errorf("robot rejected report (code %d)", *result.ErrorCode)
	}
	return nil
}

type businessReportNotificationHandler struct{}

func (businessReportNotificationHandler) Type() string            { return businessReportNotificationTaskType }
func (businessReportNotificationHandler) Interval() time.Duration { return 5 * time.Minute }
func (businessReportNotificationHandler) NewPayload() any         { return struct{}{} }
func (businessReportNotificationHandler) Enabled() bool {
	week, due := businessReportDueWeek(time.Now())
	if !due {
		return false
	}
	cfg, err := model.GetBusinessReportNotificationConfig()
	if err != nil || (!cfg.WeComEnabled && !cfg.DingTalkEnabled) {
		return false
	}
	delivery, err := model.GetBusinessReportNotificationDelivery()
	if err != nil {
		return false
	}
	if delivery.Week != week.Format("2006-01-02") {
		return true
	}
	return (cfg.WeComEnabled && !delivery.WeComSent) || (cfg.DingTalkEnabled && !delivery.DingTalkSent)
}

func (businessReportNotificationHandler) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	err := deliverWeeklyBusinessReport(ctx, task, runnerID, time.Now(), GetSSRFProtectedHTTPClient())
	status, message := model.SystemTaskStatusSucceeded, ""
	if err != nil {
		status, message = model.SystemTaskStatusFailed, err.Error()
	}
	_ = model.FinishSystemTask(task.TaskID, runnerID, status, nil, message)
}

func deliverWeeklyBusinessReport(ctx context.Context, task *model.SystemTask, runnerID string, now time.Time, client *http.Client) error {
	week, due := businessReportDueWeek(now)
	if !due {
		return nil
	}
	cfg, err := model.GetBusinessReportNotificationConfig()
	if err != nil {
		return err
	}
	if !cfg.WeComEnabled && !cfg.DingTalkEnabled {
		return nil
	}
	delivery, err := model.GetBusinessReportNotificationDelivery()
	if err != nil {
		return errors.New("could not read report delivery status")
	}
	if delivery.Week != week.Format("2006-01-02") {
		report, err := model.GetWeeklyBusinessReport(week)
		if err != nil {
			return errors.New("could not generate weekly business report")
		}
		delivery = model.BusinessReportNotificationDelivery{Week: week.Format("2006-01-02"), Content: formatWeeklyBusinessReport(report)}
		if err := model.SaveBusinessReportNotificationDelivery(delivery); err != nil {
			return errors.New("could not save weekly business report")
		}
	}
	var failures []error
	destinations := []struct {
		platform, webhook, secret string
		enabled                   bool
		sent                      *bool
	}{
		{"wecom", cfg.WeComWebhook, "", cfg.WeComEnabled, &delivery.WeComSent},
		{"dingtalk", cfg.DingTalkWebhook, cfg.DingTalkSecret, cfg.DingTalkEnabled, &delivery.DingTalkSent},
	}
	for _, destination := range destinations {
		if !destination.enabled || *destination.sent {
			continue
		}
		if err := ctx.Err(); err != nil {
			return errors.New("report delivery cancelled")
		}
		// Confirm the shared runner lease before every external side effect.
		if err := model.UpdateSystemTaskState(task.TaskID, runnerID, map[string]string{"week": delivery.Week}); err != nil {
			return errors.New("report delivery lease unavailable")
		}
		if err := SendBusinessReportRobot(ctx, client, destination.platform, destination.webhook, destination.secret, delivery.Content, now); err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", destination.platform, err))
			continue
		}
		*destination.sent = true
		// Checkpoint each successful destination independently: retries do not resend
		// a successful platform when the other platform is unavailable.
		if err := model.SaveBusinessReportNotificationDelivery(delivery); err != nil {
			return errors.New("could not save robot delivery receipt")
		}
	}
	return errors.Join(failures...)
}

func init() { RegisterSystemTaskHandler(businessReportNotificationHandler{}) }
