package model

import (
	"errors"
	"fmt"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

const (
	PaymentProviderAlipayOfficial = "alipay_official"
	PaymentProviderAlipayAIWeb    = "alipay_ai_web"
	PaymentProviderWechatOfficial = "wechat_official"
)

func IsOfficialAlipayProvider(provider string) bool {
	return provider == PaymentProviderAlipayOfficial || provider == PaymentProviderAlipayAIWeb
}

func IsOfficialPaymentProvider(provider string) bool {
	return IsOfficialAlipayProvider(provider) || provider == PaymentProviderWechatOfficial
}

type OfficialPaymentConfigVersion struct {
	ID       int    `json:"-"`
	Provider string `json:"-" gorm:"size:32;uniqueIndex:official_config_revision"`
	Revision int    `json:"-" gorm:"uniqueIndex:official_config_revision"`
	Config   string `json:"-" gorm:"type:text"`
}

func GetOfficialPaymentConfig(provider string, version int) (setting.OfficialPaymentConfig, error) {
	c := setting.OfficialPaymentConfig{Provider: provider, VerificationMode: "public_key"}
	if !IsOfficialPaymentProvider(provider) {
		return c, errors.New("invalid official payment provider")
	}
	var row OfficialPaymentConfigVersion
	query := DB.Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)}).Where("provider = ?", provider)
	if version > 0 {
		query = query.Where("id = ?", version)
	}
	err := query.Order("id DESC").First(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) && version == 0 {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err = common.UnmarshalJsonStr(row.Config, &c); err != nil {
		return c, errors.New("invalid saved payment configuration")
	}
	c.Version = row.ID
	return c, nil
}

func SaveOfficialPaymentConfig(c setting.OfficialPaymentConfig) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		tx = tx.Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)})
		var previous OfficialPaymentConfigVersion
		err := lockForUpdate(tx).Where("provider = ?", c.Provider).Order("id DESC").First(&previous).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return errors.New("could not read payment configuration")
		}
		if previous.ID != c.Version {
			return errors.New("payment configuration changed; reload before saving")
		}
		encoded, err := common.Marshal(c)
		if err != nil {
			return err
		}
		row := OfficialPaymentConfigVersion{Provider: c.Provider, Revision: previous.Revision + 1, Config: string(encoded)}
		if err := tx.Create(&row).Error; err != nil {
			return errors.New("could not save payment configuration; reload and retry")
		}
		return nil
	})
}

// OfficialPaymentConfigVersions retains the checkout's configuration as the
// trust anchor while allowing later credentials for that merchant to rotate.
func OfficialPaymentConfigVersions(provider string, fromVersion int) ([]setting.OfficialPaymentConfig, error) {
	if !IsOfficialPaymentProvider(provider) || fromVersion <= 0 {
		return nil, errors.New("invalid payment configuration version")
	}
	var rows []OfficialPaymentConfigVersion
	err := DB.Session(&gorm.Session{Logger: gormlogger.Default.LogMode(gormlogger.Silent)}).
		Where("provider = ? AND id >= ?", provider, fromVersion).Order("id DESC").Find(&rows).Error
	if err != nil {
		return nil, errors.New("could not read payment configuration versions")
	}
	configs := make([]setting.OfficialPaymentConfig, 0, len(rows))
	for _, row := range rows {
		var cfg setting.OfficialPaymentConfig
		if err := common.UnmarshalJsonStr(row.Config, &cfg); err != nil {
			return nil, errors.New("invalid saved payment configuration")
		}
		cfg.Provider, cfg.Version = row.Provider, row.ID
		configs = append(configs, cfg)
	}
	return configs, nil
}

// OfficialPaymentOrder is the immutable checkout snapshot, plus mutable payment
// state. Nullable platform IDs allow multiple unpaid orders on all three DBs.
type OfficialPaymentOrder struct {
	QuoteID           string  `json:"-" gorm:"size:64"`
	RequestedAmount   int64   `json:"-"`
	ID                int     `json:"-"`
	TradeNo           string  `json:"trade_no" gorm:"size:32;uniqueIndex"`
	UserID            int     `json:"-" gorm:"index"`
	Provider          string  `json:"provider" gorm:"size:32;uniqueIndex:official_provider_transaction"`
	ConfigVersion     int     `json:"-"`
	Kind              string  `json:"kind" gorm:"size:16"`
	PlanID            int     `json:"-"`
	Amount            int64   `json:"-"`
	CreditedQuota     int     `json:"-" gorm:"type:bigint"`
	ReferralBaseQuota int     `json:"-" gorm:"type:bigint"`
	TotalCents        int64   `json:"total_cents" gorm:"type:bigint"`
	Currency          string  `json:"currency" gorm:"size:8"`
	ExchangeRate      string  `json:"-" gorm:"size:64"`
	AppID             string  `json:"-" gorm:"size:64"`
	MerchantID        string  `json:"-" gorm:"size:64"`
	Scene             string  `json:"scene" gorm:"size:16"`
	Subject           string  `json:"-" gorm:"size:128"`
	Status            string  `json:"status" gorm:"size:16;index"`
	CreatedAt         int64   `json:"-"`
	ExpiresAt         int64   `json:"expires_at"`
	NextCheckAt       int64   `json:"-" gorm:"index"`
	PlatformTradeNo   *string `json:"-" gorm:"size:128;uniqueIndex:official_provider_transaction"`
	Action            string  `json:"action" gorm:"size:16"`
	PaymentURL        string  `json:"payment_url" gorm:"type:text"`
}

