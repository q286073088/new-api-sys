package model

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupAgentDatabase(t *testing.T, dialect string) {
	t.Helper()
	setupReferralDatabase(t, dialect, false)
	old := setting.GetAgentSetting()
	t.Cleanup(func() { require.NoError(t, setting.UpdateAgentSetting(common.GetJsonString(old))) })
	require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":100,"withdrawal_fee_bps":0,"balance_transfer_rate_bps":10000}`))
	require.NoError(t, setting.UpdateReferralSetting(`{"enabled":true,"level1_percent":3,"level2_percent":2,"delay_days":3}`))
	t.Setenv("CRYPTO_SECRET", "agent-durable-test-key")
}

func TestAgentBalanceTransferRateSettingCompatibility(t *testing.T) {
	legacy := `{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":10000,"withdrawal_fee_bps":0}`
	parsed, err := setting.ParseAgentSetting(legacy)
	require.NoError(t, err)
	assert.Equal(t, 10000, parsed.BalanceTransferRateBPS, "legacy settings keep the original one-to-one conversion")

	for _, rate := range []int{10000, 99999} {
		value := fmt.Sprintf(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":10000,"withdrawal_fee_bps":0,"balance_transfer_rate_bps":%d}`, rate)
		parsed, err := setting.ParseAgentSetting(value)
		require.NoError(t, err)
		assert.Equal(t, rate, parsed.BalanceTransferRateBPS)
	}
	for _, rate := range []int{0, 9999, 100000} {
		value := fmt.Sprintf(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":10000,"withdrawal_fee_bps":0,"balance_transfer_rate_bps":%d}`, rate)
		_, err := setting.ParseAgentSetting(value)
		assert.Error(t, err)
	}
}

// Twelve invitation edges ensure agents are not limited to ordinary referral depth.
func agentTestTeam(t *testing.T, serial int, rates []int) (int, []int) {
	t.Helper()
	ids := []int{}
	inviter := 0
	for i := range 13 {
		user := User{Username: fmt.Sprintf("agent-%d-%d", serial, i), AffCode: fmt.Sprintf("agent-%d-%d", serial, i), InviterId: inviter, Status: common.UserStatusEnabled}
		require.NoError(t, DB.Create(&user).Error)
		if i < len(rates) {
			level := AgentLevel{Name: fmt.Sprintf("level-%d-%d", serial, i), RateBPS: rates[i], Enabled: true}
			require.NoError(t, SaveAgentLevel(&level, 1))
			require.NoError(t, SaveAgentMember(&AgentMember{UserID: user.Id, LevelID: level.ID, Enabled: true}, 1))
			ids = append(ids, user.Id)
		}
		inviter = user.Id
	}
	return inviter, ids
}
func agentTestTopUp(t *testing.T, buyer int, trade string, paid int64) TopUp {
	t.Helper()
	order := TopUp{UserId: buyer, Amount: 100, Money: 100, TradeNo: trade, PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusPending}
	require.NoError(t, order.Insert())
	_, err := RechargeEpay(trade, "alipay", "", &TopUpPayment{Currency: "CNY", PaidAmount: paid})
	require.NoError(t, err)
	require.NoError(t, DB.First(&order, order.Id).Error)
	return order
}

func TestAgentCommissionDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupAgentDatabase(t, dialect)
			cases := []struct {
				rates []int
				want  []int64
			}{
				{[]int{3000}, []int64{3000}},
				{[]int{3000, 1000}, []int64{2000, 1000}},
				{[]int{3000, 2000, 1000}, []int64{1000, 1000, 1000}},
				{[]int{3000, 1000, 4000}, []int64{0, 0, 4000}},
				{[]int{3000, 3000}, []int64{0, 3000}},
			}
			for i, tc := range cases {
				buyer, ids := agentTestTeam(t, i, tc.rates)
				order := agentTestTopUp(t, buyer, fmt.Sprintf("agent-example-%d", i), 10000)
				var records []AgentCommission
				require.NoError(t, DB.Where("top_up_id = ?", order.Id).Order("user_id").Find(&records).Error)
				require.Len(t, records, len(tc.want))
				for j, c := range records {
					assert.Equal(t, ids[j], c.UserID)
					assert.Equal(t, tc.want[j], c.AmountCents)
					assert.Zero(t, c.ReferralDeductionCents)
					assert.EqualValues(t, 10000, c.PaidCents)
					assert.Equal(t, c.CreatedAt+3*86400, c.AvailableAt)
				}
				already, err := RechargeEpay(order.TradeNo, "alipay", "", &TopUpPayment{Currency: "CNY", PaidAmount: 100})
				require.NoError(t, err)
				assert.True(t, already)
				var count int64
				require.NoError(t, DB.Model(&AgentCommission{}).Where("top_up_id = ?", order.Id).Count(&count).Error)
				assert.EqualValues(t, len(tc.want), count)
			}
			buyer, ids := agentTestTeam(t, 10, []int{3000})
			require.NoError(t, setting.UpdateReferralSetting(`{"enabled":false,"level1_percent":3,"level2_percent":2,"delay_days":3}`))
			discount := agentTestTopUp(t, buyer, "agent-discount", 8001)
			var c AgentCommission
			require.NoError(t, DB.Where("top_up_id = ?", discount.Id).First(&c).Error)
			assert.EqualValues(t, 2400, c.AmountCents, "cash uses actual discounted receipt and floors cents")
			assert.Zero(t, c.ReferralDeductionCents)
			before := c
			var member AgentMember
			require.NoError(t, DB.First(&member, ids[0]).Error)
			override := 1000
			member.OverrideRateBPS = &override
			require.NoError(t, SaveAgentMember(&member, 1))
			member.OverrideRateBPS = nil
			member.Enabled = false
			require.NoError(t, SaveAgentMember(&member, 1))
			disabled := agentTestTopUp(t, buyer, "agent-disabled", 10000)
			var disabledCount int64
			require.NoError(t, DB.Model(&AgentCommission{}).Where("top_up_id = ?", disabled.Id).Count(&disabledCount).Error)
			assert.Zero(t, disabledCount)
			require.NoError(t, setting.UpdateAgentSetting(`{"enabled":false,"delay_days":0,"minimum_withdrawal_cents":100,"withdrawal_fee_bps":0}`))
			count, err := SettleDueAgentCommissions(context.Background(), c.AvailableAt)
			require.NoError(t, err)
			assert.Positive(t, count, "disabling agent or new commissions must not cancel historical earnings")
			require.NoError(t, DB.First(&c, c.ID).Error)
			assert.Equal(t, "settled", c.Status)
			assert.Equal(t, before.PathSnapshot, c.PathSnapshot)
			assert.Equal(t, before.AmountCents, c.AmountCents)
			assert.Equal(t, before.RateBPS, c.RateBPS)
			var a AgentAccount
			require.NoError(t, DB.First(&a, ids[0]).Error)
			assert.EqualValues(t, 2400, a.AvailableCents)
			var unrelatedCount int64
			require.NoError(t, DB.Model(&AgentCommission{}).Where("user_id = ?", buyer).Count(&unrelatedCount).Error)
			assert.Zero(t, unrelatedCount, "buyers do not earn their own agent commissions")
		})
	}
}

