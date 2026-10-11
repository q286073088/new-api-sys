package controller

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"
)

func performTopupDetailsRequest(t *testing.T, method, path string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	router := gin.New()
	router.GET("/api/user/topup/details", GetTopUpDetails)
	router.GET("/api/user/topup/details/export", ExportTopUpDetails)
	router.GET("/api/user/topup/details/:id", GetTopUpDetail)
	router.ServeHTTP(recorder, httptest.NewRequest(method, path, nil))
	return recorder
}

func TestFinanceExportsPreserveCompleteSnapshotDuringChanges(t *testing.T) {
	for _, kind := range []string{"orders", "invoices"} {
		t.Run(kind, func(t *testing.T) {
			db := setupManageUserTestDB(t)
			require.NoError(t, db.AutoMigrate(&model.OfficialPaymentOrder{}, &model.InvoiceApplication{}))
			owner := model.User{Username: "snapshot-owner", Role: common.RoleCommonUser, AffCode: "snapshot-owner"}
			require.NoError(t, db.Create(&owner).Error)
			orders := make([]model.TopUp, 101)
			invoices := make([]model.InvoiceApplication, 101)
			for i := range orders {
				orders[i] = model.TopUp{UserId: owner.Id, TradeNo: fmt.Sprintf("SNAPSHOT_%03d", i), PaymentMethod: model.PaymentProviderAlipayOfficial, PaymentProvider: model.PaymentProviderAlipayOfficial, Status: common.TopUpStatusSuccess, CreateTime: 100, Money: 12.01, Amount: 2}
				invoices[i] = model.InvoiceApplication{UserID: owner.Id, Status: model.InvoicePending, Title: fmt.Sprintf("Invoice %03d", i), TaxNumber: "001234567890123456", BankAccount: "001234567890123456789", AmountCents: 1201}
			}
			require.NoError(t, db.Create(&orders).Error)
			require.NoError(t, db.Create(&invoices).Error)
			tradeNo := "2026092322001474791408312146"
			require.NoError(t, db.Create(&model.OfficialPaymentOrder{TradeNo: orders[0].TradeNo, UserID: owner.Id, Provider: orders[0].PaymentProvider, PlatformTradeNo: &tradeNo, AppID: "private-app-id"}).Error)
			outsideOrder := model.TopUp{UserId: owner.Id, TradeNo: "OUTSIDE", PaymentMethod: "wxpay", Status: common.TopUpStatusSuccess, CreateTime: 200}
			require.NoError(t, db.Create(&outsideOrder).Error)
			require.NoError(t, db.Create(&model.InvoiceApplication{UserID: owner.Id + 1, Status: model.InvoicePending, Title: "Other customer"}).Error)
			router := gin.New()
			path := "/api/user/topup/details/export"
			query := "?keyword=SNAPSHOT&status=success&payment_method=alipay_official&from=100&to=200&p=2&page_size=1"
			handler := gin.HandlerFunc(ExportTopUpDetails)
			if kind == "invoices" {
				path = "/api/user/invoice/admin/export"
				query = fmt.Sprintf("?user_id=%d&status=pending&p=2&page_size=1", owner.Id)
				handler = AdminExportInvoices
			}
			router.GET(path, handler)

			// A writer commits after the SELECT has read its rows but before the
			// response is assembled. The live filter keeps the same total count.
			changed := false
			require.NoError(t, db.Callback().Query().After("gorm:query").Register("test:finance_export_change", func(tx *gorm.DB) {
				if changed || tx.Error != nil {
					return
				}
				changed = true
				err := db.Transaction(func(writer *gorm.DB) error {
					if kind == "orders" {
						if err := writer.Model(&orders[0]).Update("status", common.TopUpStatusPending).Error; err != nil {
							return err
						}
						replacement := orders[0]
						replacement.Id = 0
						replacement.TradeNo = "SNAPSHOT_NEW"
						replacement.Status = common.TopUpStatusSuccess
						return writer.Create(&replacement).Error
					}
					if err := writer.Model(&invoices[0]).Update("status", model.InvoiceApproved).Error; err != nil {
						return err
					}
					replacement := invoices[0]
					replacement.ID = 0
					replacement.Title = "New invoice"
					replacement.Status = model.InvoicePending
					return writer.Create(&replacement).Error
				})
				_ = tx.AddError(err)
			}))
			t.Cleanup(func() { _ = db.Callback().Query().Remove("test:finance_export_change") })
			response := httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+query, nil))
			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()
			require.True(t, gjson.Get(body, "success").Bool(), body)
			assert.True(t, changed)
			assert.Equal(t, "private, no-store", response.Header().Get("Cache-Control"))
			assert.EqualValues(t, 101, gjson.Get(body, "data.total").Int())
			items := gjson.Get(body, "data.items").Array()
			require.Len(t, items, 101)
			for i, item := range items {
				assert.EqualValues(t, 101-i, item.Get("id").Int())
			}
			if kind == "orders" {
				assert.Equal(t, "SNAPSHOT_000", items[100].Get("trade_no").String())
				assert.Equal(t, tradeNo, items[100].Get("platform_trade_no").String())
				assert.Equal(t, common.TopUpStatusSuccess, items[100].Get("status").String())
				assert.NotContains(t, body, "private-app-id")
			} else {
				assert.Equal(t, "Invoice 000", items[100].Get("title").String())
				assert.Equal(t, model.InvoicePending, items[100].Get("status").String())
				assert.Equal(t, "001234567890123456789", items[100].Get("bank_account").String())
			}
			// A new export sees the committed replacement, with no stale snapshot reuse.
			response = httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+query, nil))
			body = response.Body.String()
			require.True(t, gjson.Get(body, "success").Bool(), body)
			assert.EqualValues(t, 101, gjson.Get(body, "data.total").Int())
			assert.Len(t, gjson.Get(body, "data.items").Array(), 101)
			assert.Greater(t, gjson.Get(body, "data.items.0.id").Int(), int64(101))
			assert.EqualValues(t, 2, gjson.Get(body, "data.items.100.id").Int())

			cancelled, cancel := context.WithCancel(t.Context())
			cancel()
			response = httptest.NewRecorder()
			router.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path+query, nil).WithContext(cancelled))
			assert.False(t, gjson.Get(response.Body.String(), "success").Bool())
			assert.False(t, gjson.Get(response.Body.String(), "data.items").Exists())
		})
	}
}

