package model

import (
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

const BusinessReportNotificationConfigKey = "BusinessReportNotificationSecret"
const BusinessReportNotificationDeliveryKey = "BusinessReportNotificationDelivery"

type BusinessReportNotificationConfig struct {
	WeComEnabled    bool   `json:"wecom_enabled"`
	WeComWebhook    string `json:"wecom_webhook"`
	DingTalkEnabled bool   `json:"dingtalk_enabled"`
	DingTalkWebhook string `json:"dingtalk_webhook"`
	DingTalkSecret  string `json:"dingtalk_secret"`
}

type BusinessReportNotificationPatch struct {
	WeComEnabled    *bool   `json:"wecom_enabled"`
	WeComWebhook    *string `json:"wecom_webhook"`
	DingTalkEnabled *bool   `json:"dingtalk_enabled"`
	DingTalkWebhook *string `json:"dingtalk_webhook"`
	DingTalkSecret  *string `json:"dingtalk_secret"`
}

func (c BusinessReportNotificationConfig) Masked() map[string]bool {
	return map[string]bool{
		"wecom_enabled": c.WeComEnabled, "wecom_webhook_configured": c.WeComWebhook != "",
		"dingtalk_enabled": c.DingTalkEnabled, "dingtalk_webhook_configured": c.DingTalkWebhook != "", "dingtalk_secret_configured": c.DingTalkSecret != "",
	}
}

// Only official robot endpoints are accepted; credentials never enter SQL logs.
func ValidateBusinessReportRobotURL(platform, raw string) error {
	u, err := url.Parse(raw)
	if err != nil {
		return errors.New("invalid robot webhook URL")
	}
	host, path, key := "qyapi.weixin.qq.com", "/cgi-bin/webhook/send", "key"
	if platform == "dingtalk" {
		host, path, key = "oapi.dingtalk.com", "/robot/send", "access_token"
	} else if platform != "wecom" {
		return errors.New("invalid robot platform")
	}
	q, err := url.ParseQuery(u.RawQuery)
	if err != nil || u.Scheme != "https" || u.Host != host || u.Path != path || u.RawPath != "" || u.User != nil || u.Fragment != "" || len(q) != 1 || len(q[key]) != 1 || !robotCredentialPattern.MatchString(q.Get(key)) {
		return errors.New("use the official HTTPS robot webhook URL")
	}
	return nil
}

var robotCredentialPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,256}$`)

func GetBusinessReportNotificationConfig() (BusinessReportNotificationConfig, error) {
	var cfg BusinessReportNotificationConfig
	var row Option
	err := DB.Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)}).Where(&Option{Key: BusinessReportNotificationConfigKey}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, errors.New("could not read report notification configuration")
	}
	if err := common.UnmarshalJsonStr(row.Value, &cfg); err != nil {
		return cfg, errors.New("invalid report notification configuration")
	}
	return cfg, nil
}

func SaveBusinessReportNotificationConfig(p BusinessReportNotificationPatch) (BusinessReportNotificationConfig, error) {
	var cfg BusinessReportNotificationConfig
	err := DB.Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)}).Transaction(func(tx *gorm.DB) error {
		row := Option{Key: BusinessReportNotificationConfigKey, Value: "{}"}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return errors.New("could not save report notification configuration")
		}
		if err := lockForUpdate(tx).Where(&Option{Key: row.Key}).Take(&row).Error; err != nil {
			return errors.New("could not read report notification configuration")
		}
		if err := common.UnmarshalJsonStr(row.Value, &cfg); err != nil {
			return errors.New("invalid report notification configuration")
		}
		if p.WeComEnabled != nil {
			cfg.WeComEnabled = *p.WeComEnabled
		}
		if p.DingTalkEnabled != nil {
			cfg.DingTalkEnabled = *p.DingTalkEnabled
		}
		if p.WeComWebhook != nil {
			cfg.WeComWebhook = strings.TrimSpace(*p.WeComWebhook)
		}
		if p.DingTalkWebhook != nil {
			cfg.DingTalkWebhook = strings.TrimSpace(*p.DingTalkWebhook)
		}
		if p.DingTalkSecret != nil {
			cfg.DingTalkSecret = strings.TrimSpace(*p.DingTalkSecret)
		}
		if cfg.WeComWebhook != "" || cfg.WeComEnabled {
			if err := ValidateBusinessReportRobotURL("wecom", cfg.WeComWebhook); err != nil {
				return err
			}
		}
		if cfg.DingTalkWebhook != "" || cfg.DingTalkEnabled {
			if err := ValidateBusinessReportRobotURL("dingtalk", cfg.DingTalkWebhook); err != nil {
				return err
			}
		}
		if cfg.DingTalkSecret != "" && (!strings.HasPrefix(cfg.DingTalkSecret, "SEC") || !robotCredentialPattern.MatchString(cfg.DingTalkSecret)) {
			return errors.New("invalid DingTalk signing secret")
		}
		data, err := common.Marshal(cfg)
		if err != nil {
			return err
		}
		if err := tx.Model(&Option{}).Where(&Option{Key: row.Key}).Update("value", string(data)).Error; err != nil {
			return errors.New("could not save report notification configuration")
		}
		return nil
	})
	return cfg, err
}

type BusinessReportNotificationDelivery struct {
	Week         string `json:"week"`
	Content      string `json:"content"`
	WeComSent    bool   `json:"wecom_sent"`
	DingTalkSent bool   `json:"dingtalk_sent"`
}

func GetBusinessReportNotificationDelivery() (BusinessReportNotificationDelivery, error) {
	var delivery BusinessReportNotificationDelivery
	var row Option
	err := DB.Where(&Option{Key: BusinessReportNotificationDeliveryKey}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return delivery, nil
	}
	if err != nil {
		return delivery, err
	}
	err = common.UnmarshalJsonStr(row.Value, &delivery)
	return delivery, err
}

func SaveBusinessReportNotificationDelivery(delivery BusinessReportNotificationDelivery) error {
	data, err := common.Marshal(delivery)
	if err != nil {
		return err
	}
	return DB.Clauses(clause.OnConflict{Columns: []clause.Column{{Name: "key"}}, DoUpdates: clause.AssignmentColumns([]string{"value"})}).Create(&Option{Key: BusinessReportNotificationDeliveryKey, Value: string(data)}).Error
}

type BusinessReportPeriodMetrics struct {
	Registered int64
	PaidUsers  int64
	Revenue    decimal.Decimal
}

type WeeklyBusinessReport struct {
	WeekStart    time.Time
	WeekEnd      time.Time
	TotalAt      time.Time
	LastWeek     BusinessReportPeriodMetrics
	PreviousWeek BusinessReportPeriodMetrics
	Total        BusinessReportPeriodMetrics
}

// Totals are cut off at Monday 09:00 Shanghai time, even on delayed delivery.
// Payment revenue retains disabled and deleted accounts' history, matching the
// dashboard; registered/unique paid users exclude disabled and soft-deleted
// accounts. Gifts and unpaid orders do not qualify. Windows are half-open to
// avoid shared boundary rows.
func GetWeeklyBusinessReport(weekEnd time.Time) (WeeklyBusinessReport, error) {
	report := WeeklyBusinessReport{WeekStart: weekEnd.AddDate(0, 0, -7), WeekEnd: weekEnd, TotalAt: weekEnd.Add(9 * time.Hour)}
	err := DB.Transaction(func(tx *gorm.DB) error {
		periods := []struct {
			start, end time.Time
			metrics    *BusinessReportPeriodMetrics
		}{
			{report.WeekStart, report.WeekEnd, &report.LastWeek},
			{report.WeekStart.AddDate(0, 0, -7), report.WeekStart, &report.PreviousWeek},
			{time.Unix(0, 0), report.TotalAt, &report.Total},
		}
		for _, period := range periods {
			if err := tx.Model(&User{}).Where("status = ? AND created_at >= ? AND created_at < ?", common.UserStatusEnabled, period.start.Unix(), period.end.Unix()).Count(&period.metrics.Registered).Error; err != nil {
				return err
			}
			payments := tx.Model(&TopUp{}).Where("status = ? AND (is_gift = ? OR is_gift IS NULL) AND complete_time >= ? AND complete_time < ?", common.TopUpStatusSuccess, false, period.start.Unix(), period.end.Unix())
			if err := payments.Session(&gorm.Session{}).Select("COALESCE(SUM(money),0)").Scan(&period.metrics.Revenue).Error; err != nil {
				return err
			}
			activeUsers := tx.Model(&User{}).Select("id").Where("status = ? AND created_at < ?", common.UserStatusEnabled, period.end.Unix())
			if err := payments.Session(&gorm.Session{}).Where("money > 0 AND user_id IN (?)", activeUsers).Distinct("user_id").Count(&period.metrics.PaidUsers).Error; err != nil {
				return err
			}
		}
		return nil
	})
	return report, err
}