func TestAgentCashEligibilityAndReferralInteraction(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupAgentDatabase(t, dialect)
			buyer, ids := agentTestTeam(t, 20, []int{3000})
			var rootMember AgentMember
			require.NoError(t, DB.First(&rootMember, ids[0]).Error)
			require.NoError(t, SaveAgentMember(&AgentMember{UserID: buyer, LevelID: rootMember.LevelID, Enabled: true}, 1))
			var buyerUser User
			require.NoError(t, DB.First(&buyerUser, buyer).Error)
			require.NoError(t, SaveAgentMember(&AgentMember{UserID: buyerUser.InviterId, LevelID: rootMember.LevelID, Enabled: true}, 1))
			order := agentTestTopUp(t, buyer, "agent-referral-overlap", 10000)
			var overlap AgentCommission
			require.NoError(t, DB.Where("top_up_id = ? AND user_id = ?", order.Id, buyerUser.InviterId).First(&overlap).Error)
			assert.EqualValues(t, 3000, overlap.AmountCents)
			var reward ReferralReward
			require.NoError(t, DB.Where("top_up_id = ? AND user_id = ?", order.Id, buyerUser.InviterId).First(&reward).Error)
			assert.Equal(t, 3000, reward.Quota)
			require.NoError(t, setting.UpdateReferralSetting(`{"enabled":false,"level1_percent":3,"level2_percent":2,"delay_days":3}`))
			noReferralOrder := agentTestTopUp(t, buyer, "agent-no-referral-reward", 10000)
			var noReferralCommission AgentCommission
			require.NoError(t, DB.Where("top_up_id = ?", noReferralOrder.Id).First(&noReferralCommission).Error)
			assert.EqualValues(t, 3000, noReferralCommission.AmountCents)
			var noReferralRewardCount int64
			require.NoError(t, DB.Model(&ReferralReward{}).Where("top_up_id = ?", noReferralOrder.Id).Count(&noReferralRewardCount).Error)
			assert.Zero(t, noReferralRewardCount)
			// Only one parent: no phantom second-level deduction.
			direct := User{Username: "agent-direct", AffCode: "agent-direct", InviterId: ids[0], Status: common.UserStatusEnabled}
			require.NoError(t, DB.Create(&direct).Error)
			directOrder := agentTestTopUp(t, direct.Id, "agent-missing-second", 10000)
			overlap = AgentCommission{}
			require.NoError(t, DB.Where("top_up_id = ?", directOrder.Id).First(&overlap).Error)
			assert.EqualValues(t, 3000, overlap.AmountCents)
			assert.Zero(t, overlap.ReferralDeductionCents)
			for i, tc := range []struct {
				currency string
				paid     int64
				want     string
			}{
				{"USD", 10000, "unverified_or_non_cny_currency"}, {"", 0, "unverified_or_non_cny_currency"}, {"CNY", 0, "unverified_paid_amount"},
			} {
				o := TopUp{UserId: buyer, Amount: 100, Money: 100, TradeNo: fmt.Sprintf("agent-excluded-%d", i), PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusPending}
				require.NoError(t, o.Insert())
				_, err := RechargeEpay(o.TradeNo, "", "", &TopUpPayment{Currency: tc.currency, PaidAmount: tc.paid})
				require.NoError(t, err)
				var snapshot AgentOrderSnapshot
				require.NoError(t, DB.First(&snapshot, o.Id).Error)
				assert.False(t, snapshot.Eligible)
				assert.Equal(t, tc.want, snapshot.Reason)
			}
			for _, gift := range []bool{false, true} {
				_, err := AdjustUserQuota(buyer, common.RoleRootUser, "add", 100000, QuotaCreditOptions{Gift: gift, PaidAmountCents: 6000})
				require.NoError(t, err)
				var manual TopUp
				require.NoError(t, DB.Where("user_id = ?", buyer).Order("id DESC").First(&manual).Error)
				var snapshot AgentOrderSnapshot
				require.NoError(t, DB.First(&snapshot, manual.Id).Error)
				assert.Equal(t, !gift, snapshot.Eligible)
				if gift {
					assert.Equal(t, "gift", snapshot.Reason)
				} else {
					assert.EqualValues(t, 6000, snapshot.PaidCents)
				}
			}
			receipt, err := VerifiedTopUpPayment("cny", "80.01")
			require.NoError(t, err)
			assert.EqualValues(t, 8001, receipt.PaidAmount)
			for _, amount := range []string{"0", "-1", "0.001", "90000000000001", "NaN"} {
				_, err = VerifiedTopUpPayment("CNY", amount)
				assert.Error(t, err)
			}
		})
	}
}

func TestAgentWithdrawalsReversalAndConcurrency(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupAgentDatabase(t, dialect)
			require.NoError(t, setting.UpdateReferralSetting(`{"enabled":false,"level1_percent":3,"level2_percent":2,"delay_days":3}`))
			require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":0,"minimum_withdrawal_cents":100,"withdrawal_fee_bps":200}`))
			buyer, ids := agentTestTeam(t, 30, []int{10000})
			agentID := ids[0]
			order := agentTestTopUp(t, buyer, "agent-finance", 30000)
			bank := AgentBankDetails{AccountName: "张三", BankName: "测试银行", CardNumber: "6222000000001234"}
			require.NoError(t, SaveAgentBank(agentID, bank))
			var encrypted AgentBankCard
			require.NoError(t, DB.First(&encrypted, agentID).Error)
			assert.NotContains(t, encrypted.EncryptedDetails, bank.CardNumber)
			_, err := DecryptAgentBank(agentID+1, encrypted.EncryptedDetails)
			assert.Error(t, err)
			masked := MaskAgentBank(bank)
			assert.NotEqual(t, bank.AccountName, masked.AccountName)
			assert.Equal(t, "************1234", masked.CardNumber)
			w, err := ApplyAgentWithdrawal(agentID, 10000, "agent-request-00001")
			require.NoError(t, err)
			assert.EqualValues(t, 200, w.FeeCents)
			assert.EqualValues(t, 9800, w.NetCents)
			duplicate, err := ApplyAgentWithdrawal(agentID, 10000, "agent-request-00001")
			require.NoError(t, err)
			assert.Equal(t, w.ID, duplicate.ID)
			_, err = ApplyAgentWithdrawal(agentID, 10001, "agent-request-00001")
			assert.Error(t, err)
			bank.CardNumber = "6222000000009999"
			require.NoError(t, SaveAgentBank(agentID, bank))
			original, err := DecryptAgentBank(agentID, w.EncryptedBank)
			require.NoError(t, err)
			assert.Equal(t, "6222000000001234", original.CardNumber)
			assert.Error(t, UpdateAgentWithdrawal(w.ID, AgentWithdrawalAction{Action: "cancelled", ActorID: buyer, OwnerID: buyer}))
			for range 2 {
				require.NoError(t, UpdateAgentWithdrawal(w.ID, AgentWithdrawalAction{Action: "approved", ActorID: 1}))
			}
			paidAt := common.GetTimestamp()
			require.NoError(t, UpdateAgentWithdrawal(w.ID, AgentWithdrawalAction{Action: "paid", ActorID: 1, BankReference: "bank-0001", PaidAt: paidAt}))
			require.NoError(t, UpdateAgentWithdrawal(w.ID, AgentWithdrawalAction{Action: "paid", ActorID: 1, BankReference: "bank-0001", PaidAt: paidAt}))
			assert.Error(t, UpdateAgentWithdrawal(w.ID, AgentWithdrawalAction{Action: "failed", ActorID: 1, Reason: "cannot undo paid"}))
			second, err := ApplyAgentWithdrawal(agentID, 15000, "agent-request-00002")
			require.NoError(t, err)
			for range 2 {
				require.NoError(t, ReverseAgentCommissions(order.TradeNo, "external refund", "refund-1", 1))
			}
			var a AgentAccount
			require.NoError(t, DB.First(&a, agentID).Error)
			assert.EqualValues(t, 0, a.AvailableCents)
			assert.EqualValues(t, 15000, a.FrozenCents)
			assert.EqualValues(t, 25000, a.DebtCents)
			_, err = ApplyAgentWithdrawal(agentID, 100, "agent-request-debt")
			assert.Error(t, err)
			require.NoError(t, UpdateAgentWithdrawal(second.ID, AgentWithdrawalAction{Action: "cancelled", OwnerID: agentID, ActorID: agentID}))
			require.NoError(t, DB.First(&a, agentID).Error)
			assert.EqualValues(t, 10000, a.DebtCents)
			assert.Zero(t, a.FrozenCents)
			agentTestTopUp(t, buyer, "agent-debt-offset", 15000)
			require.NoError(t, DB.First(&a, agentID).Error)
			assert.Zero(t, a.DebtCents)
			assert.EqualValues(t, 5000, a.AvailableCents)
			assert.EqualValues(t, 9800, a.WithdrawnCents)
			// Two simultaneous distinct requests cannot spend the same cash twice.
			var wg sync.WaitGroup
			errs := make(chan error, 2)
			for i := range 2 {
				wg.Go(func() {
					_, err := ApplyAgentWithdrawal(agentID, 5000, fmt.Sprintf("agent-parallel-%02d", i))
					errs <- err
				})
			}
			wg.Wait()
			close(errs)
			successes := 0
			for e := range errs {
				if e == nil {
					successes++
				}
			}
			assert.Equal(t, 1, successes)
			require.NoError(t, DB.First(&a, agentID).Error)
			assert.Zero(t, a.AvailableCents)
			assert.EqualValues(t, 5000, a.FrozenCents)
			var ledger []AgentLedger
			require.NoError(t, DB.Where("user_id = ?", agentID).Order("id").Find(&ledger).Error)
			var available, frozen, debt int64
			for _, entry := range ledger {
				available += entry.AvailableDelta
				frozen += entry.FrozenDelta
				debt += entry.DebtDelta
				assert.Equal(t, available, entry.AvailableCents)
				assert.Equal(t, frozen, entry.FrozenCents)
				assert.Equal(t, debt, entry.DebtCents)
			}
			assert.Equal(t, a.AvailableCents, available)
			assert.Equal(t, a.FrozenCents, frozen)
			assert.Equal(t, a.DebtCents, debt)
			// Pending reversals never reach the wallet, even under task retries.
			require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":100,"withdrawal_fee_bps":0}`))
			pending := agentTestTopUp(t, buyer, "agent-pending-reverse", 10000)
			require.NoError(t, ReverseAgentCommissions(pending.TradeNo, "refund", "refund-2", 1))
			count, err := SettleDueAgentCommissions(context.Background(), common.GetTimestamp()+4*86400)
			require.NoError(t, err)
			assert.Zero(t, count)
		})
	}
}

