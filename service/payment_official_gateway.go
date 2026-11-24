package service

import (
	"bytes"
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/shopspring/decimal"
	"github.com/smartwalle/alipay/v3"
	"github.com/smartwalle/ncrypto"
	"github.com/wechatpay-apiv3/wechatpay-go/core"
	"github.com/wechatpay-apiv3/wechatpay-go/core/auth"
	"github.com/wechatpay-apiv3/wechatpay-go/core/auth/verifiers"
	"github.com/wechatpay-apiv3/wechatpay-go/core/downloader"
	"github.com/wechatpay-apiv3/wechatpay-go/core/notify"
	"github.com/wechatpay-apiv3/wechatpay-go/core/option"
	"github.com/wechatpay-apiv3/wechatpay-go/services/payments"
	"github.com/wechatpay-apiv3/wechatpay-go/services/payments/h5"
	"github.com/wechatpay-apiv3/wechatpay-go/services/payments/native"
	"github.com/wechatpay-apiv3/wechatpay-go/utils"
)

var officialReceiptAmount = regexp.MustCompile(`^[0-9]{1,10}(\.[0-9]{1,2})?$`)

// Downloaders have no background goroutine. Entries are refreshed on use; an
// application restart can bootstrap through the SDK's authenticated APIv3
// certificate download even if the operator's original certificate rotated.
var officialWechatCertificates = struct {
	sync.Mutex
	items map[[32]byte]officialWechatCertificateEntry
}{items: make(map[[32]byte]officialWechatCertificateEntry)}

type officialWechatCertificateEntry struct {
	visitor *downloader.CertificateDownloader
	loaded  time.Time
	checked time.Time
}

func newOfficialAlipay(cfg setting.OfficialPaymentConfig) (*alipay.Client, error) {
	c, err := alipay.New(cfg.AppID, cfg.PrivateKey, !cfg.Sandbox, alipay.WithHTTPClient(&http.Client{Timeout: 15 * time.Second}))
	if err != nil {
		return nil, err
	}
	switch cfg.VerificationMode {
	case "public_key":
		err = c.LoadAliPayPublicKey(cfg.PublicKey)
	case "certificate":
		if err = c.LoadAppPublicCert(cfg.AppCertificate); err != nil {
			return nil, err
		}
		if err = c.LoadAliPayRootCert(cfg.RootCertificate); err != nil {
			return nil, err
		}
		err = c.LoadAliPayPublicCert(cfg.PlatformCertificate)
	default:
		return nil, errors.New("unknown signature verification mode")
	}
	return c, err
}

// The merchant's current credentials can change independently of an order's
// immutable app, merchant, and configuration version. Verification retains the
// original and later trusted keys to accept notices during rotation overlap.
type officialWechatVerifier struct {
	config       setting.OfficialPaymentConfig
	privateKey   *rsa.PrivateKey
	verifiers    []auth.Verifier
	apiKeys      []string
	certificates bool
}

