package model

import (
	"errors"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func SaveAgentLevel(level *AgentLevel, actorID int) error {
	level.Name = strings.TrimSpace(level.Name)
	if level.Name == "" || len(level.Name) > 80 || level.RateBPS < 0 || level.RateBPS > 10000 {
		return AgentError("等级名称或分佣比例无效")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := lockAgentFinance(tx); err != nil {
			return err
		}
		var previous AgentLevel
		if level.ID != 0 {
			if err := tx.First(&previous, level.ID).Error; err != nil {
				return err
			}
		}
		if err := tx.Save(level).Error; err != nil {
			return err
		}
		detail, err := common.Marshal(map[string]any{"before": previous, "after": level})
		if err != nil {
			return err
		}
		return agentOperation(tx, "level_updated", level.ID, actorID, string(detail))
	})
}
func SaveAgentMember(member *AgentMember, actorID int) error {
	if member.UserID <= 0 || member.LevelID <= 0 || (member.OverrideRateBPS != nil && (*member.OverrideRateBPS < 0 || *member.OverrideRateBPS > 10000)) {
		return AgentError("代理配置无效")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := lockAgentFinance(tx); err != nil {
			return err
		}
		var user User
		if err := tx.Select("id").First(&user, member.UserID).Error; err != nil {
			return err
		}
		var level AgentLevel
		if err := tx.First(&level, member.LevelID).Error; err != nil {
			return err
		}
		var previous AgentMember
		if err := tx.First(&previous, member.UserID).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		member.UpdatedAt = common.GetTimestamp()
		if err := tx.Clauses(clause.OnConflict{UpdateAll: true}).Create(member).Error; err != nil {
			return err
		}
		if _, err := agentAccount(tx, member.UserID); err != nil {
			return err
		}
		detail, err := common.Marshal(map[string]any{"before": previous, "after": member})
		if err != nil {
			return err
		}
		return agentOperation(tx, "member_updated", member.UserID, actorID, string(detail))
	})
}

func ApplyAgentWithdrawal(userID int, amount int64, requestKey string) (*AgentWithdrawal, error) {
	if amount <= 0 || amount > MaxAgentCents || len(requestKey) < 16 || len(requestKey) > 80 {
		return nil, AgentError("提现金额或请求标识无效")
	}
	var w AgentWithdrawal
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockAgentFinance(tx); err != nil {
			return err
		}
		if err := tx.Where("user_id = ? AND request_key = ?", userID, requestKey).First(&w).Error; err == nil {
			if w.AmountCents != amount {
				return AgentError("请求标识已用于不同的提现金额")
			}
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var member AgentMember
		if err := tx.First(&member, userID).Error; err != nil {
			return AgentError("尚未开通代理账户")
		}
		config := setting.GetAgentSetting()
		if amount < config.MinimumWithdrawalCents {
			return AgentError("申请金额低于最低提现金额")
		}
		a, err := agentAccount(tx, userID)
		if err != nil {
			return err
		}
		if a.DebtCents > 0 {
			return AgentError("存在待抵扣款，暂不能提现")
		}
		if a.AvailableCents < amount {
			return AgentError("可提现余额不足")
		}
		var card AgentBankCard
		if err := tx.First(&card, userID).Error; err != nil {
			return AgentError("请先设置收款银行卡")
		}
		if _, err := DecryptAgentBank(userID, card.EncryptedDetails); err != nil {
			return err
		}
		fee := agentRatio(amount, int64(config.WithdrawalFeeBPS), 10000, true)
		if amount-fee <= 0 {
			return AgentError("扣除手续费后到账金额必须大于零")
		}
		w = AgentWithdrawal{UserID: userID, RequestKey: requestKey, AmountCents: amount, FeeBPS: config.WithdrawalFeeBPS, FeeCents: fee, NetCents: amount - fee, EncryptedBank: card.EncryptedDetails, Status: "pending_review", CreatedAt: common.GetTimestamp()}
		if err := tx.Create(&w).Error; err != nil {
			return err
		}
		if err := appendAgentLedger(tx, a, "withdrawal_freeze", w.ID, userID, -amount, amount, 0); err != nil {
			return err
		}
		return agentOperation(tx, "withdrawal_applied", w.ID, userID, "pending_review")
	})
	return &w, err
}

type AgentWithdrawalAction struct {
	Action        string
	ActorID       int
	OwnerID       int // Required for a self-service cancellation.
	Reason        string
	BankReference string
	PaidAt        int64
}