func TestTopUpDetailsListAndSummary(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.OfficialPaymentOrder{}))
	user := model.User{Username: "order-owner", DisplayName: "Order Owner", Role: common.RoleCommonUser, AffCode: "order-aff"}
	require.NoError(t, db.Create(&user).Error)
	gift := model.TopUp{UserId: user.Id, Amount: 300, TradeNo: "ADMIN_GIFT", PaymentMethod: model.PaymentMethodAdmin, PaymentProvider: model.PaymentProviderAdmin, Status: common.TopUpStatusSuccess, IsGift: true, CompleteTime: 100}
	require.NoError(t, db.Create(&gift).Error)
	unbilledAdmin := model.TopUp{UserId: user.Id, Amount: 400, TradeNo: "ADMIN_UNBILLED", PaymentMethod: model.PaymentMethodAdmin, Status: common.TopUpStatusSuccess, CompleteTime: 150}
	require.NoError(t, db.Create(&unbilledAdmin).Error)
	invoiceCents := int64(6600)
	billedAdmin := model.TopUp{UserId: user.Id, Amount: 500, Money: 66, InvoiceAmountCents: &invoiceCents, TradeNo: "ADMIN_BILLED", PaymentMethod: model.PaymentMethodAdmin, PaymentProvider: model.PaymentProviderAdmin, Status: common.TopUpStatusSuccess, CompleteTime: 250}
	require.NoError(t, db.Create(&billedAdmin).Error)
	paid := model.TopUp{UserId: user.Id, Amount: 10, Money: 88, TradeNo: "USR1NOEPAY", PaymentMethod: "alipay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusSuccess, CompleteTime: 200}
	require.NoError(t, db.Create(&paid).Error)
	onlineGift := model.TopUp{UserId: user.Id, Amount: 6, Money: 12, TradeNo: "ONLINE_GIFT", PaymentMethod: model.PaymentMethodStripe, PaymentProvider: model.PaymentProviderStripe, Status: common.TopUpStatusSuccess, IsGift: true, CompleteTime: 220}
	require.NoError(t, db.Create(&onlineGift).Error)
	pending := model.TopUp{UserId: user.Id, Amount: 5, Money: 44, TradeNo: "USR2NOEPAY", PaymentMethod: "wxpay", PaymentProvider: model.PaymentProviderEpay, Status: common.TopUpStatusPending}
	require.NoError(t, db.Create(&pending).Error)

	recorder := performTopupDetailsRequest(t, http.MethodGet, "/api/user/topup/details?keyword=USR1")
	require.Equal(t, http.StatusOK, recorder.Code)
	body := recorder.Body.String()
	assert.True(t, gjson.Get(body, "success").Bool())
	assert.Equal(t, int64(1), gjson.Get(body, "data.total").Int())
	assert.Equal(t, "order-owner", gjson.Get(body, "data.items.0.username").String())
	assert.NotContains(t, body, "password")

	recorder = performTopupDetailsRequest(t, http.MethodGet, "/api/user/topup/details?keyword=ADMIN")
	require.Equal(t, http.StatusOK, recorder.Code)
	adminBody := recorder.Body.String()
	assert.Contains(t, adminBody, "ADMIN_BILLED")
	assert.NotContains(t, adminBody, "ADMIN_UNBILLED")
	assert.NotContains(t, adminBody, "ADMIN_GIFT")

	recorder = performTopupDetailsRequest(t, http.MethodGet, "/api/user/topup/details?keyword=ONLINE_GIFT")
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, int64(1), gjson.Get(recorder.Body.String(), "data.total").Int())
	assert.Contains(t, recorder.Body.String(), "ONLINE_GIFT")

	recorder = performTopupDetailsRequest(t, http.MethodGet, "/api/user/topup/details?status=pending")
	require.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, int64(1), gjson.Get(recorder.Body.String(), "data.total").Int())

	recorder = httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(recorder)
	ctx.Request = httptest.NewRequest(http.MethodGet, "/api/user/topup/details/summary/"+itoa(user.Id), nil)
	ctx.Params = gin.Params{{Key: "userId", Value: itoa(user.Id)}}
	GetTopUpDetailSummary(ctx)
	require.Equal(t, http.StatusOK, recorder.Code)
	summary := gjson.Get(recorder.Body.String(), "data")
	assert.Equal(t, int64(4), summary.Get("order_count").Int())
	assert.Equal(t, int64(3), summary.Get("success_count").Int())
	assert.Equal(t, 154.0, summary.Get("total_paid_money").Float())
	// Administrator gifts are hidden from the order list but still credited.
	assert.Equal(t, int64(2), summary.Get("gift_count").Int())
	giftQuota := int64(300 + 12*common.QuotaPerUnit)
	assert.Equal(t, giftQuota, summary.Get("gift_quota").Int())
	assert.Equal(t, int64(500+10*common.QuotaPerUnit)+giftQuota, summary.Get("total_credited_quota").Int())
}