func newOfficialWechat(cfg setting.OfficialPaymentConfig) (*core.Client, *officialWechatVerifier, error) {
	configs := []setting.OfficialPaymentConfig{cfg}
	if cfg.Version > 0 {
		var err error
		configs, err = model.OfficialPaymentConfigVersions(cfg.Provider, cfg.Version)
		if err != nil {
			return nil, nil, err
		}
	}
	v := &officialWechatVerifier{}
	seenKeys := make(map[string]bool)
	for _, candidate := range configs {
		if candidate.Provider != cfg.Provider || candidate.MerchantID != cfg.MerchantID {
			continue
		}
		key, err := utils.LoadPrivateKey(candidate.PrivateKey)
		if err != nil || key.N.BitLen() < 2048 || candidate.CertificateSerial == "" || len(candidate.APIv3Key) != 32 {
			continue
		}
		var verifier auth.Verifier
		switch candidate.VerificationMode {
		case "public_key":
			publicKey, err := utils.LoadPublicKey(candidate.PublicKey)
			if err != nil || publicKey.N.BitLen() < 2048 || candidate.PublicKeyID == "" {
				continue
			}
			verifier = verifiers.NewSHA256WithRSAPubkeyVerifier(candidate.PublicKeyID, *publicKey)
		case "certificate":
			cert, err := utils.LoadCertificate(candidate.PlatformCertificate)
			if err != nil {
				continue
			}
			publicKey, ok := cert.PublicKey.(*rsa.PublicKey)
			if !ok || publicKey.N.BitLen() < 2048 {
				continue
			}
			verifier = verifiers.NewSHA256WithRSAVerifier(core.NewCertificateMapWithList([]*x509.Certificate{cert}))
			v.certificates = true
		default:
			continue
		}
		if v.privateKey == nil {
			v.config, v.privateKey = candidate, key
		}
		v.verifiers = append(v.verifiers, verifier)
		if candidate.VerificationMode == "certificate" {
			officialWechatCertificates.Lock()
			cached := officialWechatCertificates.items[officialWechatCertificateCacheKey(candidate)]
			officialWechatCertificates.Unlock()
			if cached.visitor != nil {
				// Keep downloaded certificates usable while this merchant switches
				// to public-key mode or replaces its API v3 download credentials.
				v.verifiers = append(v.verifiers, verifiers.NewSHA256WithRSAVerifier(cached.visitor))
			}
		}
		if !seenKeys[candidate.APIv3Key] {
			v.apiKeys = append(v.apiKeys, candidate.APIv3Key)
			seenKeys[candidate.APIv3Key] = true
		}
	}
	if v.privateKey == nil {
		return nil, nil, errors.New("invalid WeChat merchant credentials")
	}
	client, err := core.NewClient(context.Background(),
		option.WithMerchantCredential(cfg.MerchantID, v.config.CertificateSerial, v.privateKey),
		option.WithVerifier(v), option.WithHTTPClient(&http.Client{Timeout: 15 * time.Second}))
	return client, v, err
}

func officialWechatCertificateCacheKey(cfg setting.OfficialPaymentConfig) [32]byte {
	// Include the credential material so an updated key cannot reuse a downloader
	// initialized with a retired API key, including after database replacement.
	return sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s\x00%s\x00%s", cfg.Version,
		cfg.MerchantID, cfg.CertificateSerial, cfg.PrivateKey, cfg.APIv3Key)))
}

func (v *officialWechatVerifier) certificateDownloader(ctx context.Context, force bool) (*downloader.CertificateDownloader, error) {
	cacheKey := officialWechatCertificateCacheKey(v.config)
	now := time.Now()
	officialWechatCertificates.Lock()
	entry := officialWechatCertificates.items[cacheKey]
	if (!force && entry.visitor != nil && now.Sub(entry.loaded) < 5*time.Minute) || now.Sub(entry.checked) < 15*time.Second {
		officialWechatCertificates.Unlock()
		if entry.visitor == nil {
			return nil, errors.New("WeChat certificate refresh pending")
		}
		return entry.visitor, nil
	}
	entry.checked = now
	officialWechatCertificates.items[cacheKey] = entry
	officialWechatCertificates.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	visitor, err := downloader.NewCertificateDownloader(ctx, v.config.MerchantID, v.privateKey, v.config.CertificateSerial, v.config.APIv3Key)
	if err != nil {
		if entry.visitor != nil {
			return entry.visitor, nil
		}
		return nil, errors.New("WeChat certificate refresh failed")
	}
	officialWechatCertificates.Lock()
	for key, cached := range officialWechatCertificates.items {
		if now.Sub(cached.checked) > time.Hour {
			delete(officialWechatCertificates.items, key)
		}
	}
	officialWechatCertificates.items[cacheKey] = officialWechatCertificateEntry{visitor: visitor, loaded: now, checked: now}
	officialWechatCertificates.Unlock()
	return visitor, nil
}

