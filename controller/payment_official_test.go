package controller

import (
	"bytes"
	"context"
	"crypto"
	"crypto/aes"
	"crypto/cipher"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"math"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"
	"github.com/gin-gonic/gin"
	"github.com/shopspring/decimal"
	"github.com/smartwalle/alipay/v3"
	"github.com/smartwalle/ncrypto"
	"github.com/smartwalle/nsign"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

type officialPaymentTransport func(*http.Request) (*http.Response, error)

func (f officialPaymentTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

type officialGatewayFixture struct {
	failQuery, failClose               bool
	certificate                        string
	badCipher                          bool
	config                             setting.OfficialPaymentConfig
	sellerID                           string
	platformKey                        *rsa.PrivateKey
	order                              *model.OfficialPaymentOrder
	paid, closed, notFound, failPrepay bool
	prepayCalls                        int
	lastPayload                        map[string]any
	payerCents                         *int64
	queryPassback                      string
	notificationOverrides              url.Values
}

func newOfficialGatewayFixture(t *testing.T, provider string) *officialGatewayFixture {
	t.Helper()
	db := setupEpayDomainPayments(t)
	require.NoError(t, db.AutoMigrate(&model.OfficialPaymentConfigVersion{}, &model.OfficialPaymentOrder{}))
	merchant, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	platform, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	public, err := x509.MarshalPKIXPublicKey(&platform.PublicKey)
	require.NoError(t, err)
	private, err := x509.MarshalPKCS8PrivateKey(merchant)
	require.NoError(t, err)
	fixture := &officialGatewayFixture{platformKey: platform, config: setting.OfficialPaymentConfig{
		Provider: provider, Enabled: true, Desktop: true, Mobile: true, AppID: "test-app", MerchantID: "test-merchant", VerificationMode: "public_key",
		PrivateKey: string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private})),
		PublicKey:  string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public})), PublicKeyID: "PUB_KEY_ID_TEST",
		CertificateSerial: "SERIAL", APIv3Key: "12345678901234567890123456789012", WebsiteURL: "https://console.example", WebsiteName: "Test store",
	}}
	require.NoError(t, service.SaveOfficialPaymentSettings(fixture.config))
	fixture.config, err = model.GetOfficialPaymentConfig(provider, 0)
	require.NoError(t, err)
	old := http.DefaultTransport
	http.DefaultTransport = officialPaymentTransport(func(r *http.Request) (*http.Response, error) { return fixture.respond(t, r) })
	t.Cleanup(func() { http.DefaultTransport = old })
	return fixture
}

func (f *officialGatewayFixture) signature(t *testing.T, body string) string {
	t.Helper()
	digest := sha256.Sum256([]byte(body))
	signature, err := rsa.SignPKCS1v15(rand.Reader, f.platformKey, crypto.SHA256, digest[:])
	require.NoError(t, err)
	return base64.StdEncoding.EncodeToString(signature)
}

func (f *officialGatewayFixture) transaction() map[string]any {
	state := "NOTPAY"
	if f.paid {
		state = "SUCCESS"
	}
	if f.closed {
		state = "CLOSED"
	}
	amount := map[string]any{"total": f.order.TotalCents, "currency": "CNY"}
	if f.payerCents != nil {
		amount["payer_total"], amount["payer_currency"] = *f.payerCents, "CNY"
	}
	return map[string]any{"appid": f.config.AppID, "mchid": f.config.MerchantID, "out_trade_no": f.order.TradeNo, "transaction_id": "upstream-" + f.order.TradeNo,
		"trade_state": state, "amount": amount}
}

func (f *officialGatewayFixture) respond(t *testing.T, r *http.Request) (*http.Response, error) {
	t.Helper()
	status := http.StatusOK
	var body string
	if strings.Contains(r.URL.Host, "alipay") {
		require.NoError(t, r.ParseForm())
		method := r.Form.Get("method")
		if (f.failQuery && method == "alipay.trade.query") || (f.failClose && method == "alipay.trade.close") {
			return nil, errors.New("simulated network error")
		}
		payload := map[string]any{"code": "10000", "msg": "Success", "out_trade_no": f.order.TradeNo, "trade_no": "upstream-" + f.order.TradeNo,
			"trade_status": "WAIT_BUYER_PAY", "total_amount": fmt.Sprintf("%.2f", float64(f.order.TotalCents)/100)}
		if f.payerCents != nil {
			payload["buyer_pay_amount"] = decimal.NewFromInt(*f.payerCents).Div(decimal.NewFromInt(100)).StringFixed(2)
		}
		passback := f.order.TradeNo
		if f.queryPassback != "" {
			passback = f.queryPassback
		}
		payload["passback_params"] = passback
		if f.paid {
			payload["trade_status"] = "TRADE_SUCCESS"
		}
		if f.closed {
			payload["trade_status"] = "TRADE_CLOSED"
		}
		if f.notFound {
			payload["code"] = "40004"
			payload["sub_code"] = "ACQ.TRADE_NOT_EXIST"
		}
		if method == "alipay.trade.close" {
			f.closed = true
		}
		encoded := common.GetJsonString(payload)
		body = fmt.Sprintf(`{%q:%s,"sign":%q}`, strings.ReplaceAll(method, ".", "_")+"_response", encoded, f.signature(t, encoded))
	} else {
		if (f.failQuery && r.Method == http.MethodGet) || (f.failClose && strings.HasSuffix(r.URL.Path, "/close")) {
			return nil, errors.New("simulated network error")
		}
		switch {
		case r.URL.Path == "/v3/certificates":
			block, err := aes.NewCipher([]byte(f.config.APIv3Key))
			require.NoError(t, err)
			gcm, err := cipher.NewGCM(block)
			require.NoError(t, err)
			ciphertext := gcm.Seal(nil, []byte("123456789012"), []byte(f.certificate), []byte("certificate"))
			body = common.GetJsonString(map[string]any{"data": []any{map[string]any{
				"serial_no": f.config.PublicKeyID, "effective_time": time.Now().Add(-time.Hour).Format(time.RFC3339), "expire_time": time.Now().Add(time.Hour).Format(time.RFC3339),
				"encrypt_certificate": map[string]any{"algorithm": "AEAD_AES_256_GCM", "nonce": "123456789012", "associated_data": "certificate", "ciphertext": base64.StdEncoding.EncodeToString(ciphertext)},
			}}})
		case r.Method == http.MethodPost && !strings.HasSuffix(r.URL.Path, "/close"):
			f.prepayCalls++
			if f.failPrepay {
				return nil, errors.New("simulated timeout")
			}
			require.NoError(t, common.DecodeJson(r.Body, &f.lastPayload))
			body = `{"code_url":"weixin://wxpay/bizpayurl?pr=test"}`
			if strings.HasSuffix(r.URL.Path, "/h5") {
				body = `{"h5_url":"https://wx.tenpay.com/cgi-bin/mmpayweb-bin/checkmweb?prepay_id=test"}`
			}
		case strings.HasSuffix(r.URL.Path, "/close"):
			f.closed = true
			status = http.StatusNoContent
		default:
			body = common.GetJsonString(f.transaction())
			if f.notFound {
				status = http.StatusNotFound
				body = `{"code":"ORDER_NOT_EXIST","message":"missing"}`
			}
		}
	}
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body)), Header: http.Header{
		"Content-Type": []string{"application/json"}, "Wechatpay-Serial": []string{f.config.PublicKeyID}, "Wechatpay-Timestamp": []string{timestamp},
		"Wechatpay-Nonce": []string{"test-nonce"}, "Wechatpay-Signature": []string{f.signature(t, timestamp+"\ntest-nonce\n"+body+"\n")},
	}, Request: r}, nil
}

