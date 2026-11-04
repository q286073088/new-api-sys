package model

import (
	"context"
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// VerifiedTopUpPayment is used only after a provider signature/receipt check.
// CNY has two decimal places. Foreign currency is retained without conversion.
func VerifiedTopUpPayment(currency, amount string) (*TopUpPayment, error) {
	p := &TopUpPayment{Currency: strings.ToUpper(strings.TrimSpace(currency))}
	if p.Currency != "CNY" {
		return p, nil
	}
	value, err := decimal.NewFromString(amount)
	if err != nil || !value.IsPositive() || !value.Equal(value.Truncate(2)) || value.GreaterThan(decimal.NewFromInt(MaxAgentCents).Div(decimal.NewFromInt(100))) {
		return nil, AgentError("无效的人民币实付金额")
	}
	p.PaidAmount = value.Mul(decimal.NewFromInt(100)).IntPart()
	return p, nil
}
func (topUp *TopUp) snapshotAgentPayment(payment *TopUpPayment) {
	if payment == nil {
		return
	}
	topUp.PaymentCurrency = strings.ToUpper(strings.TrimSpace(payment.Currency))
	if topUp.PaymentCurrency == "CNY" && payment.PaidAmount > 0 && payment.PaidAmount <= MaxAgentCents {
		v := payment.PaidAmount
		topUp.PaidAmountCents = &v
	}
}

type agentPathNode struct {
	UserID  int  `json:"user_id"`
	LevelID int  `json:"level_id"`
	RateBPS int  `json:"rate_bps"`
	Active  bool `json:"active"`
}

func agentInvitationPath(tx *gorm.DB, userID int) ([]agentPathNode, error) {
	var source User
	if err := tx.Select("id", "inviter_id").First(&source, userID).Error; err != nil {
		return nil, err
	}
	seen := map[int]bool{source.Id: true}
	path := []agentPathNode{}
	for ancestorID := source.InviterId; ancestorID > 0; {
		if seen[ancestorID] {
			return nil, AgentError("邀请关系包含循环")
		}
		seen[ancestorID] = true
		var user User
		if err := tx.Select("id", "inviter_id").First(&user, ancestorID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				break
			}
			return nil, err
		}
		node := agentPathNode{UserID: user.Id}
		var member AgentMember
		if err := tx.First(&member, user.Id).Error; err == nil {
			node.LevelID = member.LevelID
			var level AgentLevel
			if err := tx.First(&level, member.LevelID).Error; err != nil {
				return nil, err
			}
			node.RateBPS = level.RateBPS
			if member.OverrideRateBPS != nil {
				node.RateBPS = *member.OverrideRateBPS
			}
			node.Active = member.Enabled && level.Enabled
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, err
		}
		path = append(path, node)
		ancestorID = user.InviterId
	}
	return path, nil
}

// planAgentCommissions is shared by paid top-ups and explicit historical backfills.
// The enclosing snapshot stores the path once; persistence attaches it to each row.
func planAgentCommissions(topUp *TopUp, path []agentPathNode, paidCents, deduction int64) []AgentCommission {
	commissions := []AgentCommission{}
	covered := 0
	for _, node := range path {
		if !node.Active {
			continue
		}
		commissions = append(commissions, AgentCommission{
			TopUpID: topUp.Id, TradeNo: topUp.TradeNo, UserID: node.UserID, InviteeID: topUp.UserId,
			PaidCents: paidCents, RateBPS: node.RateBPS, CoveredRateBPS: covered,
			ReferralDeductionCents: deduction, AmountCents: agentCommissionCents(paidCents, node.RateBPS, covered, deduction),
			Status: "pending",
		})
		covered = max(covered, node.RateBPS)
	}
	return commissions
}

