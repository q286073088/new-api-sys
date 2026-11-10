package model

import (
	"context"
	"errors"
)

type UserSpendAggregate struct {
	UserID int   `gorm:"column:user_id"`
	Quota  int64 `gorm:"column:net_quota"`
}

// QueryUserSpendAggregates reads already-settled consume and refund logs. It
// deliberately stays on LOG_DB so monitoring never changes the billing path.
func QueryUserSpendAggregates(ctx context.Context, startTimestamp, endTimestamp, minimumQuotaExclusive int64) ([]UserSpendAggregate, error) {
	if endTimestamp <= startTimestamp {
		return nil, nil
	}
	if LOG_DB == nil {
		return nil, errors.New("log database is not initialized")
	}
	var rows []UserSpendAggregate
	err := LOG_DB.WithContext(ctx).
		Table("logs").
		Select("user_id, SUM(CASE WHEN type = ? THEN quota ELSE -ABS(quota) END) AS net_quota", LogTypeConsume).
		Where("user_id > 0 AND created_at >= ? AND created_at < ? AND type IN ?", startTimestamp, endTimestamp, []int{LogTypeConsume, LogTypeRefund}).
		Group("user_id").
		Having("SUM(CASE WHEN type = ? THEN quota ELSE -ABS(quota) END) > ?", LogTypeConsume, minimumQuotaExclusive).
		Order("net_quota DESC, user_id ASC").
		Limit(3).
		Find(&rows).Error
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func LoadUsernamesByID(ctx context.Context, ids []int) (map[int]string, error) {
	result := make(map[int]string, len(ids))
	if len(ids) == 0 || DB == nil {
		return result, nil
	}
	type userNameRow struct {
		ID       int
		Username string
	}
	var rows []userNameRow
	if err := DB.WithContext(ctx).Model(&User{}).Select("id", "username").Where("id IN ?", ids).Find(&rows).Error; err != nil {
		return nil, err
	}
	for _, row := range rows {
		result[row.ID] = row.Username
	}
	return result, nil
}

type ChannelAlertDisableState struct {
	ID          int         `gorm:"column:id"`
	Name        string      `gorm:"column:name"`
	Status      int         `gorm:"column:status"`
	AutoBan     *int        `gorm:"column:auto_ban"`
	Key         string      `gorm:"column:key"`
	ChannelInfo ChannelInfo `gorm:"column:channel_info"`
}

func LoadChannelAlertDisableStates(ctx context.Context, ids []int) (map[int]ChannelAlertDisableState, error) {
	result := make(map[int]ChannelAlertDisableState, len(ids))
	if len(ids) == 0 {
		return result, nil
	}
	if DB == nil {
		return nil, errors.New("main database is not initialized")
	}
	for start := 0; start < len(ids); start += 500 {
		end := min(start+500, len(ids))
		var rows []ChannelAlertDisableState
		if err := DB.WithContext(ctx).Model(&Channel{}).
			Select("id", "name", "status", "auto_ban", "key", "channel_info").
			Where("id IN ?", ids[start:end]).Find(&rows).Error; err != nil {
			return nil, err
		}
		for _, row := range rows {
			result[row.ID] = row
		}
	}
	return result, nil
}