func (f *officialGatewayFixture) notification(t *testing.T, wrongAmount, badSignature bool) *http.Request {
	t.Helper()
	path := fmt.Sprintf("/api/payments/official/%s/%d/notify", f.config.Provider, f.config.Version)
	if model.IsOfficialAlipayProvider(f.config.Provider) {
		money := fmt.Sprintf("%.2f", float64(f.order.TotalCents)/100)
		if wrongAmount {
			money = "0.01"
		}
		sellerID := f.config.MerchantID
		if f.sellerID != "" {
			sellerID = f.sellerID
		}
		values := url.Values{"notify_type": {alipay.NotifyTypeTradeStatusSync}, "app_id": {f.config.AppID}, "seller_id": {sellerID}, "out_trade_no": {f.order.TradeNo},
			"trade_no": {"upstream-" + f.order.TradeNo}, "passback_params": {f.order.TradeNo}, "total_amount": {money}, "trade_status": {"TRADE_SUCCESS"}, "sign_type": {"RSA2"}}
		if f.payerCents != nil {
			values.Set("buyer_pay_amount", decimal.NewFromInt(*f.payerCents).Div(decimal.NewFromInt(100)).StringFixed(2))
		}
		for key, override := range f.notificationOverrides {
			values[key] = append([]string(nil), override...)
		}
		signer, err := alipay.New("test", string(pem.EncodeToMemory(&pem.Block{Type: "RSA PRIVATE KEY", Bytes: x509.MarshalPKCS1PrivateKey(f.platformKey)})), true)
		require.NoError(t, err)
		sign, err := signer.SignValues(values, nsign.WithIgnore("sign_type"))
		require.NoError(t, err)
		values.Set("sign", base64.StdEncoding.EncodeToString(sign))
		if badSignature {
			values.Set("sign", "invalid")
		}
		r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(values.Encode()))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		return r
	}
	transaction := f.transaction()
	transaction["trade_state"] = "SUCCESS"
	if wrongAmount {
		transaction["amount"] = map[string]any{"total": 1, "currency": "CNY"}
	}
	block, err := aes.NewCipher([]byte(f.config.APIv3Key))
	require.NoError(t, err)
	gcm, err := cipher.NewGCM(block)
	require.NoError(t, err)
	ciphertext := gcm.Seal(nil, []byte("123456789012"), []byte(common.GetJsonString(transaction)), []byte("transaction"))
	if f.badCipher {
		ciphertext[0] ^= 1
	}
	body := common.GetJsonString(map[string]any{"id": "notice-1", "event_type": "TRANSACTION.SUCCESS", "resource_type": "encrypt-resource",
		"resource": map[string]any{"algorithm": "AEAD_AES_256_GCM", "original_type": "transaction", "nonce": "123456789012", "associated_data": "transaction", "ciphertext": base64.StdEncoding.EncodeToString(ciphertext)}})
	r := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	timestamp := strconv.FormatInt(time.Now().Unix(), 10)
	r.Header.Set("Wechatpay-Serial", f.config.PublicKeyID)
	r.Header.Set("Wechatpay-Timestamp", timestamp)
	r.Header.Set("Wechatpay-Nonce", "notice")
	r.Header.Set("Wechatpay-Signature", f.signature(t, timestamp+"\nnotice\n"+body+"\n"))
	if badSignature {
		r.Header.Set("Wechatpay-Signature", "invalid")
	}
	return r
}

func TestOfficialPaymentGatewayLifecycle(t *testing.T) {
	for _, provider := range []string{model.PaymentProviderAlipayOfficial, model.PaymentProviderAlipayAIWeb, model.PaymentProviderWechatOfficial} {
		for _, scene := range []string{"desktop", "mobile"} {
			for _, kind := range []string{"topup", "subscription"} {
				t.Run(provider+"/"+scene+"/"+kind, func(t *testing.T) {
					f := newOfficialGatewayFixture(t, provider)
					oldRate := operation_setting.USDExchangeRate
					operation_setting.USDExchangeRate = 7.3
					t.Cleanup(func() { operation_setting.USDExchangeRate = oldRate })
					request := service.OfficialPaymentRequest{Provider: provider, Kind: kind, Scene: scene, Amount: 10, RequestID: "test-request-00000001"}
					if kind == "subscription" {
						request.Amount = 0
						request.PlanID = 91
						require.NoError(t, model.DB.Create(&model.SubscriptionPlan{Id: 91, Title: "Plan", Currency: "USD", PriceAmount: 1.23, Enabled: true, DurationUnit: "month", DurationValue: 1}).Error)
					}
					quote, err := service.QuoteOfficialPayment(3, request)
					require.NoError(t, err)
					want := int64(1000)
					if kind == "subscription" {
						want = 898
					}
					assert.Equal(t, want, quote.TotalCents)
					request.QuoteID = quote.QuoteID
					f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
					require.NoError(t, err)
					assert.Len(t, f.order.TradeNo, 32)
					if model.IsOfficialAlipayProvider(provider) {
						u, err := url.Parse(f.order.PaymentURL)
						require.NoError(t, err)
						method := "alipay.trade.page.pay"
						if scene == "mobile" && provider != model.PaymentProviderAlipayAIWeb {
							method = "alipay.trade.wap.pay"
						}
						assert.Equal(t, method, u.Query().Get("method"))
						var biz map[string]any
						require.NoError(t, common.UnmarshalJsonStr(u.Query().Get("biz_content"), &biz))
						assert.NotEmpty(t, biz["time_expire"])
					} else {
						assert.Equal(t, float64(want), f.lastPayload["amount"].(map[string]any)["total"])
					}
					cfg := f.config
					cfg.Enabled = false
					require.NoError(t, service.SaveOfficialPaymentSettings(cfg))
					for _, bad := range []struct{ amount, signature bool }{{true, false}, {false, true}} {
						require.Error(t, service.HandleOfficialPaymentNotify(context.Background(), provider, f.config.Version, f.notification(t, bad.amount, bad.signature), ""))
					}
					f.paid = true
					require.NoError(t, service.HandleOfficialPaymentNotify(context.Background(), provider, f.config.Version, f.notification(t, false, false), ""))
					require.NoError(t, service.HandleOfficialPaymentNotify(context.Background(), provider, f.config.Version, f.notification(t, false, false), ""))
					result, err := service.SyncOfficialPayment(context.Background(), f.order, 3, "")
					require.NoError(t, err)
					assert.Equal(t, common.TopUpStatusSuccess, result.Status)
					topup := model.GetTopUpByTradeNo(f.order.TradeNo)
					require.NotNil(t, topup)
					assert.Equal(t, want, *topup.InvoiceAmountCents)
					var buyer model.User
					require.NoError(t, model.DB.First(&buyer, 3).Error)
					if kind == "topup" {
						assert.Equal(t, 10000, buyer.Quota)
					} else {
						assert.Zero(t, buyer.Quota)
					}
				})
			}
		}
	}
}

