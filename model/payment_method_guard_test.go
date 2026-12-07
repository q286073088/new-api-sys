package model

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEpayOrderBindingDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		for _, released := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/upgrade_%t", dialect, released), func(t *testing.T) {
				setupReferralDatabase(t, dialect, released)
				previousConfigs, previousMap := common.GetJsonString(operation_setting.GetEpayDomainConfigs()), common.OptionMap
				common.OptionMap = map[string]string{}
				t.Cleanup(func() {
					require.NoError(t, operation_setting.UpdateEpayDomainConfigs(previousConfigs))
					common.OptionMap = previousMap
				})
				if released {
					require.NoError(t, DB.Create(&releasedReferralTopUp{UserId: 3, Amount: 7, Money: 49, TradeNo: "historical-epay", PaymentMethod: "alipay", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusSuccess}).Error)
					require.NoError(t, DB.Create(&Option{Key: "EpayId", Value: "historical-merchant"}).Error)
				}
				require.NoError(t, migrateDB())
				referralUsers(t)
				const config = `[{"id":"merchant-a","domain":"a.example.com","merchant_id":"10001","key":"persisted-secret","pay_address":"https://pay.example.com"}]`
				require.NoError(t, UpdateOption(operation_setting.EpayDomainConfigsKey, config))
				binding := &EpayOrderBinding{Domain: "a.example.com", MerchantID: "10001", MerchantKey: "persisted-secret", PayAddress: "https://pay.example.com"}
				order := &TopUp{UserId: 3, Amount: 10, Money: 10, TradeNo: "bound-payment", PaymentMethod: "alipay", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusPending}
				require.NoError(t, CreateEpayTopUp(order, binding))
				// A second startup preserves both the old rows and the new binding.
				require.NoError(t, migrateDB())
				storedBinding, err := GetEpayOrderBinding(order.TradeNo)
				require.NoError(t, err)
				assert.Equal(t, binding.Id, storedBinding.Id)
				assert.Equal(t, EpayOrderTopUp, storedBinding.OrderType)
				assert.Equal(t, "persisted-secret", storedBinding.MerchantKey)
				assert.JSONEq(t, `{}`, common.GetJsonString(storedBinding))
				var stored Option
				require.NoError(t, DB.Where(&Option{Key: operation_setting.EpayDomainConfigsKey}).First(&stored).Error)
				require.NoError(t, operation_setting.UpdateEpayDomainConfigs(`[]`))
				require.NoError(t, updateOptionMap(stored.Key, stored.Value))
				assert.Equal(t, "persisted-secret", operation_setting.GetEpayMerchant("A.example.com:443").Key)
				masked := `[{"id":"merchant-a","domain":"renamed.example.com","merchant_id":"10001","key":"","pay_address":"https://pay.example.com"}]`
				require.NoError(t, UpdateOption(operation_setting.EpayDomainConfigsKey, masked))
				assert.Equal(t, "persisted-secret", operation_setting.GetEpayMerchant("renamed.example.com").Key)
				duplicate := *storedBinding
				duplicate.Id = 0
				assert.Error(t, DB.Create(&duplicate).Error, "an order cannot acquire a second merchant binding")
				invalid := &TopUp{UserId: 3, Amount: 1, Money: 1, TradeNo: "binding-rollback", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusPending}
				assert.Error(t, CreateEpayTopUp(invalid, &EpayOrderBinding{MerchantID: "10001", PayAddress: "https://pay.example.com"}))
				var count int64
				require.NoError(t, DB.Model(&TopUp{}).Where("trade_no = ?", invalid.TradeNo).Count(&count).Error)
				assert.Zero(t, count, "an order must roll back when its merchant cannot be bound")
				if released {
					old := GetTopUpByTradeNo("historical-epay")
					require.NotNil(t, old)
					assert.EqualValues(t, 7, old.Amount)
					assert.Equal(t, 49.0, old.Money)
					assert.Equal(t, common.TopUpStatusSuccess, old.Status)
					var historical Option
					require.NoError(t, DB.Where(&Option{Key: "EpayId"}).First(&historical).Error)
					assert.Equal(t, "historical-merchant", historical.Value)
				}
			})
		}
	}
}

