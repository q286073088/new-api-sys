package model

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestQuotaReminderDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		for _, released := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/upgrade_%t", dialect, released), func(t *testing.T) {
				setupReferralDatabase(t, dialect, released)
				users := referralUsers(t)
				for _, user := range users[2:] {
					require.NoError(t, DB.Model(&user).Updates(map[string]any{
						"email": user.Username + "@example.test", "setting": `{"quota_warning_threshold":100}`,
					}).Error)
				}
				require.NoError(t, DB.Model(&users[2]).Update("quota", 40).Error)
				if released {
					// The released users table has no reminder state. Keep its
					// balances, settings, and uniqueness constraints during upgrade.
					require.NoError(t, DB.Migrator().DropColumn(&User{}, "QuotaReminderAt"))
					require.NoError(t, DB.Migrator().DropColumn(&User{}, "QuotaReminderThreshold"))
				}
				for range 2 {
					require.NoError(t, migrateDB())
					require.NoError(t, migrateLOGDB())
				}
				var user User
				require.NoError(t, DB.First(&user, 3).Error)
				assert.Equal(t, 40, user.Quota)
				assert.Zero(t, user.QuotaReminderAt)
				require.Error(t, DB.Create(&User{Username: user.Username, AffCode: "duplicate"}).Error)
				var logCount int64
				require.NoError(t, LOG_DB.Model(&Log{}).Count(&logCount).Error)
				assert.Zero(t, logCount, "migration must not send or create historical reminders")
				require.NoError(t, DB.Create(&TopUp{UserId: 3, Amount: 1, Money: 1, TradeNo: "paid-history", Status: common.TopUpStatusSuccess}).Error)

				// Cross midnight and an hour boundary without resetting the limit.
				now := time.Date(2026, 10, 8, 23, 59, 0, 0, time.UTC).Unix()
				allowed, err := claimWalletQuotaReminderForTest(3, now)
				require.NoError(t, err)
				assert.True(t, allowed, "first low balance reminder")
				// An unrelated profile save cannot restore stale reminder state.
				user.QuotaReminderAt = now - 86400
				user.DisplayName = "Updated profile"
				require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return user.UpdateWithTx(tx, false) }))
				for _, offset := range []int64{0, 60, 600, 3600, 86400 - 1} {
					allowed, err = claimWalletQuotaReminderForTest(3, now+offset)
					require.NoError(t, err)
					assert.False(t, allowed, "continuous low balance at +%ds", offset)
				}
				// Migration/restart must preserve an already claimed reminder.
				require.NoError(t, migrateDB())
				allowed, err = claimWalletQuotaReminderForTest(3, now+120)
				require.NoError(t, err)
				assert.False(t, allowed)
				allowed, err = claimWalletQuotaReminderForTest(3, now+86400)
				require.NoError(t, err)
				assert.True(t, allowed, "continuous low balance may remind after 24 hours")
				now += 86400

				_, err = AdjustUserQuota(3, common.RoleRootUser, "add", 30, QuotaCreditOptions{Gift: true})
				require.NoError(t, err)
				allowed, err = claimWalletQuotaReminderForTest(3, now+1)
				require.NoError(t, err)
				assert.False(t, allowed, "top-up to 70 is still below 100")
				_, err = AdjustUserQuota(3, common.RoleRootUser, "add", 30, QuotaCreditOptions{Gift: true})
				require.NoError(t, err)
				_, err = AdjustUserQuota(3, common.RoleRootUser, "subtract", 1)
				require.NoError(t, err)
				allowed, err = claimWalletQuotaReminderForTest(3, now+2)
				require.NoError(t, err)
				assert.True(t, allowed, "recovery to 100 followed by a new drop re-arms immediately")
				allowed, err = claimWalletQuotaReminderForTest(3, now+3)
				require.NoError(t, err)
				assert.False(t, allowed, "new low-balance period still has a daily limit")

				rollback := errors.New("cancel test credit")
				err = DB.Transaction(func(tx *gorm.DB) error {
					if err := creditTopUpQuota(tx, 3, 10, nil); err != nil {
						return err
					}
					return rollback
				})
				require.ErrorIs(t, err, rollback)
				allowed, err = claimWalletQuotaReminderForTest(3, now+4)
				require.NoError(t, err)
				assert.False(t, allowed, "rolled-back credit must not reset the reminder")

				_, err = AdjustUserQuota(3, common.RoleRootUser, "override", 200)
				require.NoError(t, err)
				_, err = AdjustUserQuota(3, common.RoleRootUser, "subtract", 150)
				require.NoError(t, err)
				// Competing workers on the same account must elect one sender.
				type claimResult struct {
					allowed bool
					err     error
				}
				start := make(chan struct{})
				results := make(chan claimResult, 4)
				var workers sync.WaitGroup
				for range 4 {
					workers.Go(func() {
						<-start
						allowed, err := claimWalletQuotaReminderForTest(3, now+5)
						results <- claimResult{allowed, err}
					})
				}
				close(start)
				workers.Wait()
				close(results)
				claims := 0
				for result := range results {
					require.NoError(t, result.err)
					if result.allowed {
						claims++
					}
				}
				assert.Equal(t, 1, claims)
				allowed, err = claimWalletQuotaReminderForTest(4, now+5)
				require.NoError(t, err)
				assert.False(t, allowed, "accounts using only signup gifts are not eligible")
				for _, order := range []TopUp{
					{UserId: 4, Amount: 1, Money: 1, TradeNo: "pending-payment", Status: common.TopUpStatusPending},
					{UserId: 4, Amount: 1, Money: 1, TradeNo: "gift-payment", Status: common.TopUpStatusSuccess, IsGift: true},
					{UserId: 4, Amount: 1000, Money: 0, TradeNo: "free-credit", Status: common.TopUpStatusSuccess},
				} {
					require.NoError(t, DB.Create(&order).Error)
					allowed, err = claimWalletQuotaReminderForTest(4, now+5)
					require.NoError(t, err)
					assert.False(t, allowed, "non-paid history: %s", order.TradeNo)
				}
				require.NoError(t, DB.Create(&TopUp{UserId: 4, Amount: 1, Money: 1, TradeNo: "first-real-payment", Status: common.TopUpStatusSuccess}).Error)
				allowed, err = claimWalletQuotaReminderForTest(4, now+5)
				require.NoError(t, err)
				assert.True(t, allowed, "first paid top-up enables reminders independently of other accounts")
				allowed, err = claimWalletQuotaReminderForTest(999, now+5)
				require.NoError(t, err)
				assert.False(t, allowed, "missing account cannot claim")
				require.NoError(t, DB.First(&user, 3).Error)
				encoded, err := common.Marshal(user)
				require.NoError(t, err)
				assert.NotContains(t, string(encoded), "quota_reminder")

				t.Run("pending_debits_do_not_rearm_partial_credits", func(t *testing.T) {
					useUserCacheMiniRedis(t)
					resetBatchUpdateTestState(t)
					common.BatchUpdateEnabled = true
					require.NoError(t, DB.Model(&User{}).Where("id = ?", 3).Update("quota", 1000).Error)
					_, err := GetUserCache(3)
					require.NoError(t, err)
					reserved, err := TryReserveUserQuota(3, 960)
					require.NoError(t, err)
					require.True(t, reserved)
					assert.Equal(t, 1000, getUserQuotaFromDB(t, 3), "debit has not been flushed yet")
					_, err = AdjustUserQuota(3, common.RoleRootUser, "add", 30, QuotaCreditOptions{Gift: true})
					require.NoError(t, err)
					allowed, err := claimWalletQuotaReminderForTest(3, now+6)
					require.NoError(t, err)
					assert.False(t, allowed, "available balance is only 70 despite a larger database balance")
					_, err = AdjustUserQuota(3, common.RoleRootUser, "add", 30, QuotaCreditOptions{Gift: true})
					require.NoError(t, err)
					_, err = AdjustUserQuota(3, common.RoleRootUser, "subtract", 1)
					require.NoError(t, err)
					allowed, err = claimWalletQuotaReminderForTest(3, now+7)
					require.NoError(t, err)
					assert.True(t, allowed, "available balance recovered to 100 before falling to 99")
					batchUpdate()
					assert.Equal(t, 99, getUserQuotaFromDB(t, 3), "reminder checks must not change accounting")
				})

				for _, scenario := range []string{
					"stale_check_after_recovery", "two_credits_before_cache_sync", "changed_threshold", "settlement_crosses_threshold",
					"credit_followed_by_immediate_debit", "rearm_failure_does_not_repeat_credit", "lock_failure_still_applies_credit",
				} {
					t.Run(scenario, func(t *testing.T) {
						require.NoError(t, DB.Model(&User{}).Where("id = ?", 3).Updates(map[string]any{
							"quota": 40, "quota_reminder_at": 0, "setting": `{"quota_warning_threshold":100}`,
						}).Error)
						reminder, err := ClaimWalletQuotaReminder(3, now)
						require.NoError(t, err)
						require.NotNil(t, reminder)
						switch scenario {
						case "stale_check_after_recovery":
							observed, err := GetUserQuota(3, false)
							require.NoError(t, err)
							require.Less(t, observed, 100)
							_, err = AdjustUserQuota(3, common.RoleRootUser, "add", 60, QuotaCreditOptions{Gift: true})
							require.NoError(t, err)
							reminder, err = ClaimWalletQuotaReminder(3, now+1)
							require.NoError(t, err)
							assert.Nil(t, reminder, "a stale check must not claim a recovered wallet")
							_, err = AdjustUserQuota(3, common.RoleRootUser, "subtract", 1)
							require.NoError(t, err)
							reminder, err = ClaimWalletQuotaReminder(3, now+2)
							require.NoError(t, err)
							require.NotNil(t, reminder)
							assert.Equal(t, 99, reminder.Quota, "email uses the new period's balance")
						case "two_credits_before_cache_sync":
							useUserCacheMiniRedis(t)
							_, err = GetUserCache(3)
							require.NoError(t, err)
							// A commits; B acquires the row before A synchronizes its cache delta.
							for range 2 {
								require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return creditTopUpQuota(tx, 3, 30, nil) }))
							}
							syncCreditUserQuotaCache(3, 30, "first credit")
							syncCreditUserQuotaCache(3, 30, "second credit")
							balance, err := GetUserQuota(3, false)
							require.NoError(t, err)
							require.Equal(t, 100, balance)
							_, err = AdjustUserQuota(3, common.RoleRootUser, "subtract", 1)
							require.NoError(t, err)
							reminder, err = ClaimWalletQuotaReminder(3, now+1)
							require.NoError(t, err)
							assert.NotNil(t, reminder, "combined credits recovered the wallet")
						case "changed_threshold":
							require.NoError(t, DB.Model(&User{}).Where("id = ?", 3).Update("setting", `{"quota_warning_threshold":200}`).Error)
							_, err = AdjustUserQuota(3, common.RoleRootUser, "add", 60, QuotaCreditOptions{Gift: true})
							require.NoError(t, err)
							reminder, err = ClaimWalletQuotaReminder(3, now+1)
							require.NoError(t, err)
							assert.Nil(t, reminder, "100 remains below the current threshold of 200")
						case "settlement_crosses_threshold":
							useUserCacheMiniRedis(t)
							resetBatchUpdateTestState(t)
							require.NoError(t, DB.Model(&User{}).Where("id = ?", 3).Updates(map[string]any{"quota": 110, "quota_reminder_at": 0}).Error)
							_, err = GetUserCache(3)
							require.NoError(t, err)
							require.NoError(t, DecreaseUserQuota(3, 20, false))
							reminder, err = ClaimWalletQuotaReminder(3, now+1)
							require.NoError(t, err)
							require.NotNil(t, reminder, "settlement must make the first threshold crossing visible")
							assert.Equal(t, 90, reminder.Quota)
							assert.Equal(t, 90, getUserQuotaFromDB(t, 3))
						case "credit_followed_by_immediate_debit":
							server := useUserCacheMiniRedis(t)
							_, err = GetUserCache(3)
							require.NoError(t, err)
							require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return creditTopUpQuota(tx, 3, 60, nil) }))
							// Interleave a deduction after Redis applies the credit but
							// before the caller can perform a separate balance read.
							common.RDB.AddHook(&afterReminderCreditHook{after: func() {
								server.HSet(getUserCacheKey(3), "Quota", "99")
							}})
							syncCreditUserQuotaCache(3, 60, "credit before concurrent debit")
							require.NoError(t, DB.Model(&User{}).Where("id = ?", 3).Update("quota", 99).Error)
							reminder, err = ClaimWalletQuotaReminder(3, now+1)
							require.NoError(t, err)
							require.NotNil(t, reminder, "the atomic credit recovered to 100 before the concurrent debit")
							assert.Equal(t, 99, reminder.Quota)
						case "rearm_failure_does_not_repeat_credit", "lock_failure_still_applies_credit":
							useUserCacheMiniRedis(t)
							_, err = GetUserCache(3)
							require.NoError(t, err)
							require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return creditTopUpQuota(tx, 3, 60, nil) }))
							injected := errors.New("reminder persistence unavailable")
							if scenario == "rearm_failure_does_not_repeat_credit" {
								require.NoError(t, DB.Callback().Update().Before("gorm:update").Register("test:reminder_failure", func(tx *gorm.DB) {
									if fields, ok := tx.Statement.Dest.(map[string]any); ok && fields["quota_reminder_at"] == 0 {
										tx.AddError(injected)
									}
								}))
								t.Cleanup(func() { _ = DB.Callback().Update().Remove("test:reminder_failure") })
							} else {
								require.NoError(t, DB.Callback().Query().Before("gorm:query").Register("test:reminder_failure", func(tx *gorm.DB) { tx.AddError(injected) }))
								t.Cleanup(func() { _ = DB.Callback().Query().Remove("test:reminder_failure") })
							}
							syncCreditUserQuotaCache(3, 60, "credit with reminder error")
							balance, err := cacheGetUserBase(3)
							require.NoError(t, err)
							assert.Equal(t, 100, balance.Quota, "committed credit must reach Redis exactly once even when reminder state fails")
						}
					})
				}
			})
		}
	}
}

