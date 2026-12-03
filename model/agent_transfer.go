package model

import (
	"errors"
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

// AgentBalanceTransfer is a completed, immutable cash-to-quota conversion.
// It is not a paid top-up and cannot generate referral rewards or an invoice.
type AgentBalanceTransfer struct {
	ID                int    `json:"id"`
	UserID            int    `json:"user_id" gorm:"index;uniqueIndex:idx_agent_transfer_request"`
	RequestKey        string `json:"-" gorm:"type:varchar(80);uniqueIndex:idx_agent_transfer_request"`
	AmountCents       int64  `json:"amount_cents"`
	Quota             int    `json:"quota"`
	ConversionRateBPS int    `json:"conversion_rate_bps" gorm:"not null;default:10000"`
	BasePrice         string `json:"base_price" gorm:"type:varchar(340)"`
	QuotaPerUnit      string `json:"quota_per_unit" gorm:"type:varchar(340)"`
	CreatedAt         int64  `json:"created_at"`
}

type AgentBalanceTransferQuote struct {
	AmountCents       int64  `json:"amount_cents"`
	Quota             int    `json:"quota"`
	ConversionRateBPS int    `json:"conversion_rate_bps"`
	BasePrice         string `json:"base_price"`
	QuotaPerUnit      string `json:"quota_per_unit"`
}

type AgentBalanceTransferRequest struct {
	Quota             int    `json:"quota"`
	AmountCents       int64  `json:"amount_cents"`
	ConversionRateBPS int    `json:"conversion_rate_bps"`
	BasePrice         string `json:"base_price"`
	QuotaPerUnit      string `json:"quota_per_unit"`
	RequestKey        string `json:"request_key"`
}

func QuoteAgentBalanceTransfer(cents int64) (*AgentBalanceTransferQuote, error) {
	return quoteAgentCashConversion(cents, setting.GetAgentSetting().BalanceTransferRateBPS)
}

func quoteAgentCashConversion(cents int64, conversionRateBPS int) (*AgentBalanceTransferQuote, error) {
	if cents <= 0 || cents > MaxAgentCents {
		return nil, AgentError("划转金额无效")
	}
	if conversionRateBPS < setting.AgentBalanceTransferMinimumRateBPS || conversionRateBPS > setting.AgentBalanceTransferMaximumRateBPS {
		return nil, AgentError("代理现金兑换倍率无效")
	}
	price, unit := operation_setting.Price, common.QuotaPerUnit
	if price <= 0 || unit <= 0 || math.IsNaN(price) || math.IsInf(price, 0) || math.IsNaN(unit) || math.IsInf(unit, 0) {
		return nil, AgentError("充值基础比例无效，暂时无法划转")
	}
	basePrice, quotaUnit := decimal.NewFromFloat(price), decimal.NewFromFloat(unit)
	// Apply the multiplier to the exact base-rate quotient, then floor once;
	// payment discounts, group multipliers and display-currency rates do not apply.
	numerator := decimal.NewFromInt(cents).Mul(quotaUnit).Mul(decimal.NewFromInt(int64(conversionRateBPS)))
	denominator := basePrice.Mul(decimal.NewFromInt(100 * 10000))
	quotaValue, _ := numerator.QuoRem(denominator, 0)
	quota, err := common.WalletQuotaFromDecimalStrict(quotaValue)
	if err != nil || quota <= 0 {
		return nil, AgentError("划转后的 API 额度超出允许范围")
	}
	return &AgentBalanceTransferQuote{AmountCents: cents, Quota: quota, ConversionRateBPS: conversionRateBPS, BasePrice: basePrice.String(), QuotaPerUnit: quotaUnit.String()}, nil
}

func TransferAgentBalance(userID int, request AgentBalanceTransferRequest) (*AgentBalanceTransfer, error) {
	if userID <= 0 || request.AmountCents <= 0 || request.AmountCents > MaxAgentCents || request.ConversionRateBPS < setting.AgentBalanceTransferMinimumRateBPS || request.ConversionRateBPS > setting.AgentBalanceTransferMaximumRateBPS || len(request.RequestKey) < 16 || len(request.RequestKey) > 80 || len(request.BasePrice) > 340 || len(request.QuotaPerUnit) > 340 {
		return nil, AgentError("划转金额或请求标识无效")
	}
	var transfer AgentBalanceTransfer
	applied := false
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockAgentFinance(tx); err != nil {
			return err
		}
		if err := tx.Where("user_id = ? AND request_key = ?", userID, request.RequestKey).First(&transfer).Error; err == nil {
			if transfer.AmountCents != request.AmountCents || transfer.Quota != request.Quota || transfer.ConversionRateBPS != request.ConversionRateBPS || transfer.BasePrice != request.BasePrice || transfer.QuotaPerUnit != request.QuotaPerUnit {
				return AgentError("请求标识已用于不同的划转")
			}
			return nil
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var member AgentMember
		if err := tx.First(&member, userID).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return AgentError("尚未开通代理账户")
			}
			return err
		}
		quote, err := QuoteAgentBalanceTransfer(request.AmountCents)
		if err != nil {
			return err
		}
		if quote.Quota != request.Quota || quote.ConversionRateBPS != request.ConversionRateBPS || quote.BasePrice != request.BasePrice || quote.QuotaPerUnit != request.QuotaPerUnit {
			return AgentError("充值基础比例已变更或兑换倍率已变更，请重新确认划转")
		}
		account, err := agentAccount(tx, userID)
		if err != nil {
			return err
		}
		if account.DebtCents > 0 || account.AvailableCents < request.AmountCents {
			return AgentError("可用余额不足")
		}
		if err := creditTopUpQuota(tx, userID, quote.Quota, nil); err != nil {
			if errors.Is(err, ErrTopUpQuotaLimitExceeded) {
				return AgentError("API 余额超出允许范围")
			}
			return err
		}
		transfer = AgentBalanceTransfer{UserID: userID, RequestKey: request.RequestKey, AmountCents: request.AmountCents, Quota: quote.Quota, ConversionRateBPS: quote.ConversionRateBPS, BasePrice: quote.BasePrice, QuotaPerUnit: quote.QuotaPerUnit, CreatedAt: common.GetTimestamp()}
		if err := tx.Create(&transfer).Error; err != nil {
			return err
		}
		if err := appendAgentLedger(tx, account, "balance_transfer", transfer.ID, userID, -request.AmountCents, 0, 0); err != nil {
			return err
		}
		detail, err := common.Marshal(transfer)
		if err != nil {
			return err
		}
		if err := agentOperation(tx, "balance_transfer", transfer.ID, userID, string(detail)); err != nil {
			return err
		}
		applied = true
		return nil
	})
	if err != nil {
		return nil, err
	}
	if applied {
		syncCreditUserQuotaCache(userID, transfer.Quota, "agent balance transfer")
	}
	return &transfer, nil
}

// migrateAgentBalanceTransferRate preserves the original conversion behavior for
// records created before the configurable multiplier was introduced.
func migrateAgentBalanceTransferRate(tx *gorm.DB) error {
	return tx.Model(&AgentBalanceTransfer{}).
		Where("conversion_rate_bps = ?", 0).
		Update("conversion_rate_bps", setting.AgentBalanceTransferDefaultRateBPS).Error
}