func TestTopUpDetailsPlatformTradeNo(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.OfficialPaymentOrder{}))
	user := model.User{Username: "transaction-owner", AffCode: "transaction-aff"}
	require.NoError(t, db.Create(&user).Error)
	tests := []struct {
		name, provider, kind, status, platformTradeNo, want string
		missingSnapshot, otherOwner                         bool
	}{
		{name: "alipay_topup", platformTradeNo: "2026092322001474791408312146", want: "2026092322001474791408312146"},
		{name: "alipay_subscription", kind: "subscription", platformTradeNo: "2026092322001474791408312147", want: "2026092322001474791408312147"},
		{name: "pending", status: common.TopUpStatusPending},
		{name: "legacy", missingSnapshot: true},
		{name: "epay", provider: model.PaymentProviderEpay, platformTradeNo: "different-provider-transaction"},
		{name: "other_owner", otherOwner: true, platformTradeNo: "different-owner-transaction"},
	}
	for _, test := range tests {
		provider, status, kind := test.provider, test.status, test.kind
		if provider == "" {
			provider = model.PaymentProviderAlipayOfficial
		}
		if status == "" {
			status = common.TopUpStatusSuccess
		}
		if kind == "" {
			kind = "topup"
		}
		topup := model.TopUp{UserId: user.Id, TradeNo: test.name, PaymentProvider: provider, PaymentMethod: provider, Status: status, Money: 10}
		require.NoError(t, db.Create(&topup).Error)
		if !test.missingSnapshot {
			payment := model.OfficialPaymentOrder{TradeNo: test.name, UserID: user.Id, Provider: model.PaymentProviderAlipayOfficial,
				Kind: kind, Status: status, AppID: "private-app-id", PaymentURL: "https://example.test/private-payment-link"}
			if test.platformTradeNo != "" {
				payment.PlatformTradeNo = &test.platformTradeNo
			}
			if test.otherOwner {
				payment.UserID++
			}
			require.NoError(t, db.Create(&payment).Error)
		}
		t.Run(test.name, func(t *testing.T) {
			list := performTopupDetailsRequest(t, http.MethodGet, "/api/user/topup/details?keyword="+test.name)
			require.Equal(t, http.StatusOK, list.Code)
			body := list.Body.String()
			require.True(t, gjson.Get(body, "success").Bool(), body)
			require.Equal(t, int64(1), gjson.Get(body, "data.total").Int())
			assert.Equal(t, test.want, gjson.Get(body, "data.items.0.platform_trade_no").String())
			assert.Equal(t, gjson.String, gjson.Get(body, "data.items.0.platform_trade_no").Type)
			assert.NotContains(t, body, "private-app-id")
			assert.NotContains(t, body, "private-payment-link")

			detail := performTopupDetailsRequest(t, http.MethodGet, "/api/user/topup/details/"+strconv.Itoa(topup.Id))
			require.Equal(t, http.StatusOK, detail.Code)
			body = detail.Body.String()
			require.True(t, gjson.Get(body, "success").Bool(), body)
			assert.Equal(t, test.name, gjson.Get(body, "data.trade_no").String())
			assert.Equal(t, test.want, gjson.Get(body, "data.platform_trade_no").String())
			assert.NotContains(t, body, "private-app-id")
			assert.NotContains(t, body, "private-payment-link")
		})
	}
	for _, test := range []struct {
		query string
		want  int64
	}{
		{query: "?keyword=2026092322001474791408312146", want: 1},
		{query: "?keyword=1408312147", want: 1},
		{query: "?keyword=2026092322001474791408312146&status=pending"},
		{query: "?keyword=different-provider-transaction"},
		{query: "?keyword=different-owner-transaction"},
		{query: "?p=1&page_size=2", want: int64(len(tests))},
	} {
		t.Run(test.query, func(t *testing.T) {
			response := performTopupDetailsRequest(t, http.MethodGet, "/api/user/topup/details"+test.query)
			require.Equal(t, http.StatusOK, response.Code)
			body := response.Body.String()
			require.True(t, gjson.Get(body, "success").Bool(), body)
			assert.Equal(t, test.want, gjson.Get(body, "data.total").Int())
			assert.Len(t, gjson.Get(body, "data.items").Array(), int(min(test.want, 2)))
		})
	}
}