func TestOfficialPaymentAIWebUsesPagePayAndQueryWithoutNotifyURL(t *testing.T) {
	f := newOfficialGatewayFixture(t, model.PaymentProviderAlipayAIWeb)
	previousCallback, previousAddress := operation_setting.CustomCallbackAddress, system_setting.ServerAddress
	t.Cleanup(func() {
		operation_setting.CustomCallbackAddress, system_setting.ServerAddress = previousCallback, previousAddress
	})
	operation_setting.CustomCallbackAddress = ""
	system_setting.ServerAddress = "http://console.example"
	require.NoError(t, service.SaveOfficialPaymentSettings(f.config))
	var err error
	f.config, err = model.GetOfficialPaymentConfig(model.PaymentProviderAlipayAIWeb, 0)
	require.NoError(t, err)
	request := service.OfficialPaymentRequest{Provider: f.config.Provider, Kind: "topup", Scene: "mobile", Amount: 10, RequestID: "ai-web-query-notify-001"}
	quote, err := service.QuoteOfficialPayment(3, request)
	require.NoError(t, err)
	request.QuoteID = quote.QuoteID
	f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
	require.NoError(t, err)
	link, err := url.Parse(f.order.PaymentURL)
	require.NoError(t, err)
	assert.Equal(t, "alipay.trade.page.pay", link.Query().Get("method"))
	assert.Empty(t, link.Query().Get("notify_url"))
	var biz map[string]any
	require.NoError(t, common.UnmarshalJsonStr(link.Query().Get("biz_content"), &biz))
	assert.Equal(t, "FAST_INSTANT_TRADE_PAY", biz["product_code"])
	f.paid = true
	result, err := service.SyncOfficialPayment(context.Background(), f.order, 3, "")
	require.NoError(t, err)
	assert.Equal(t, common.TopUpStatusSuccess, result.Status)
}

func TestOfficialPaymentQueryAndRetry(t *testing.T) {
	for _, provider := range []string{model.PaymentProviderAlipayOfficial, model.PaymentProviderAlipayAIWeb, model.PaymentProviderWechatOfficial} {
		for _, outcome := range []string{"paid", "closed", "missing", "network_retry", "query_error", "close_error"} {
			t.Run(provider+"/"+outcome, func(t *testing.T) {
				f := newOfficialGatewayFixture(t, provider)
				request := service.OfficialPaymentRequest{Provider: provider, Kind: "topup", Scene: "desktop", Amount: 10, RequestID: "retry-request-0000001"}
				quote, err := service.QuoteOfficialPayment(3, request)
				require.NoError(t, err)
				request.QuoteID = quote.QuoteID
				f.failPrepay = outcome == "network_retry" && provider == model.PaymentProviderWechatOfficial
				f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
				if f.failPrepay {
					require.Error(t, err)
				} else {
					require.NoError(t, err)
				}
				require.NotNil(t, f.order)
				bad := request
				bad.QuoteID = "changed"
				_, err = service.CheckoutOfficialPayment(context.Background(), 3, bad, "")
				require.Error(t, err)
				if outcome == "network_retry" {
					f.failPrepay = false
					result, err := service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
					require.NoError(t, err)
					assert.Equal(t, f.order.TradeNo, result.TradeNo)
					var count int64
					require.NoError(t, model.DB.Model(&model.OfficialPaymentOrder{}).Count(&count).Error)
					assert.EqualValues(t, 1, count)
					return
				}
				f.paid = outcome == "paid"
				f.notFound = outcome == "missing"
				if outcome != "paid" {
					f.order.ExpiresAt = time.Now().Add(-time.Minute).Unix()
					require.NoError(t, model.DB.Model(f.order).Update("expires_at", f.order.ExpiresAt).Error)
				}
				f.failQuery, f.failClose = outcome == "query_error", outcome == "close_error"
				result, err := service.SyncOfficialPayment(context.Background(), f.order, 3, "")
				if f.failQuery || f.failClose {
					require.Error(t, err)
					assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(f.order.TradeNo).Status)
					assert.False(t, f.closed)
					f.failQuery, f.failClose = false, false
					require.NoError(t, model.DB.Model(f.order).Update("next_check_at", 0).Error)
					result, err = service.SyncOfficialPayment(context.Background(), f.order, 3, "")
				}
				require.NoError(t, err)
				want := common.TopUpStatusExpired
				if f.paid {
					want = common.TopUpStatusSuccess
				}
				assert.Equal(t, want, result.Status)
			})
		}
	}
}

