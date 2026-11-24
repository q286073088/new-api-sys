package service

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"math"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const OfficialPaymentMaxCents int64 = 100_000_000 // CNY 1 million per checkout.
var officialRequestID = regexp.MustCompile(`^[a-zA-Z0-9-]{16,64}$`)
var ErrOfficialPaymentQuoteChanged = errors.New("支付报价已变化，请重新确认")

type OfficialPaymentRequest struct {
	Provider  string `json:"provider"`
	Kind      string `json:"kind"`
	Scene     string `json:"scene"`
	Amount    int64  `json:"amount"`
	PlanID    int    `json:"plan_id"`
	QuoteID   string `json:"quote_id"`
	RequestID string `json:"request_id"`
}

type OfficialPaymentQuote struct {
	QuoteID    string                     `json:"quote_id"`
	TotalCents int64                      `json:"total_cents"`
	Currency   string                     `json:"currency"`
	Snapshot   model.OfficialPaymentOrder `json:"-"`
}

func OfficialPaymentCents(amount decimal.Decimal) (int64, error) {
	cents := amount.Mul(decimal.NewFromInt(100)).Round(0)
	if cents.LessThan(decimal.NewFromInt(1)) || cents.GreaterThan(decimal.NewFromInt(OfficialPaymentMaxCents)) {
		return 0, errors.New("支付金额必须在人民币 0.01 至 1000000 元之间")
	}
	return cents.IntPart(), nil
}

func QuoteOfficialPayment(userID int, req OfficialPaymentRequest) (*OfficialPaymentQuote, error) {
	if !operation_setting.IsPaymentComplianceConfirmed() {
		return nil, errors.New("在线支付未启用")
	}
	cfg, err := model.GetOfficialPaymentConfig(req.Provider, 0)
	if err != nil {
		return nil, err
	}
	if !cfg.Enabled || (req.Scene != "desktop" && req.Scene != "mobile") ||
		(req.Scene == "desktop" && !cfg.Desktop) || (req.Scene == "mobile" && !cfg.Mobile) {
		return nil, errors.New("当前支付场景未启用")
	}
	order := model.OfficialPaymentOrder{UserID: userID, Provider: req.Provider, ConfigVersion: cfg.Version, Kind: req.Kind,
		PlanID: req.PlanID, Amount: req.Amount, AppID: cfg.AppID, MerchantID: cfg.MerchantID, Scene: req.Scene, Currency: "CNY"}
	var money decimal.Decimal
	if req.Kind == "topup" {
		if req.PlanID != 0 || req.Amount <= 0 || req.Amount > common.MaxWalletQuota {
			return nil, errors.New("充值数量无效")
		}
		unit := common.QuotaPerUnit
		price := operation_setting.Price
		if unit <= 0 || math.IsNaN(unit) || math.IsInf(unit, 0) || price <= 0 || math.IsNaN(price) || math.IsInf(price, 0) {
			return nil, errors.New("充值兑换比例无效")
		}
		amount := decimal.NewFromInt(req.Amount)
		if operation_setting.GetQuotaDisplayType() == operation_setting.QuotaDisplayTypeTokens {
			amount = amount.Div(decimal.NewFromFloat(unit))
		}
		if amount.LessThan(decimal.NewFromInt(int64(operation_setting.MinTopUp))) {
			return nil, errors.New("充值数量低于最低充值限制")
		}
		// Keep the existing whole-unit credit rule in TOKENS display mode.
		order.Amount = amount.IntPart()
		order.CreditedQuota, err = common.WalletQuotaFromDecimalStrict(decimal.NewFromInt(order.Amount).Mul(decimal.NewFromFloat(unit)))
		if err != nil || order.CreditedQuota <= 0 {
			return nil, model.ErrInvalidTopUpQuota
		}
		if err = model.ValidateTopUpQuotaCapacity(userID, order.CreditedQuota); err != nil {
			return nil, err
		}
		group, err := model.GetUserGroup(userID, true)
		if err != nil {
			return nil, err
		}
		ratio := common.GetTopupGroupRatio(group)
		if ratio == 0 {
			ratio = 1
		}
		discount := 1.0
		if value, ok := operation_setting.GetPaymentSetting().AmountDiscount[int(req.Amount)]; ok {
			discount = value
		}
		if ratio <= 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) || discount <= 0 || math.IsNaN(discount) || math.IsInf(discount, 0) {
			return nil, errors.New("充值倍率无效")
		}
		money = amount.Mul(decimal.NewFromFloat(price)).Mul(decimal.NewFromFloat(ratio)).Mul(decimal.NewFromFloat(discount)).Round(2)
		order.ReferralBaseQuota, err = common.WalletQuotaFromDecimalStrict(money.Div(decimal.NewFromFloat(price)).Mul(decimal.NewFromFloat(unit)).Truncate(0))
		if err != nil {
			return nil, err
		}
		order.Subject = "账户余额充值"
	} else if req.Kind == "subscription" {
		if req.Amount != 0 || req.PlanID <= 0 {
			return nil, errors.New("套餐参数无效")
		}
		plan, err := model.GetSubscriptionPlanById(req.PlanID)
		if err != nil {
			return nil, err
		}
		if !plan.Enabled || plan.PriceAmount <= 0 || math.IsNaN(plan.PriceAmount) || math.IsInf(plan.PriceAmount, 0) || plan.Currency != "USD" {
			return nil, errors.New("套餐未启用或价格无效")
		}
		if plan.MaxPurchasePerUser > 0 {
			count, err := model.CountUserSubscriptionsByPlan(userID, plan.Id)
			if err != nil {
				return nil, err
			}
			if count >= int64(plan.MaxPurchasePerUser) {
				return nil, errors.New("已达到该套餐购买上限")
			}
		}
		rate := operation_setting.USDExchangeRate
		if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
			return nil, errors.New("人民币汇率无效")
		}
		order.ExchangeRate = decimal.NewFromFloat(rate).String()
		money = decimal.NewFromFloat(plan.PriceAmount).Mul(decimal.NewFromFloat(rate))
		order.Subject = "订阅套餐购买"
	} else {
		return nil, errors.New("支付业务类型无效")
	}
	order.TotalCents, err = OfficialPaymentCents(money)
	if err != nil {
		return nil, err
	}
	encoded, err := common.Marshal(order)
	if err != nil {
		return nil, err
	}
	// Include private snapshot fields explicitly: JSON intentionally omits them.
	digest := sha256.Sum256([]byte(fmt.Sprintf("%s:%d:%d:%d:%d:%d:%d:%s:%d:%s", encoded, userID, order.ConfigVersion, order.PlanID, order.Amount, order.CreditedQuota, order.ReferralBaseQuota, order.ExchangeRate, req.Amount, order.Subject)))
	return &OfficialPaymentQuote{QuoteID: fmt.Sprintf("%x", digest), TotalCents: order.TotalCents, Currency: "CNY", Snapshot: order}, nil
}