func itoa(value int) string {
	return strconv.Itoa(value)
}

func TestTopUpDetailsMixedCollations(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.OfficialPaymentOrder{}))
	type collationPair struct {
		name, topup, payment string
	}
	collations := []collationPair{{name: "default"}}
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		collations = []collationPair{
			{"unicode_general", "utf8mb4_unicode_ci", "utf8mb4_general_ci"},
			{"general_unicode", "utf8mb4_general_ci", "utf8mb4_unicode_ci"},
		}
		var supports0900 int64
		require.NoError(t, db.Raw("SELECT COUNT(*) FROM information_schema.COLLATIONS WHERE COLLATION_NAME = ?", "utf8mb4_0900_ai_ci").Scan(&supports0900).Error)
		if supports0900 > 0 {
			collations = append(collations, collationPair{"unicode_0900", "utf8mb4_unicode_ci", "utf8mb4_0900_ai_ci"},
				collationPair{"0900_unicode", "utf8mb4_0900_ai_ci", "utf8mb4_unicode_ci"})
		}
	}
	owner := model.User{Username: "collation-owner", AffCode: "collation-owner"}
	require.NoError(t, db.Create(&owner).Error)
	var unmatched []model.TopUp
	for _, name := range []string{"legacy", "other_provider", "other_owner"} {
		order := model.TopUp{UserId: owner.Id, TradeNo: name, PaymentProvider: model.PaymentProviderAlipayOfficial,
			PaymentMethod: model.PaymentProviderAlipayOfficial, Status: common.TopUpStatusSuccess, Money: 10}
		require.NoError(t, db.Create(&order).Error)
		if name != "legacy" {
			platformTradeNo := "unrelated-" + name
			payment := model.OfficialPaymentOrder{TradeNo: order.TradeNo, UserID: owner.Id, Provider: order.PaymentProvider, PlatformTradeNo: &platformTradeNo}
			if name == "other_provider" {
				payment.Provider = model.PaymentProviderWechatOfficial
			} else {
				payment.UserID++
			}
			require.NoError(t, db.Create(&payment).Error)
		}
		unmatched = append(unmatched, order)
	}
	// Quotes, backslashes and Unicode must survive collation normalization.
	unicodeTradeNo := "COLLATION\"订单\\value"
	unicodePlatformTradeNo := "2026092322001474791408312147"
	unicodeOrder := model.TopUp{UserId: owner.Id, TradeNo: unicodeTradeNo, PaymentProvider: model.PaymentProviderAlipayOfficial,
		PaymentMethod: model.PaymentProviderAlipayOfficial, Status: common.TopUpStatusSuccess, Money: 10}
	require.NoError(t, db.Create(&unicodeOrder).Error)
	require.NoError(t, db.Create(&model.OfficialPaymentOrder{TradeNo: unicodeOrder.TradeNo, UserID: owner.Id, Provider: unicodeOrder.PaymentProvider,
		PlatformTradeNo: &unicodePlatformTradeNo}).Error)
	platformTradeNo := "2026092322001474791408312146"
	order := model.TopUp{UserId: owner.Id, TradeNo: "COLLATION_ORDER", PaymentProvider: model.PaymentProviderAlipayOfficial,
		PaymentMethod: model.PaymentProviderAlipayOfficial, Status: common.TopUpStatusSuccess, Money: 10, Amount: 10}
	require.NoError(t, db.Create(&order).Error)
	require.NoError(t, db.Create(&model.OfficialPaymentOrder{TradeNo: order.TradeNo, UserID: owner.Id, Provider: order.PaymentProvider,
		PlatformTradeNo: &platformTradeNo, AppID: "private-collation-app"}).Error)
	for _, collation := range collations {
		t.Run(collation.name, func(t *testing.T) {
			if collation.topup != "" {
				require.NoError(t, db.Exec("ALTER TABLE top_ups CONVERT TO CHARACTER SET utf8mb4 COLLATE "+collation.topup).Error)
				require.NoError(t, db.Exec("ALTER TABLE official_payment_orders CONVERT TO CHARACTER SET utf8mb4 COLLATE "+collation.payment).Error)
			}
			for _, test := range []struct {
				name, path, field string
			}{
				{"list", "/api/user/topup/details", "data.items.0.platform_trade_no"},
				{"search platform transaction", "/api/user/topup/details?keyword=" + platformTradeNo, "data.items.0.platform_trade_no"},
				{"export", "/api/user/topup/details/export?keyword=" + platformTradeNo, "data.items.0.platform_trade_no"},
				{"detail", "/api/user/topup/details/" + strconv.Itoa(order.Id), "data.platform_trade_no"},
			} {
				t.Run(test.name, func(t *testing.T) {
					response := performTopupDetailsRequest(t, http.MethodGet, test.path)
					require.Equal(t, http.StatusOK, response.Code)
					body := response.Body.String()
					require.True(t, gjson.Get(body, "success").Bool(), body)
					assert.Equal(t, platformTradeNo, gjson.Get(body, test.field).String())
					assert.NotContains(t, body, "private-collation-app")
				})
			}
			for _, item := range unmatched {
				response := performTopupDetailsRequest(t, http.MethodGet, "/api/user/topup/details/"+strconv.Itoa(item.Id))
				body := response.Body.String()
				require.True(t, gjson.Get(body, "success").Bool(), body)
				assert.Empty(t, gjson.Get(body, "data.platform_trade_no").String(), item.TradeNo)
			}
			response := performTopupDetailsRequest(t, http.MethodGet, "/api/user/topup/details/"+strconv.Itoa(unicodeOrder.Id))
			body := response.Body.String()
			require.True(t, gjson.Get(body, "success").Bool(), body)
			assert.Equal(t, unicodeTradeNo, gjson.Get(body, "data.trade_no").String())
			assert.Equal(t, unicodePlatformTradeNo, gjson.Get(body, "data.platform_trade_no").String())
		})
	}
}