func insertUserForPaymentGuardTest(t *testing.T, id int, quota int) *User {
	t.Helper()
	user := &User{
		Id:       id,
		Username: "payment_guard_user",
		Status:   common.UserStatusEnabled,
		Quota:    quota,
	}
	require.NoError(t, DB.Create(user).Error)
	return user
}

func insertSubscriptionPlanForPaymentGuardTest(t *testing.T, id int) *SubscriptionPlan {
	t.Helper()
	plan := &SubscriptionPlan{
		Id:            id,
		Title:         "Guard Plan",
		PriceAmount:   9.99,
		Currency:      "USD",
		DurationUnit:  SubscriptionDurationMonth,
		DurationValue: 1,
		Enabled:       true,
		TotalAmount:   1000,
	}
	require.NoError(t, DB.Create(plan).Error)
	return plan
}

func insertSubscriptionOrderForPaymentGuardTest(t *testing.T, tradeNo string, userID int, planID int, paymentProvider string) {
	t.Helper()
	order := &SubscriptionOrder{
		UserId:          userID,
		PlanId:          planID,
		Money:           9.99,
		TradeNo:         tradeNo,
		PaymentMethod:   paymentProvider,
		PaymentProvider: paymentProvider,
		Status:          common.TopUpStatusPending,
		CreateTime:      time.Now().Unix(),
	}
	require.NoError(t, order.Insert())
}

func insertTopUpForPaymentGuardTest(t *testing.T, tradeNo string, userID int, paymentProvider string) {
	t.Helper()
	topUp := &TopUp{
		UserId:          userID,
		Amount:          2,
		Money:           9.99,
		TradeNo:         tradeNo,
		PaymentMethod:   paymentProvider,
		PaymentProvider: paymentProvider,
		Status:          common.TopUpStatusPending,
		CreateTime:      time.Now().Unix(),
	}
	require.NoError(t, topUp.Insert())
}

func getTopUpStatusForPaymentGuardTest(t *testing.T, tradeNo string) string {
	t.Helper()
	topUp := GetTopUpByTradeNo(tradeNo)
	require.NotNil(t, topUp)
	return topUp.Status
}

func countUserSubscriptionsForPaymentGuardTest(t *testing.T, userID int) int64 {
	t.Helper()
	var count int64
	require.NoError(t, DB.Model(&UserSubscription{}).Where("user_id = ?", userID).Count(&count).Error)
	return count
}

func getUserQuotaForPaymentGuardTest(t *testing.T, userID int) int {
	t.Helper()
	var user User
	require.NoError(t, DB.Select("quota").Where("id = ?", userID).First(&user).Error)
	return user.Quota
}

func TestRechargeWaffoPancake_RejectsMismatchedPaymentMethod(t *testing.T) {
	truncateTables(t)

	insertUserForPaymentGuardTest(t, 101, 0)
	insertTopUpForPaymentGuardTest(t, "waffo-pancake-guard", 101, PaymentProviderStripe)

	err := RechargeWaffoPancake("waffo-pancake-guard")
	require.Error(t, err)

	topUp := GetTopUpByTradeNo("waffo-pancake-guard")
	require.NotNil(t, topUp)
	assert.Equal(t, common.TopUpStatusPending, topUp.Status)
	assert.Equal(t, 0, getUserQuotaForPaymentGuardTest(t, 101))
}

func TestUpdatePendingTopUpStatus_RejectsMismatchedPaymentProvider(t *testing.T) {
	testCases := []struct {
		name                    string
		tradeNo                 string
		storedPaymentProvider   string
		expectedPaymentProvider string
		targetStatus            string
	}{
		{
			name:                    "stripe expire",
			tradeNo:                 "stripe-expire-guard",
			storedPaymentProvider:   PaymentProviderCreem,
			expectedPaymentProvider: PaymentProviderStripe,
			targetStatus:            common.TopUpStatusExpired,
		},
		{
			name:                    "waffo failed",
			tradeNo:                 "waffo-failed-guard",
			storedPaymentProvider:   PaymentProviderStripe,
			expectedPaymentProvider: PaymentProviderWaffo,
			targetStatus:            common.TopUpStatusFailed,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			truncateTables(t)
			insertUserForPaymentGuardTest(t, 150, 0)
			insertTopUpForPaymentGuardTest(t, tc.tradeNo, 150, tc.storedPaymentProvider)

			err := UpdatePendingTopUpStatus(tc.tradeNo, tc.expectedPaymentProvider, tc.targetStatus)
			require.ErrorIs(t, err, ErrPaymentMethodMismatch)
			assert.Equal(t, common.TopUpStatusPending, getTopUpStatusForPaymentGuardTest(t, tc.tradeNo))
		})
	}
}

