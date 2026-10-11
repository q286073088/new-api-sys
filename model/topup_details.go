package model

import (
	"context"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

type TopUpDetail struct {
	TopUp
	Username        string `json:"username"`
	DisplayName     string `json:"display_name"`
	CreditedQuota   int64  `json:"credited_quota"`
	PlatformTradeNo string `json:"platform_trade_no"`
}

type TopUpUserSummary struct {
	OrderCount         int64   `json:"order_count"`
	SuccessCount       int64   `json:"success_count"`
	GiftCount          int64   `json:"gift_count"`
	TotalPaidMoney     float64 `json:"total_paid_money"`
	TotalCreditedQuota int64   `json:"total_credited_quota"`
	GiftQuota          int64   `json:"gift_quota"`
	FirstSuccessAt     int64   `json:"first_success_at"`
	LastSuccessAt      int64   `json:"last_success_at"`
}

type TopUpDetailFilter struct {
	Keyword       string
	Status        string
	PaymentMethod string
	From          int64
	To            int64
}

func billableTopUpDetailScope(query *gorm.DB) *gorm.DB {
	adminCredit := "(COALESCE(top_ups.payment_provider, '') = ? OR (COALESCE(top_ups.payment_provider, '') = '' AND top_ups.payment_method = ?))"
	return query.Where(
		"(NOT "+adminCredit+" OR COALESCE(top_ups.invoice_amount_cents, 0) > 0)",
		PaymentProviderAdmin, PaymentMethodAdmin,
	)
}

func topUpDetailQuery(filter TopUpDetailFilter) (*gorm.DB, error) {
	tradeNo, provider := "top_ups.trade_no", "top_ups.payment_provider"
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		// The lossless JSON round trip makes these expressions coercible strings.
		// The indexed payment columns then determine comparison collations, even
		// when historical top-up columns use different MySQL collations.
		tradeNo = "JSON_UNQUOTE(JSON_QUOTE(top_ups.trade_no))"
		provider = "JSON_UNQUOTE(JSON_QUOTE(top_ups.payment_provider))"
	}
	query := billableTopUpDetailScope(DB.Model(&TopUp{})).
		Select("top_ups.*, users.username AS username, users.display_name AS display_name, COALESCE(official_payment.platform_trade_no, '') AS platform_trade_no").
		Joins("LEFT JOIN users ON users.id = top_ups.user_id").
		Joins("LEFT JOIN official_payment_orders AS official_payment ON official_payment.trade_no = " + tradeNo + " AND official_payment.provider = " + provider + " AND official_payment.user_id = top_ups.user_id")
	if filter.Keyword != "" {
		pattern, err := sanitizeLikePattern(filter.Keyword)
		if err != nil {
			return nil, err
		}
		likePattern := "%" + pattern + "%"
		query = query.Where(
			"(top_ups.trade_no LIKE ? ESCAPE '!' OR official_payment.platform_trade_no LIKE ? ESCAPE '!' OR users.username LIKE ? ESCAPE '!' OR users.display_name LIKE ? ESCAPE '!')",
			likePattern, likePattern, likePattern, likePattern,
		)
	}
	if filter.Status != "" {
		query = query.Where("top_ups.status = ?", filter.Status)
	}
	if filter.PaymentMethod != "" {
		query = query.Where("top_ups.payment_method = ?", filter.PaymentMethod)
	}
	if filter.From > 0 {
		query = query.Where("top_ups.create_time >= ?", filter.From)
	}
	if filter.To > 0 {
		query = query.Where("top_ups.create_time < ?", filter.To)
	}
	return query, nil
}

func GetTopUpDetails(filter TopUpDetailFilter, page *common.PageInfo) ([]TopUpDetail, int64, error) {
	query, err := topUpDetailQuery(filter)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}
	items := make([]TopUpDetail, 0, page.GetPageSize())
	if err := query.Order("top_ups.id DESC").Limit(page.GetPageSize()).Offset(page.GetStartIdx()).Scan(&items).Error; err != nil {
		return nil, 0, err
	}
	for i := range items {
		items[i].CreditedQuota = creditedQuotaOrZero(&items[i].TopUp)
	}
	return items, total, nil
}

// GetTopUpDetailsForExport fixes membership and values with a single SELECT.
// Separate count queries or live pagination can duplicate or omit financial rows.
func GetTopUpDetailsForExport(ctx context.Context, filter TopUpDetailFilter) ([]TopUpDetail, error) {
	query, err := topUpDetailQuery(filter)
	if err != nil {
		return nil, err
	}
	items := make([]TopUpDetail, 0)
	if err := query.WithContext(ctx).Order("top_ups.id DESC").Find(&items).Error; err != nil {
		return nil, err
	}
	for i := range items {
		items[i].CreditedQuota = creditedQuotaOrZero(&items[i].TopUp)
	}
	return items, nil
}

func GetTopUpDetail(id int) (*TopUpDetail, error) {
	query, err := topUpDetailQuery(TopUpDetailFilter{})
	if err != nil {
		return nil, err
	}
	var item TopUpDetail
	err = query.
		Where("top_ups.id = ?", id).
		Scan(&item).Error
	if err != nil {
		return nil, err
	}
	if item.Id == 0 {
		return nil, ErrTopUpNotFound
	}
	item.CreditedQuota = creditedQuotaOrZero(&item.TopUp)
	return &item, nil
}

// creditedQuotaOrZero is the display value for audit views; an order whose
// amount cannot be converted was never credited, so it contributes nothing.
func creditedQuotaOrZero(topUp *TopUp) int64 {
	quota, err := topUp.CreditedQuota()
	if err != nil {
		return 0
	}
	return int64(quota)
}

// GetTopUpUserSummary counts orders visible in the details list. Gift totals
// also include administrator gifts, which the list hides because they carry
// no invoice amount but are still credited to the user.
func GetTopUpUserSummary(userID int) (TopUpUserSummary, error) {
	var summary TopUpUserSummary
	var orders []TopUp
	if err := billableTopUpDetailScope(DB.Select("id", "amount", "money", "payment_method", "payment_provider", "credited_quota_snapshot", "is_gift", "complete_time")).
		Where("user_id = ? AND status = ?", userID, common.TopUpStatusSuccess).
		Order("complete_time ASC").Find(&orders).Error; err != nil {
		return summary, err
	}
	for _, order := range orders {
		summary.SuccessCount++
		if order.IsGift {
			continue
		}
		summary.TotalCreditedQuota += creditedQuotaOrZero(&order)
		summary.TotalPaidMoney += order.Money
		if summary.FirstSuccessAt == 0 {
			summary.FirstSuccessAt = order.CompleteTime
		}
		summary.LastSuccessAt = order.CompleteTime
	}
	var gifts []TopUp
	if err := DB.Select("id", "amount", "money", "payment_method", "payment_provider", "credited_quota_snapshot").
		Where("user_id = ? AND status = ? AND is_gift = ?", userID, common.TopUpStatusSuccess, true).
		Find(&gifts).Error; err != nil {
		return summary, err
	}
	for _, gift := range gifts {
		summary.GiftCount++
		summary.GiftQuota += creditedQuotaOrZero(&gift)
	}
	summary.TotalCreditedQuota += summary.GiftQuota
	if err := billableTopUpDetailScope(DB.Model(&TopUp{})).Where("user_id = ?", userID).Count(&summary.OrderCount).Error; err != nil {
		return summary, err
	}
	return summary, nil
}
