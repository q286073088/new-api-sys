package model

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"math"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// Dates on planned rewards are intentionally zero. Both waiting periods start
// at confirmation, while the signed preview freezes the calculation inputs.
type CommissionBackfillPreview struct {
	OrderType         string                   `json:"order_type"`
	TopUpID           int                      `json:"top_up_id"`
	TradeNo           string                   `json:"trade_no"`
	UserID            int                      `json:"user_id"`
	Username          string                   `json:"username"`
	OrderStatus       string                   `json:"order_status"`
	CompleteTime      int64                    `json:"complete_time"`
	PaidCents         int64                    `json:"paid_cents"`
	Currency          string                   `json:"currency"`
	PaidSource        string                   `json:"paid_source"`
	BaseQuota         int                      `json:"base_quota"`
	BaseSource        string                   `json:"base_source"`
	BasePrice         string                   `json:"base_price"`
	QuotaPerUnit      string                   `json:"quota_per_unit"`
	ReferralEnabled   bool                     `json:"referral_enabled"`
	AgentEnabled      bool                     `json:"agent_enabled"`
	ReferralDelayDays int                      `json:"referral_delay_days"`
	AgentDelayDays    int                      `json:"agent_delay_days"`
	Path              []agentPathNode          `json:"path"`
	ReferralRewards   []ReferralReward         `json:"referral_rewards"`
	AgentCommissions  []AgentCommission        `json:"agent_commissions"`
	Eligible          bool                     `json:"eligible"`
	BlockedReason     string                   `json:"blocked_reason"`
	PreviewHash       string                   `json:"preview_hash"`
	Backfill          *AgentCommissionBackfill `json:"backfill"`
}

type CommissionBackfillRequest struct {
	TradeNo     string `json:"trade_no"`
	PreviewHash string `json:"preview_hash"`
	Reason      string `json:"reason"`
}

func PreviewCommissionBackfill(tradeNo string, actorID int) (*CommissionBackfillPreview, error) {
	tradeNo = strings.TrimSpace(tradeNo)
	if tradeNo == "" || len(tradeNo) > 255 || actorID <= 0 {
		return nil, AgentError("请填写有效的充值订单号")
	}
	var preview *CommissionBackfillPreview
	err := DB.Transaction(func(tx *gorm.DB) error {
		var err error
		var order TopUp
		if err := tx.Where("trade_no = ?", tradeNo).First(&order).Error; err != nil {
			if !errors.Is(err, gorm.ErrRecordNotFound) {
				return err
			}
			var subscription SubscriptionOrder
			if subscriptionErr := tx.Where("trade_no = ?", tradeNo).First(&subscription).Error; subscriptionErr != nil {
				if errors.Is(subscriptionErr, gorm.ErrRecordNotFound) {
					return err
				}
				return subscriptionErr
			}
			preview, err = subscriptionBackfillWithoutTopUp(tx, &subscription)
			return err
		}
		preview, err = commissionBackfillPreview(tx, &order, actorID)
		return err
	})
	return preview, err
}

func subscriptionBackfillWithoutTopUp(tx *gorm.DB, order *SubscriptionOrder) (*CommissionBackfillPreview, error) {
	referral, agents := setting.GetReferralSetting(), setting.GetAgentSetting()
	provider := order.PaymentProvider
	if provider == "" {
		provider = order.PaymentMethod
	}
	p := &CommissionBackfillPreview{
		OrderType: "subscription", TradeNo: order.TradeNo, UserID: order.UserId,
		OrderStatus: order.Status, CompleteTime: order.CompleteTime,
		ReferralEnabled: referral.Enabled, AgentEnabled: agents.Enabled,
		ReferralDelayDays: referral.DelayDays, AgentDelayDays: agents.DelayDays,
		Path: []agentPathNode{}, ReferralRewards: []ReferralReward{}, AgentCommissions: []AgentCommission{},
	}
	var source User
	if err := tx.Select("id", "username").First(&source, order.UserId).Error; err != nil {
		return nil, err
	}
	p.Username = source.Username
	switch {
	case order.Status != common.TopUpStatusSuccess:
		p.BlockedReason = "order_not_success"
	case provider == PaymentProviderBalance:
		p.BlockedReason = "balance_transfer"
	default:
		p.BlockedReason = "missing_topup_snapshot"
	}
	return p, nil
}