func CheckoutOfficialPayment(ctx context.Context, userID int, req OfficialPaymentRequest, clientIP string) (*model.OfficialPaymentOrder, error) {
	if !officialRequestID.MatchString(req.RequestID) {
		return nil, errors.New("invalid payment request ID")
	}
	digest := sha256.Sum256([]byte(fmt.Sprintf("%d:%s", userID, req.RequestID)))
	tradeNo := fmt.Sprintf("OP%x", digest[:15])
	created := false
	order, err := model.GetOfficialPaymentOrder(tradeNo, userID)
	if errors.Is(err, gorm.ErrRecordNotFound) {
		quote, err := QuoteOfficialPayment(userID, req)
		if err != nil {
			return nil, err
		}
		if req.QuoteID == "" || req.QuoteID != quote.QuoteID {
			return nil, ErrOfficialPaymentQuoteChanged
		}
		order = &quote.Snapshot
		order.QuoteID, order.RequestedAmount = req.QuoteID, req.Amount
		order.TradeNo, order.CreatedAt, order.ExpiresAt, order.Status = tradeNo, time.Now().Unix(), time.Now().Add(30*time.Minute).Unix(), common.TopUpStatusPending
		if err := model.CreateOfficialPaymentOrder(order); err != nil {
			// A concurrent retry can create the same order; never create another.
			order, err = model.GetOfficialPaymentOrder(tradeNo, userID)
			if err != nil {
				return nil, errors.New("创建支付订单失败")
			}
		} else {
			created = true
		}
	} else if err != nil {
		return nil, err
	}
	if order.QuoteID != req.QuoteID || order.RequestedAmount != req.Amount || order.Provider != req.Provider || order.Kind != req.Kind || order.Scene != req.Scene || order.PlanID != req.PlanID {
		return nil, errors.New("payment request ID already used")
	}
	if order.Status != common.TopUpStatusPending {
		return order, nil
	}
	// WeChat H5 links last only five minutes. A resumed checkout queries the
	// existing order before obtaining a fresh link under the same trade number.
	refreshH5 := order.Provider == model.PaymentProviderWechatOfficial && order.Scene == "mobile"
	if order.PaymentURL != "" && order.ExpiresAt > time.Now().Unix() && !refreshH5 {
		return order, nil
	}
	if !created {
		if order.NextCheckAt > time.Now().Unix() {
			return order, errors.New("订单正在确认中，请稍后使用同一订单重试")
		}
		if _, err := SyncOfficialPayment(ctx, order, userID, clientIP); err != nil {
			return order, err
		}
		order, err = model.GetOfficialPaymentOrder(tradeNo, userID)
		if err != nil || order.Status != common.TopUpStatusPending {
			return order, err
		}
	}
	if order.ExpiresAt <= time.Now().Unix() {
		return order, errors.New("订单已超过付款期限，请刷新支付状态")
	}
	cfg, err := model.GetOfficialPaymentConfig(order.Provider, order.ConfigVersion)
	if err != nil {
		return order, err
	}
	action, paymentURL, err := createOfficialPayment(ctx, cfg, order, clientIP)
	if err != nil {
		return order, errors.New("支付服务暂时不可用，请使用同一订单重试")
	}
	if err = model.SaveOfficialPaymentAction(tradeNo, action, paymentURL); err != nil {
		return order, err
	}
	order.Action, order.PaymentURL = action, paymentURL
	return order, nil
}