func UpdateAgentWithdrawal(id int, action AgentWithdrawalAction) error {
	action.Reason = strings.TrimSpace(action.Reason)
	action.BankReference = strings.TrimSpace(action.BankReference)
	if len(action.Reason) > 500 || len(action.BankReference) > 120 {
		return AgentError("处理说明过长")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := lockAgentFinance(tx); err != nil {
			return err
		}
		var w AgentWithdrawal
		if err := lockForUpdate(tx).First(&w, id).Error; err != nil {
			return err
		}
		if action.OwnerID != 0 && w.UserID != action.OwnerID {
			return gorm.ErrRecordNotFound
		}
		if action.Action == "cancelled" && (action.OwnerID <= 0 || action.ActorID != w.UserID) {
			return AgentError("只能撤销本人的待审核提现")
		}
		if w.Status == action.Action {
			if action.Action == "paid" && (w.BankReference != action.BankReference || w.PaidAt != action.PaidAt) {
				return AgentError("该申请已按其他银行流水登记打款")
			}
			return nil
		}
		refund := false
		switch action.Action {
		case "approved", "rejected", "cancelled":
			if w.Status != "pending_review" {
				return AgentError("只有待审核申请可执行此操作")
			}
			if action.Action == "rejected" && action.Reason == "" {
				return AgentError("请填写拒绝原因")
			}
			refund = action.Action != "approved"
			if action.Action != "cancelled" {
				w.ReviewerID = action.ActorID
				w.ReviewedAt = common.GetTimestamp()
			}
		case "failed":
			if w.Status != "approved" || action.Reason == "" {
				return AgentError("仅待打款申请可确认打款失败，并需填写原因")
			}
			refund = true
		case "paid":
			if w.Status != "approved" || action.BankReference == "" || action.PaidAt < w.CreatedAt || action.PaidAt > common.GetTimestamp() {
				return AgentError("请核对待打款状态、银行流水号和实际付款时间")
			}
			w.PaidAt = action.PaidAt
			w.PayerID = action.ActorID
			w.BankReference = action.BankReference
		default:
			return AgentError("无效的提现操作")
		}
		if refund || action.Action == "paid" {
			a, err := agentAccount(tx, w.UserID)
			if err != nil {
				return err
			}
			if refund {
				offset := min(w.AmountCents, a.DebtCents)
				if err := appendAgentLedger(tx, a, "withdrawal_"+action.Action, w.ID, action.ActorID, w.AmountCents-offset, -w.AmountCents, -offset); err != nil {
					return err
				}
			} else {
				if a.WithdrawnCents > MaxAgentCents-w.NetCents {
					return AgentError("累计提现金额超出范围")
				}
				a.WithdrawnCents += w.NetCents
				if err := appendAgentLedger(tx, a, "withdrawal_paid", w.ID, action.ActorID, 0, -w.AmountCents, 0); err != nil {
					return err
				}
			}
		}
		w.Status = action.Action
		w.Reason = action.Reason
		if err := tx.Save(&w).Error; err != nil {
			return err
		}
		detail, err := common.Marshal(map[string]any{"status": w.Status, "reason": action.Reason, "bank_reference": action.BankReference, "paid_at": action.PaidAt})
		if err != nil {
			return err
		}
		return agentOperation(tx, "withdrawal_"+action.Action, w.ID, action.ActorID, string(detail))
	})
}

type AgentReversalPreview struct {
	OrderSnapshot   *AgentOrderSnapshot      `json:"order_snapshot"`
	TopUpID         int                      `json:"top_up_id"`
	TradeNo         string                   `json:"trade_no"`
	AlreadyReversed bool                     `json:"already_reversed"`
	Commissions     []AgentCommission        `json:"commissions"`
	Reversal        *AgentCommissionReversal `json:"reversal,omitempty"`
}

func PreviewAgentReversal(tradeNo string) (*AgentReversalPreview, error) {
	var topUp TopUp
	if err := DB.Where("trade_no = ?", tradeNo).First(&topUp).Error; err != nil {
		return nil, err
	}
	p := &AgentReversalPreview{TopUpID: topUp.Id, TradeNo: tradeNo, Commissions: []AgentCommission{}}
	var snapshot AgentOrderSnapshot
	if err := DB.First(&snapshot, topUp.Id).Error; err == nil {
		p.OrderSnapshot = &snapshot
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	if err := DB.Where("top_up_id = ?", topUp.Id).Order("id").Find(&p.Commissions).Error; err != nil {
		return nil, err
	}
	var reversal AgentCommissionReversal
	if err := DB.Where("top_up_id = ?", topUp.Id).First(&reversal).Error; err == nil {
		p.AlreadyReversed = true
		p.Reversal = &reversal
	} else if !errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, err
	}
	return p, nil
}
func ReverseAgentCommissions(tradeNo, reason, external string, actorID int) error {
	reason = strings.TrimSpace(reason)
	external = strings.TrimSpace(external)
	if tradeNo == "" || reason == "" || external == "" || len(reason) > 500 || len(external) > 255 {
		return AgentError("请填写充值订单、冲正原因和外部处理参考信息")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		var topUp TopUp
		if err := lockForUpdate(tx).Where("trade_no = ?", tradeNo).First(&topUp).Error; err != nil {
			return err
		}
		if err := lockAgentFinance(tx); err != nil {
			return err
		}
		var existing AgentCommissionReversal
		if err := tx.Where("top_up_id = ?", topUp.Id).First(&existing).Error; err == nil {
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var commissions []AgentCommission
		if err := lockForUpdate(tx).Where("top_up_id = ?", topUp.Id).Order("user_id").Find(&commissions).Error; err != nil {
			return err
		}
		if len(commissions) == 0 {
			return AgentError("该充值订单没有代理佣金记录")
		}
		reversal := AgentCommissionReversal{TopUpID: topUp.Id, Reason: reason, ExternalReference: external, ActorID: actorID, CreatedAt: common.GetTimestamp()}
		if err := tx.Create(&reversal).Error; err != nil {
			return err
		}
		for _, c := range commissions {
			if c.Status == "settled" {
				a, err := agentAccount(tx, c.UserID)
				if err != nil {
					return err
				}
				taken := min(a.AvailableCents, c.AmountCents)
				if err := appendAgentLedger(tx, a, "commission_reversal", c.ID, actorID, -taken, 0, c.AmountCents-taken); err != nil {
					return err
				}
			} else if c.Status != "pending" {
				return AgentError("佣金状态不能冲正")
			}
			if err := tx.Model(&c).Update("status", "reversed").Error; err != nil {
				return err
			}
		}
		return agentOperation(tx, "commission_reversal", topUp.Id, actorID, common.GetJsonString(reversal))
	})
}