func TestOfficialPaymentAlipayQueryRejectsMismatchedPassback(t *testing.T) {
	f := newOfficialGatewayFixture(t, model.PaymentProviderAlipayAIWeb)
	request := service.OfficialPaymentRequest{Provider: f.config.Provider, Kind: "topup", Scene: "desktop", Amount: 10, RequestID: "query-passback-mismatch-1"}
	quote, err := service.QuoteOfficialPayment(3, request)
	require.NoError(t, err)
	request.QuoteID = quote.QuoteID
	f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
	require.NoError(t, err)
	f.paid = true
	f.queryPassback = "different-order"
	_, err = service.SyncOfficialPayment(context.Background(), f.order, 3, "")
	require.ErrorIs(t, err, model.ErrPaymentMethodMismatch)
	stored, err := model.GetOfficialPaymentOrder(f.order.TradeNo, 3)
	require.NoError(t, err)
	assert.Equal(t, common.TopUpStatusPending, stored.Status)
	assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(f.order.TradeNo).Status)
}

func TestOfficialPaymentAlipayNotificationSkipsNonPaymentEvents(t *testing.T) {
	cases := []struct {
		name      string
		overrides url.Values
		wantError bool
	}{
		{name: "refund fields", overrides: url.Values{
			"refund_status": {"REFUND_SUCCESS"}, "refund_amount": {"1.00"}, "refund_fee": {"0.01"},
			"gmt_refund": {"2026-11-24 12:00:00"}, "dback_status": {"SUCCESS"}, "dback_amount": {"1.00"},
		}},
		{name: "refund request number", overrides: url.Values{"out_request_no": {"refund-request"}}},
		{name: "refund business number", overrides: url.Values{"out_biz_no": {"refund-business"}}},
		{name: "unsupported notification type", overrides: url.Values{"notify_type": {"refund"}}},
		{name: "mismatched passback", overrides: url.Values{"passback_params": {"different-order"}}, wantError: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newOfficialGatewayFixture(t, model.PaymentProviderAlipayAIWeb)
			request := service.OfficialPaymentRequest{Provider: f.config.Provider, Kind: "topup", Scene: "desktop", Amount: 10, RequestID: "notify-boundary-test-1"}
			quote, err := service.QuoteOfficialPayment(3, request)
			require.NoError(t, err)
			request.QuoteID = quote.QuoteID
			f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
			require.NoError(t, err)
			f.notificationOverrides = tc.overrides
			err = service.HandleOfficialPaymentNotify(context.Background(), f.config.Provider, f.config.Version, f.notification(t, false, false), "")
			if tc.wantError {
				require.ErrorIs(t, err, model.ErrPaymentMethodMismatch)
			} else {
				require.NoError(t, err)
			}
			stored, err := model.GetOfficialPaymentOrder(f.order.TradeNo, 3)
			require.NoError(t, err)
			assert.Equal(t, common.TopUpStatusPending, stored.Status)
			assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(f.order.TradeNo).Status)
			var buyer model.User
			require.NoError(t, model.DB.First(&buyer, 3).Error)
			assert.Zero(t, buyer.Quota)
		})
	}
}

func TestOfficialPaymentSettingsAndOwnership(t *testing.T) {
	f := newOfficialGatewayFixture(t, model.PaymentProviderAlipayOfficial)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	GetOfficialPaymentSettings(c)
	assert.NotContains(t, recorder.Body.String(), "BEGIN RSA PRIVATE KEY")
	assert.Contains(t, recorder.Body.String(), `"private_key_configured":true`)
	masked := f.config.Masked()
	masked.Desktop = false
	require.NoError(t, service.SaveOfficialPaymentSettings(masked))
	saved, err := model.GetOfficialPaymentConfig(f.config.Provider, 0)
	require.NoError(t, err)
	assert.Equal(t, f.config.PrivateKey, saved.PrivateKey)
	recorder = httptest.NewRecorder()
	c, _ = gin.CreateTestContext(recorder)
	c.Set("id", 99)
	c.Params = gin.Params{{Key: "trade_no", Value: "not-my-order"}}
	GetOfficialPaymentOrder(c)
	assert.Equal(t, http.StatusNotFound, recorder.Code)
}

func TestOfficialPaymentAlipaySettingsReportInvalidField(t *testing.T) {
	db := setupEpayDomainPayments(t)
	require.NoError(t, db.AutoMigrate(&model.OfficialPaymentConfigVersion{}))
	cfg := setting.OfficialPaymentConfig{Provider: model.PaymentProviderAlipayAIWeb, Enabled: true, Desktop: true,
		AppID: "9021000172642329", Sandbox: true, VerificationMode: "public_key"}
	err := service.SaveOfficialPaymentSettings(cfg)
	require.ErrorContains(t, err, "应用私钥")

	saved, err := model.GetOfficialPaymentConfig(model.PaymentProviderAlipayAIWeb, 0)
	require.NoError(t, err)
	assert.Zero(t, saved.Version)
}

func TestOfficialPaymentSettingsRejectsAppPublicKeyAsPlatformKey(t *testing.T) {
	db := setupEpayDomainPayments(t)
	require.NoError(t, db.AutoMigrate(&model.OfficialPaymentConfigVersion{}))
	merchant, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	private := x509.MarshalPKCS1PrivateKey(merchant)

	public, err := x509.MarshalPKIXPublicKey(&merchant.PublicKey)
	require.NoError(t, err)
	cfg := setting.OfficialPaymentConfig{Provider: model.PaymentProviderAlipayAIWeb, Enabled: true, Desktop: true,
		AppID: "9021000172642329", Sandbox: true, VerificationMode: "public_key",
		PrivateKey: base64.StdEncoding.EncodeToString(private), PublicKey: base64.StdEncoding.EncodeToString(public)}
	err = service.SaveOfficialPaymentSettings(cfg)
	require.ErrorContains(t, err, "支付宝公钥")
	_, err = model.GetOfficialPaymentConfig(model.PaymentProviderAlipayAIWeb, 0)
	require.NoError(t, err)
}

func TestOfficialPaymentSettingsAcceptsKeysWrappedByDocumentation(t *testing.T) {
	db := setupEpayDomainPayments(t)
	require.NoError(t, db.AutoMigrate(&model.OfficialPaymentConfigVersion{}))
	merchant, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	platform, err := rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	private := x509.MarshalPKCS1PrivateKey(merchant)

	public, err := x509.MarshalPKIXPublicKey(&platform.PublicKey)
	require.NoError(t, err)
	privateText, publicText := base64.StdEncoding.EncodeToString(private), base64.StdEncoding.EncodeToString(public)
	cfg := setting.OfficialPaymentConfig{Provider: model.PaymentProviderAlipayAIWeb, Enabled: true, Desktop: true,
		AppID: " 9021000172642329 ", Sandbox: true, VerificationMode: "public_key",
		PrivateKey: "AIPAY_PRIVATE_PKCS_KEY=\"" + privateText + "\"\n", PublicKey: "# 沙箱支付宝公钥\n" + publicText + "\r\n"}
	require.NoError(t, service.SaveOfficialPaymentSettings(cfg))
	saved, err := model.GetOfficialPaymentConfig(model.PaymentProviderAlipayAIWeb, 0)
	require.NoError(t, err)
	assert.Equal(t, "9021000172642329", saved.AppID)
	assert.Equal(t, privateText, saved.PrivateKey)
	assert.Equal(t, publicText, saved.PublicKey)
}