func TestAgentMoneyRoundingAndSettings(t *testing.T) {
	assert.EqualValues(t, 1, agentRatio(1, 5000, 10000, true))
	assert.EqualValues(t, 0, agentRatio(1, 5000, 10000, false))
	assert.EqualValues(t, 9000000000000000, agentRatio(MaxAgentCents, 10000, 10000, false))
	for _, raw := range []string{`null`, `{"delay_days":-1}`, `{"delay_days":0,"minimum_withdrawal_cents":100,"withdrawal_fee_bps":10000}`} {
		_, err := setting.ParseAgentSetting(raw)
		assert.Error(t, err)
	}
}

// Concurrent delivery, settlement and finance retries must have a single cash effect.
func TestAgentSnapshotAndConcurrentLifecycle(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupAgentDatabase(t, dialect)
			require.NoError(t, setting.UpdateReferralSetting(`{"enabled":false,"level1_percent":3,"level2_percent":2,"delay_days":3}`))
			buyer, ids := agentTestTeam(t, 40, []int{3000, 1000})
			branchBuyer, branchIDs := agentTestTeam(t, 41, []int{9000})
			order := TopUp{UserId: buyer, Amount: 100, Money: 100, TradeNo: "agent-concurrent-order", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusPending}
			require.NoError(t, order.Insert())
			var wg sync.WaitGroup
			errs := make(chan error, 2)
			for range 2 {
				wg.Go(func() {
					_, err := RechargeEpay(order.TradeNo, "alipay", "", &TopUpPayment{Currency: "CNY", PaidAmount: 10000})
					errs <- err
				})
			}
			wg.Wait()
			for range 2 {
				require.NoError(t, <-errs)
			}
			var records []AgentCommission
			require.NoError(t, DB.Where("top_up_id = ?", order.Id).Order("user_id").Find(&records).Error)
			require.Len(t, records, 2)
			assert.EqualValues(t, 2000, records[0].AmountCents)
			assert.EqualValues(t, 1000, records[1].AmountCents)
			var crossBranch int64
			require.NoError(t, DB.Model(&AgentCommission{}).Where("user_id = ?", branchIDs[0]).Count(&crossBranch).Error)
			assert.Zero(t, crossBranch)
			snapshot := records[0]
			// The override can be cleared back to the current grade, without changing history.
			var member AgentMember
			require.NoError(t, DB.First(&member, ids[0]).Error)
			override := 5000
			member.OverrideRateBPS = &override
			require.NoError(t, SaveAgentMember(&member, 1))
			var level AgentLevel
			require.NoError(t, DB.First(&level, member.LevelID).Error)
			level.RateBPS = 4000
			require.NoError(t, SaveAgentLevel(&level, 1))
			overrideOrder := agentTestTopUp(t, buyer, "agent-override", 10000)
			var changed AgentCommission
			require.NoError(t, DB.Where("top_up_id = ? AND user_id = ?", overrideOrder.Id, ids[0]).First(&changed).Error)
			assert.Equal(t, 5000, changed.RateBPS)
			member.OverrideRateBPS = nil
			require.NoError(t, SaveAgentMember(&member, 1))
			gradeOrder := agentTestTopUp(t, buyer, "agent-follow-grade", 10000)
			changed = AgentCommission{}
			require.NoError(t, DB.Where("top_up_id = ? AND user_id = ?", gradeOrder.Id, ids[0]).First(&changed).Error)
			assert.Equal(t, 4000, changed.RateBPS)
			level.Enabled = false
			require.NoError(t, SaveAgentLevel(&level, 1))
			disabledOrder := agentTestTopUp(t, buyer, "agent-level-disabled", 10000)
			var disabledCount int64
			require.NoError(t, DB.Model(&AgentCommission{}).Where("top_up_id = ? AND user_id = ?", disabledOrder.Id, ids[0]).Count(&disabledCount).Error)
			assert.Zero(t, disabledCount)
			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return SetUserInviter(tx, buyer, branchBuyer) }))
			now := common.GetTimestamp() + 4*86400
			for range 2 {
				wg.Go(func() { _, err := SettleDueAgentCommissions(context.Background(), now); errs <- err })
			}
			wg.Wait()
			for range 2 {
				require.NoError(t, <-errs)
			}
			var after AgentCommission
			require.NoError(t, DB.First(&after, snapshot.ID).Error)
			assert.Equal(t, snapshot.PathSnapshot, after.PathSnapshot)
			assert.Equal(t, snapshot.AmountCents, after.AmountCents)
			var a AgentAccount
			require.NoError(t, DB.First(&a, ids[0]).Error)
			assert.EqualValues(t, 9000, a.AvailableCents)
			require.NoError(t, SaveAgentBank(ids[0], AgentBankDetails{AccountName: "Original Owner", BankName: "Bank", CardNumber: "6222000000001234"}))
			w, err := ApplyAgentWithdrawal(ids[0], 1000, "concurrent-finance-0001")
			require.NoError(t, err)
			paidAt := common.GetTimestamp()
			for _, action := range []AgentWithdrawalAction{{Action: "approved", ActorID: 1}, {Action: "paid", ActorID: 1, BankReference: "single-bank-reference", PaidAt: paidAt}} {
				for range 2 {
					wg.Go(func() { errs <- UpdateAgentWithdrawal(w.ID, action) })
				}
				wg.Wait()
				for range 2 {
					require.NoError(t, <-errs)
				}
			}
			for range 2 {
				wg.Go(func() { errs <- ReverseAgentCommissions(order.TradeNo, "external refund", "refund-concurrent", 1) })
			}
			wg.Wait()
			for range 2 {
				require.NoError(t, <-errs)
			}
			require.NoError(t, DB.First(&a, ids[0]).Error)
			assert.EqualValues(t, 6000, a.AvailableCents)
			assert.EqualValues(t, 1000, a.WithdrawnCents)
			assert.Zero(t, a.FrozenCents)
			var count int64
			require.NoError(t, DB.Model(&AgentLedger{}).Where("user_id = ? AND kind = ?", ids[0], "commission_reversal").Count(&count).Error)
			assert.EqualValues(t, 1, count)
			preview, err := PreviewAgentReversal(order.TradeNo)
			require.NoError(t, err)
			assert.True(t, preview.AlreadyReversed)
			require.NotNil(t, preview.OrderSnapshot)
			assert.Equal(t, snapshot.PathSnapshot, preview.OrderSnapshot.PathSnapshot)
		})
	}
}

func agentTransferRequest(t *testing.T, cents int64, key string) AgentBalanceTransferRequest {
	t.Helper()
	quote, err := QuoteAgentBalanceTransfer(cents)
	require.NoError(t, err)
	return AgentBalanceTransferRequest{AmountCents: cents, Quota: quote.Quota, ConversionRateBPS: quote.ConversionRateBPS, BasePrice: quote.BasePrice, QuotaPerUnit: quote.QuotaPerUnit, RequestKey: key}
}

func TestAgentBalanceTransferDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupAgentDatabase(t, dialect)
			operation_setting.Price, common.QuotaPerUnit = 7.3, 500000
			operation_setting.GetPaymentSetting().AmountDiscount = map[int]float64{100: 0.8}
			user := User{Username: "cash-transfer", AffCode: "cash-transfer", Quota: 123, AffQuota: 456}
			require.NoError(t, DB.Create(&user).Error)
			level := AgentLevel{Name: "transfer-level", RateBPS: 3000, Enabled: true}
			require.NoError(t, SaveAgentLevel(&level, 1))
			require.NoError(t, SaveAgentMember(&AgentMember{UserID: user.Id, LevelID: level.ID, Enabled: true}, 1))
			require.NoError(t, DB.Model(&AgentAccount{}).Where("user_id = ?", user.Id).Updates(map[string]any{"available_cents": 20000, "frozen_cents": 1000}).Error)
			request := agentTransferRequest(t, 7300, "transfer-request-001")
			assert.Equal(t, 5000000, request.Quota, "base price only, without recharge discounts")
			assert.Equal(t, 10000, request.ConversionRateBPS)
			assert.Equal(t, "7.3", request.BasePrice)
			transfer, err := TransferAgentBalance(user.Id, request)
			require.NoError(t, err)
			assert.Equal(t, request.Quota, transfer.Quota)
			operation_setting.Price = 8
			repeated, err := TransferAgentBalance(user.Id, request)
			require.NoError(t, err)
			assert.Equal(t, transfer.ID, repeated.ID, "retries reuse the original completed conversion even after a price change")
			changed := request
			changed.AmountCents++
			_, err = TransferAgentBalance(user.Id, changed)
			require.Error(t, err)
			changed = request
			changed.RequestKey = "transfer-price-changed"
			_, err = TransferAgentBalance(user.Id, changed)
			require.ErrorContains(t, err, "基础比例已变更")
			operation_setting.Price = 7.3
			require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":100,"withdrawal_fee_bps":0,"balance_transfer_rate_bps":11000}`))
			changedRate := request
			changedRate.RequestKey = "transfer-rate-changed"
			_, err = TransferAgentBalance(user.Id, changedRate)
			require.ErrorContains(t, err, "兑换倍率")
			require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":100,"withdrawal_fee_bps":0,"balance_transfer_rate_bps":10000}`))
			floor := agentTransferRequest(t, 1, "transfer-request-cent")
			assert.Equal(t, 684, floor.Quota)
			_, err = TransferAgentBalance(user.Id, floor)
			require.NoError(t, err)
			var account AgentAccount
			require.NoError(t, DB.First(&account, user.Id).Error)
			assert.EqualValues(t, 12699, account.AvailableCents)
			assert.EqualValues(t, 1000, account.FrozenCents)
			require.NoError(t, DB.First(&user, user.Id).Error)
			assert.Equal(t, 5000807, user.Quota)
			assert.Equal(t, 456, user.AffQuota)
			for _, table := range []any{&TopUp{}, &ReferralReward{}, &AgentCommission{}} {
				var count int64
				require.NoError(t, DB.Model(table).Count(&count).Error)
				assert.Zero(t, count, "a cash transfer must not become a new paid top-up or commission")
			}
			var entries []AgentLedger
			require.NoError(t, DB.Where("kind = ?", "balance_transfer").Order("id").Find(&entries).Error)
			require.Len(t, entries, 2)
			assert.EqualValues(t, -7300, entries[0].AvailableDelta)
			assert.EqualValues(t, -1, entries[1].AvailableDelta)
			assert.Equal(t, transfer.ID, entries[0].ReferenceID)

			// Quota-capacity failure rolls back cash, conversion and journal together.
			require.NoError(t, DB.Model(&user).Update("quota", common.MaxWalletQuota).Error)
			_, err = TransferAgentBalance(user.Id, agentTransferRequest(t, 100, "transfer-overflow-01"))
			require.ErrorContains(t, err, "API 余额")
			require.NoError(t, DB.First(&account, user.Id).Error)
			assert.EqualValues(t, 12699, account.AvailableCents)
			require.NoError(t, DB.Model(&user).Update("quota", 0).Error)
			require.NoError(t, DB.Model(&account).Update("debt_cents", 100).Error)
			_, err = TransferAgentBalance(user.Id, agentTransferRequest(t, 100, "transfer-negative-01"))
			require.ErrorContains(t, err, "可用余额不足")
			require.NoError(t, DB.Model(&account).Updates(map[string]any{"debt_cents": 0, "available_cents": 20000}).Error)

			// Different requests contend for one balance; frozen funds are unavailable.
			requests := []AgentBalanceTransferRequest{
				agentTransferRequest(t, 12000, "transfer-concurrent-a"),
				agentTransferRequest(t, 12000, "transfer-concurrent-b"),
			}
			results := make(chan error, len(requests))
			var wg sync.WaitGroup
			for _, input := range requests {
				wg.Go(func() { _, transferErr := TransferAgentBalance(user.Id, input); results <- transferErr })
			}
			wg.Wait()
			close(results)
			success := 0
			for result := range results {
				if result == nil {
					success++
				} else {
					assert.ErrorContains(t, result, "可用余额不足")
				}
			}
			assert.Equal(t, 1, success)
			require.NoError(t, DB.First(&account, user.Id).Error)
			assert.EqualValues(t, 8000, account.AvailableCents)
			assert.EqualValues(t, 1000, account.FrozenCents)
			// Concurrent retries have exactly one conversion and quota credit.
			retry := agentTransferRequest(t, 7300, "transfer-concurrent-retry")
			retryErrors := make(chan error, 2)
			for range 2 {
				wg.Go(func() { _, transferErr := TransferAgentBalance(user.Id, retry); retryErrors <- transferErr })
			}
			wg.Wait()
			close(retryErrors)
			for result := range retryErrors {
				require.NoError(t, result)
			}
			require.NoError(t, DB.First(&account, user.Id).Error)
			assert.EqualValues(t, 700, account.AvailableCents)
			require.NoError(t, DB.First(&user, user.Id).Error)
			assert.Equal(t, 13219178, user.Quota)
			var count int64
			require.NoError(t, DB.Model(&AgentBalanceTransfer{}).Count(&count).Error)
			assert.EqualValues(t, 4, count)
			duplicate := *transfer
			duplicate.ID = 0
			assert.Error(t, DB.Create(&duplicate).Error, "request uniqueness survives database constraints")
		})
	}
}

func TestAgentBalanceTransferMultiplierDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupAgentDatabase(t, dialect)
			operation_setting.Price, common.QuotaPerUnit = 7.3, 500000
			require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":100,"withdrawal_fee_bps":0,"balance_transfer_rate_bps":11000}`))

			user := User{Username: "cash-transfer-uplift", AffCode: "cash-transfer-uplift"}
			require.NoError(t, DB.Create(&user).Error)
			level := AgentLevel{Name: "transfer-uplift-level", RateBPS: 1000, Enabled: true}
			require.NoError(t, SaveAgentLevel(&level, 1))
			require.NoError(t, SaveAgentMember(&AgentMember{UserID: user.Id, LevelID: level.ID, Enabled: true}, 1))
			require.NoError(t, DB.Model(&AgentAccount{}).Where("user_id = ?", user.Id).Update("available_cents", 10000).Error)

			quote, err := QuoteAgentBalanceTransfer(7300)
			require.NoError(t, err)
			assert.Equal(t, 11000, quote.ConversionRateBPS)
			assert.Equal(t, 5500000, quote.Quota)
			floorQuote, err := QuoteAgentBalanceTransfer(1)
			require.NoError(t, err)
			assert.Equal(t, 753, floorQuote.Quota, "the final exact conversion is floored to one quota unit")

			request := agentTransferRequest(t, 7300, "transfer-uplift-request")
			transfer, err := TransferAgentBalance(user.Id, request)
			require.NoError(t, err)
			assert.Equal(t, 11000, transfer.ConversionRateBPS)
			assert.Equal(t, 5500000, transfer.Quota)
			var saved AgentBalanceTransfer
			require.NoError(t, DB.First(&saved, transfer.ID).Error)
			assert.Equal(t, 11000, saved.ConversionRateBPS)
			var account AgentAccount
			require.NoError(t, DB.First(&account, user.Id).Error)
			assert.EqualValues(t, 2700, account.AvailableCents)
			var updated User
			require.NoError(t, DB.First(&updated, user.Id).Error)
			assert.Equal(t, 5500000, updated.Quota)

			require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":100,"withdrawal_fee_bps":0,"balance_transfer_rate_bps":99999}`))
			maxRateQuote, err := QuoteAgentBalanceTransfer(7300)
			require.NoError(t, err)
			assert.Equal(t, 99999, maxRateQuote.ConversionRateBPS)
			assert.Equal(t, 49999500, maxRateQuote.Quota)
			_, err = QuoteAgentBalanceTransfer(MaxAgentCents)
			assert.ErrorContains(t, err, "超出允许范围")
		})
	}
}

func TestCommissionBackfillDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupAgentDatabase(t, dialect)
			buyer, ids := agentTestTeam(t, 60, []int{3000, 1000})
			require.NoError(t, DB.Model(&User{}).Where("id = ?", buyer).Updates(map[string]any{"quota": 123456, "email": "buyer@example.test"}).Error)
			base, paid := 100000, int64(10000)
			order := TopUp{UserId: buyer, Amount: 100, Money: 100, TradeNo: "backfill-deep-team", PaymentProvider: PaymentProviderEpay, PaymentMethod: "alipay", Status: common.TopUpStatusSuccess, CompleteTime: common.GetTimestamp() - 864000, ReferralBaseQuota: &base, PaymentCurrency: "CNY", PaidAmountCents: &paid}
			require.NoError(t, DB.Create(&order).Error)
			original := order
			// An empty original payment snapshot must not prevent an explicit backfill.
			originalSnapshot := AgentOrderSnapshot{TopUpID: order.Id, Eligible: true, Currency: "CNY", PaidCents: paid, PathSnapshot: "[]", CreatedAt: order.CompleteTime}
			require.NoError(t, DB.Create(&originalSnapshot).Error)
			preview, err := PreviewCommissionBackfill(order.TradeNo, 1)
			require.NoError(t, err)
			require.True(t, preview.Eligible, preview.BlockedReason)
			assert.Equal(t, "order_snapshot", preview.BaseSource)
			require.Len(t, preview.Path, 12)
			require.Len(t, preview.ReferralRewards, 2)
			require.Len(t, preview.AgentCommissions, 2)
			assert.EqualValues(t, 1000, preview.AgentCommissions[0].AmountCents)
			assert.EqualValues(t, 2000, preview.AgentCommissions[1].AmountCents)
			assert.Zero(t, preview.AgentCommissions[1].ReferralDeductionCents)
			var count int64
			require.NoError(t, DB.Model(&ReferralReward{}).Count(&count).Error)
			assert.Zero(t, count, "preview must not create rewards")
			request := CommissionBackfillRequest{TradeNo: order.TradeNo, PreviewHash: preview.PreviewHash, Reason: "补发承诺的历史佣金"}
			start := common.GetTimestamp()
			results := make(chan error, 2)
			var wg sync.WaitGroup
			for range 2 {
				wg.Go(func() { results <- BackfillOrderCommissions(request, 1) })
			}
			wg.Wait()
			close(results)
			for result := range results {
				require.NoError(t, result)
			}
			for _, entity := range []any{&AgentCommissionBackfill{}, &AgentOperation{}} {
				q := DB.Model(entity)
				if _, ok := entity.(*AgentOperation); ok {
					q = q.Where("kind = ?", "commission_backfill")
				}
				require.NoError(t, q.Count(&count).Error)
				assert.EqualValues(t, 1, count)
			}
			var rewards []ReferralReward
			require.NoError(t, DB.Where("top_up_id = ?", order.Id).Order("level").Find(&rewards).Error)
			require.Len(t, rewards, 2)
			assert.Equal(t, 3000, rewards[0].Quota)
			assert.Equal(t, 2000, rewards[1].Quota)
			assert.GreaterOrEqual(t, rewards[0].CreatedAt, start)
			assert.Equal(t, rewards[0].CreatedAt+3*86400, rewards[0].AvailableAt)
			var commissions []AgentCommission
			require.NoError(t, DB.Where("top_up_id = ?", order.Id).Order("user_id").Find(&commissions).Error)
			require.Len(t, commissions, 2)
			assert.Equal(t, []int{ids[0], ids[1]}, []int{commissions[0].UserID, commissions[1].UserID})
			assert.Equal(t, commissions[0].CreatedAt+3*86400, commissions[0].AvailableAt)
			// New terms and relationships cannot alter the confirmed snapshot.
			other := User{Username: "backfill-other-branch", AffCode: "backfill-other-branch"}
			require.NoError(t, DB.Create(&other).Error)
			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return SetUserInviter(tx, buyer, other.Id) }))
			operation_setting.Price = 2
			history, err := PreviewCommissionBackfill(order.TradeNo, 1)
			require.NoError(t, err)
			require.NotNil(t, history.Backfill)
			assert.False(t, history.Eligible)
			assert.Equal(t, "already_backfilled", history.BlockedReason)
			assert.Equal(t, preview.Path, history.Path)
			assert.Equal(t, preview.AgentCommissions, history.AgentCommissions)
			now := max(rewards[0].AvailableAt, commissions[0].AvailableAt)
			for range 2 {
				_, err := SettleDueReferralRewards(context.Background(), now)
				require.NoError(t, err)
				_, err = SettleDueAgentCommissions(context.Background(), now)
				require.NoError(t, err)
			}
			var account AgentAccount
			require.NoError(t, DB.First(&account, ids[0]).Error)
			assert.EqualValues(t, 2000, account.AvailableCents)
			account = AgentAccount{}
			require.NoError(t, DB.First(&account, ids[1]).Error)
			assert.EqualValues(t, 1000, account.AvailableCents)
			for _, reward := range rewards {
				var user User
				require.NoError(t, DB.First(&user, reward.UserID).Error)
				assert.Equal(t, reward.Quota, user.AffQuota)
			}
			var buyerAfter User
			require.NoError(t, DB.First(&buyerAfter, buyer).Error)
			assert.Equal(t, 123456, buyerAfter.Quota, "backfill must never credit the buyer again")
			require.NoError(t, DB.First(&order, order.Id).Error)
			assert.Equal(t, original, order, "all original order fields must remain unchanged")
			var snapshot AgentOrderSnapshot
			require.NoError(t, DB.First(&snapshot, order.Id).Error)
			assert.Equal(t, originalSnapshot, snapshot)
			require.NoError(t, DB.Model(&EmailNotification{}).Where("user_id = ?", buyer).Count(&count).Error)
			assert.Zero(t, count, "no second recharge-success email")
			// Backfilled cash participates in the existing reversal workflow once.
			require.NoError(t, ReverseAgentCommissions(order.TradeNo, "退款", "refund-legacy", 1))
			require.NoError(t, ReverseAgentCommissions(order.TradeNo, "退款", "refund-legacy", 1))
			account = AgentAccount{}
			require.NoError(t, DB.First(&account, ids[0]).Error)
			assert.Zero(t, account.AvailableCents)
			require.NoError(t, DB.Model(&ReferralReward{}).Where("top_up_id = ? AND status = ?", order.Id, ReferralRewardSettled).Count(&count).Error)
			assert.EqualValues(t, 2, count, "agent reversal leaves ordinary rewards unchanged")

			// A long active-agent snapshot exceeding MySQL TEXT must persist and reload.
			level := AgentLevel{Name: "backfill-long-chain", RateBPS: 3000, Enabled: true}
			require.NoError(t, DB.Create(&level).Error)
			inviter := 0
			for i := range 200 {
				ancestor := User{Username: fmt.Sprintf("backfill-long-%d", i), AffCode: fmt.Sprintf("backfill-long-%d", i), InviterId: inviter}
				require.NoError(t, DB.Create(&ancestor).Error)
				require.NoError(t, DB.Create(&AgentMember{UserID: ancestor.Id, LevelID: level.ID, Enabled: true}).Error)
				inviter = ancestor.Id
			}
			longBuyer := User{Username: "backfill-long-buyer", AffCode: "backfill-long-buyer", InviterId: inviter}
			require.NoError(t, DB.Create(&longBuyer).Error)
			longOrder := TopUp{UserId: longBuyer.Id, TradeNo: "backfill-long-path", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusSuccess, PaymentCurrency: "CNY", PaidAmountCents: &paid, ReferralBaseQuota: &base}
			require.NoError(t, DB.Create(&longOrder).Error)
			longPreview, err := PreviewCommissionBackfill(longOrder.TradeNo, 1)
			require.NoError(t, err)
			require.True(t, longPreview.Eligible)
			require.Len(t, longPreview.AgentCommissions, 200)
			require.NoError(t, BackfillOrderCommissions(CommissionBackfillRequest{TradeNo: longOrder.TradeNo, PreviewHash: longPreview.PreviewHash, Reason: "Long team historical rewards"}, 1))
			longHistory, err := PreviewCommissionBackfill(longOrder.TradeNo, 1)
			require.NoError(t, err)
			require.NotNil(t, longHistory.Backfill)
			assert.Greater(t, len(longHistory.Backfill.Snapshot), 65535)
			assert.Len(t, longHistory.Path, 200)
			assert.Equal(t, longPreview.AgentCommissions, longHistory.AgentCommissions)
			require.NoError(t, DB.Where("top_up_id = ?", longOrder.Id).Find(&commissions).Error)
			require.Len(t, commissions, 200)
			for _, commission := range commissions {
				var frozenPath []agentPathNode
				require.NoError(t, common.UnmarshalJsonStr(commission.PathSnapshot, &frozenPath))
				assert.Equal(t, longPreview.Path, frozenPath)
			}
		})
	}
}

func TestSubscriptionAgentCommissionDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupAgentDatabase(t, dialect)
			agent := User{Username: "subscription-agent", AffCode: "subscription-agent", Status: common.UserStatusEnabled}
			require.NoError(t, DB.Create(&agent).Error)
			level := AgentLevel{Name: "subscription-level", RateBPS: 1000, Enabled: true}
			require.NoError(t, SaveAgentLevel(&level, 1))
			require.NoError(t, SaveAgentMember(&AgentMember{UserID: agent.Id, LevelID: level.ID, Enabled: true}, 1))

			plan := SubscriptionPlan{
				Title: "Commission Subscription", PriceAmount: 12.34, Currency: "CNY",
				DurationUnit: SubscriptionDurationMonth, DurationValue: 1,
				TotalAmount: 10000, Enabled: true,
			}
			require.NoError(t, DB.Create(&plan).Error)

			currentBuyer := User{Username: "subscription-current-buyer", AffCode: "subscription-current-buyer", InviterId: agent.Id, Status: common.UserStatusEnabled}
			require.NoError(t, DB.Create(&currentBuyer).Error)
			currentOrder := SubscriptionOrder{
				UserId: currentBuyer.Id, PlanId: plan.Id, Money: 12.34, TradeNo: "subscription-current-cash",
				PaymentMethod: "alipay", PaymentProvider: PaymentProviderEpay,
				Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp(),
			}
			require.NoError(t, DB.Create(&currentOrder).Error)
			receipt := &TopUpPayment{Currency: "CNY", PaidAmount: 1234}
			require.NoError(t, CompleteSubscriptionOrder(currentOrder.TradeNo, "", PaymentProviderEpay, "alipay", receipt))
			var currentTopUp TopUp
			require.NoError(t, DB.Where("trade_no = ?", currentOrder.TradeNo).First(&currentTopUp).Error)
			assert.Equal(t, PaymentProviderEpay, currentTopUp.PaymentProvider)
			assert.Equal(t, "CNY", currentTopUp.PaymentCurrency)
			require.NotNil(t, currentTopUp.PaidAmountCents)
			assert.EqualValues(t, 1234, *currentTopUp.PaidAmountCents)
			var currentCommissions []AgentCommission
			require.NoError(t, DB.Where("top_up_id = ?", currentTopUp.Id).Find(&currentCommissions).Error)
			require.Len(t, currentCommissions, 1)
			assert.Equal(t, agent.Id, currentCommissions[0].UserID)
			assert.EqualValues(t, 123, currentCommissions[0].AmountCents)
			assert.Equal(t, currentOrder.TradeNo, currentCommissions[0].TradeNo)
			assert.Equal(t, "pending", currentCommissions[0].Status)
			require.NoError(t, CompleteSubscriptionOrder(currentOrder.TradeNo, "", PaymentProviderEpay, "alipay", &TopUpPayment{Currency: "CNY", PaidAmount: 99999}))
			require.NoError(t, DB.Where("top_up_id = ?", currentTopUp.Id).Find(&currentCommissions).Error)
			assert.Len(t, currentCommissions, 1, "duplicate provider callbacks must not duplicate commissions")
			assert.EqualValues(t, 1234, *GetTopUpByTradeNo(currentOrder.TradeNo).PaidAmountCents)

			lateBuyer := User{Username: "subscription-late-buyer", AffCode: "subscription-late-buyer", Status: common.UserStatusEnabled}
			require.NoError(t, DB.Create(&lateBuyer).Error)
			lateOrder := SubscriptionOrder{
				UserId: lateBuyer.Id, PlanId: plan.Id, Money: 50, TradeNo: "subscription-late-cash",
				PaymentMethod: "alipay", PaymentProvider: PaymentProviderEpay,
				Status: common.TopUpStatusPending, CreateTime: common.GetTimestamp(),
			}
			require.NoError(t, DB.Create(&lateOrder).Error)
			require.NoError(t, CompleteSubscriptionOrder(lateOrder.TradeNo, "", PaymentProviderEpay, "alipay", &TopUpPayment{Currency: "CNY", PaidAmount: 5000}))
			lateTopUp := GetTopUpByTradeNo(lateOrder.TradeNo)
			require.NotNil(t, lateTopUp)
			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return SetUserInviter(tx, lateBuyer.Id, agent.Id) }))
			preview, err := PreviewCommissionBackfill(lateOrder.TradeNo, 7)
			require.NoError(t, err)
			require.True(t, preview.Eligible, preview.BlockedReason)
			assert.Equal(t, "subscription", preview.OrderType)
			assert.Zero(t, preview.BaseQuota, "subscriptions do not use top-up referral reward bases")
			assert.Empty(t, preview.ReferralRewards, "subscription backfill only creates agent cash commissions")
			require.Len(t, preview.AgentCommissions, 1)
			assert.Equal(t, agent.Id, preview.AgentCommissions[0].UserID)
			assert.EqualValues(t, 500, preview.AgentCommissions[0].AmountCents)
			require.NoError(t, BackfillOrderCommissions(CommissionBackfillRequest{
				TradeNo: lateOrder.TradeNo, PreviewHash: preview.PreviewHash, Reason: "补发订阅现金佣金",
			}, 7))
			var backfilled []AgentCommission
			require.NoError(t, DB.Where("top_up_id = ?", lateTopUp.Id).Find(&backfilled).Error)
			require.Len(t, backfilled, 1)
			assert.EqualValues(t, 500, backfilled[0].AmountCents)
			var referralRewards int64
			require.NoError(t, DB.Model(&ReferralReward{}).Where("top_up_id = ?", lateTopUp.Id).Count(&referralRewards).Error)
			assert.Zero(t, referralRewards)

			balanceBuyer := User{Username: "subscription-balance-buyer", AffCode: "subscription-balance-buyer", InviterId: agent.Id, Quota: 5000, Status: common.UserStatusEnabled}
			require.NoError(t, DB.Create(&balanceBuyer).Error)
			balancePlan := SubscriptionPlan{
				Title: "Balance Subscription", PriceAmount: 1.25, Currency: "CNY",
				DurationUnit: SubscriptionDurationMonth, DurationValue: 1,
				TotalAmount: 1000, Enabled: true,
			}
			require.NoError(t, DB.Create(&balancePlan).Error)
			require.NoError(t, PurchaseSubscriptionWithBalance(balanceBuyer.Id, balancePlan.Id))
			var balanceOrder SubscriptionOrder
			require.NoError(t, DB.Where("user_id = ? AND payment_provider = ?", balanceBuyer.Id, PaymentProviderBalance).First(&balanceOrder).Error)
			assert.Nil(t, GetTopUpByTradeNo(balanceOrder.TradeNo))
			balancePreview, err := PreviewCommissionBackfill(balanceOrder.TradeNo, 7)
			require.NoError(t, err)
			assert.Equal(t, "balance_transfer", balancePreview.BlockedReason)
			assert.False(t, balancePreview.Eligible)
			var balanceCommissionCount int64
			require.NoError(t, DB.Model(&AgentCommission{}).Where("trade_no = ?", balanceOrder.TradeNo).Count(&balanceCommissionCount).Error)
			assert.Zero(t, balanceCommissionCount)

			officialBuyer := User{Username: "subscription-official-buyer", AffCode: "subscription-official-buyer", InviterId: agent.Id, Status: common.UserStatusEnabled}
			require.NoError(t, DB.Create(&officialBuyer).Error)
			officialOrder := OfficialPaymentOrder{
				TradeNo: "subscription-official-cash", UserID: officialBuyer.Id, Provider: PaymentProviderAlipayOfficial,
				ConfigVersion: 1, Kind: "subscription", PlanID: plan.Id, TotalCents: 8888,
				Currency: "CNY", AppID: "test-app", MerchantID: "test-merchant",
				Status: common.TopUpStatusPending, CreatedAt: common.GetTimestamp(), ExpiresAt: common.GetTimestamp() + 3600,
			}
			require.NoError(t, CreateOfficialPaymentOrder(&officialOrder))
			require.NoError(t, CompleteOfficialPayment(OfficialPaymentReceipt{
				Provider: officialOrder.Provider, ConfigVersion: officialOrder.ConfigVersion,
				TradeNo: officialOrder.TradeNo, PlatformTradeNo: "official-platform-trade",
				AppID: officialOrder.AppID, MerchantID: officialOrder.MerchantID,
				Currency: "CNY", TotalCents: officialOrder.TotalCents,
				Payment: &TopUpPayment{Currency: "CNY", PaidAmount: 7700},
			}, ""))
			officialTopUp := GetTopUpByTradeNo(officialOrder.TradeNo)
			require.NotNil(t, officialTopUp)
			require.NotNil(t, officialTopUp.PaidAmountCents)
			assert.EqualValues(t, 7700, *officialTopUp.PaidAmountCents, "commission uses verified payer cash, not checkout total")
			var officialCommissions []AgentCommission
			require.NoError(t, DB.Where("top_up_id = ?", officialTopUp.Id).Find(&officialCommissions).Error)
			require.Len(t, officialCommissions, 1)
			assert.EqualValues(t, 770, officialCommissions[0].AmountCents)
		})
	}
}

