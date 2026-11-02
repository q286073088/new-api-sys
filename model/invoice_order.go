package model

import (
	"errors"
	"math"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const MaxInvoiceOrders = 100

// InvoiceOrder preserves the paid order details even after a rejected application
// releases its claim. It does not create associations for historical invoices.
type InvoiceOrder struct {
	ID              int    `json:"id"`
	InvoiceID       int    `json:"invoice_id" gorm:"uniqueIndex:idx_invoice_order,priority:1;index"`
	TopUpID         int    `json:"topup_id" gorm:"uniqueIndex:idx_invoice_order,priority:2;index"`
	TradeNo         string `json:"trade_no" gorm:"type:varchar(255)"`
	AmountCents     int64  `json:"amount_cents"`
	PaymentMethod   string `json:"payment_method" gorm:"type:varchar(50)"`
	PaymentProvider string `json:"payment_provider" gorm:"type:varchar(50)"`
	CreatedAt       int64  `json:"created_at"`
	CompletedAt     int64  `json:"completed_at"`
}

// InvoiceOrderClaim is retained for pending/approved invoices and deleted on
// rejection. A primary key on the order protects against concurrent reuse.
type InvoiceOrderClaim struct {
	TopUpID   int `gorm:"primaryKey;autoIncrement:false"`
	InvoiceID int `gorm:"index"`
}

// InvoiceOrderCutover freezes the historical eligible-user cohort and the last
// existing top-up ID once, during migration. New eligibility grants do not
// accidentally exclude previously unbilled orders of other users.
type InvoiceOrderCutover struct {
	ID          int `gorm:"primaryKey;autoIncrement:false"`
	LastTopUpID int
	// Pending orders at cutover remain eligible if they are paid later.
	PendingTopUpIDs string `gorm:"type:text"`
	AllUsers        bool
	UserIDs         string `gorm:"type:text"`
	CreatedAt       int64
}

// InitializeInvoiceOrderCutover must run after AutoMigrate and before serving
// traffic. Repeated startup must never advance the historical boundary.
func InitializeInvoiceOrderCutover(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		var existing InvoiceOrderCutover
		err := tx.First(&existing, 1).Error
		if err == nil {
			return nil
		}
		if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		historical := setting.GetInvoiceSetting()
		var option Option
		err = tx.Where(&Option{Key: setting.InvoiceSettingKey}).First(&option).Error
		if err == nil {
			historical, err = setting.ParseInvoiceSetting(option.Value)
			if err != nil {
				return err
			}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		var lastID int
		if err := tx.Model(&TopUp{}).Select("COALESCE(MAX(id), 0)").Scan(&lastID).Error; err != nil {
			return err
		}
		var pendingIDs []int
		if err := tx.Model(&TopUp{}).Where("id <= ? AND status = ?", lastID, common.TopUpStatusPending).Order("id").Pluck("id", &pendingIDs).Error; err != nil {
			return err
		}
		pendingJSON, err := common.Marshal(pendingIDs)
		if err != nil {
			return err
		}
		userIDs, err := common.Marshal(historical.UserIDs)
		if err != nil {
			return err
		}
		cutover := InvoiceOrderCutover{ID: 1, LastTopUpID: lastID, PendingTopUpIDs: string(pendingJSON), AllUsers: historical.AllUsers, UserIDs: string(userIDs), CreatedAt: common.GetTimestamp()}
		return tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&cutover).Error
	})
}

// Load this immutable scope before opening a write transaction. Under MySQL RR,
// a regular SELECT before acquiring the top-up and user locks could freeze the
// aggregate-limit snapshot before a concurrent application commits.
func invoiceOrderScopeForUser(db *gorm.DB, userID int) (func(*gorm.DB) *gorm.DB, error) {
	var cutover InvoiceOrderCutover
	if err := db.First(&cutover, 1).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("invoice order selection is not initialized")
		}
		return nil, err
	}
	var userIDs []int
	if err := common.UnmarshalJsonStr(cutover.UserIDs, &userIDs); err != nil {
		return nil, err
	}
	var cutoff int
	var pendingIDs []int
	if cutover.AllUsers || slices.Contains(userIDs, userID) {
		cutoff = cutover.LastTopUpID
		if cutover.PendingTopUpIDs != "" {
			if err := common.UnmarshalJsonStr(cutover.PendingTopUpIDs, &pendingIDs); err != nil {
				return nil, err
			}
		}
	}
	return func(tx *gorm.DB) *gorm.DB {
		orders := tx.Where("user_id = ?", userID)
		if len(pendingIDs) != 0 {
			return orders.Where("(id > ? OR id IN ?)", cutoff, pendingIDs)
		}
		return orders.Where("id > ?", cutoff)
	}, nil
}

func invoiceTopUpAmountCents(order TopUp) (*int64, error) {
	cents := order.InvoiceAmountCents
	currency := strings.ToUpper(strings.TrimSpace(order.PaymentCurrency))
	// Only legacy Epay payments have an unambiguous CNY settlement amount.
	if cents == nil && (currency == "" || currency == "CNY") && (order.PaymentProvider == PaymentProviderEpay || order.PaymentProvider == "" && (order.PaymentMethod == "alipay" || order.PaymentMethod == "wxpay" || order.PaymentMethod == "qqpay")) {
		if math.IsNaN(order.Money) || math.IsInf(order.Money, 0) {
			return nil, errors.New("invalid historical payment amount")
		}
		amount := decimal.NewFromFloat(order.Money).Mul(decimal.NewFromInt(100)).Round(0)
		if amount.IsNegative() || amount.GreaterThan(decimal.NewFromInt(MaxInvoiceAmountCents)) {
			return nil, errors.New("invalid historical payment amount")
		}
		value := amount.IntPart()
		cents = &value
	}
	if cents != nil && (*cents < 0 || *cents > MaxInvoiceAmountCents) {
		return nil, errors.New("invalid invoice order amount")
	}
	return cents, nil
}

// EligibleInvoiceOrders applies the same ownership, payment, gift, historical
// cutoff and claim rules as submission. Pagination counts only verified orders.
func EligibleInvoiceOrders(tx *gorm.DB, userID, offset, limit int) ([]InvoiceOrder, int, error) {
	if !setting.GetInvoiceSetting().Allows(userID) {
		return nil, 0, errors.New("invoice service is not available")
	}
	orderScope, err := invoiceOrderScopeForUser(tx, userID)
	if err != nil {
		return nil, 0, err
	}
	var orders []TopUp
	claims := tx.Model(&InvoiceOrderClaim{}).Select("top_up_id")
	if err := tx.Scopes(orderScope).Where("status = ? AND (is_gift = ? OR is_gift IS NULL)", common.TopUpStatusSuccess, false).
		Where("id NOT IN (?)", claims).Order("id DESC").Find(&orders).Error; err != nil {
		return nil, 0, err
	}
	items := make([]InvoiceOrder, 0, len(orders))
	for _, order := range orders {
		cents, err := invoiceTopUpAmountCents(order)
		if err != nil {
			return nil, 0, err
		}
		if cents == nil || *cents <= 0 {
			continue
		}
		items = append(items, InvoiceOrder{TopUpID: order.Id, TradeNo: order.TradeNo, AmountCents: *cents, PaymentMethod: order.PaymentMethod, PaymentProvider: order.PaymentProvider, CreatedAt: order.CreateTime, CompletedAt: order.CompleteTime})
	}
	total := len(items)
	start := min(max(0, offset), total)
	end := start + min(max(0, limit), total-start)
	return items[start:end], total, nil
}