func subscriptionReceiptPayment(order *SubscriptionOrder) (string, int64, string) {
	provider := order.PaymentProvider
	if provider == "" {
		provider = order.PaymentMethod
	}
	switch provider {
	case PaymentProviderEpay, "alipay", "wxpay", "qqpay":
		var receipt struct {
			Money string `json:"money"`
		}
		if order.ProviderPayload != "" && common.UnmarshalJsonStr(order.ProviderPayload, &receipt) == nil && receipt.Money != "" {
			payment, err := VerifiedTopUpPayment("CNY", receipt.Money)
			if err == nil {
				return "CNY", payment.PaidAmount, "subscription_receipt"
			}
			return "CNY", 0, ""
		}
		if order.ProviderPayload != "" {
			return "CNY", 0, ""
		}
		if !math.IsNaN(order.Money) && !math.IsInf(order.Money, 0) {
			amount := decimal.NewFromFloat(order.Money)
			if amount.IsPositive() && amount.Equal(amount.Truncate(2)) && amount.LessThanOrEqual(decimal.NewFromInt(MaxAgentCents).Div(decimal.NewFromInt(100))) {
				return "CNY", amount.Mul(decimal.NewFromInt(100)).IntPart(), "legacy_epay"
			}
		}
	case PaymentProviderStripe:
		var receipt struct {
			AmountTotal string `json:"amount_total"`
			Currency    string `json:"currency"`
		}
		if common.UnmarshalJsonStr(order.ProviderPayload, &receipt) == nil {
			currency := strings.ToUpper(strings.TrimSpace(receipt.Currency))
			amount, err := strconv.ParseInt(receipt.AmountTotal, 10, 64)
			if currency == "CNY" && err == nil && amount >= 0 {
				return currency, amount, "subscription_receipt"
			}
			return currency, 0, ""
		}
	case PaymentProviderCreem:
		var receipt struct {
			Object struct {
				Order struct {
					AmountPaid int64  `json:"amount_paid"`
					Currency   string `json:"currency"`
				} `json:"order"`
			} `json:"object"`
		}
		if common.UnmarshalJsonStr(order.ProviderPayload, &receipt) == nil {
			currency := strings.ToUpper(strings.TrimSpace(receipt.Object.Order.Currency))
			if currency == "CNY" && receipt.Object.Order.AmountPaid >= 0 {
				return currency, receipt.Object.Order.AmountPaid, "subscription_receipt"
			}
			return currency, 0, ""
		}
	case PaymentProviderWaffoPancake:
		var receipt struct {
			Data struct {
				Currency string `json:"currency"`
				Amount   string `json:"amount"`
			} `json:"data"`
		}
		if common.UnmarshalJsonStr(order.ProviderPayload, &receipt) == nil {
			currency := strings.ToUpper(strings.TrimSpace(receipt.Data.Currency))
			payment, err := VerifiedTopUpPayment(currency, receipt.Data.Amount)
			if err == nil && currency == "CNY" {
				return currency, payment.PaidAmount, "subscription_receipt"
			}
			return currency, 0, ""
		}
	}
	return "", 0, ""
}