func TestCompleteSubscriptionOrder_RejectsMismatchedPaymentProvider(t *testing.T) {
	truncateTables(t)

	insertUserForPaymentGuardTest(t, 202, 0)
	plan := insertSubscriptionPlanForPaymentGuardTest(t, 301)
	insertSubscriptionOrderForPaymentGuardTest(t, "sub-guard-order", 202, plan.Id, PaymentProviderStripe)

	err := CompleteSubscriptionOrder("sub-guard-order", `{"provider":"epay"}`, PaymentProviderEpay, "alipay", nil)
	require.ErrorIs(t, err, ErrPaymentMethodMismatch)

	order := GetSubscriptionOrderByTradeNo("sub-guard-order")
	require.NotNil(t, order)
	assert.Equal(t, common.TopUpStatusPending, order.Status)
	assert.Zero(t, countUserSubscriptionsForPaymentGuardTest(t, 202))

	topUp := GetTopUpByTradeNo("sub-guard-order")
	assert.Nil(t, topUp)
}

func TestExpireSubscriptionOrder_RejectsMismatchedPaymentProvider(t *testing.T) {
	truncateTables(t)

	insertUserForPaymentGuardTest(t, 303, 0)
	plan := insertSubscriptionPlanForPaymentGuardTest(t, 401)
	insertSubscriptionOrderForPaymentGuardTest(t, "sub-expire-guard", 303, plan.Id, PaymentProviderStripe)

	err := ExpireSubscriptionOrder("sub-expire-guard", PaymentProviderCreem)
	require.ErrorIs(t, err, ErrPaymentMethodMismatch)

	order := GetSubscriptionOrderByTradeNo("sub-expire-guard")
	require.NotNil(t, order)
	assert.Equal(t, common.TopUpStatusPending, order.Status)
}

func createEpayTestOrder(t *testing.T, userId int, tradeNo string, provider string, status string) TopUp {
	t.Helper()
	topUp := TopUp{
		UserId:          userId,
		Amount:          2,
		Money:           10.0,
		TradeNo:         tradeNo,
		PaymentMethod:   "alipay",
		PaymentProvider: provider,
		CreateTime:      common.GetTimestamp(),
		Status:          status,
	}
	require.NoError(t, DB.Create(&topUp).Error)
	return topUp
}

func TestRechargeEpayCreditsQuotaExactlyOnce(t *testing.T) {
	truncateTables(t)

	oldQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = oldQuotaPerUnit })

	user := insertUserForPaymentGuardTest(t, 501, 0)
	order := createEpayTestOrder(t, user.Id, "EPAYTESTONCE", PaymentProviderEpay, common.TopUpStatusPending)

	alreadyDone, err := RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
	require.NoError(t, err)
	assert.False(t, alreadyDone)
	assert.Equal(t, 2*500000, getUserQuotaForPaymentGuardTest(t, user.Id))

	reloaded := GetTopUpByTradeNo(order.TradeNo)
	require.NotNil(t, reloaded)
	assert.Equal(t, common.TopUpStatusSuccess, reloaded.Status)
	assert.NotZero(t, reloaded.CompleteTime)

	alreadyDone, err = RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
	require.NoError(t, err)
	assert.True(t, alreadyDone)
	assert.Equal(t, 2*500000, getUserQuotaForPaymentGuardTest(t, user.Id))
}