type afterReminderCreditHook struct {
	once  sync.Once
	after func()
}

func (h *afterReminderCreditHook) BeforeProcess(ctx context.Context, _ redis.Cmder) (context.Context, error) {
	return ctx, nil
}

func (h *afterReminderCreditHook) AfterProcess(_ context.Context, cmd redis.Cmder) error {
	if cmd.Name() == "eval" {
		h.once.Do(h.after)
	}
	return nil
}

func (*afterReminderCreditHook) BeforeProcessPipeline(ctx context.Context, _ []redis.Cmder) (context.Context, error) {
	return ctx, nil
}

func (*afterReminderCreditHook) AfterProcessPipeline(context.Context, []redis.Cmder) error {
	return nil
}

func claimWalletQuotaReminderForTest(userID int, now int64) (bool, error) {
	reminder, err := ClaimWalletQuotaReminder(userID, now)
	return reminder != nil, err
}

func TestNotificationOutboxDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		for _, released := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/upgrade_%t", dialect, released), func(t *testing.T) {
				setupReferralDatabase(t, dialect, released)
				users := referralUsers(t)
				for _, user := range users[:3] {
					require.NoError(t, DB.Model(&user).Update("email", user.Username+"@example.test").Error)
				}
				if released {
					require.NoError(t, DB.Create(&releasedReferralTopUp{UserId: 3, Amount: 1, TradeNo: "historical", Status: common.TopUpStatusSuccess}).Error)
					require.NoError(t, LOG_DB.Migrator().DropColumn(&Log{}, "HiddenForUser"))
					require.NoError(t, LOG_DB.Omit("HiddenForUser").Create(&Log{UserId: 3, Type: LogTypeTopup, Content: "historical log"}).Error)
				}
				for range 2 {
					require.NoError(t, migrateDB())
					require.NoError(t, migrateLOGDB())
				}
				var count int64
				require.NoError(t, DB.Model(&EmailNotification{}).Count(&count).Error)
				assert.Zero(t, count, "upgrades must not email historical payments")
				if released {
					logs, total, err := GetUserLogs(3, LogTypeUnknown, 0, 0, "", "", 0, 10, "", "", "")
					require.NoError(t, err)
					assert.EqualValues(t, 1, total)
					require.Len(t, logs, 1)
					assert.Equal(t, "historical log", logs[0].Content)
				}
				ctx := context.Background()
				require.NoError(t, MarkAnnouncementViewed(ctx, 3, "id:announcement"))
				require.NoError(t, MarkAnnouncementViewed(ctx, 3, "id:announcement"))
				keys, err := GetAnnouncementViews(ctx, 3)
				require.NoError(t, err)
				assert.Equal(t, []string{"id:announcement"}, keys)
				keys, err = GetAnnouncementViews(ctx, 2)
				require.NoError(t, err)
				assert.Empty(t, keys)

				order := TopUp{UserId: 3, Amount: 100, Money: 100, TradeNo: "notified-payment", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusPending}
				require.NoError(t, order.Insert())
				_, err = RechargeEpay(order.TradeNo, "", "")
				require.NoError(t, err)
				_, err = RechargeEpay(order.TradeNo, "", "")
				require.NoError(t, err)
				var emails []EmailNotification
				require.NoError(t, DB.Find(&emails).Error)
				require.Len(t, emails, 1)
				assert.Equal(t, "buyer@example.test", emails[0].Email)
				assert.Contains(t, emails[0].Content, order.TradeNo)
				var reward ReferralReward
				require.NoError(t, DB.First(&reward).Error)
				settled, err := SettleDueReferralRewards(ctx, reward.AvailableAt-1)
				require.NoError(t, err)
				assert.Zero(t, settled)
				settled, err = SettleDueReferralRewards(ctx, reward.AvailableAt)
				require.NoError(t, err)
				assert.Equal(t, 2, settled)
				_, err = SettleDueReferralRewards(ctx, reward.AvailableAt)
				require.NoError(t, err)
				require.NoError(t, DB.Find(&emails).Error)
				require.Len(t, emails, 3)
				now := common.GetTimestamp()
				sent := make(map[string]int)
				summary, err := DispatchEmailNotifications(ctx, now, func(subject, receiver, content string) error {
					sent[receiver]++
					if receiver == "parent@example.test" {
						return errors.New("SMTP unavailable")
					}
					return nil
				})
				require.Error(t, err)
				assert.Equal(t, EmailDeliverySummary{Sent: 2, Failed: 1}, summary)
				var parent User
				require.NoError(t, DB.First(&parent, 2).Error)
				assert.Equal(t, 5000, parent.AffQuota, "SMTP failure cannot undo settlement")
				sender := func(_, receiver, _ string) error { sent[receiver]++; return nil }
				summary, err = DispatchEmailNotifications(ctx, now, sender)
				require.NoError(t, err)
				assert.Zero(t, summary.Sent)
				summary, err = DispatchEmailNotifications(ctx, now+300, sender)
				require.NoError(t, err)
				assert.Equal(t, 1, summary.Sent)
				assert.Equal(t, map[string]int{"buyer@example.test": 1, "parent@example.test": 2, "grandparent@example.test": 1}, sent)

				require.NoError(t, setting.UpdateReferralSetting(`{"enabled":true,"level1_percent":5,"level2_percent":2,"delay_days":0}`))
				immediate := TopUp{UserId: 3, Amount: 100, Money: 100, TradeNo: "immediate-payment", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusPending}
				require.NoError(t, immediate.Insert())
				_, err = RechargeEpay(immediate.TradeNo, "", "")
				require.NoError(t, err)
				require.NoError(t, DB.Model(&EmailNotification{}).Count(&count).Error)
				assert.EqualValues(t, 6, count)
			})
		}
	}
}