func TestOfficialPaymentWechatCertificateRotationAndDecryption(t *testing.T) {
	f := newOfficialGatewayFixture(t, model.PaymentProviderWechatOfficial)
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &f.platformKey.PublicKey, f.platformKey)
	require.NoError(t, err)
	f.config.PlatformCertificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	f.config.VerificationMode = "certificate"
	// The saved certificate is old. The authenticated certificate endpoint
	// provides the replacement before payment responses and notices arrive.
	f.platformKey, err = rsa.GenerateKey(rand.Reader, 2048)
	require.NoError(t, err)
	cert.SerialNumber = big.NewInt(2)
	der, err = x509.CreateCertificate(rand.Reader, cert, cert, &f.platformKey.PublicKey, f.platformKey)
	require.NoError(t, err)
	f.certificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	f.config.PublicKeyID = "02"
	require.NoError(t, service.SaveOfficialPaymentSettings(f.config))
	f.config, err = model.GetOfficialPaymentConfig(f.config.Provider, 0)
	require.NoError(t, err)
	request := service.OfficialPaymentRequest{Provider: f.config.Provider, Kind: "topup", Scene: "desktop", Amount: 10, RequestID: "certificate-request-1"}
	quote, err := service.QuoteOfficialPayment(3, request)
	require.NoError(t, err)
	request.QuoteID = quote.QuoteID
	f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
	require.NoError(t, err)
	f.badCipher = true
	require.Error(t, service.HandleOfficialPaymentNotify(context.Background(), f.config.Provider, f.config.Version, f.notification(t, false, false), ""))
	assert.Equal(t, common.TopUpStatusPending, model.GetTopUpByTradeNo(f.order.TradeNo).Status)
	f.badCipher = false
	require.NoError(t, service.HandleOfficialPaymentNotify(context.Background(), f.config.Provider, f.config.Version, f.notification(t, false, false), ""))
	assert.Equal(t, common.TopUpStatusSuccess, model.GetTopUpByTradeNo(f.order.TradeNo).Status)
}

func TestOfficialPaymentAmountBoundaries(t *testing.T) {
	for _, tc := range []struct {
		input   string
		cents   int64
		invalid bool
	}{
		{"0.005", 1, false}, {"1.235", 124, false}, {"1000000", 100000000, false},
		{"0.004", 0, true}, {"-1", 0, true}, {"1000000.01", 0, true},
	} {
		t.Run(tc.input, func(t *testing.T) {
			result, err := service.OfficialPaymentCents(decimal.RequireFromString(tc.input))
			if tc.invalid {
				require.Error(t, err)
			} else {
				require.NoError(t, err)
				assert.Equal(t, tc.cents, result)
			}
		})
	}
	f := newOfficialGatewayFixture(t, model.PaymentProviderAlipayOfficial)
	originalPrice := operation_setting.Price
	defer func() { operation_setting.Price = originalPrice }()
	request := service.OfficialPaymentRequest{Provider: f.config.Provider, Kind: "topup", Scene: "desktop", Amount: 10, RequestID: "quote-changes-0001"}
	quote, err := service.QuoteOfficialPayment(3, request)
	require.NoError(t, err)
	request.QuoteID = quote.QuoteID
	operation_setting.Price = originalPrice * 2
	_, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "")
	require.ErrorIs(t, err, service.ErrOfficialPaymentQuoteChanged)
	for _, price := range []float64{0, -1, math.NaN(), math.Inf(1)} {
		operation_setting.Price = price
		_, err = service.QuoteOfficialPayment(3, request)
		require.Error(t, err)
	}
}

func TestOfficialPaymentSettingsRequireRootAndExcludeSecrets(t *testing.T) {
	f := newOfficialGatewayFixture(t, model.PaymentProviderWechatOfficial)
	var sqlLog bytes.Buffer
	originalDB := model.DB
	model.DB = model.DB.Session(&gorm.Session{Logger: gormlogger.New(log.New(&sqlLog, "", 0), gormlogger.Config{LogLevel: gormlogger.Info})})
	t.Cleanup(func() { model.DB = originalDB })
	router := gin.New()
	router.GET("/api/option/official-payments", middleware.RootAuth(), GetOfficialPaymentSettings)
	router.PUT("/api/option/official-payments", middleware.RootAuth(), SaveOfficialPaymentSettings)
	for i, role := range []int{0, common.RoleCommonUser, common.RoleAdminUser, common.RoleRootUser} {
		token := fmt.Sprintf("official-settings-role-%d", role)
		if role > 0 {
			require.NoError(t, model.DB.Create(&model.User{Id: 100 + i, Username: token, AffCode: token, Role: role, Status: common.UserStatusEnabled, AuthVersion: 1, AccessToken: &token}).Error)
		}
		expected := http.StatusForbidden
		if role == 0 {
			expected = http.StatusUnauthorized
		}
		if role == common.RoleRootUser {
			expected = http.StatusOK
		}
		for _, method := range []string{http.MethodGet, http.MethodPut} {
			request := httptest.NewRequest(method, "/api/option/official-payments", strings.NewReader(common.GetJsonString(f.config)))
			request.Header.Set("Content-Type", "application/json")
			if role > 0 {
				request.Header.Set("Authorization", "Bearer "+token)
			}
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, request)
			assert.Equal(t, expected, recorder.Code)
			assert.NotContains(t, recorder.Body.String(), f.config.APIv3Key)
			assert.NotContains(t, recorder.Body.String(), "BEGIN PRIVATE KEY")
		}
	}
	assert.NotContains(t, sqlLog.String(), f.config.APIv3Key)
	assert.NotContains(t, sqlLog.String(), "BEGIN PRIVATE KEY")
	var audits []model.AuditLog
	require.NoError(t, model.LOG_DB.Find(&audits).Error)
	assert.NotContains(t, common.GetJsonString(audits), f.config.APIv3Key)
	assert.NotContains(t, common.GetJsonString(audits), "BEGIN PRIVATE KEY")
	saved, err := model.GetOfficialPaymentConfig(f.config.Provider, 0)
	require.NoError(t, err)
	saved.PrivateKey, saved.APIv3Key = "", ""
	require.NoError(t, service.SaveOfficialPaymentSettings(saved))
	saved, err = model.GetOfficialPaymentConfig(f.config.Provider, 0)
	require.NoError(t, err)
	assert.Equal(t, f.config.APIv3Key, saved.APIv3Key)
	assert.Equal(t, f.config.PrivateKey, saved.PrivateKey)
}