func (v *officialWechatVerifier) Verify(ctx context.Context, serial, message, signature string) error {
	knownSerial := false
	for _, verifier := range v.verifiers {
		if verifier.Verify(ctx, serial, message, signature) == nil {
			return nil
		}
		if configuredSerial, err := verifier.GetSerial(ctx); err == nil && configuredSerial == serial {
			knownSerial = true
		}
	}
	if !knownSerial && v.certificates && v.config.Version > 0 && !strings.HasPrefix(serial, "PUB_KEY_ID_") {
		visitor, err := v.certificateDownloader(ctx, false)
		if err == nil {
			if _, ok := visitor.Get(ctx, serial); ok {
				return verifiers.NewSHA256WithRSAVerifier(visitor).Verify(ctx, serial, message, signature)
			}
		}
		visitor, err = v.certificateDownloader(ctx, true)
		if err == nil {
			return verifiers.NewSHA256WithRSAVerifier(visitor).Verify(ctx, serial, message, signature)
		}
	}
	return errors.New("untrusted WeChat payment signature")
}

func (v *officialWechatVerifier) GetSerial(ctx context.Context) (string, error) {
	if v.config.VerificationMode == "certificate" && v.config.Version > 0 {
		visitor, err := v.certificateDownloader(ctx, false)
		if err == nil {
			return verifiers.NewSHA256WithRSAVerifier(visitor).GetSerial(ctx)
		}
	}
	return v.verifiers[0].GetSerial(ctx)
}

// Key material is routinely copied from environment files or documentation.
// Strip the wrapper pieces so a correct key is not rejected for paste artifacts.
func normalizeOfficialKeyMaterial(value string) string {
	value = strings.TrimSpace(strings.TrimPrefix(value, "\ufeff"))
	for strings.HasPrefix(value, "#") {
		_, rest, ok := strings.Cut(value, "\n")
		if !ok {
			return ""
		}
		value = strings.TrimSpace(rest)
	}
	value = trimOfficialKeyQuotes(value)
	if name, rest, ok := strings.Cut(value, "="); ok && name != "" && len(name) <= 64 {
		envName := true
		for _, r := range name {
			if (r < 'A' || r > 'Z') && (r < '0' || r > '9') && r != '_' {
				envName = false
				break
			}
		}
		if envName {
			value = strings.TrimSpace(rest)
		}
	}
	value = trimOfficialKeyQuotes(value)
	if strings.HasPrefix(value, "-----BEGIN") {
		return value
	}
	return strings.Join(strings.Fields(value), "")
}

func trimOfficialKeyQuotes(value string) string {
	if len(value) < 2 {
		return value
	}
	if (value[0] == '"' && value[len(value)-1] == '"') || (value[0] == '\'' && value[len(value)-1] == '\'') {
		return strings.TrimSpace(value[1 : len(value)-1])
	}
	return value
}

func validateOfficialClient(cfg setting.OfficialPaymentConfig) error {
	cfg.Version = 0 // Saving validates local key material without a network request.
	if model.IsOfficialAlipayProvider(cfg.Provider) {
		key, err := ncrypto.DecodePrivateKey([]byte(cfg.PrivateKey)).PKCS1().RSAPrivateKey()
		if err != nil {
			key, err = ncrypto.DecodePrivateKey([]byte(cfg.PrivateKey)).PKCS8().RSAPrivateKey()
		}
		if err != nil || key.N.BitLen() < 2048 {
			return errors.New("应用私钥无效：请填写支付宝密钥工具生成的原始私钥，不能带变量名前缀、引号或说明文字")
		}
		switch cfg.VerificationMode {
		case "public_key":
			publicKey, err := ncrypto.DecodePublicKey([]byte(cfg.PublicKey)).PKIX().RSAPublicKey()
			if err != nil || publicKey.N.BitLen() < 2048 {
				return errors.New("支付宝公钥无效：请填写开放平台应用详情中的支付宝公钥，不是应用公钥")
			}
			if publicKey.Equal(&key.PublicKey) {
				return errors.New("支付宝公钥不能与应用公钥相同：请填写开放平台应用详情中的支付宝公钥")
			}
		case "certificate":
			app, err := utils.LoadCertificate(cfg.AppCertificate)
			if err != nil {
				return errors.New("应用公钥证书无效")
			}
			appKey, ok := app.PublicKey.(*rsa.PublicKey)
			if !ok || !appKey.Equal(&key.PublicKey) {
				return errors.New("应用公钥证书与应用私钥不匹配")
			}
			platform, err := utils.LoadCertificate(cfg.PlatformCertificate)
			if err != nil {
				return errors.New("支付宝公钥证书无效")
			}
			publicKey, ok := platform.PublicKey.(*rsa.PublicKey)
			if !ok || publicKey.N.BitLen() < 2048 {
				return errors.New("支付宝公钥证书无效")
			}
			remaining := []byte(cfg.RootCertificate)
			foundRoot := false
			for len(remaining) > 0 {
				block, rest := pem.Decode(remaining)
				if block == nil {
					break
				}
				remaining = rest
				cert, err := x509.ParseCertificate(block.Bytes)
				if err != nil {
					return errors.New("支付宝根证书无效")
				}
				if cert.SignatureAlgorithm == x509.SHA256WithRSA || cert.SignatureAlgorithm == x509.SHA1WithRSA {
					foundRoot = true
				}
			}
			if !foundRoot {
				return errors.New("支付宝根证书无效")
			}
		default:
			return errors.New("验签模式无效：请选择公钥或证书")
		}
		_, err = newOfficialAlipay(cfg)
		return err
	}
	if _, _, err := newOfficialWechat(cfg); err != nil {
		return fmt.Errorf("微信支付商户密钥或证书配置无效：%w", err)
	}
	return nil
}