func commissionBackfillPreview(tx *gorm.DB, order *TopUp, actorID int) (*CommissionBackfillPreview, error) {
	referral, agents := setting.GetReferralSetting(), setting.GetAgentSetting()
	p := &CommissionBackfillPreview{
		OrderType: "topup", TopUpID: order.Id, TradeNo: order.TradeNo, UserID: order.UserId,
		OrderStatus: order.Status, CompleteTime: order.CompleteTime,
		ReferralEnabled: referral.Enabled, AgentEnabled: agents.Enabled,
		ReferralDelayDays: referral.DelayDays, AgentDelayDays: agents.DelayDays,
		Path: []agentPathNode{}, ReferralRewards: []ReferralReward{}, AgentCommissions: []AgentCommission{},
	}
	var existing AgentCommissionBackfill
	if err := tx.Where("top_up_id = ?", order.Id).First(&existing).Error; err == nil {
		if err := common.UnmarshalJsonStr(string(existing.Snapshot), p); err != nil {
			return nil, err
		}
		records := []AgentCommissionBackfill{existing}
		if err := PopulateCommissionBackfillActors(tx, records); err != nil {
			return nil, err
		}
		existing = records[0]
		p.Eligible, p.BlockedReason, p.PreviewHash, p.Backfill = false, "already_backfilled", "", &existing
		return p, nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	var subscriptionOrder *SubscriptionOrder
	var subscription SubscriptionOrder
	if err := tx.Where("trade_no = ?", order.TradeNo).First(&subscription).Error; err == nil {
		if subscription.UserId != order.UserId {
			p.BlockedReason = "order_mismatch"
			return p, nil
		}
		subscriptionOrder = &subscription
		p.OrderType = "subscription"
		p.OrderStatus = subscription.Status
		p.CompleteTime = subscription.CompleteTime
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	var source User
	if err := tx.Select("id", "username").First(&source, order.UserId).Error; err != nil {
		return nil, err
	}
	p.Username = source.Username
	if path, pathErr := agentInvitationPath(tx, order.UserId); pathErr == nil {
		p.Path = path
	}
	provider := order.PaymentProvider
	if subscriptionOrder != nil {
		provider = subscriptionOrder.PaymentProvider
		if provider == "" {
			provider = subscriptionOrder.PaymentMethod
		}
	} else if provider == "" {
		provider = order.PaymentMethod
	}
	switch {
	case order.Status != common.TopUpStatusSuccess || subscriptionOrder != nil && subscriptionOrder.Status != common.TopUpStatusSuccess:
		p.BlockedReason = "order_not_success"
	case order.IsGift:
		p.BlockedReason = "gift"
	case provider == PaymentProviderBalance:
		p.BlockedReason = "balance_transfer"
	case !operation_setting.IsPaymentComplianceConfirmed():
		p.BlockedReason = "payment_compliance_disabled"
	}
	if p.BlockedReason != "" {
		return p, nil
	}
	var count int64
	switch provider {
	case PaymentProviderEpay, PaymentProviderAdmin, PaymentProviderStripe, PaymentProviderCreem,
		PaymentProviderWaffo, PaymentProviderWaffoPancake, PaymentProviderAlipayOfficial, PaymentProviderAlipayAIWeb, PaymentProviderWechatOfficial:
	default:
		if order.PaymentProvider != "" || (provider != "alipay" && provider != "wxpay" && provider != "qqpay") {
			p.BlockedReason = "unsupported_order"
			return p, nil
		}
	}
	var reversedCount int64
	if err := tx.Model(&AgentCommissionReversal{}).Where("top_up_id = ?", order.Id).Count(&reversedCount).Error; err != nil {
		return nil, err
	}
	if reversedCount > 0 {
		p.BlockedReason = "already_reversed"
		return p, nil
	}
	for _, entity := range []any{&ReferralReward{}, &AgentCommission{}} {
		if err := tx.Model(entity).Where("top_up_id = ?", order.Id).Count(&count).Error; err != nil {
			return nil, err
		}
		if count > 0 {
			p.BlockedReason = "already_rewarded"
			return p, nil
		}
	}
	// Exact CNY cash receipts qualify. Subscription receipts are reconstructed
	// only from their verified provider payload when no payment snapshot exists.
	currency := strings.ToUpper(strings.TrimSpace(order.PaymentCurrency))
	if subscriptionOrder != nil {
		if currency == "CNY" && order.PaidAmountCents != nil {
			p.PaidCents, p.PaidSource = *order.PaidAmountCents, "verified_payment"
		} else if currency == "" && order.PaidAmountCents == nil {
			if err := tx.Model(&AgentOrderSnapshot{}).Where("top_up_id = ?", order.Id).Count(&count).Error; err != nil {
				return nil, err
			}
			if count == 0 {
				currency, p.PaidCents, p.PaidSource = subscriptionReceiptPayment(subscriptionOrder)
			}
		}
	} else if currency == "CNY" && order.PaidAmountCents != nil {
		p.PaidCents, p.PaidSource = *order.PaidAmountCents, "verified_payment"
	} else if (currency == "" || currency == "CNY") && provider == PaymentProviderAdmin && order.PaidAmountCents == nil && order.InvoiceAmountCents != nil {
		p.PaidCents, p.PaidSource = *order.InvoiceAmountCents, "manual_receipt"
		currency = "CNY"
	} else if currency == "" && order.PaidAmountCents == nil && (order.PaymentProvider == PaymentProviderEpay || order.PaymentProvider == "" && (provider == "alipay" || provider == "wxpay" || provider == "qqpay")) {
		if err := tx.Model(&AgentOrderSnapshot{}).Where("top_up_id = ?", order.Id).Count(&count).Error; err != nil {
			return nil, err
		}
		if count == 0 && !math.IsNaN(order.Money) && !math.IsInf(order.Money, 0) {
			amount := decimal.NewFromFloat(order.Money)
			if amount.IsPositive() && amount.Equal(amount.Truncate(2)) && amount.LessThanOrEqual(decimal.NewFromInt(MaxAgentCents).Div(decimal.NewFromInt(100))) {
				p.PaidCents, p.PaidSource, currency = amount.Mul(decimal.NewFromInt(100)).IntPart(), "legacy_epay", "CNY"
			}
		}
	} else if currency == "" && order.PaidAmountCents == nil && IsOfficialPaymentProvider(provider) {
		if err := tx.Model(&AgentOrderSnapshot{}).Where("top_up_id = ?", order.Id).Count(&count).Error; err != nil {
			return nil, err
		}
		if count == 0 {
			var official OfficialPaymentOrder
			err := tx.Where("trade_no = ? AND provider = ? AND kind = ? AND status = ?", order.TradeNo, provider, "topup", common.TopUpStatusSuccess).First(&official).Error
			if err == nil {
				if strings.EqualFold(strings.TrimSpace(official.Currency), "CNY") && official.TotalCents > 0 && official.TotalCents <= MaxAgentCents {
					p.PaidCents, p.PaidSource, currency = official.TotalCents, "verified_payment", "CNY"
				}
			} else if !errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, err
			} else if order.InvoiceAmountCents != nil && *order.InvoiceAmountCents > 0 && *order.InvoiceAmountCents <= MaxAgentCents {
				p.PaidCents, p.PaidSource, currency = *order.InvoiceAmountCents, "verified_payment", "CNY"
			}
		}
	}
	p.Currency = currency
	if currency != "CNY" || p.PaidCents <= 0 || p.PaidCents > MaxAgentCents {
		p.BlockedReason = "unverified_cny_payment"
		return p, nil
	}
	p.Currency = "CNY"
	if subscriptionOrder == nil && order.ReferralBaseQuota != nil {
		p.BaseQuota, p.BaseSource = *order.ReferralBaseQuota, "order_snapshot"
	} else if subscriptionOrder == nil {
		// Referral bases use only the recharge price, never the agent cash multiplier.
		quote, err := quoteAgentCashConversion(p.PaidCents, setting.AgentBalanceTransferDefaultRateBPS)
		if err != nil {
			p.BlockedReason = "invalid_base"
			return p, nil
		}
		p.BaseQuota, p.BaseSource = quote.Quota, "current_base_price"
		p.BasePrice, p.QuotaPerUnit = quote.BasePrice, quote.QuotaPerUnit
	}
	if subscriptionOrder == nil && (p.BaseQuota <= 0 || p.BaseQuota > common.MaxWalletQuota) {
		p.BlockedReason = "invalid_base"
		return p, nil
	}
	path, err := agentInvitationPath(tx, order.UserId)
	if err != nil {
		return nil, err
	}
	p.Path = path
	if subscriptionOrder == nil && referral.Enabled {
		for i, rate := range []float64{referral.Level1Percent, referral.Level2Percent} {
			if i >= len(path) {
				break
			}
			quota, err := common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(int64(p.BaseQuota)).Mul(decimal.NewFromFloat(rate)).Div(decimal.NewFromInt(100)).Truncate(0))
			if err != nil {
				return nil, err
			}
			if quota <= 0 {
				continue
			}
			directID := order.UserId
			if i > 0 {
				directID = path[i-1].UserID
			}
			p.ReferralRewards = append(p.ReferralRewards, ReferralReward{TopUpID: order.Id, UserID: path[i].UserID, InviteeID: order.UserId, DirectInviteeID: directID, Level: i + 1, BaseQuota: p.BaseQuota, Rate: rate, Quota: quota, Status: ReferralRewardPending})
		}
	}
	if agents.Enabled {
		p.AgentCommissions = planAgentCommissions(order, path, p.PaidCents)
	}
	positive := len(p.ReferralRewards) > 0
	for _, commission := range p.AgentCommissions {
		positive = positive || commission.AmountCents > 0
	}
	if !positive {
		p.BlockedReason = "no_rewards"
		return p, nil
	}
	p.Eligible = true
	// Bind every order field, calculation setting, and recipient to this actor.
	// Recalculation at confirmation rejects changed relationships or settings.
	payload, err := common.Marshal(struct {
		Order        *TopUp
		Subscription *SubscriptionOrder
		Preview      *CommissionBackfillPreview
		Referral     setting.ReferralSetting
		Agents       setting.AgentSetting
		ActorID      int
	}{order, subscriptionOrder, p, referral, agents, actorID})
	if err != nil {
		return nil, err
	}
	signature := hmac.New(sha256.New, []byte(common.CryptoSecret))
	signature.Write([]byte("commission-backfill-v1:"))
	signature.Write(payload)
	p.PreviewHash = hex.EncodeToString(signature.Sum(nil))
	return p, nil
}

