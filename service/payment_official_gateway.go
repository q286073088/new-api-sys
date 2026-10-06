package service

import (
	"context"
	"crypto/rsa"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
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
	"github.com/wechatpay-apiv3/wechatpay-go/core/auth/validators"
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
	items map[int]officialWechatCertificateEntry
}{items: make(map[int]officialWechatCertificateEntry)}

type officialWechatCertificateEntry struct {
	visitor *downloader.CertificateDownloader
	loaded  time.Time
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

func newOfficialWechat(cfg setting.OfficialPaymentConfig) (*core.Client, *notify.Handler, error) {
	key, err := utils.LoadPrivateKey(cfg.PrivateKey)
	if err != nil {
		return nil, nil, err
	}
	if key.N.BitLen() < 2048 || cfg.CertificateSerial == "" {
		return nil, nil, errors.New("invalid merchant key or certificate serial")
	}
	var authOption core.ClientOption
	var handler *notify.Handler
	switch cfg.VerificationMode {
	case "public_key":
		publicKey, err := utils.LoadPublicKey(cfg.PublicKey)
		if err != nil {
			return nil, nil, err
		}
		if cfg.PublicKeyID == "" || publicKey.N.BitLen() < 2048 {
			return nil, nil, errors.New("invalid WeChat public key")
		}
		authOption = option.WithWechatPayPublicKeyAuthCipher(cfg.MerchantID, cfg.CertificateSerial, key, cfg.PublicKeyID, publicKey)
		handler = notify.NewNotifyHandler(cfg.APIv3Key, verifiers.NewSHA256WithRSAPubkeyVerifier(cfg.PublicKeyID, *publicKey))
	case "certificate":
		cert, err := utils.LoadCertificate(cfg.PlatformCertificate)
		if err != nil {
			return nil, nil, err
		}
		certs := []*x509.Certificate{cert}
		authOption = option.WithWechatPayAuthCipher(cfg.MerchantID, cfg.CertificateSerial, key, certs)
		handler = notify.NewNotifyHandler(cfg.APIv3Key, verifiers.NewSHA256WithRSAVerifier(core.NewCertificateMapWithList(certs)))
	default:
		return nil, nil, errors.New("unknown signature verification mode")
	}
	c, err := core.NewClient(context.Background(), authOption, option.WithHTTPClient(&http.Client{Timeout: 15 * time.Second}))
	if err == nil && cfg.VerificationMode == "certificate" && cfg.Version > 0 {
		officialWechatCertificates.Lock()
		defer officialWechatCertificates.Unlock()
		entry, ok := officialWechatCertificates.items[cfg.Version]
		if !ok || time.Since(entry.loaded) > 5*time.Minute {
			ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
			defer cancel()
			visitor, downloadErr := downloader.NewCertificateDownloader(ctx, cfg.MerchantID, key, cfg.CertificateSerial, cfg.APIv3Key)
			if downloadErr != nil {
				return nil, nil, errors.New("微信支付平台证书更新失败")
			}
			entry = officialWechatCertificateEntry{visitor: visitor, loaded: time.Now()}
			for version, cached := range officialWechatCertificates.items {
				if time.Since(cached.loaded) > time.Hour {
					delete(officialWechatCertificates.items, version)
				}
			}
			officialWechatCertificates.items[cfg.Version] = entry
		}
		verifier := verifiers.NewSHA256WithRSAVerifier(entry.visitor)
		c = core.NewClientWithValidator(c, validators.NewWechatPayResponseValidator(verifier))
		handler = notify.NewNotifyHandler(cfg.APIv3Key, verifier)
	}
	return c, handler, err
}

func validateOfficialClient(cfg setting.OfficialPaymentConfig) error {
	cfg.Version = 0 // Saving validates local key material without a network request.
	if cfg.Provider == model.PaymentProviderAlipayOfficial {
		key, err := ncrypto.DecodePrivateKey([]byte(cfg.PrivateKey)).PKCS1().RSAPrivateKey()
		if err != nil {
			key, err = ncrypto.DecodePrivateKey([]byte(cfg.PrivateKey)).PKCS8().RSAPrivateKey()
		}
		if err != nil || key.N.BitLen() < 2048 {
			return errors.New("invalid Alipay private key")
		}
		if cfg.VerificationMode == "certificate" {
			app, err := utils.LoadCertificate(cfg.AppCertificate)
			if err != nil {
				return err
			}
			appKey, ok := app.PublicKey.(*rsa.PublicKey)
			if !ok || !appKey.Equal(&key.PublicKey) {
				return errors.New("application certificate does not match private key")
			}
			platform, err := utils.LoadCertificate(cfg.PlatformCertificate)
			if err != nil {
				return err
			}
			publicKey, ok := platform.PublicKey.(*rsa.PublicKey)
			if !ok || publicKey.N.BitLen() < 2048 {
				return errors.New("invalid platform certificate")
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
					return err
				}
				if cert.SignatureAlgorithm == x509.SHA256WithRSA || cert.SignatureAlgorithm == x509.SHA1WithRSA {
					foundRoot = true
				}
			}
			if !foundRoot {
				return errors.New("invalid Alipay root certificate")
			}
		}
		_, err = newOfficialAlipay(cfg)
		return err
	}
	_, _, err := newOfficialWechat(cfg)
	return err
}

