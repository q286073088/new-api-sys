package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	gormlogger "gorm.io/gorm/logger"
)

const ChannelAlertNotificationConfigKey = "ChannelAlertNotificationSecret"

type ChannelAlertNotificationConfig struct {
	WeComEnabled bool   `json:"wecom_enabled"`
	WeComWebhook string `json:"wecom_webhook"`
}

type ChannelAlertNotificationPatch struct {
	WeComEnabled *bool   `json:"wecom_enabled"`
	WeComWebhook *string `json:"wecom_webhook"`
}

func (c ChannelAlertNotificationConfig) Masked() map[string]bool {
	return map[string]bool{
		"wecom_enabled":            c.WeComEnabled,
		"wecom_webhook_configured": c.WeComWebhook != "",
	}
}

func GetChannelAlertNotificationConfig() (ChannelAlertNotificationConfig, error) {
	var cfg ChannelAlertNotificationConfig
	if DB == nil {
		return cfg, errors.New("database is not initialized")
	}
	var row Option
	err := DB.Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)}).
		Where(&Option{Key: ChannelAlertNotificationConfigKey}).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return cfg, nil
	}
	if err != nil {
		return cfg, errors.New("could not read channel alert notification configuration")
	}
	if err := common.UnmarshalJsonStr(row.Value, &cfg); err != nil {
		return cfg, errors.New("invalid channel alert notification configuration")
	}
	if cfg.WeComWebhook != "" && ValidateBusinessReportRobotURL("wecom", cfg.WeComWebhook) != nil {
		return cfg, errors.New("invalid channel alert notification destination")
	}
	return cfg, nil
}

func SaveChannelAlertNotificationConfig(p ChannelAlertNotificationPatch) (ChannelAlertNotificationConfig, error) {
	var cfg ChannelAlertNotificationConfig
	if DB == nil {
		return cfg, errors.New("database is not initialized")
	}
	err := DB.Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)}).Transaction(func(tx *gorm.DB) error {
		row := Option{Key: ChannelAlertNotificationConfigKey, Value: "{}"}
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&row).Error; err != nil {
			return errors.New("could not save channel alert notification configuration")
		}
		if err := lockForUpdate(tx).Where(&Option{Key: row.Key}).Take(&row).Error; err != nil {
			return errors.New("could not read channel alert notification configuration")
		}
		if err := common.UnmarshalJsonStr(row.Value, &cfg); err != nil {
			return errors.New("invalid channel alert notification configuration")
		}
		if p.WeComEnabled != nil {
			cfg.WeComEnabled = *p.WeComEnabled
		}
		if p.WeComWebhook != nil {
			cfg.WeComWebhook = strings.TrimSpace(*p.WeComWebhook)
		}
		if cfg.WeComWebhook != "" {
			if err := ValidateBusinessReportRobotURL("wecom", cfg.WeComWebhook); err != nil {
				return err
			}
		}
		data, err := common.Marshal(cfg)
		if err != nil {
			return err
		}
		if err := tx.Model(&Option{}).Where(&Option{Key: row.Key}).Update("value", string(data)).Error; err != nil {
			return errors.New("could not save channel alert notification configuration")
		}
		return nil
	})
	return cfg, err
}
