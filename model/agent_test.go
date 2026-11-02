package model

import (
	"context"
	"fmt"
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
	require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":100,"withdrawal_fee_bps":0}`))
	require.NoError(t, setting.UpdateReferralSetting(`{"enabled":true,"level1_percent":3,"level2_percent":2,"delay_days":3}`))
	t.Setenv("CRYPTO_SECRET", "agent-durable-test-key")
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
				{[]int{3000}, []int64{2500}},
				{[]int{3000, 1000}, []int64{1500, 500}},
				{[]int{3000, 2000, 1000}, []int64{500, 500, 500}},
				{[]int{3000, 1000, 4000}, []int64{0, 0, 3500}},
				{[]int{3000, 3000}, []int64{0, 2500}},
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
					assert.EqualValues(t, 500, c.ReferralDeductionCents)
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
			assert.EqualValues(t, 2500, overlap.AmountCents)
			var reward ReferralReward
			require.NoError(t, DB.Where("top_up_id = ? AND user_id = ?", order.Id, buyerUser.InviterId).First(&reward).Error)
			assert.Equal(t, 3000, reward.Quota)
			// Only one parent: no phantom second-level deduction.
			direct := User{Username: "agent-direct", AffCode: "agent-direct", InviterId: ids[0], Status: common.UserStatusEnabled}
			require.NoError(t, DB.Create(&direct).Error)
			directOrder := agentTestTopUp(t, direct.Id, "agent-missing-second", 10000)
			overlap = AgentCommission{}
			require.NoError(t, DB.Where("top_up_id = ?", directOrder.Id).First(&overlap).Error)
			assert.EqualValues(t, 2700, overlap.AmountCents)
			assert.EqualValues(t, 300, overlap.ReferralDeductionCents)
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
	return AgentBalanceTransferRequest{AmountCents: cents, Quota: quote.Quota, BasePrice: quote.BasePrice, QuotaPerUnit: quote.QuotaPerUnit, RequestKey: key}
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