func SaveOfficialPaymentSettings(cfg setting.OfficialPaymentConfig) error {
	previous, err := model.GetOfficialPaymentConfig(cfg.Provider, 0)
	if err != nil {
		return err
	}
	if cfg.Version != previous.Version {
		return errors.New("支付配置已变化，请刷新后重试")
	}
	cfg.PrivateKey = normalizeOfficialKeyMaterial(cfg.PrivateKey)
	cfg.PublicKey = normalizeOfficialKeyMaterial(cfg.PublicKey)
	cfg.APIv3Key = strings.TrimSpace(cfg.APIv3Key)
	if cfg.PrivateKey == "" {
		cfg.PrivateKey = previous.PrivateKey
	}
	if cfg.APIv3Key == "" {
		cfg.APIv3Key = previous.APIv3Key
	}
	cfg.AppID, cfg.MerchantID = strings.TrimSpace(cfg.AppID), strings.TrimSpace(cfg.MerchantID)
	if cfg.Enabled {
		if !cfg.Desktop && !cfg.Mobile {
			return errors.New("请至少启用一种支付场景")
		}
		if cfg.AppID == "" || (cfg.Provider == model.PaymentProviderWechatOfficial && cfg.MerchantID == "") || len(cfg.AppID) > 64 || len(cfg.MerchantID) > 64 {
			return errors.New("应用 ID 或商户号无效")
		}
		if cfg.Provider != model.PaymentProviderAlipayAIWeb {
			callback, err := url.Parse(GetCallbackAddress())
			if err != nil || callback.Scheme != "https" || callback.Hostname() == "" || callback.User != nil || callback.RawQuery != "" || callback.Fragment != "" {
				return errors.New("请先配置 HTTPS 公网回调地址")
			}
		}
		if cfg.Provider == model.PaymentProviderWechatOfficial {
			if cfg.Sandbox || len(cfg.APIv3Key) != 32 {
				return errors.New("微信 API v3 密钥必须为 32 字节，不支持沙箱")
			}
			if cfg.Mobile {
				u, err := url.Parse(cfg.WebsiteURL)
				if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || cfg.WebsiteName == "" {
					return errors.New("请配置有效的 H5 网站名称及 HTTPS 地址")
				}
			}
		}
		if err := validateOfficialClient(cfg); err != nil {
			return err
		}
	}
	return model.SaveOfficialPaymentConfig(cfg)
}

type officialPaymentMaintenance struct{}

func (officialPaymentMaintenance) Type() string            { return "official_payment_reconciliation" }
func (officialPaymentMaintenance) Enabled() bool           { return true }
func (officialPaymentMaintenance) Interval() time.Duration { return time.Minute }
func (officialPaymentMaintenance) NewPayload() any         { return struct{}{} }
func (officialPaymentMaintenance) Run(ctx context.Context, task *model.SystemTask, runnerID string) {
	orders, err := model.DueOfficialPayments()
	failures := 0
	if err == nil {
		for i := range orders {
			if ctx.Err() != nil {
				err = ctx.Err()
				break
			}
			if _, syncErr := SyncOfficialPayment(ctx, &orders[i], 0, ""); syncErr != nil {
				failures++
			}
		}
	}
	status := model.SystemTaskStatusSucceeded
	message := ""
	if err != nil {
		status = model.SystemTaskStatusFailed
		message = "payment reconciliation unavailable"
	}
	_ = model.FinishSystemTask(task.TaskID, runnerID, status, map[string]any{"checked": len(orders), "retry_pending": failures}, message)
}
func init() { RegisterSystemTaskHandler(officialPaymentMaintenance{}) }