func TestRechargeEpayKeepsRedisAndDatabaseCreditInSync(t *testing.T) {
	truncateTables(t)
	useUserCacheMiniRedis(t)

	oldQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 5
	t.Cleanup(func() { common.QuotaPerUnit = oldQuotaPerUnit })

	user := insertUserForPaymentGuardTest(t, 502, 7)
	require.NoError(t, populateUserCache(*user))
	order := createEpayTestOrder(t, user.Id, "EPAYTESTREDISSYNC", PaymentProviderEpay, common.TopUpStatusPending)

	alreadyDone, err := RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
	require.NoError(t, err)
	assert.False(t, alreadyDone)
	assert.Equal(t, 17, getUserQuotaForPaymentGuardTest(t, user.Id))
	cached, err := cacheGetUserBase(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 17, cached.Quota)

	alreadyDone, err = RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
	require.NoError(t, err)
	assert.True(t, alreadyDone)
	cached, err = cacheGetUserBase(user.Id)
	require.NoError(t, err)
	assert.Equal(t, 17, cached.Quota)
}

func TestRechargeEpayUpdatesPaymentMethodToActual(t *testing.T) {
	truncateTables(t)

	oldQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = oldQuotaPerUnit })

	user := insertUserForPaymentGuardTest(t, 503, 0)
	order := createEpayTestOrder(t, user.Id, "EPAYTESTMETHOD", PaymentProviderEpay, common.TopUpStatusPending)

	alreadyDone, err := RechargeEpay(order.TradeNo, "wxpay", "127.0.0.1")
	require.NoError(t, err)
	assert.False(t, alreadyDone)

	reloaded := GetTopUpByTradeNo(order.TradeNo)
	require.NotNil(t, reloaded)
	assert.Equal(t, "wxpay", reloaded.PaymentMethod)
	assert.Equal(t, 2*500000, getUserQuotaForPaymentGuardTest(t, user.Id))
}

func TestRechargeEpayRejectsForeignAndNonPendingOrders(t *testing.T) {
	truncateTables(t)

	oldQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = oldQuotaPerUnit })

	user := insertUserForPaymentGuardTest(t, 504, 7)

	t.Run("order from another payment provider", func(t *testing.T) {
		order := createEpayTestOrder(t, user.Id, "EPAYTESTSTRIPE", PaymentProviderStripe, common.TopUpStatusPending)
		_, err := RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
		assert.ErrorIs(t, err, ErrPaymentMethodMismatch)
		assert.Equal(t, 7, getUserQuotaForPaymentGuardTest(t, user.Id))
	})

	t.Run("order that is not pending", func(t *testing.T) {
		order := createEpayTestOrder(t, user.Id, "EPAYTESTEXPIRED", PaymentProviderEpay, common.TopUpStatusExpired)
		_, err := RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
		assert.ErrorIs(t, err, ErrTopUpStatusInvalid)
		assert.Equal(t, 7, getUserQuotaForPaymentGuardTest(t, user.Id))
	})

	t.Run("missing order", func(t *testing.T) {
		_, err := RechargeEpay("EPAYTESTMISSING", "alipay", "127.0.0.1")
		assert.ErrorIs(t, err, ErrTopUpNotFound)
	})
}

func TestRechargeEpayRejectsQuotaOverflowBeforeCompletingOrder(t *testing.T) {
	truncateTables(t)

	oldQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = float64(common.MaxWalletQuota + 1)
	t.Cleanup(func() { common.QuotaPerUnit = oldQuotaPerUnit })

	user := insertUserForPaymentGuardTest(t, 505, 3)
	order := createEpayTestOrder(t, user.Id, "EPAYTESTOVERFLOW", PaymentProviderEpay, common.TopUpStatusPending)

	_, err := RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
	require.Error(t, err)
	assert.Equal(t, 3, getUserQuotaForPaymentGuardTest(t, user.Id))
	assert.Equal(t, common.TopUpStatusPending, getTopUpStatusForPaymentGuardTest(t, order.TradeNo))
}