func TestOfficialPaymentAlipayCertificatesAndSandbox(t *testing.T) {
	f := newOfficialGatewayFixture(t, model.PaymentProviderAlipayOfficial)
	key, err := ncrypto.DecodePrivateKey([]byte(f.config.PrivateKey)).PKCS8().RSAPrivateKey()
	require.NoError(t, err)
	template := &x509.Certificate{SerialNumber: big.NewInt(3), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), SignatureAlgorithm: x509.SHA256WithRSA}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	require.NoError(t, err)
	f.config.AppCertificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	template.SerialNumber = big.NewInt(4)
	der, err = x509.CreateCertificate(rand.Reader, template, template, &f.platformKey.PublicKey, f.platformKey)
	require.NoError(t, err)
	f.config.PlatformCertificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	f.config.RootCertificate = f.config.PlatformCertificate
	f.config.VerificationMode, f.config.Sandbox = "certificate", true
	bad := f.config
	bad.RootCertificate = "invalid"
	require.Error(t, service.SaveOfficialPaymentSettings(bad))
	bad = f.config
	bad.AppCertificate = f.config.PlatformCertificate
	require.Error(t, service.SaveOfficialPaymentSettings(bad))
	require.NoError(t, service.SaveOfficialPaymentSettings(f.config))
	f.config, err = model.GetOfficialPaymentConfig(f.config.Provider, 0)
	require.NoError(t, err)
	request := service.OfficialPaymentRequest{Provider: f.config.Provider, Kind: "topup", Scene: "desktop", Amount: 10, RequestID: "alipay-certificate-1"}
	quote, err := service.QuoteOfficialPayment(3, request)
	require.NoError(t, err)
	request.QuoteID = quote.QuoteID
	f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "")
	require.NoError(t, err)
	link, err := url.Parse(f.order.PaymentURL)
	require.NoError(t, err)
	assert.Contains(t, link.Host, "alipaydev.com")
	assert.NotEmpty(t, link.Query().Get("app_cert_sn"))
	assert.NotEmpty(t, link.Query().Get("alipay_root_cert_sn"))
	require.NoError(t, service.HandleOfficialPaymentNotify(context.Background(), f.config.Provider, f.config.Version, f.notification(t, false, false), ""))
}

func TestOfficialPaymentAlipayDefaultSeller(t *testing.T) {
	for _, provider := range []string{model.PaymentProviderAlipayOfficial, model.PaymentProviderAlipayAIWeb} {
		for _, scene := range []string{"desktop", "mobile"} {
			for _, queryFirst := range []bool{false, true} {
				t.Run(fmt.Sprintf("%s/%s/query_first_%t", provider, scene, queryFirst), func(t *testing.T) {
					f := newOfficialGatewayFixture(t, provider)
					f.config.MerchantID = "  "
					require.NoError(t, service.SaveOfficialPaymentSettings(f.config))
					var err error
					f.config, err = model.GetOfficialPaymentConfig(f.config.Provider, 0)
					require.NoError(t, err)
					assert.Empty(t, f.config.MerchantID)
					f.sellerID = "2088123456789012"
					request := service.OfficialPaymentRequest{Provider: f.config.Provider, Kind: "topup", Scene: scene, Amount: 10, RequestID: "default-seller-test-1"}
					quote, err := service.QuoteOfficialPayment(3, request)
					require.NoError(t, err)
					request.QuoteID = quote.QuoteID
					f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "")
					require.NoError(t, err)
					link, err := url.Parse(f.order.PaymentURL)
					require.NoError(t, err)
					var biz map[string]any
					require.NoError(t, common.UnmarshalJsonStr(link.Query().Get("biz_content"), &biz))
					assert.NotContains(t, biz, "seller_id")
					// Later settings do not change the account selected by this checkout.
					updated := f.config
					updated.MerchantID, updated.Enabled = "other-seller", false
					require.NoError(t, service.SaveOfficialPaymentSettings(updated))
					require.Error(t, service.HandleOfficialPaymentNotify(context.Background(), f.config.Provider, f.config.Version, f.notification(t, false, true), ""))
					require.Error(t, service.HandleOfficialPaymentNotify(context.Background(), f.config.Provider, f.config.Version, f.notification(t, true, false), ""))
					app := f.config.AppID
					f.config.AppID = "other-app"
					require.Error(t, service.HandleOfficialPaymentNotify(context.Background(), f.config.Provider, f.config.Version, f.notification(t, false, false), ""))
					f.config.AppID = app
					f.paid = true
					if queryFirst {
						_, err = service.SyncOfficialPayment(context.Background(), f.order, 3, "")
						require.NoError(t, err)
					}
					for range 2 {
						require.NoError(t, service.HandleOfficialPaymentNotify(context.Background(), f.config.Provider, f.config.Version, f.notification(t, false, false), ""))
					}
					result, err := service.SyncOfficialPayment(context.Background(), f.order, 3, "")
					require.NoError(t, err)
					assert.Equal(t, common.TopUpStatusSuccess, result.Status)
					var buyer model.User
					require.NoError(t, model.DB.First(&buyer, 3).Error)
					assert.Equal(t, 10000, buyer.Quota)
				})
			}
		}
	}
	t.Run("explicit seller remains enforced", func(t *testing.T) {
		f := newOfficialGatewayFixture(t, model.PaymentProviderAlipayOfficial)
		f.order = &model.OfficialPaymentOrder{TradeNo: "not-created", TotalCents: 1000}
		f.sellerID = "other-seller"
		require.ErrorIs(t, service.HandleOfficialPaymentNotify(context.Background(), f.config.Provider, f.config.Version, f.notification(t, false, false), ""), model.ErrPaymentMethodMismatch)
	})
	t.Run("wechat merchant remains required", func(t *testing.T) {
		f := newOfficialGatewayFixture(t, model.PaymentProviderWechatOfficial)
		f.config.MerchantID = " "
		require.Error(t, service.SaveOfficialPaymentSettings(f.config))
	})
}