func createOfficialPayment(ctx context.Context, cfg setting.OfficialPaymentConfig, order *model.OfficialPaymentOrder, clientIP string) (string, string, error) {
	notifyURL := fmt.Sprintf("%s/api/payments/official/%s/%d/notify", strings.TrimRight(GetCallbackAddress(), "/"), order.Provider, order.ConfigVersion)
	returnURL := strings.TrimRight(system_setting.ServerAddress, "/") + "/wallet?official_order=" + url.QueryEscape(order.TradeNo)
	if order.Provider == model.PaymentProviderAlipayOfficial {
		c, err := newOfficialAlipay(cfg)
		if err != nil {
			return "", "", err
		}
		trade := alipay.Trade{NotifyURL: notifyURL, ReturnURL: returnURL, Subject: order.Subject, OutTradeNo: order.TradeNo,
			TotalAmount: decimal.NewFromInt(order.TotalCents).Div(decimal.NewFromInt(100)).StringFixed(2), SellerId: cfg.MerchantID,
			TimeExpire: time.Unix(order.ExpiresAt, 0).In(time.FixedZone("CST", 8*3600)).Format("2006-01-02 15:04:05")}
		var link *url.URL
		if order.Scene == "mobile" {
			trade.ProductCode = "QUICK_WAP_WAY"
			link, err = c.TradeWapPay(alipay.TradeWapPay{Trade: trade, TimeExpire: trade.TimeExpire, QuitURL: returnURL})
		} else {
			trade.ProductCode = "FAST_INSTANT_TRADE_PAY"
			link, err = c.TradePagePay(alipay.TradePagePay{Trade: trade})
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

func officialWechatReceipt(cfg setting.OfficialPaymentConfig, t *payments.Transaction) (model.OfficialPaymentReceipt, error) {
	if t == nil || t.OutTradeNo == nil || t.TransactionId == nil || t.Appid == nil || t.Mchid == nil || t.Amount == nil || t.Amount.Total == nil || t.Amount.Currency == nil {
		return model.OfficialPaymentReceipt{}, errors.New("incomplete WeChat payment receipt")
	}
	return model.OfficialPaymentReceipt{Provider: cfg.Provider, ConfigVersion: cfg.Version, TradeNo: *t.OutTradeNo,
		PlatformTradeNo: *t.TransactionId, AppID: *t.Appid, MerchantID: *t.Mchid, Currency: *t.Amount.Currency, TotalCents: *t.Amount.Total}, nil
}

func HandleOfficialPaymentNotify(ctx context.Context, provider string, version int, request *http.Request, ip string) error {
	cfg, err := model.GetOfficialPaymentConfig(provider, version)
	if err != nil {
		return err
	}
	if provider == model.PaymentProviderAlipayOfficial {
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
		if n.AppId != cfg.AppID || n.SellerId != cfg.MerchantID {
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
			PlatformTradeNo: n.TradeNo, AppID: n.AppId, MerchantID: n.SellerId, Currency: "CNY", TotalCents: cents}, ip)
	}
	_, handler, err := newOfficialWechat(cfg)
	if err != nil {
		return err
	}
	transaction := new(payments.Transaction)
	event, err := handler.ParseNotifyRequest(ctx, request, transaction)
	if err != nil {
		return err
	}
	if event.EventType != "TRANSACTION.SUCCESS" || transaction.TradeState == nil || *transaction.TradeState != "SUCCESS" {
		return nil
	}
	receipt, err := officialWechatReceipt(cfg, transaction)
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
	if order.Provider == model.PaymentProviderAlipayOfficial {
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
		if r.OutTradeNo != order.TradeNo {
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
				PlatformTradeNo: r.TradeNo, AppID: cfg.AppID, MerchantID: cfg.MerchantID, Currency: currency, TotalCents: cents}, ip)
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
