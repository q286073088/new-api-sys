package model

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// ClaimQuotaReminder reserves one delivery attempt per continuous low-balance
// period in 24 hours. Keeping the claim in the primary DB prevents duplicate
// sends across workers, restarts, and Redis cache eviction. A failed/ambiguous
// SMTP attempt keeps its claim rather than risking repeated deliveries. This
// entry is used for subscription quota; wallet alerts use ClaimWalletQuotaReminder.
func ClaimQuotaReminder(userID int, threshold, now int64) (bool, error) {
	if userID <= 0 || threshold <= 0 || now <= 0 {
		return false, errors.New("invalid quota reminder claim")
	}
	return claimQuotaReminder(DB, userID, threshold, now)
}

func claimQuotaReminder(tx *gorm.DB, userID int, threshold, now int64) (bool, error) {
	// Only a successful paid top-up makes an account eligible. Signup gifts,
	// check-ins, gift credits, unpaid orders, and free manual credits do not.
	paidTopUp := tx.Model(&TopUp{}).Select("1").
		Where("top_ups.user_id = users.id AND status = ? AND money > 0", common.TopUpStatusSuccess).
		Where("is_gift = ? OR is_gift IS NULL", false)
	result := tx.Model(&User{}).Where("EXISTS (?)", paidTopUp).
		Where("id = ? AND (quota_reminder_at = 0 OR quota_reminder_at <= ?)", userID, now-int64(24*time.Hour/time.Second)).
		Updates(map[string]any{"quota_reminder_at": now, "quota_reminder_threshold": threshold})
	return result.RowsAffected == 1, result.Error
}

// ClaimWalletQuotaReminder checks the current wallet and settings under the
// same user-row lock used when applying a committed credit to the cache.
// Callers must build the email from this snapshot, not a relay's older balance.
func ClaimWalletQuotaReminder(userID int, now int64) (*UserBase, error) {
	if userID <= 0 || now <= 0 {
		return nil, errors.New("invalid quota reminder claim")
	}
	var reminder *UserBase
	err := DB.Transaction(func(tx *gorm.DB) error {
		user, err := lockQuotaReminderUser(tx, userID)
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		}
		if err != nil {
			return err
		}
		setting := user.GetSetting()
		if (setting.NotifyType != "" && setting.NotifyType != "email") ||
			(setting.NotificationEmail == "" && user.Email == "") {
			return nil
		}
		threshold := int64(common.QuotaRemindThreshold)
		if setting.QuotaWarningThreshold != 0 {
			threshold = int64(setting.QuotaWarningThreshold)
		}
		balance := user.Quota
		if cached, cacheErr := cacheGetUserBase(userID); cacheErr == nil {
			balance = cached.Quota
		}
		if threshold <= 0 || int64(balance) >= threshold {
			return nil
		}
		claimed, err := claimQuotaReminder(tx, userID, threshold, now)
		if err != nil {
			return err
		}
		if claimed {
			reminder = user.ToBaseUser()
			reminder.Quota = balance
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return reminder, nil
}

func lockQuotaReminderUser(tx *gorm.DB, userID int) (*User, error) {
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		// SQLite has no FOR UPDATE. Acquire its write lock before reading so
		// two readers cannot race while upgrading a deferred transaction.
		if err := tx.Model(&User{}).Where("id = ?", userID).
			UpdateColumn("quota_reminder_at", gorm.Expr("quota_reminder_at")).Error; err != nil {
			return nil, err
		}
	}
	var user User
	err := lockForUpdate(tx).First(&user, userID).Error
	return &user, err
}

// rearmQuotaReminderAfterCredit runs while the user row is locked and the
// committed credit is visible in the wallet's active balance source. It uses
// current settings; changing a threshold alone does not start a new period.
func rearmQuotaReminderAfterCredit(tx *gorm.DB, user *User, balance int64) error {
	threshold := int64(common.QuotaRemindThreshold)
	if setting := user.GetSetting(); setting.QuotaWarningThreshold != 0 {
		threshold = int64(setting.QuotaWarningThreshold)
	}
	if threshold <= 0 || balance < threshold || user.QuotaReminderAt == 0 {
		return nil
	}
	return tx.Model(&User{}).Where("id = ?", user.Id).Update("quota_reminder_at", 0).Error
}