func TestSubscriptionCommissionBackfillLegacyReceiptMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupAgentDatabase(t, dialect)
			agent := User{Username: "legacy-subscription-agent", AffCode: "legacy-subscription-agent", Status: common.UserStatusEnabled}
			require.NoError(t, DB.Create(&agent).Error)
			level := AgentLevel{Name: "legacy-subscription-level", RateBPS: 1000, Enabled: true}
			require.NoError(t, SaveAgentLevel(&level, 1))
			require.NoError(t, SaveAgentMember(&AgentMember{UserID: agent.Id, LevelID: level.ID, Enabled: true}, 1))
			buyer := User{Username: "legacy-subscription-buyer", AffCode: "legacy-subscription-buyer", Status: common.UserStatusEnabled}
			require.NoError(t, DB.Create(&buyer).Error)

			stripePayload, err := common.Marshal(map[string]any{"amount_total": "8990", "currency": "cny"})
			require.NoError(t, err)
			creemPayload, err := common.Marshal(map[string]any{"object": map[string]any{"order": map[string]any{"amount_paid": 8990, "currency": "CNY"}}})
			require.NoError(t, err)
			pancakePayload, err := common.Marshal(map[string]any{"data": map[string]any{"amount": "89.90", "currency": "CNY"}})
			require.NoError(t, err)
			cases := []struct {
				provider string
				method   string
				payload  string
				paid     int64
				source   string
			}{
				{provider: PaymentProviderEpay, method: "alipay", payload: common.GetJsonString(map[string]any{"Money": "89.90"}), paid: 8990, source: "subscription_receipt"},
				{provider: PaymentProviderStripe, payload: string(stripePayload), paid: 8990, source: "subscription_receipt"},
				{provider: PaymentProviderCreem, payload: string(creemPayload), paid: 8990, source: "subscription_receipt"},
				{provider: PaymentProviderWaffoPancake, payload: string(pancakePayload), paid: 8990, source: "subscription_receipt"},
				{provider: PaymentProviderEpay, method: "alipay", paid: 9999, source: "legacy_epay"},
			}
			for i, tc := range cases {
				tradeNo := fmt.Sprintf("legacy-subscription-%d", i)
				completedAt := common.GetTimestamp() - int64(i+1)*86400
				subscription := SubscriptionOrder{
					UserId: buyer.Id, Money: 99.99, TradeNo: tradeNo,
					PaymentMethod: tc.method, PaymentProvider: tc.provider,
					Status: common.TopUpStatusSuccess, CreateTime: completedAt - 60,
					CompleteTime: completedAt, ProviderPayload: tc.payload,
				}
				require.NoError(t, DB.Create(&subscription).Error)
				topUp := TopUp{
					UserId: buyer.Id, Money: 99.99, TradeNo: tradeNo,
					PaymentMethod: tc.method, Status: common.TopUpStatusSuccess,
					CreateTime: completedAt - 60, CompleteTime: completedAt,
				}
				require.NoError(t, DB.Create(&topUp).Error)
			}
			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return SetUserInviter(tx, buyer.Id, agent.Id) }))

			for i, tc := range cases {
				tradeNo := fmt.Sprintf("legacy-subscription-%d", i)
				preview, err := PreviewCommissionBackfill(tradeNo, 9)
				require.NoError(t, err)
				require.True(t, preview.Eligible, preview.BlockedReason)
				assert.Equal(t, "subscription", preview.OrderType)
				assert.Equal(t, tc.paid, preview.PaidCents)
				assert.Equal(t, tc.source, preview.PaidSource)
				assert.Empty(t, preview.ReferralRewards)
				require.Len(t, preview.AgentCommissions, 1)
				assert.EqualValues(t, tc.paid/10, preview.AgentCommissions[0].AmountCents)
			}

			foreignPayload, err := common.Marshal(map[string]any{"amount_total": "8990", "currency": "usd"})
			require.NoError(t, err)
			foreign := SubscriptionOrder{
				UserId: buyer.Id, Money: 99.99, TradeNo: "legacy-subscription-foreign",
				PaymentProvider: PaymentProviderStripe, Status: common.TopUpStatusSuccess,
				CompleteTime: common.GetTimestamp(), ProviderPayload: string(foreignPayload),
			}
			require.NoError(t, DB.Create(&foreign).Error)
			foreignTopUp := TopUp{UserId: buyer.Id, Money: 99.99, TradeNo: foreign.TradeNo, Status: common.TopUpStatusSuccess, CompleteTime: foreign.CompleteTime}
			require.NoError(t, DB.Create(&foreignTopUp).Error)
			foreignPreview, err := PreviewCommissionBackfill(foreign.TradeNo, 9)
			require.NoError(t, err)
			assert.Equal(t, "unverified_cny_payment", foreignPreview.BlockedReason)
			assert.False(t, foreignPreview.Eligible)

			invoiceCents := int64(9999)
			official := SubscriptionOrder{
				UserId: buyer.Id, Money: 99.99, TradeNo: "legacy-subscription-official",
				PaymentProvider: PaymentProviderAlipayOfficial, Status: common.TopUpStatusSuccess,
				CompleteTime: common.GetTimestamp(),
			}
			require.NoError(t, DB.Create(&official).Error)
			invoiceOnlyTopUp := TopUp{
				UserId: buyer.Id, Money: 99.99, TradeNo: official.TradeNo, Status: common.TopUpStatusSuccess,
				CompleteTime: official.CompleteTime, InvoiceAmountCents: &invoiceCents,
			}
			require.NoError(t, DB.Create(&invoiceOnlyTopUp).Error)
			invoiceOnlyPreview, err := PreviewCommissionBackfill(official.TradeNo, 9)
			require.NoError(t, err)
			assert.Equal(t, "unverified_cny_payment", invoiceOnlyPreview.BlockedReason, "invoice total must not be treated as actual payer cash")
		})
	}
}

func TestCommissionBackfillLegacyUpgrade(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, true)
			oldAgent := setting.GetAgentSetting()
			t.Cleanup(func() { require.NoError(t, setting.UpdateAgentSetting(common.GetJsonString(oldAgent))) })
			require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":0,"minimum_withdrawal_cents":10000,"withdrawal_fee_bps":0,"balance_transfer_rate_bps":11000}`))
			require.NoError(t, setting.UpdateReferralSetting(`{"enabled":true,"level1_percent":3,"level2_percent":2,"delay_days":0}`))
			referralUsers(t)
			require.NoError(t, DB.Model(&User{}).Where("id = ?", 3).Updates(map[string]any{"inviter_id": 0, "quota": 765432}).Error)
			legacy := releasedReferralTopUp{UserId: 3, Amount: 999, Money: 100, TradeNo: "backfill-legacy", PaymentMethod: "alipay", Status: common.TopUpStatusSuccess, CompleteTime: 100}
			require.NoError(t, DB.Create(&legacy).Error)
			for range 2 {
				require.NoError(t, migrateDB())
			}
			operation_setting.Price = 2
			operation_setting.GetPaymentSetting().AmountDiscount = map[int]float64{100: 0.5}
			for i, rate := range []int{3000, 1000} {
				level := AgentLevel{Name: fmt.Sprintf("backfill-level-%d", i), RateBPS: rate, Enabled: true}
				require.NoError(t, SaveAgentLevel(&level, 1))
				require.NoError(t, SaveAgentMember(&AgentMember{UserID: i + 1, LevelID: level.ID, Enabled: true}, 1))
			}
			before, err := PreviewCommissionBackfill(legacy.TradeNo, 1)
			require.NoError(t, err)
			assert.Equal(t, "no_rewards", before.BlockedReason)
			require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return SetUserInviter(tx, 3, 2) }))
			preview, err := PreviewCommissionBackfill(legacy.TradeNo, 1)
			require.NoError(t, err)
			require.True(t, preview.Eligible, preview.BlockedReason)
			assert.Equal(t, "legacy_epay", preview.PaidSource)
			assert.Equal(t, "current_base_price", preview.BaseSource)
			assert.Equal(t, "2", preview.BasePrice)
			assert.Equal(t, 50000, preview.BaseQuota, "derive from actual Money and today's base price without discounts")
			assert.Equal(t, 1500, preview.ReferralRewards[0].Quota)
			assert.Equal(t, 1000, preview.ReferralRewards[1].Quota)
			assert.EqualValues(t, 1000, preview.AgentCommissions[0].AmountCents)
			assert.EqualValues(t, 2000, preview.AgentCommissions[1].AmountCents)
			request := CommissionBackfillRequest{TradeNo: legacy.TradeNo, PreviewHash: preview.PreviewHash, Reason: "历史订单补发"}
			require.NoError(t, BackfillOrderCommissions(request, 1))
			var buyer, parent, root User
			require.NoError(t, DB.First(&buyer, 3).Error)
			require.NoError(t, DB.First(&parent, 2).Error)
			require.NoError(t, DB.First(&root, 1).Error)
			assert.Equal(t, 765432, buyer.Quota)
			assert.Equal(t, 1500, parent.AffQuota)
			assert.Equal(t, 1100, root.AffQuota)
			var order TopUp
			require.NoError(t, DB.First(&order, legacy.Id).Error)
			assert.Nil(t, order.ReferralBaseQuota, "reconstruction is stored only in the backfill, not as a historical receipt")
			assert.Nil(t, order.PaidAmountCents)
			for range 2 {
				require.NoError(t, migrateDB())
			}
			recorder := &migrationSQLRecorder{}
			require.NoError(t, DB.Session(&gorm.Session{Logger: recorder}).AutoMigrate(&AgentCommissionBackfill{}))
			assert.Empty(t, recorder.schemaMutations(), "restarts must not repeat backfill DDL")
			duplicate := AgentCommissionBackfill{TopUpID: order.Id, TradeNo: order.TradeNo}
			assert.Error(t, DB.Create(&duplicate).Error, "order-level uniqueness survives restart")
			var count int64
			require.NoError(t, DB.Model(&AgentCommissionBackfill{}).Count(&count).Error)
			assert.EqualValues(t, 1, count)
			require.NoError(t, BackfillOrderCommissions(request, 1))
		})
	}
}