func TestRechargeEpayEnforcesFinalWalletQuotaLimit(t *testing.T) {
	oldQuotaPerUnit := common.QuotaPerUnit
	common.QuotaPerUnit = 500000
	t.Cleanup(func() { common.QuotaPerUnit = oldQuotaPerUnit })

	testCases := []struct {
		name         string
		currentQuota int
		wantErr      bool
		wantQuota    int
		wantStatus   string
	}{
		{
			name:         "allows exact highest representable wallet balance",
			currentQuota: common.MaxWalletQuota - 1_000_000,
			wantQuota:    common.MaxWalletQuota,
			wantStatus:   common.TopUpStatusSuccess,
		},
		{
			name:         "rejects balance above wallet quota domain",
			currentQuota: common.MaxWalletQuota - 999_999,
			wantErr:      true,
			wantQuota:    common.MaxWalletQuota - 999_999,
			wantStatus:   common.TopUpStatusPending,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			truncateTables(t)
			user := insertUserForPaymentGuardTest(t, 506, tc.currentQuota)
			order := createEpayTestOrder(t, user.Id, "EPAYTESTWALLETLIMIT", PaymentProviderEpay, common.TopUpStatusPending)

			_, err := RechargeEpay(order.TradeNo, "alipay", "127.0.0.1")
			if tc.wantErr {
				require.ErrorIs(t, err, ErrTopUpQuotaLimitExceeded)
			} else {
				require.NoError(t, err)
			}
			assert.Equal(t, tc.wantQuota, getUserQuotaForPaymentGuardTest(t, user.Id))
			assert.Equal(t, tc.wantStatus, getTopUpStatusForPaymentGuardTest(t, order.TradeNo))
		})
	}
}

func TestOfficialPaymentDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		for _, upgrade := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/upgrade_%t", dialect, upgrade), func(t *testing.T) {
				setupReferralDatabase(t, dialect, upgrade)
				if upgrade {
					require.NoError(t, DB.Create(&releasedReferralTopUp{UserId: 3, Amount: 2, Money: 14, TradeNo: "legacy-official-upgrade", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusSuccess}).Error)
				}
				require.NoError(t, migrateDB())
				referralUsers(t)
				plan := insertSubscriptionPlanForPaymentGuardTest(t, 51)
				for _, provider := range []string{PaymentProviderAlipayOfficial, PaymentProviderAlipayAIWeb, PaymentProviderWechatOfficial} {
					cfg := setting.OfficialPaymentConfig{Provider: provider, Enabled: true, Desktop: true, AppID: "app", MerchantID: "merchant", PrivateKey: "original-secret"}
					require.NoError(t, SaveOfficialPaymentConfig(cfg))
					cfg, err := GetOfficialPaymentConfig(provider, 0)
					require.NoError(t, err)
					oldVersion := cfg.Version
					assert.Empty(t, cfg.Masked().PrivateKey)
					assert.True(t, cfg.Masked().PrivateKeyConfigured)
					cfg.Enabled = false
					cfg.PrivateKey = "replacement-secret"
					require.NoError(t, SaveOfficialPaymentConfig(cfg))
					old, err := GetOfficialPaymentConfig(provider, oldVersion)
					require.NoError(t, err)
					assert.Equal(t, "original-secret", old.PrivateKey)
					versions, err := OfficialPaymentConfigVersions(provider, oldVersion)
					require.NoError(t, err)
					require.Len(t, versions, 2)
					assert.Equal(t, "replacement-secret", versions[0].PrivateKey)
					assert.Equal(t, oldVersion, versions[1].Version)
					assert.Equal(t, provider, versions[0].Provider)
					assert.Error(t, SaveOfficialPaymentConfig(cfg), "stale save must not replace newer configuration")
					for _, kind := range []string{"topup", "subscription"} {
						tradeNo := provider + "-" + kind
						order := OfficialPaymentOrder{TradeNo: tradeNo, UserID: 3, Provider: provider, ConfigVersion: oldVersion, Kind: kind,
							AppID: "app", MerchantID: "merchant", Currency: "CNY", TotalCents: 900, Amount: 10, CreditedQuota: 10000, ReferralBaseQuota: 9000,
							Status: common.TopUpStatusPending, CreatedAt: time.Now().Unix(), ExpiresAt: time.Now().Add(30 * time.Minute).Unix()}
						if kind == "subscription" {
							order.PlanID = plan.Id
							order.CreditedQuota = 0
							order.Amount = 0
						}
						require.NoError(t, CreateOfficialPaymentOrder(&order))
						receipt := OfficialPaymentReceipt{Provider: provider, ConfigVersion: oldVersion, TradeNo: tradeNo, PlatformTradeNo: "platform-" + tradeNo,
							AppID: "app", MerchantID: "merchant", Currency: "CNY", TotalCents: 900}
						for _, change := range []func(*OfficialPaymentReceipt){
							func(r *OfficialPaymentReceipt) { r.TotalCents = 1 }, func(r *OfficialPaymentReceipt) { r.Currency = "USD" },
							func(r *OfficialPaymentReceipt) { r.MerchantID = "other" }, func(r *OfficialPaymentReceipt) { r.AppID = "other" },
							func(r *OfficialPaymentReceipt) { r.ConfigVersion++ }, func(r *OfficialPaymentReceipt) { r.Provider = PaymentProviderEpay },
						} {
							bad := receipt
							change(&bad)
							require.Error(t, CompleteOfficialPayment(bad, ""))
						}
						start := make(chan struct{})
						var wg sync.WaitGroup
						results := make(chan error, 2)
						for range 2 {
							wg.Go(func() { <-start; results <- CompleteOfficialPayment(receipt, "") })
						}
						close(start)
						wg.Wait()
						close(results)
						for result := range results {
							require.NoError(t, result)
						}
						stored, err := GetOfficialPaymentOrder(tradeNo, 3)
						require.NoError(t, err)
						assert.Equal(t, common.TopUpStatusSuccess, stored.Status)
						_, err = GetOfficialPaymentOrder(tradeNo, 99)
						require.Error(t, err)
						require.NoError(t, ExpireOfficialPayment(tradeNo))
						topup := GetTopUpByTradeNo(tradeNo)
						require.NotNil(t, topup)
						assert.Equal(t, provider, topup.PaymentProvider)
						require.NotNil(t, topup.InvoiceAmountCents)
						assert.EqualValues(t, 900, *topup.InvoiceAmountCents)
						if kind == "topup" {
							originalUnit := common.QuotaPerUnit
							common.QuotaPerUnit = 17
							quota, err := topup.CreditedQuota()
							require.NoError(t, err)
							assert.Equal(t, 10000, quota)
							common.QuotaPerUnit = originalUnit
							var rewards []ReferralReward
							require.NoError(t, DB.Where("top_up_id = ?", topup.Id).Find(&rewards).Error)
							assert.Len(t, rewards, 2)
						}
					}
				}
				var user User
				require.NoError(t, DB.First(&user, 3).Error)
				assert.Equal(t, 30000, user.Quota)
				var count int64
				require.NoError(t, DB.Model(&UserSubscription{}).Where("user_id = ?", 3).Count(&count).Error)
				assert.EqualValues(t, 3, count)
				require.NoError(t, migrateDB())
				var orders []OfficialPaymentOrder
				require.NoError(t, DB.Find(&orders).Error)
				assert.Len(t, orders, 6)
				summary, err := InvoiceSummaryForUser(DB, 3)
				require.NoError(t, err)
				expected := int64(5400)
				if upgrade {
					expected += 1400
					assert.Equal(t, 14.0, GetTopUpByTradeNo("legacy-official-upgrade").Money)
				}
				assert.Equal(t, expected, summary.AvailableAmountCents)
				originalUnit := common.QuotaPerUnit
				common.QuotaPerUnit = 17
				accountSummary, err := GetTopUpUserSummary(3)
				require.NoError(t, err)
				expectedQuota := int64(30000)
				if upgrade {
					expectedQuota += 34
				}
				assert.Equal(t, expectedQuota, accountSummary.TotalCreditedQuota)
				invitees, _, err := GetReferralInvitees(2, 0, &common.PageInfo{Page: 1, PageSize: 10})
				require.NoError(t, err)
				require.Len(t, invitees, 1)
				assert.EqualValues(t, expectedQuota, invitees[0].TopUpQuota)
				common.QuotaPerUnit = originalUnit
				// A reused platform transaction must roll back the credit,
				// referral rows and invoice state as one transaction.
				duplicate := orders[0]
				duplicate.ID, duplicate.PlatformTradeNo = 0, nil
				duplicate.TradeNo, duplicate.Status = "duplicate-platform", common.TopUpStatusPending
				duplicate.Kind, duplicate.CreditedQuota, duplicate.Amount = "topup", 10000, 10
				require.NoError(t, CreateOfficialPaymentOrder(&duplicate))
				receipt := OfficialPaymentReceipt{Provider: duplicate.Provider, ConfigVersion: duplicate.ConfigVersion, TradeNo: duplicate.TradeNo,
					PlatformTradeNo: *orders[0].PlatformTradeNo, AppID: duplicate.AppID, MerchantID: duplicate.MerchantID, Currency: "CNY", TotalCents: duplicate.TotalCents}
				require.Error(t, CompleteOfficialPayment(receipt, ""))
				require.NoError(t, DB.First(&user, 3).Error)
				assert.Equal(t, 30000, user.Quota)
				assert.Equal(t, common.TopUpStatusPending, GetTopUpByTradeNo(duplicate.TradeNo).Status)
				receipt.PlatformTradeNo = "unique-but-over-limit"
				require.NoError(t, DB.Model(&User{}).Where("id = ?", 3).Update("quota", common.MaxWalletQuota).Error)
				require.ErrorIs(t, CompleteOfficialPayment(receipt, ""), ErrTopUpQuotaLimitExceeded)
				stored, err := GetOfficialPaymentOrder(duplicate.TradeNo, 3)
				require.NoError(t, err)
				assert.Nil(t, stored.PlatformTradeNo)
				assert.Equal(t, common.TopUpStatusPending, stored.Status)

				// An implicit Alipay seller must support query and notify
				// receipts racing, without relaxing explicit merchant checks.
				require.NoError(t, DB.Model(&User{}).Where("id = ?", 3).Update("quota", 30000).Error)
				for _, kind := range []string{"topup", "subscription"} {
					var implicit OfficialPaymentOrder
					require.NoError(t, DB.Where("provider = ? AND kind = ? AND status = ?", PaymentProviderAlipayOfficial, kind, common.TopUpStatusSuccess).First(&implicit).Error)
					implicit.ID, implicit.PlatformTradeNo = 0, nil
					implicit.TradeNo, implicit.MerchantID, implicit.Status = "default-seller-"+kind, "", common.TopUpStatusPending
					require.NoError(t, CreateOfficialPaymentOrder(&implicit))
					query := OfficialPaymentReceipt{Provider: implicit.Provider, ConfigVersion: implicit.ConfigVersion,
						TradeNo: implicit.TradeNo, PlatformTradeNo: "platform-" + implicit.TradeNo, AppID: implicit.AppID, Currency: "CNY", TotalCents: implicit.TotalCents}
					notification := query
					notification.MerchantID = "2088123456789012"
					start := make(chan struct{})
					results := make(chan error, 2)
					var workers sync.WaitGroup
					for _, receipt := range []OfficialPaymentReceipt{query, notification} {
						workers.Go(func() { <-start; results <- CompleteOfficialPayment(receipt, "") })
					}
					close(start)
					workers.Wait()
					close(results)
					for err := range results {
						require.NoError(t, err)
					}
					require.NoError(t, CompleteOfficialPayment(notification, ""))
					assert.Equal(t, common.TopUpStatusSuccess, GetTopUpByTradeNo(implicit.TradeNo).Status)
				}
				require.NoError(t, DB.First(&user, 3).Error)
				assert.Equal(t, 40000, user.Quota)
				require.NoError(t, DB.Model(&UserSubscription{}).Where("user_id = ?", 3).Count(&count).Error)
				assert.EqualValues(t, 4, count)
				summary, err = InvoiceSummaryForUser(DB, 3)
				require.NoError(t, err)
				assert.Equal(t, expected+1800, summary.AvailableAmountCents)

			})
		}
	}
}