func GetOfficialPaymentOrder(tradeNo string, userID int) (*OfficialPaymentOrder, error) {
	var order OfficialPaymentOrder
	q := DB.Where("trade_no = ?", tradeNo)
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	if err := q.First(&order).Error; err != nil {
		return nil, err
	}
	return &order, nil
}

func CreateOfficialPaymentOrder(order *OfficialPaymentOrder) error {
	if !IsOfficialPaymentProvider(order.Provider) || order.TotalCents <= 0 || order.Currency != "CNY" || order.ConfigVersion <= 0 {
		return errors.New("invalid payment snapshot")
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Create(order).Error; err != nil {
			return err
		}
		money := float64(order.TotalCents) / 100
		if order.Kind == "subscription" {
			return tx.Create(&SubscriptionOrder{UserId: order.UserID, PlanId: order.PlanID, Money: money, TradeNo: order.TradeNo,
				PaymentMethod: order.Provider, PaymentProvider: order.Provider, CreateTime: order.CreatedAt, Status: common.TopUpStatusPending}).Error
		}
		if order.Kind != "topup" || order.CreditedQuota <= 0 || order.CreditedQuota > common.MaxWalletQuota {
			return ErrInvalidTopUpQuota
		}
		return tx.Create(&TopUp{UserId: order.UserID, Amount: order.Amount, Money: money, TradeNo: order.TradeNo,
			PaymentMethod: order.Provider, PaymentProvider: order.Provider, CreateTime: order.CreatedAt, Status: common.TopUpStatusPending,
			CreditedQuotaSnapshot: &order.CreditedQuota, ReferralBaseQuota: &order.ReferralBaseQuota, InvoiceAmountCents: &order.TotalCents}).Error
	})
}

// OfficialPaymentReceipt is produced only after SDK verification. Notify and
// query responses both pass through this transaction, never a browser return.
type OfficialPaymentReceipt struct {
	Provider, TradeNo, PlatformTradeNo, AppID, MerchantID, Currency string
	ConfigVersion                                                   int
	TotalCents                                                      int64
	Payment                                                         *TopUpPayment
}