// Called in the same payment transaction, after ordinary rewards exist. No
// background task ever discovers old top-ups to calculate new commissions.
func snapshotAgentCommissions(tx *gorm.DB, topUp *TopUp) error {
	var existing AgentOrderSnapshot
	if err := tx.First(&existing, topUp.Id).Error; err == nil {
		return nil
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return err
	}
	config := setting.GetAgentSetting()
	snapshot := AgentOrderSnapshot{TopUpID: topUp.Id, Currency: topUp.PaymentCurrency, CreatedAt: topUp.CompleteTime, PathSnapshot: "[]"}
	if topUp.PaidAmountCents != nil {
		snapshot.PaidCents = *topUp.PaidAmountCents
	}
	switch {
	case topUp.IsGift:
		snapshot.Reason = "gift"
	case topUp.PaymentProvider == PaymentProviderBalance:
		snapshot.Reason = "balance_transfer"
	case !operation_setting.IsPaymentComplianceConfirmed():
		snapshot.Reason = "payment_compliance_disabled"
	case !config.Enabled:
		snapshot.Reason = "agent_commission_disabled"
	case topUp.PaymentCurrency != "CNY":
		snapshot.Reason = "unverified_or_non_cny_currency"
	case snapshot.PaidCents <= 0 || snapshot.PaidCents > MaxAgentCents:
		snapshot.Reason = "unverified_paid_amount"
	default:
		snapshot.Eligible = true
	}
	if err := tx.Model(topUp).Updates(map[string]any{"payment_currency": topUp.PaymentCurrency, "paid_amount_cents": topUp.PaidAmountCents, "agent_eligible": snapshot.Eligible, "agent_exclusion_reason": snapshot.Reason}).Error; err != nil {
		return err
	}
	if !snapshot.Eligible {
		return tx.Create(&snapshot).Error
	}
	path, err := agentInvitationPath(tx, topUp.UserId)
	if err != nil {
		return err
	}
	encoded, err := common.Marshal(path)
	if err != nil {
		return err
	}
	snapshot.PathSnapshot = string(encoded)
	if err := tx.Create(&snapshot).Error; err != nil {
		return err
	}
	var rewards []ReferralReward
	if err := tx.Where("top_up_id = ?", topUp.Id).Find(&rewards).Error; err != nil {
		return err
	}
	var rewardQuota int64
	for _, reward := range rewards {
		if reward.Status != ReferralRewardCancelled {
			rewardQuota += int64(reward.Quota)
		}
	}
	var deduction int64
	if topUp.ReferralBaseQuota != nil && *topUp.ReferralBaseQuota > 0 {
		deduction = agentRatio(snapshot.PaidCents, rewardQuota, int64(*topUp.ReferralBaseQuota), false)
	}
	for _, commission := range planAgentCommissions(topUp, path, snapshot.PaidCents, deduction) {
		commission.PathSnapshot = snapshot.PathSnapshot
		commission.CreatedAt = topUp.CompleteTime
		commission.AvailableAt = topUp.CompleteTime + int64(config.DelayDays)*86400
		if err := tx.Create(&commission).Error; err != nil {
			return err
		}
		if config.DelayDays == 0 {
			if err := settleAgentCommission(tx, &commission, topUp.CompleteTime); err != nil {
				return err
			}
		}
	}
	return nil
}
func settleAgentCommission(tx *gorm.DB, c *AgentCommission, now int64) error {
	if c.Status != "pending" || c.AvailableAt > now {
		return nil
	}
	a, err := agentAccount(tx, c.UserID)
	if err != nil {
		return err
	}
	offset := min(c.AmountCents, a.DebtCents)
	if err := appendAgentLedger(tx, a, "commission", c.ID, 0, c.AmountCents-offset, 0, -offset); err != nil {
		return err
	}
	return tx.Model(c).Updates(map[string]any{"status": "settled", "settled_at": now}).Error
}
func SettleDueAgentCommissions(ctx context.Context, now int64) (int, error) {
	if !operation_setting.IsPaymentComplianceConfirmed() {
		return 0, nil
	}
	count, last := 0, 0
	for {
		var batch []AgentCommission
		if err := DB.WithContext(ctx).Where("id > ? AND status = ? AND available_at <= ?", last, "pending", now).Order("id").Limit(200).Find(&batch).Error; err != nil {
			return count, err
		}
		if len(batch) == 0 {
			return count, nil
		}
		for _, candidate := range batch {
			last = candidate.ID
			settled := false
			err := DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
				var topUp TopUp
				if err := lockForUpdate(tx).First(&topUp, candidate.TopUpID).Error; err != nil {
					return err
				}
				if err := lockAgentFinance(tx); err != nil {
					return err
				}
				var c AgentCommission
				if err := lockForUpdate(tx).First(&c, candidate.ID).Error; err != nil {
					return err
				}
				if c.Status != "pending" || c.AvailableAt > now {
					return nil
				}
				if topUp.Status != common.TopUpStatusSuccess {
					return nil
				}
				if err := settleAgentCommission(tx, &c, now); err != nil {
					return err
				}
				settled = true
				return nil
			})
			if err != nil {
				return count, err
			}
			if settled {
				count++
			}
		}
	}
}