func TestEmailDeliveryClaimsAndRecipientChanges(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			users := referralUsers(t)
			require.NoError(t, DB.Model(&users[2]).Update("email", "buyer@example.test").Error)
			queued, err := QueueUserEmail(DB, "admin:one", 3, "Hello", "<script>alert('x')</script>\nWelcome")
			require.NoError(t, err)
			assert.True(t, queued)
			queued, err = QueueUserEmail(DB, "admin:one", 3, "Hello", "same request")
			require.NoError(t, err)
			assert.False(t, queued)
			queued, err = QueueUserEmail(DB, "admin:no-email", 4, "Hello", "Welcome")
			require.NoError(t, err)
			assert.False(t, queued)
			now, ctx := common.GetTimestamp()+3600, context.Background()
			summary, err := DispatchEmailNotifications(ctx, now, func(_, receiver, body string) error {
				assert.Equal(t, "buyer@example.test", receiver)
				assert.NotContains(t, body, "<script>")
				assert.Contains(t, body, "&lt;script&gt;")
				assert.Contains(t, body, "<br>")
				other, err := DispatchEmailNotifications(ctx, now, func(_, _, _ string) error { t.Error("another worker sent a claimed email"); return nil })
				require.NoError(t, err)
				assert.Zero(t, other.Sent)
				return nil
			})
			require.NoError(t, err)
			assert.Equal(t, 1, summary.Sent)
			_, err = QueueUserEmail(DB, "admin:old-address", 3, "Hello", "Welcome")
			require.NoError(t, err)
			require.NoError(t, DB.Model(&users[2]).Update("email", "changed@example.test").Error)
			summary, err = DispatchEmailNotifications(ctx, now, func(_, _, _ string) error { t.Error("email sent to old address"); return nil })
			require.NoError(t, err)
			assert.Equal(t, 1, summary.Skipped)
		})
	}
}