func CompleteOfficialPayment(receipt OfficialPaymentReceipt, callerIP string) error {
	var credited int
	var changed bool
	var groupChanged bool
	var order OfficialPaymentOrder
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := lockForUpdate(tx).Where("trade_no = ?", receipt.TradeNo).First(&order).Error; err != nil {
			return err
		}
		// An omitted Alipay seller delegates to the account linked to AppID.
		// Signed notifications identify that seller; signed queries omit it.
		if !IsOfficialPaymentProvider(receipt.Provider) || order.Provider != receipt.Provider || order.ConfigVersion != receipt.ConfigVersion ||
			order.AppID != receipt.AppID || (order.MerchantID != receipt.MerchantID &&
			!(IsOfficialAlipayProvider(order.Provider) && order.MerchantID == "")) || order.Currency != receipt.Currency ||
			order.TotalCents != receipt.TotalCents || receipt.PlatformTradeNo == "" || len(receipt.PlatformTradeNo) > 128 {
			return errors.New("payment receipt does not match checkout")
		}
		if order.PlatformTradeNo != nil && *order.PlatformTradeNo != receipt.PlatformTradeNo {
			return ErrPaymentMethodMismatch
		}
		if order.Status == common.TopUpStatusSuccess {
			return nil
		}
		if order.Status != common.TopUpStatusPending {
			return ErrTopUpStatusInvalid
		}
		if order.Kind == "topup" {
			var topUp TopUp
			if err := lockForUpdate(tx).Where("trade_no = ?", order.TradeNo).First(&topUp).Error; err != nil {
				return err
			}
			if topUp.PaymentProvider != order.Provider {
				return ErrPaymentMethodMismatch
			}
			if topUp.Status != common.TopUpStatusSuccess {
				if topUp.Status != common.TopUpStatusPending {
					return ErrTopUpStatusInvalid
				}
				credited = order.CreditedQuota
				if credited <= 0 || credited > common.MaxWalletQuota {
					return ErrInvalidTopUpQuota
				}
				topUp.snapshotAgentPayment(receipt.Payment)
				topUp.Status, topUp.CompleteTime = common.TopUpStatusSuccess, common.GetTimestamp()
				if err := tx.Save(&topUp).Error; err != nil {
					return err
				}
				if err := creditTopUpWithReferral(tx, &topUp, credited, nil); err != nil {
					return err
				}
			}
		} else {
			var subscriptionOrder SubscriptionOrder
			if err := lockForUpdate(tx).Where("trade_no = ?", order.TradeNo).First(&subscriptionOrder).Error; err != nil {
				return err
			}
			if subscriptionOrder.PaymentProvider != order.Provider || subscriptionOrder.Status != common.TopUpStatusPending {
				return ErrPaymentMethodMismatch
			}
			subscriptionOrder.Status, subscriptionOrder.CompleteTime = common.TopUpStatusSuccess, common.GetTimestamp()
			topUp, err := upsertSubscriptionTopUpTx(tx, &subscriptionOrder, receipt.Payment)
			if err != nil {
				return err
			}
			topUp.InvoiceAmountCents = &order.TotalCents
			if err := tx.Save(topUp).Error; err != nil {
				return err
			}
			if err := lockAgentFinance(tx); err != nil {
				return err
			}
			var user User
			if err := lockForUpdate(tx).Select("id").Where("id = ?", order.UserID).First(&user).Error; err != nil {
				return err
			}
			var plan SubscriptionPlan
			if err := tx.First(&plan, order.PlanID).Error; err != nil {
				return err
			}
			sub, err := CreateUserSubscriptionFromPlanTx(tx, order.UserID, &plan, "order")
			if err != nil {
				return err
			}
			groupChanged = sub.PrevUserGroup != ""
			if err := tx.Save(&subscriptionOrder).Error; err != nil {
				return err
			}
			if err := snapshotAgentCommissions(tx, topUp); err != nil {
				return err
			}
		}
		order.Status, order.PlatformTradeNo = common.TopUpStatusSuccess, &receipt.PlatformTradeNo
		changed = true
		return tx.Save(&order).Error
	})
	if err != nil || !changed {
		return err
	}
	if credited > 0 {
		syncCreditUserQuotaCache(order.UserID, credited, "official payment")
	}
	if groupChanged {
		refreshSubscriptionUserGroupCache(order.UserID, "official payment")
	}
	RecordTopupLog(order.UserID, fmt.Sprintf("官方支付成功，订单 %s，金额 CNY %.2f", order.TradeNo, float64(order.TotalCents)/100), callerIP, order.Provider, order.Provider)
	return nil
}

func ExpireOfficialPayment(tradeNo string) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		var order OfficialPaymentOrder
		if err := lockForUpdate(tx).Where("trade_no = ?", tradeNo).First(&order).Error; err != nil {
			return err
		}
		if order.Status != common.TopUpStatusPending {
			return nil
		}
		order.Status = common.TopUpStatusExpired
		if err := tx.Save(&order).Error; err != nil {
			return err
		}
		q := tx.Model(&TopUp{})
		if order.Kind == "subscription" {
			q = tx.Model(&SubscriptionOrder{})
		}
		return q.Where("trade_no = ? AND status = ?", tradeNo, common.TopUpStatusPending).Updates(map[string]any{"status": common.TopUpStatusExpired, "complete_time": time.Now().Unix()}).Error
	})
}

func SaveOfficialPaymentAction(tradeNo, action, url string) error {
	return DB.Model(&OfficialPaymentOrder{}).Where("trade_no = ? AND status = ?", tradeNo, common.TopUpStatusPending).
		Updates(map[string]any{"action": action, "payment_url": url}).Error
}

func ClaimOfficialPaymentCheck(tradeNo string) (bool, error) {
	now := common.GetTimestamp()
	r := DB.Model(&OfficialPaymentOrder{}).Where("trade_no = ? AND status = ? AND next_check_at <= ?", tradeNo, common.TopUpStatusPending, now).
		Update("next_check_at", now+15)
	return r.RowsAffected == 1, r.Error
}

func DueOfficialPayments() ([]OfficialPaymentOrder, error) {
	var orders []OfficialPaymentOrder
	err := DB.Where("status = ? AND next_check_at <= ? AND created_at <= ?", common.TopUpStatusPending, common.GetTimestamp(), common.GetTimestamp()-15).
		Order("next_check_at ASC, id ASC").Limit(100).Find(&orders).Error
	return orders, err
}