func createOfficialPayment(ctx context.Context, cfg setting.OfficialPaymentConfig, order *model.OfficialPaymentOrder, clientIP string) (string, string, error) {
	callbackAddress := strings.TrimRight(GetCallbackAddress(), "/")
	callback, callbackErr := url.Parse(callbackAddress)
	notifyURL := ""
	if callbackErr == nil && callback.Scheme == "https" && callback.Hostname() != "" && callback.User == nil && callback.RawQuery == "" && callback.Fragment == "" {
		notifyURL = fmt.Sprintf("%s/api/payments/official/%s/%d/notify", callbackAddress, order.Provider, order.ConfigVersion)
	} else if order.Provider != model.PaymentProviderAlipayAIWeb {
		return "", "", errors.New("invalid official payment notification URL")
	}
	returnURL := strings.TrimRight(system_setting.ServerAddress, "/") + "/wallet?official_order=" + url.QueryEscape(order.TradeNo)
	if model.IsOfficialAlipayProvider(order.Provider) {
		c, err := newOfficialAlipay(cfg)
		if err != nil {
			return "", "", err
		}
		trade := alipay.Trade{NotifyURL: notifyURL, ReturnURL: returnURL, Subject: order.Subject, OutTradeNo: order.TradeNo,
			PassbackParams: order.TradeNo,
			TotalAmount:    decimal.NewFromInt(order.TotalCents).Div(decimal.NewFromInt(100)).StringFixed(2), SellerId: cfg.MerchantID,
			TimeExpire: time.Unix(order.ExpiresAt, 0).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")}
		var link *url.URL
		if order.Scene == "mobile" && order.Provider != model.PaymentProviderAlipayAIWeb {
			trade.ProductCode = "QUICK_WAP_WAY"
			link, err = c.TradeWapPay(alipay.TradeWapPay{Trade: trade, TimeExpire: trade.TimeExpire, QuitURL: returnURL})
		} else {
			trade.ProductCode = "FAST_INSTANT_TRADE_PAY"
			integrationType := ""
			if order.Provider == model.PaymentProviderAlipayAIWeb {
				integrationType = "PCWEB"
			}
			link, err = c.TradePagePay(alipay.TradePagePay{Trade: trade, IntegrationType: integrationType})
		}
		if err != nil {
			return "", "", err
		}
		return "redirect", link.String(), nil
	}
	c, _, err := newOfficialWechat(cfg)
	if err != nil {
		return "", "", err
	}
	expiry := time.Unix(order.ExpiresAt, 0)
	if order.Scene == "mobile" {
		svc := h5.H5ApiService{Client: c}
		r, _, err := svc.Prepay(ctx, h5.PrepayRequest{Appid: &cfg.AppID, Mchid: &cfg.MerchantID, Description: &order.Subject,
			OutTradeNo: &order.TradeNo, TimeExpire: &expiry, NotifyUrl: &notifyURL, Amount: &h5.Amount{Total: &order.TotalCents, Currency: core.String("CNY")},
			SceneInfo: &h5.SceneInfo{PayerClientIp: &clientIP, H5Info: &h5.H5Info{Type: core.String("Wap"), AppName: &cfg.WebsiteName, AppUrl: &cfg.WebsiteURL}}})
		if err != nil {
			return "", "", err
		}
		if r == nil || r.H5Url == nil {
			return "", "", errors.New("missing H5 payment URL")
		}
		link, err := url.Parse(*r.H5Url)
		if err != nil {
			return "", "", err
		}
		query := link.Query()
		query.Set("redirect_url", returnURL)
		link.RawQuery = query.Encode()
		return "redirect", link.String(), nil
	}
	svc := native.NativeApiService{Client: c}
	r, _, err := svc.Prepay(ctx, native.PrepayRequest{Appid: &cfg.AppID, Mchid: &cfg.MerchantID, Description: &order.Subject,
		OutTradeNo: &order.TradeNo, TimeExpire: &expiry, NotifyUrl: &notifyURL, Amount: &native.Amount{Total: &order.TotalCents, Currency: core.String("CNY")}})
	if err != nil {
		return "", "", err
	}
	if r == nil || r.CodeUrl == nil {
		return "", "", errors.New("missing QR payment URL")
	}
	return "qrcode", *r.CodeUrl, nil
}

func alipayReceiptAmount(value string) (int64, error) {
	if !officialReceiptAmount.MatchString(value) {
		return 0, errors.New("invalid payment receipt amount")
	}
	amount, err := decimal.NewFromString(value)
	if err != nil {
		return 0, err
	}
	return OfficialPaymentCents(amount)
}

// The total and merchant receipt can include discounts or subsidies. Cash
// commissions use only the verified buyer payment, without a total fallback.
func officialAlipayPayment(currency, amount string, totalCents int64) *model.TopUpPayment {
	payment, err := model.VerifiedTopUpPayment(currency, amount)
	if err != nil || payment.PaidAmount > totalCents {
		return nil
	}
	return payment
}

func officialWechatReceipt(cfg setting.OfficialPaymentConfig, t *payments.Transaction) (model.OfficialPaymentReceipt, error) {
	if t == nil || t.OutTradeNo == nil || t.TransactionId == nil || t.Appid == nil || t.Mchid == nil || t.Amount == nil || t.Amount.Total == nil || t.Amount.Currency == nil {
		return model.OfficialPaymentReceipt{}, errors.New("incomplete WeChat payment receipt")
	}
	receipt := model.OfficialPaymentReceipt{Provider: cfg.Provider, ConfigVersion: cfg.Version, TradeNo: *t.OutTradeNo,
		PlatformTradeNo: *t.TransactionId, AppID: *t.Appid, MerchantID: *t.Mchid, Currency: *t.Amount.Currency, TotalCents: *t.Amount.Total}
	// Total validates the checkout. Only the signed payer amount represents
	// customer cash after discounts; omitted fields must never fall back to total.
	if t.Amount.PayerTotal != nil && t.Amount.PayerCurrency != nil && *t.Amount.PayerTotal <= *t.Amount.Total {
		receipt.Payment = &model.TopUpPayment{Currency: *t.Amount.PayerCurrency, PaidAmount: *t.Amount.PayerTotal}
	}
	return receipt, nil
}

func HandleOfficialPaymentNotify(ctx context.Context, provider string, version int, request *http.Request, ip string) error {
	cfg, err := model.GetOfficialPaymentConfig(provider, version)
	if err != nil {
		return err
	}
	if model.IsOfficialAlipayProvider(provider) {
		if err = request.ParseForm(); err != nil {
			return err
		}
		for _, values := range request.PostForm {
			if len(values) != 1 {
				return errors.New("duplicate notification parameter")
			}
		}
		c, err := newOfficialAlipay(cfg)
		if err != nil {
			return err
		}
		n, err := c.DecodeNotification(ctx, request.PostForm)
		if err != nil {
			return err
		}
		if n.NotifyType == "" {
			return errors.New("missing Alipay notification type")
		}
		if n.NotifyType != alipay.NotifyTypeTradeStatusSync {
			return nil
		}
		// Refunds, chargebacks, and other fund operations can reuse the same
		// trade number. A verified notification for one of those events must be
		// acknowledged without settling the original checkout.
		if n.OutRequestNo != "" || n.OutBizNo != "" || n.RefundStatus != "" || n.RefundAmount != "" ||
			n.RefundFee != "" || n.GmtRefund != "" || n.DBackStatus != "" || n.DBackAmount != "" {
			return nil
		}
		if n.OutTradeNo == "" || n.TradeNo == "" || n.AppId == "" || n.SellerId == "" || n.TotalAmount == "" {
			return errors.New("incomplete Alipay payment notification")
		}
		if n.AppId != cfg.AppID || n.SellerId == "" || len(n.SellerId) > 64 || (cfg.MerchantID != "" && n.SellerId != cfg.MerchantID) {
			return model.ErrPaymentMethodMismatch
		}
		if n.PassbackParams != "" && n.PassbackParams != n.OutTradeNo {
			return model.ErrPaymentMethodMismatch
		}
		if n.TradeStatus != alipay.TradeStatusSuccess && n.TradeStatus != alipay.TradeStatusFinished {
			return nil
		}
		cents, err := alipayReceiptAmount(n.TotalAmount)
		if err != nil {
			return err
		}
		return model.CompleteOfficialPayment(model.OfficialPaymentReceipt{Provider: provider, ConfigVersion: version, TradeNo: n.OutTradeNo,
			PlatformTradeNo: n.TradeNo, AppID: n.AppId, MerchantID: n.SellerId, Currency: "CNY", TotalCents: cents, Payment: officialAlipayPayment("CNY", n.BuyerPayAmount, cents)}, ip)
	}
	_, verifier, err := newOfficialWechat(cfg)
	if err != nil {
		return err
	}
	body, err := io.ReadAll(request.Body)
	_ = request.Body.Close()
	if err != nil {
		return err
	}
	// SDK validation always precedes decryption. Keep signing and encryption
	// key rotation independent, and retry only locally over trusted key material.
	var transaction payments.Transaction
	var event *notify.Request
	for _, apiKey := range verifier.apiKeys {
		handler, handlerErr := notify.NewRSANotifyHandler(apiKey, verifier)
		if handlerErr != nil {
			continue
		}
		request.Body = io.NopCloser(bytes.NewReader(body))
		event, err = handler.ParseNotifyRequest(ctx, request, &transaction)
		if err == nil {
			break
		}
	}
	if err != nil || event == nil {
		return errors.New("invalid WeChat payment notification")
	}
	if event.EventType != "TRANSACTION.SUCCESS" || transaction.TradeState == nil || *transaction.TradeState != "SUCCESS" {
		return nil
	}
	receipt, err := officialWechatReceipt(cfg, &transaction)
	if err != nil {
		return err
	}
	return model.CompleteOfficialPayment(receipt, ip)
}

func SyncOfficialPayment(ctx context.Context, order *model.OfficialPaymentOrder, userID int, ip string) (*model.OfficialPaymentOrder, error) {
	if userID > 0 && order.UserID != userID {
		return nil, model.ErrTopUpNotFound
	}
	claimed, err := model.ClaimOfficialPaymentCheck(order.TradeNo)
	if err != nil {
		return nil, err
	}
	if !claimed {
		return model.GetOfficialPaymentOrder(order.TradeNo, userID)
	}
	cfg, err := model.GetOfficialPaymentConfig(order.Provider, order.ConfigVersion)
	if err != nil {
		return nil, err
	}
	if model.IsOfficialAlipayProvider(order.Provider) {
		c, err := newOfficialAlipay(cfg)
		if err != nil {
			return nil, err
		}
		r, err := c.TradeQuery(ctx, alipay.TradeQuery{OutTradeNo: order.TradeNo})
		if err != nil {
			return nil, errors.New("支付宝查单暂时不可用")
		}
		if !r.IsSuccess() {
			if r.SubCode == "ACQ.TRADE_NOT_EXIST" {
				if order.ExpiresAt <= time.Now().Unix() {
					if err := model.ExpireOfficialPayment(order.TradeNo); err != nil {
						return nil, err
					}
					return model.GetOfficialPaymentOrder(order.TradeNo, userID)
				}
				return order, nil
			}
			return nil, errors.New("支付宝查单失败")
		}
		if r.OutTradeNo != order.TradeNo || (r.PassbackParams != "" && r.PassbackParams != order.TradeNo) {
			return nil, model.ErrPaymentMethodMismatch
		}
		if r.TradeStatus == alipay.TradeStatusSuccess || r.TradeStatus == alipay.TradeStatusFinished {
			cents, err := alipayReceiptAmount(r.TotalAmount)
			if err != nil {
				return nil, err
			}
			currency := r.TransCurrency
			if currency == "" {
				currency = "CNY"
			}
			err = model.CompleteOfficialPayment(model.OfficialPaymentReceipt{Provider: cfg.Provider, ConfigVersion: cfg.Version, TradeNo: r.OutTradeNo,
				PlatformTradeNo: r.TradeNo, AppID: cfg.AppID, MerchantID: cfg.MerchantID, Currency: currency, TotalCents: cents, Payment: officialAlipayPayment(currency, r.BuyerPayAmount, cents)}, ip)
			if err != nil {
				return nil, err
			}
		} else if r.TradeStatus == alipay.TradeStatusClosed {
			if err = model.ExpireOfficialPayment(order.TradeNo); err != nil {
				return nil, err
			}
		} else if order.ExpiresAt <= time.Now().Unix() {
			closed, err := c.TradeClose(ctx, alipay.TradeClose{OutTradeNo: order.TradeNo})
			if err != nil || !closed.IsSuccess() {
				return nil, errors.New("支付宝关单待重试")
			}
			if err = model.ExpireOfficialPayment(order.TradeNo); err != nil {
				return nil, err
			}
		}
	} else {
		c, _, err := newOfficialWechat(cfg)
		if err != nil {
			return nil, err
		}
		svc := native.NativeApiService{Client: c}
		r, _, err := svc.QueryOrderByOutTradeNo(ctx, native.QueryOrderByOutTradeNoRequest{OutTradeNo: &order.TradeNo, Mchid: &cfg.MerchantID})
		if err != nil {
			var apiErr *core.APIError
			if errors.As(err, &apiErr) && apiErr.Code == "ORDER_NOT_EXIST" {
				if order.ExpiresAt <= time.Now().Unix() {
					if err := model.ExpireOfficialPayment(order.TradeNo); err != nil {
						return nil, err
					}
					return model.GetOfficialPaymentOrder(order.TradeNo, userID)
				}
				return order, nil
			}
			return nil, errors.New("微信支付查单暂时不可用")
		}
		if r == nil || r.TradeState == nil || r.OutTradeNo == nil || *r.OutTradeNo != order.TradeNo || r.Appid == nil || *r.Appid != cfg.AppID || r.Mchid == nil || *r.Mchid != cfg.MerchantID {
			return nil, model.ErrPaymentMethodMismatch
		}
		if *r.TradeState == "SUCCESS" {
			receipt, err := officialWechatReceipt(cfg, r)
			if err != nil {
				return nil, err
			}
			if err = model.CompleteOfficialPayment(receipt, ip); err != nil {
				return nil, err
			}
		} else if *r.TradeState == "CLOSED" || *r.TradeState == "REVOKED" {
			if err = model.ExpireOfficialPayment(order.TradeNo); err != nil {
				return nil, err
			}
		} else if order.ExpiresAt <= time.Now().Unix() {
			if _, err = svc.CloseOrder(ctx, native.CloseOrderRequest{OutTradeNo: &order.TradeNo, Mchid: &cfg.MerchantID}); err != nil {
				return nil, errors.New("微信支付关单待重试")
			}
			if err = model.ExpireOfficialPayment(order.TradeNo); err != nil {
				return nil, err
			}
		}
	}
	return model.GetOfficialPaymentOrder(order.TradeNo, userID)
}