func TestOfficialWechatMerchantMaterialRotation(t *testing.T) {
	for _, scenario := range []string{"notification", "api_only", "public_only", "mixed_keys", "query", "close", "other_merchant", "changed_app", "concurrent", "certificate", "certificate_unavailable", "certificate_to_public"} {
		t.Run(scenario, func(t *testing.T) {
			f := newOfficialGatewayFixture(t, model.PaymentProviderWechatOfficial)
			if scenario == "certificate_to_public" {
				template := &x509.Certificate{SerialNumber: big.NewInt(21), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
				der, err := x509.CreateCertificate(rand.Reader, template, template, &f.platformKey.PublicKey, f.platformKey)
				require.NoError(t, err)
				f.config.PlatformCertificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
				template.SerialNumber = big.NewInt(22)
				der, err = x509.CreateCertificate(rand.Reader, template, template, &f.platformKey.PublicKey, f.platformKey)
				require.NoError(t, err)
				f.certificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
				f.config.VerificationMode, f.config.PublicKeyID = "certificate", "16"
				require.NoError(t, service.SaveOfficialPaymentSettings(f.config))
				f.config, err = model.GetOfficialPaymentConfig(f.config.Provider, 0)
				require.NoError(t, err)
			}
			request := service.OfficialPaymentRequest{Provider: f.config.Provider, Kind: "topup", Scene: "desktop", Amount: 10, RequestID: "merchant-rotation-001"}
			quote, err := service.QuoteOfficialPayment(3, request)
			require.NoError(t, err)
			request.QuoteID = quote.QuoteID
			f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
			require.NoError(t, err)
			anchor := f.config
			oldPlatform := f.platformKey
			oldNotice := f.notification(t, false, false)
			merchantKey, err := rsa.GenerateKey(rand.Reader, 2048)
			require.NoError(t, err)
			private, err := x509.MarshalPKCS8PrivateKey(merchantKey)
			require.NoError(t, err)
			updated := anchor
			if scenario == "certificate_to_public" {
				updated.VerificationMode = "public_key"
				f.failQuery = true // The retired certificate endpoint is no longer available.
			}
			updated.PrivateKey = string(pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: private}))
			updated.CertificateSerial = "NEW_MERCHANT_SERIAL"
			if scenario != "public_only" {
				updated.APIv3Key = "23456789012345678901234567890123"
			}
			if scenario != "api_only" {
				f.platformKey, err = rsa.GenerateKey(rand.Reader, 2048)
				require.NoError(t, err)
				public, err := x509.MarshalPKIXPublicKey(&f.platformKey.PublicKey)
				require.NoError(t, err)
				updated.PublicKey = string(pem.EncodeToMemory(&pem.Block{Type: "PUBLIC KEY", Bytes: public}))
				updated.PublicKeyID = "PUB_KEY_ID_ROTATED"
			}
			if scenario == "changed_app" {
				updated.AppID = "new-app"
			}
			if scenario == "certificate" || scenario == "certificate_unavailable" {
				template := &x509.Certificate{SerialNumber: big.NewInt(17), NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
				der, err := x509.CreateCertificate(rand.Reader, template, template, &oldPlatform.PublicKey, oldPlatform)
				require.NoError(t, err)
				updated.PlatformCertificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
				template.SerialNumber = big.NewInt(18)
				der, err = x509.CreateCertificate(rand.Reader, template, template, &f.platformKey.PublicKey, f.platformKey)
				require.NoError(t, err)
				f.certificate = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
				updated.VerificationMode, updated.PublicKeyID = "certificate", "12"
				if scenario == "certificate_unavailable" {
					updated.PlatformCertificate = f.certificate
					f.failQuery = true // A known valid notification does not require certificate download.
				}
			}
			require.NoError(t, service.SaveOfficialPaymentSettings(updated))
			f.config, err = model.GetOfficialPaymentConfig(updated.Provider, 0)
			require.NoError(t, err)
			if scenario == "other_merchant" {
				other := f.config
				other.MerchantID, other.CertificateSerial = "different-merchant", "OTHER_SERIAL"
				require.NoError(t, service.SaveOfficialPaymentSettings(other))
				invalid := *f
				invalid.config = other
				require.Error(t, service.HandleOfficialPaymentNotify(context.Background(), anchor.Provider, anchor.Version, invalid.notification(t, false, false), ""))
			}
			if scenario == "changed_app" {
				require.Error(t, service.HandleOfficialPaymentNotify(context.Background(), anchor.Provider, anchor.Version, f.notification(t, false, false), ""))
				f.config.AppID = anchor.AppID // The existing trade still belongs to the original app.
			}
			newNotice := f.notification(t, false, false)
			if scenario == "mixed_keys" {
				mixed := *f
				mixed.platformKey, mixed.config.PublicKeyID = oldPlatform, anchor.PublicKeyID
				require.NoError(t, service.HandleOfficialPaymentNotify(context.Background(), anchor.Provider, anchor.Version, mixed.notification(t, false, false), ""))
			}
			switch scenario {
			case "query", "close", "changed_app", "other_merchant", "certificate":
				transport := http.DefaultTransport
				http.DefaultTransport = officialPaymentTransport(func(r *http.Request) (*http.Response, error) {
					header := strings.TrimPrefix(r.Header.Get("Authorization"), "WECHATPAY2-SHA256-RSA2048 ")
					fields := make(map[string]string)
					for part := range strings.SplitSeq(header, ",") {
						name, value, _ := strings.Cut(strings.TrimSpace(part), "=")
						fields[name] = strings.Trim(value, "\"")
					}
					require.Equal(t, anchor.MerchantID, fields["mchid"])
					require.Equal(t, updated.CertificateSerial, fields["serial_no"])
					var body []byte
					if r.Body != nil {
						body, err = io.ReadAll(r.Body)
						require.NoError(t, err)
						r.Body = io.NopCloser(bytes.NewReader(body))
					}
					message := r.Method + "\n" + r.URL.RequestURI() + "\n" + fields["timestamp"] + "\n" + fields["nonce_str"] + "\n" + string(body) + "\n"
					digest := sha256.Sum256([]byte(message))
					signature, err := base64.StdEncoding.DecodeString(fields["signature"])
					require.NoError(t, err)
					require.NoError(t, rsa.VerifyPKCS1v15(&merchantKey.PublicKey, crypto.SHA256, digest[:], signature))
					return transport.RoundTrip(r)
				})
				f.paid = scenario != "close"
				if scenario == "close" {
					f.order.ExpiresAt = time.Now().Add(-time.Minute).Unix()
					require.NoError(t, model.DB.Model(f.order).Update("expires_at", f.order.ExpiresAt).Error)
				}
				result, err := service.SyncOfficialPayment(context.Background(), f.order, 3, "")
				require.NoError(t, err)
				if scenario == "close" {
					assert.Equal(t, common.TopUpStatusExpired, result.Status)
					assert.True(t, f.closed)
					return
				}
			case "concurrent":
				sqlDB, err := model.DB.DB()
				require.NoError(t, err)
				sqlDB.SetMaxOpenConns(1)
				var wg sync.WaitGroup
				results := make(chan error, 2)
				for _, notice := range []*http.Request{oldNotice, newNotice} {
					wg.Go(func() {
						results <- service.HandleOfficialPaymentNotify(context.Background(), anchor.Provider, anchor.Version, notice, "")
					})
				}
				wg.Wait()
				close(results)
				for err := range results {
					require.NoError(t, err)
				}
			default:
				require.NoError(t, service.HandleOfficialPaymentNotify(context.Background(), anchor.Provider, anchor.Version, newNotice, ""))
				require.NoError(t, service.HandleOfficialPaymentNotify(context.Background(), anchor.Provider, anchor.Version, oldNotice, ""))
			}
			stored, err := model.GetOfficialPaymentOrder(f.order.TradeNo, 3)
			require.NoError(t, err)
			assert.Equal(t, anchor.Version, stored.ConfigVersion)
			assert.Equal(t, anchor.AppID, stored.AppID)
			assert.Equal(t, anchor.MerchantID, stored.MerchantID)
			assert.Equal(t, quote.TotalCents, stored.TotalCents)
			assert.Equal(t, common.TopUpStatusSuccess, stored.Status)
			var buyer model.User
			require.NoError(t, model.DB.First(&buyer, 3).Error)
			assert.Equal(t, 10000, buyer.Quota)
		})
	}
}