// BackfillOrderCommissions never calls a recharge/credit entry point or updates
// the original TopUp. Only new reward rows and their own settlement are written.
func BackfillOrderCommissions(request CommissionBackfillRequest, actorID int) error {
	request.TradeNo, request.Reason = strings.TrimSpace(request.TradeNo), strings.TrimSpace(request.Reason)
	if request.TradeNo == "" || len(request.TradeNo) > 255 || len(request.PreviewHash) != 64 || request.Reason == "" || len(request.Reason) > 500 || actorID <= 0 {
		return AgentError("请先预览订单并填写补发原因")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var order TopUp
		if err := lockForUpdate(tx).Where("trade_no = ?", request.TradeNo).First(&order).Error; err != nil {
			return err
		}
		if err := lockAgentFinance(tx); err != nil {
			return err
		}
		var existing AgentCommissionBackfill
		if err := tx.Where("top_up_id = ?", order.Id).First(&existing).Error; err == nil {
			if existing.ActorID == actorID && hmac.Equal([]byte(existing.PreviewHash), []byte(request.PreviewHash)) && existing.Reason == request.Reason {
				return nil
			}
			return AgentError("该订单已补发佣金，请查看补发记录")
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		p, err := commissionBackfillPreview(tx, &order, actorID)
		if err != nil {
			return err
		}
		if !p.Eligible || !hmac.Equal([]byte(p.PreviewHash), []byte(request.PreviewHash)) {
			return AgentError("订单或返佣条件已变更，请重新预览")
		}
		encoded, err := common.Marshal(p)
		if err != nil {
			return err
		}
		now := common.GetTimestamp()
		record := AgentCommissionBackfill{TopUpID: order.Id, TradeNo: order.TradeNo, ActorID: actorID, Reason: request.Reason, PreviewHash: p.PreviewHash, Snapshot: LongText(encoded), CreatedAt: now}
		if err := tx.Create(&record).Error; err != nil {
			return err
		}
		for _, reward := range p.ReferralRewards {
			reward.CreatedAt, reward.AvailableAt = now, now+int64(p.ReferralDelayDays)*86400
			if err := tx.Create(&reward).Error; err != nil {
				return err
			}
			if p.ReferralDelayDays == 0 {
				if _, err := settleReferralReward(tx, &reward, now); err != nil {
					return err
				}
			}
		}
		pathSnapshot, err := common.Marshal(p.Path)
		if err != nil {
			return err
		}
		for _, commission := range p.AgentCommissions {
			commission.PathSnapshot = string(pathSnapshot)
			commission.CreatedAt, commission.AvailableAt = now, now+int64(p.AgentDelayDays)*86400
			if err := tx.Create(&commission).Error; err != nil {
				return err
			}
			if p.AgentDelayDays == 0 {
				if err := settleAgentCommission(tx, &commission, now); err != nil {
					return err
				}
			}
		}
		return agentOperation(tx, "commission_backfill", order.Id, actorID, common.GetJsonString(map[string]any{"backfill_id": record.ID, "reason": request.Reason, "preview_hash": p.PreviewHash}))
	})
}

// PopulateCommissionBackfillActors 批量填充补发记录的操作人用户名。
func PopulateCommissionBackfillActors(tx *gorm.DB, items []AgentCommissionBackfill) error {
	if len(items) == 0 {
		return nil
	}
	idSet := make(map[int]struct{}, len(items))
	ids := make([]int, 0, len(items))
	for i := range items {
		actorID := items[i].ActorID
		if actorID <= 0 {
			continue
		}
		if _, exists := idSet[actorID]; !exists {
			idSet[actorID] = struct{}{}
			ids = append(ids, actorID)
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var users []User
	if err := tx.Unscoped().Select("id", "username").Where("id IN ?", ids).Find(&users).Error; err != nil {
		return err
	}
	names := make(map[int]string, len(users))
	for i := range users {
		names[users[i].Id] = users[i].Username
	}
	for i := range items {
		items[i].ActorUsername = names[items[i].ActorID]
	}
	return nil
}