func TestCommissionBackfillEligibilityAndStalePreview(t *testing.T) {
	setupAgentDatabase(t, "sqlite")
	buyer, ids := agentTestTeam(t, 61, []int{3000})
	base, paid := 100000, int64(10000)
	for i, tc := range []struct {
		name    string
		change  func(*TopUp)
		prepare func(TopUp)
		blocked string
	}{
		{name: "pending", change: func(o *TopUp) { o.Status = common.TopUpStatusPending }, blocked: "order_not_success"},
		{name: "gift", change: func(o *TopUp) { o.IsGift = true }, blocked: "gift"},
		{name: "balance", change: func(o *TopUp) { o.PaymentProvider = PaymentProviderBalance }, blocked: "balance_transfer"},
		{name: "foreign", change: func(o *TopUp) { o.PaymentCurrency = "USD" }, blocked: "unverified_cny_payment"},
		{name: "unverified", change: func(o *TopUp) { o.PaymentProvider = PaymentProviderCreem; o.PaidAmountCents = nil }, blocked: "unverified_cny_payment"},
		{name: "explicit-zero", change: func(o *TopUp) { v := int64(0); o.PaidAmountCents = &v }, blocked: "unverified_cny_payment"},
		{name: "zero-base", change: func(o *TopUp) { v := 0; o.ReferralBaseQuota = &v }, blocked: "invalid_base"},
		{name: "cancelled-referral", prepare: func(o TopUp) {
			require.NoError(t, DB.Create(&ReferralReward{TopUpID: o.Id, UserID: ids[0], Level: 1, Status: ReferralRewardCancelled}).Error)
		}, blocked: "already_rewarded"},
		{name: "zero-agent", prepare: func(o TopUp) {
			require.NoError(t, DB.Create(&AgentCommission{TopUpID: o.Id, UserID: ids[0], Status: "reversed"}).Error)
		}, blocked: "already_rewarded"},
		{name: "reversal", prepare: func(o TopUp) { require.NoError(t, DB.Create(&AgentCommissionReversal{TopUpID: o.Id}).Error) }, blocked: "already_reversed"},
		{name: "unverified-modern-epay", change: func(o *TopUp) { o.PaymentCurrency = ""; o.PaidAmountCents = nil }, prepare: func(o TopUp) {
			require.NoError(t, DB.Create(&AgentOrderSnapshot{TopUpID: o.Id, Reason: "unverified_paid_amount"}).Error)
		}, blocked: "unverified_cny_payment"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			o := TopUp{UserId: buyer, Amount: 100, Money: 100, TradeNo: fmt.Sprintf("backfill-blocked-%d", i), PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusSuccess, CompleteTime: 100, ReferralBaseQuota: &base, PaymentCurrency: "CNY", PaidAmountCents: &paid}
			if tc.change != nil {
				tc.change(&o)
			}
			require.NoError(t, DB.Create(&o).Error)
			if tc.prepare != nil {
				tc.prepare(o)
			}
			p, err := PreviewCommissionBackfill(o.TradeNo, 1)
			require.NoError(t, err)
			assert.False(t, p.Eligible)
			assert.Equal(t, tc.blocked, p.BlockedReason)
			assert.Empty(t, p.PreviewHash)
			assert.Error(t, BackfillOrderCommissions(CommissionBackfillRequest{TradeNo: o.TradeNo, PreviewHash: strings.Repeat("a", 64), Reason: "blocked"}, 1))
		})
	}
	order := TopUp{UserId: buyer, TradeNo: "backfill-stale", PaymentProvider: PaymentProviderEpay, Status: common.TopUpStatusSuccess, CompleteTime: 100, ReferralBaseQuota: &base, PaymentCurrency: "CNY", PaidAmountCents: &paid}
	require.NoError(t, DB.Create(&order).Error)
	p, err := PreviewCommissionBackfill(order.TradeNo, 1)
	require.NoError(t, err)
	require.True(t, p.Eligible)
	request := CommissionBackfillRequest{TradeNo: order.TradeNo, PreviewHash: p.PreviewHash, Reason: "stale check"}
	assert.Error(t, BackfillOrderCommissions(request, 2), "preview is actor-bound")
	require.NoError(t, setting.UpdateReferralSetting(`{"enabled":false,"level1_percent":3,"level2_percent":2,"delay_days":3}`))
	assert.Error(t, BackfillOrderCommissions(request, 1), "configuration changes invalidate preview")
	p, err = PreviewCommissionBackfill(order.TradeNo, 1)
	require.NoError(t, err)
	assert.Empty(t, p.ReferralRewards)
	assert.EqualValues(t, 3000, p.AgentCommissions[0].AmountCents)
	request.PreviewHash = p.PreviewHash
	require.NoError(t, DB.Transaction(func(tx *gorm.DB) error { return SetUserInviter(tx, buyer, ids[0]) }))
	assert.Error(t, BackfillOrderCommissions(request, 1), "relationship changes invalidate preview")
	p, err = PreviewCommissionBackfill(order.TradeNo, 1)
	require.NoError(t, err)
	operation_setting.GetPaymentSetting().ComplianceConfirmed = false
	request.PreviewHash = p.PreviewHash
	assert.Error(t, BackfillOrderCommissions(request, 1), "payment compliance remains enforced")
	var count int64
	require.NoError(t, DB.Model(&AgentCommissionBackfill{}).Count(&count).Error)
	assert.Zero(t, count)

	// Official Alipay AI Web orders are eligible and read-only previews never acquire write locks.
	operation_setting.GetPaymentSetting().ComplianceConfirmed = true
	aiWebOrder := TopUp{UserId: buyer, TradeNo: "backfill-alipay-ai-web", PaymentProvider: PaymentProviderAlipayAIWeb, Status: common.TopUpStatusSuccess, CompleteTime: 100, ReferralBaseQuota: &base, PaymentCurrency: "CNY", PaidAmountCents: &paid}
	require.NoError(t, DB.Create(&aiWebOrder).Error)
	recorder := &migrationSQLRecorder{}
	previousLogger := DB.Logger
	DB.Logger = recorder
	t.Cleanup(func() { DB.Logger = previousLogger })
	aiWebPreview, err := PreviewCommissionBackfill(aiWebOrder.TradeNo, 1)
	DB.Logger = previousLogger
	require.NoError(t, err)
	require.True(t, aiWebPreview.Eligible, aiWebPreview.BlockedReason)
	assert.Equal(t, "verified_payment", aiWebPreview.PaidSource)
	for _, stmt := range recorder.statements {
		upper := strings.ToUpper(strings.TrimSpace(stmt))
		assert.False(t, strings.HasPrefix(upper, "INSERT") || strings.HasPrefix(upper, "UPDATE") || strings.HasPrefix(upper, "DELETE") || strings.Contains(upper, "FOR UPDATE"), "preview must stay read-only: %s", stmt)
	}
	require.NoError(t, BackfillOrderCommissions(CommissionBackfillRequest{TradeNo: aiWebOrder.TradeNo, PreviewHash: aiWebPreview.PreviewHash, Reason: "Alipay AI web backfill"}, 1))

	// Legacy official payment orders without PaidAmountCents fall back to OfficialPaymentOrder CNY receipts.
	legacyOfficialOrder := TopUp{UserId: buyer, TradeNo: "OP-legacy-official", PaymentMethod: PaymentProviderAlipayOfficial, PaymentProvider: PaymentProviderAlipayOfficial, Status: common.TopUpStatusSuccess, CompleteTime: 100, ReferralBaseQuota: &base}
	require.NoError(t, DB.Create(&legacyOfficialOrder).Error)
	require.NoError(t, DB.Create(&OfficialPaymentOrder{TradeNo: legacyOfficialOrder.TradeNo, UserID: buyer, Kind: "topup", Provider: PaymentProviderAlipayOfficial, Currency: "CNY", TotalCents: paid, Status: common.TopUpStatusSuccess}).Error)
	legacyOfficialPreview, err := PreviewCommissionBackfill(legacyOfficialOrder.TradeNo, 1)
	require.NoError(t, err)
	require.True(t, legacyOfficialPreview.Eligible, legacyOfficialPreview.BlockedReason)
	assert.Equal(t, paid, legacyOfficialPreview.PaidCents)
	assert.Equal(t, "verified_payment", legacyOfficialPreview.PaidSource)
	require.NoError(t, BackfillOrderCommissions(CommissionBackfillRequest{TradeNo: legacyOfficialOrder.TradeNo, PreviewHash: legacyOfficialPreview.PreviewHash, Reason: "Legacy official backfill"}, 1))

	// Blocked previews still expose the user's invitation path for diagnostics.
	blockedOfficial := TopUp{UserId: buyer, TradeNo: "OP-blocked-official", PaymentMethod: PaymentProviderAlipayOfficial, PaymentProvider: PaymentProviderAlipayOfficial, Status: common.TopUpStatusSuccess, CompleteTime: 100, ReferralBaseQuota: &base}
	require.NoError(t, DB.Create(&blockedOfficial).Error)
	require.NoError(t, DB.Create(&AgentOrderSnapshot{TopUpID: blockedOfficial.Id, Reason: "unverified_paid_amount"}).Error)
	blockedPreview, err := PreviewCommissionBackfill(blockedOfficial.TradeNo, 1)
	require.NoError(t, err)
	assert.False(t, blockedPreview.Eligible)
	assert.Equal(t, "unverified_cny_payment", blockedPreview.BlockedReason)
	assert.NotEmpty(t, blockedPreview.Path)
}