func TestOfficialWechatH5RetryRefreshesLinkUnlessPaid(t *testing.T) {
	for _, paid := range []bool{false, true} {
		t.Run(fmt.Sprintf("paid_%t", paid), func(t *testing.T) {
			f := newOfficialGatewayFixture(t, model.PaymentProviderWechatOfficial)
			request := service.OfficialPaymentRequest{Provider: f.config.Provider, Kind: "topup", Scene: "mobile", Amount: 10, RequestID: "h5-retry-request-001"}
			quote, err := service.QuoteOfficialPayment(3, request)
			require.NoError(t, err)
			request.QuoteID = quote.QuoteID
			f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
			require.NoError(t, err)
			f.paid = paid
			result, err := service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
			require.NoError(t, err)
			assert.Equal(t, f.order.TradeNo, result.TradeNo)
			assert.Equal(t, f.order.TotalCents, result.TotalCents)
			if paid {
				assert.Equal(t, 1, f.prepayCalls)
				assert.Equal(t, common.TopUpStatusSuccess, result.Status)
			} else {
				assert.Equal(t, 2, f.prepayCalls)
			}
		})
	}
}

// Both verified notification and signed query paths must distinguish a checkout
// total from customer cash, including absent or fully discounted payer amounts.
func TestAgentOfficialPaymentUsesVerifiedCustomerCash(t *testing.T) {
	for _, provider := range []string{model.PaymentProviderWechatOfficial, model.PaymentProviderAlipayOfficial, model.PaymentProviderAlipayAIWeb} {
		for _, completion := range []string{"notify", "query"} {
			for _, cash := range []int64{8000, 0, -1} {
				t.Run(fmt.Sprintf("%s/%s/cash_%d", provider, completion, cash), func(t *testing.T) {
					f := newOfficialGatewayFixture(t, provider)
					oldAgent := setting.GetAgentSetting()
					t.Cleanup(func() { require.NoError(t, setting.UpdateAgentSetting(common.GetJsonString(oldAgent))) })
					require.NoError(t, setting.UpdateAgentSetting(`{"enabled":true,"delay_days":3,"minimum_withdrawal_cents":10000,"withdrawal_fee_bps":0}`))
					require.NoError(t, setting.UpdateReferralSetting(`{"enabled":false,"level1_percent":3,"level2_percent":2,"delay_days":3}`))
					level := model.AgentLevel{Name: "Cash agent", RateBPS: 3000, Enabled: true}
					require.NoError(t, model.SaveAgentLevel(&level, 1))
					require.NoError(t, model.SaveAgentMember(&model.AgentMember{UserID: 1, LevelID: level.ID, Enabled: true}, 1))
					request := service.OfficialPaymentRequest{Provider: provider, Kind: "topup", Scene: "desktop", Amount: 100, RequestID: "agent-customer-cash-001"}
					quote, err := service.QuoteOfficialPayment(3, request)
					require.NoError(t, err)
					request.QuoteID = quote.QuoteID
					f.order, err = service.CheckoutOfficialPayment(context.Background(), 3, request, "127.0.0.1")
					require.NoError(t, err)
					if cash >= 0 {
						f.payerCents = &cash
					}
					f.paid = true
					if completion == "notify" {
						require.NoError(t, service.HandleOfficialPaymentNotify(context.Background(), provider, f.config.Version, f.notification(t, false, false), ""))
					} else {
						_, err = service.SyncOfficialPayment(context.Background(), f.order, 3, "")
						require.NoError(t, err)
					}
					topup := model.GetTopUpByTradeNo(f.order.TradeNo)
					require.NotNil(t, topup)
					assert.Equal(t, common.TopUpStatusSuccess, topup.Status)
					assert.EqualValues(t, 10000, *topup.InvoiceAmountCents)
					var commissions []model.AgentCommission
					require.NoError(t, model.DB.Where("top_up_id = ?", topup.Id).Find(&commissions).Error)
					if cash > 0 {
						require.Len(t, commissions, 1)
						assert.EqualValues(t, 2400, commissions[0].AmountCents)
						assert.Equal(t, cash, *topup.PaidAmountCents)
					} else {
						assert.Empty(t, commissions)
						assert.False(t, topup.AgentEligible)
						assert.NotEmpty(t, topup.AgentExclusionReason)
					}
				})
			}
		}
	}
}
