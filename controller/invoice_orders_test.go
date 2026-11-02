package controller

import (
	"context"
	"fmt"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"gorm.io/gorm"
)

func setupInvoiceOrdersTest(t *testing.T) (*gorm.DB, model.User, model.User, model.TopUp) {
	t.Helper()
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.InvoiceApplication{}, &model.InvoiceFile{}, &model.InvoiceOrder{}, &model.InvoiceOrderClaim{}, &model.InvoiceOrderCutover{}))
	previous := setting.GetInvoiceSetting()
	t.Cleanup(func() { require.NoError(t, setting.UpdateInvoiceSetting(common.GetJsonString(previous))) })
	owner := model.User{Username: "invoice-owner", Email: "owner@example.com", AffCode: "invoice-owner", Role: common.RoleCommonUser}
	other := model.User{Username: "invoice-other", Email: "other@example.com", AffCode: "invoice-other", Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&owner).Error)
	require.NoError(t, db.Create(&other).Error)
	historical := setting.InvoiceSetting{Enabled: true, UserIDs: []int{owner.Id}}
	require.NoError(t, setting.UpdateInvoiceSetting(common.GetJsonString(historical)))
	require.NoError(t, db.Create(&model.Option{Key: setting.InvoiceSettingKey, Value: common.GetJsonString(historical)}).Error)
	old := invoicePaidOrder(t, db, owner.Id, 500)
	invoicePaidOrder(t, db, other.Id, 700)
	require.NoError(t, db.Create(&model.InvoiceApplication{UserID: owner.Id, Type: model.InvoiceTypeGeneral, AmountCents: 500, Title: "Legacy invoice", Status: model.InvoiceApproved}).Error)
	require.NoError(t, model.InitializeInvoiceOrderCutover(db))
	require.NoError(t, setting.UpdateInvoiceSetting(`{"enabled":true,"all_users":true}`))
	return db, owner, other, old
}

func invoicePaidOrder(t *testing.T, db *gorm.DB, userID int, cents int64) model.TopUp {
	t.Helper()
	order := model.TopUp{UserId: userID, TradeNo: fmt.Sprintf("invoice-%d-%d", userID, cents), Money: float64(cents) / 100, Status: common.TopUpStatusSuccess, InvoiceAmountCents: &cents, PaymentProvider: model.PaymentProviderEpay, PaymentMethod: "alipay", CreateTime: 100, CompleteTime: 110}
	require.NoError(t, db.Create(&order).Error)
	return order
}

func TestInvoiceOrdersSelectionAndReview(t *testing.T) {
	db, owner, _, old := setupInvoiceOrdersTest(t)
	first := invoicePaidOrder(t, db, owner.Id, 1001)
	second := invoicePaidOrder(t, db, owner.Id, 2999)
	require.NoError(t, model.InitializeInvoiceOrderCutover(db))
	eligible, total, err := model.EligibleInvoiceOrders(db, owner.Id, 0, 20)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	assert.Equal(t, []int{second.Id, first.Id}, []int{eligible[0].TopUpID, eligible[1].TopUpID})
	request := model.InvoiceApplication{OrderIDs: []int{second.Id, first.Id}, Type: model.InvoiceTypeSpecial, AmountCents: 1, Title: " Test company ", TaxNumber: "123", Address: "Address", Phone: "123", BankName: "Bank", BankAccount: "00123", Status: model.InvoiceApproved, UserID: owner.Id + 1, TaxRate: 99, ExtraTaxCents: 9999}
	application, err := model.CreateInvoiceApplication(owner.Id, request)
	require.NoError(t, err)
	assert.EqualValues(t, 4000, application.AmountCents)
	assert.EqualValues(t, 200, application.ExtraTaxCents)
	assert.Equal(t, 6, application.TaxRate)
	assert.Equal(t, owner.Id, application.UserID)
	assert.Equal(t, owner.Email, application.Email)
	assert.Equal(t, model.InvoicePending, application.Status)
	assert.Equal(t, "Test company", application.Title)
	assert.Error(t, db.Create(&model.InvoiceOrderClaim{TopUpID: first.Id, InvoiceID: application.ID + 1}).Error, "the database must enforce a unique live claim")
	_, err = model.CreateInvoiceApplication(owner.Id, request)
	require.ErrorContains(t, err, "reserved")
	_, total, err = model.EligibleInvoiceOrders(db, owner.Id, 0, 20)
	require.NoError(t, err)
	assert.Zero(t, total)
	require.NoError(t, model.ReviewInvoiceApplication(application.ID, 100, model.InvoiceRejected, "Correct details", "", nil, false))
	_, total, err = model.EligibleInvoiceOrders(db, owner.Id, 0, 20)
	require.NoError(t, err)
	assert.Equal(t, 2, total)
	var links []model.InvoiceOrder
	require.NoError(t, db.Where("invoice_id = ?", application.ID).Find(&links).Error)
	assert.Len(t, links, 2, "rejection preserves the order snapshot")
	retry, err := model.CreateInvoiceApplication(owner.Id, request)
	require.NoError(t, err)
	file := &model.InvoiceFile{ContentType: "application/pdf", Data: []byte("%PDF-test")}
	require.ErrorContains(t, model.ReviewInvoiceApplication(retry.ID, 100, model.InvoiceApproved, "", "invoice.pdf", file, false), "additional 5%")
	require.NoError(t, model.ReviewInvoiceApplication(retry.ID, 100, model.InvoiceApproved, "", "invoice.pdf", file, true))
	_, err = model.CreateInvoiceApplication(owner.Id, request)
	assert.Error(t, err)
	assert.Error(t, model.ReviewInvoiceApplication(retry.ID, 100, model.InvoiceRejected, "", "", nil, false))
	var historical model.TopUp
	require.NoError(t, db.First(&historical, old.Id).Error)
	assert.Equal(t, old.TradeNo, historical.TradeNo)
	var historicalInvoice model.InvoiceApplication
	require.NoError(t, db.Where("title = ?", "Legacy invoice").First(&historicalInvoice).Error)
	assert.EqualValues(t, 500, historicalInvoice.AmountCents)
	var historicalLinks int64
	require.NoError(t, db.Model(&model.InvoiceOrder{}).Where("invoice_id = ?", historicalInvoice.ID).Count(&historicalLinks).Error)
	assert.Zero(t, historicalLinks)
}

func TestInvoiceOrdersRejectInvalidSelectionsAtomically(t *testing.T) {
	db, owner, other, old := setupInvoiceOrdersTest(t)
	valid := invoicePaidOrder(t, db, owner.Id, 101)
	foreign := invoicePaidOrder(t, db, other.Id, 202)
	unpaid := invoicePaidOrder(t, db, owner.Id, 303)
	require.NoError(t, db.Model(&unpaid).Update("status", common.TopUpStatusPending).Error)
	gift := invoicePaidOrder(t, db, owner.Id, 404)
	require.NoError(t, db.Model(&gift).Update("is_gift", true).Error)
	unknown := invoicePaidOrder(t, db, owner.Id, 505)
	require.NoError(t, db.Model(&unknown).Updates(map[string]any{"invoice_amount_cents": nil, "payment_provider": model.PaymentProviderStripe}).Error)
	zero := invoicePaidOrder(t, db, owner.Id, 0)
	negative := invoicePaidOrder(t, db, owner.Id, -1)
	excessive := invoicePaidOrder(t, db, owner.Id, model.MaxInvoiceAmountCents+1)
	cases := []struct {
		name string
		ids  []int
	}{
		{"no orders", nil}, {"duplicate", []int{valid.Id, valid.Id}}, {"foreign", []int{valid.Id, foreign.Id}},
		{"unpaid", []int{valid.Id, unpaid.Id}}, {"gift", []int{gift.Id}}, {"unverified currency", []int{unknown.Id}},
		{"zero", []int{zero.Id}}, {"negative", []int{negative.Id}}, {"too large", []int{excessive.Id}},
		{"historical cutoff", []int{old.Id}}, {"missing", []int{999999}}, {"negative id", []int{-1}},
		{"too many", make([]int, model.MaxInvoiceOrders+1)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Invoice", OrderIDs: tc.ids})
			require.Error(t, err)
			var pending, claims, links int64
			require.NoError(t, db.Model(&model.InvoiceApplication{}).Where("status = ?", model.InvoicePending).Count(&pending).Error)
			require.NoError(t, db.Model(&model.InvoiceOrderClaim{}).Count(&claims).Error)
			require.NoError(t, db.Model(&model.InvoiceOrder{}).Count(&links).Error)
			assert.Zero(t, pending)
			assert.Zero(t, claims)
			assert.Zero(t, links)
		})
	}
}

func TestInvoiceOrdersPendingAtCutoverCanBePaidLater(t *testing.T) {
	db := setupManageUserTestDB(t)
	require.NoError(t, db.AutoMigrate(&model.InvoiceApplication{}, &model.InvoiceFile{}, &model.InvoiceOrder{}, &model.InvoiceOrderClaim{}, &model.InvoiceOrderCutover{}))
	previous := setting.GetInvoiceSetting()
	t.Cleanup(func() { require.NoError(t, setting.UpdateInvoiceSetting(common.GetJsonString(previous))) })
	owner := model.User{Username: "cutover-owner", AffCode: "cutover-owner", Email: "cutover@example.com", Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&owner).Error)
	historical := setting.InvoiceSetting{Enabled: true, UserIDs: []int{owner.Id}}
	require.NoError(t, setting.UpdateInvoiceSetting(common.GetJsonString(historical)))
	require.NoError(t, db.Create(&model.Option{Key: setting.InvoiceSettingKey, Value: common.GetJsonString(historical)}).Error)
	old := invoicePaidOrder(t, db, owner.Id, 500)
	pending := invoicePaidOrder(t, db, owner.Id, 1750)
	require.NoError(t, db.Model(&pending).Updates(map[string]any{"status": common.TopUpStatusPending, "complete_time": 0}).Error)
	require.NoError(t, db.Create(&model.InvoiceApplication{UserID: owner.Id, Type: model.InvoiceTypeGeneral, AmountCents: 500, Title: "Already invoiced", Status: model.InvoiceApproved}).Error)
	require.NoError(t, model.InitializeInvoiceOrderCutover(db))
	_, total, err := model.EligibleInvoiceOrders(db, owner.Id, 0, 20)
	require.NoError(t, err)
	assert.Zero(t, total, "a pending order cannot be selected before payment")
	_, err = model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Before payment", OrderIDs: []int{pending.Id}})
	assert.Error(t, err)
	var cutover model.InvoiceOrderCutover
	require.NoError(t, db.First(&cutover, 1).Error)
	// Payment can finish in the very same second as the migration boundary.
	require.NoError(t, db.Model(&pending).Updates(map[string]any{"status": common.TopUpStatusSuccess, "complete_time": cutover.CreatedAt}).Error)
	require.NoError(t, model.InitializeInvoiceOrderCutover(db))
	eligible, total, err := model.EligibleInvoiceOrders(db, owner.Id, 0, 20)
	require.NoError(t, err)
	require.Equal(t, 1, total)
	assert.Equal(t, pending.Id, eligible[0].TopUpID)
	_, err = model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Old paid order", OrderIDs: []int{old.Id}})
	assert.Error(t, err, "already-paid historical orders remain unavailable")
	application, err := model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Paid after migration", OrderIDs: []int{pending.Id}})
	require.NoError(t, err)
	assert.EqualValues(t, 1750, application.AmountCents)
	_, err = model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Duplicate", OrderIDs: []int{pending.Id}})
	assert.ErrorContains(t, err, "reserved")
}

func TestInvoiceOrdersKeepAggregateLimitAndHistoricalCohort(t *testing.T) {
	db, owner, other, _ := setupInvoiceOrdersTest(t)
	order := invoicePaidOrder(t, db, owner.Id, 1000)
	// Historical applications can consume the aggregate limit without order links.
	require.NoError(t, db.Create(&model.InvoiceApplication{UserID: owner.Id, Status: model.InvoicePending, AmountCents: 1}).Error)
	_, err := model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Invoice", OrderIDs: []int{order.Id}})
	require.ErrorContains(t, err, "exceeds available")
	eligible, total, err := model.EligibleInvoiceOrders(db, other.Id, 0, 20)
	require.NoError(t, err)
	assert.Equal(t, 1, total, "later-enabled users retain their own unbilled old orders")
	assert.EqualValues(t, 700, eligible[0].AmountCents)
	application, err := model.CreateInvoiceApplication(other.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Invoice", OrderIDs: []int{eligible[0].TopUpID}})
	require.NoError(t, err)
	assert.EqualValues(t, 700, application.AmountCents)
	require.NoError(t, setting.UpdateInvoiceSetting(`{"enabled":false}`))
	_, err = model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Invoice", OrderIDs: []int{order.Id}})
	assert.ErrorContains(t, err, "not available")
	_, _, err = model.EligibleInvoiceOrders(db, owner.Id, 0, 20)
	assert.ErrorContains(t, err, "not available")
}

func TestInvoiceOrdersConcurrentClaims(t *testing.T) {
	for _, tc := range []struct {
		name      string
		sameOrder bool
	}{
		{"one claim per order", true}, {"aggregate limit serializes distinct selections", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, owner, _, _ := setupInvoiceOrdersTest(t)
			first := invoicePaidOrder(t, db, owner.Id, 600)
			second := first
			if !tc.sameOrder {
				second = invoicePaidOrder(t, db, owner.Id, 700)
				// Each selection fits separately, but their sum exceeds the limit.
				require.NoError(t, db.Create(&model.InvoiceApplication{UserID: owner.Id, Status: model.InvoicePending, AmountCents: 1, Title: "Legacy pending"}).Error)
			}
			if !tc.sameOrder && db.Dialector.Name() != "sqlite" {
				// Both transactions must acquire their distinct top-up locks before
				// either can claim the shared user limit. This also reproduces a
				// stale MySQL RR snapshot if cutover is read inside the transaction.
				pool, err := db.DB()
				require.NoError(t, err)
				pool.SetMaxOpenConns(4)
				ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
				defer cancel()
				model.DB = db.WithContext(ctx)
				var locked atomic.Int32
				bothLocked := make(chan struct{})
				const callback = "invoice-test:distinct-orders-locked"
				require.NoError(t, db.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
					orders, ok := tx.Statement.Dest.(*[]model.TopUp)
					if !ok || len(*orders) != 1 || ((*orders)[0].Id != first.Id && (*orders)[0].Id != second.Id) {
						return
					}
					if locked.Add(1) == 2 {
						close(bothLocked)
					}
					select {
					case <-bothLocked:
					case <-ctx.Done():
						tx.AddError(ctx.Err())
					}
				}))
				t.Cleanup(func() { require.NoError(t, db.Callback().Query().Remove(callback)) })
			}
			start := make(chan struct{})
			results := make(chan error, 2)
			var wg sync.WaitGroup
			for _, orderID := range []int{first.Id, second.Id} {
				wg.Go(func() {
					<-start
					_, err := model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Concurrent invoice", OrderIDs: []int{orderID}})
					results <- err
				})
			}
			close(start)
			wg.Wait()
			close(results)
			successes := 0
			for err := range results {
				if err == nil {
					successes++
				}
			}
			assert.Equal(t, 1, successes)
			var pending, claims, links int64
			require.NoError(t, db.Model(&model.InvoiceApplication{}).Where("title = ?", "Concurrent invoice").Count(&pending).Error)
			require.NoError(t, db.Model(&model.InvoiceOrderClaim{}).Count(&claims).Error)
			require.NoError(t, db.Model(&model.InvoiceOrder{}).Count(&links).Error)
			assert.EqualValues(t, 1, pending)
			assert.EqualValues(t, 1, claims)
			assert.EqualValues(t, 1, links)
		})
	}
}

func TestInvoiceOrdersEndpointsEnforceOwnership(t *testing.T) {
	db, owner, other, _ := setupInvoiceOrdersTest(t)
	admin := model.User{Username: "invoice-reviewer", Email: "reviewer@example.com", AffCode: "invoice-reviewer", Role: common.RoleRootUser}
	require.NoError(t, db.Create(&admin).Error)
	order := invoicePaidOrder(t, db, owner.Id, 1234)
	application, err := model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Invoice", OrderIDs: []int{order.Id}})
	require.NoError(t, err)
	for _, tc := range []struct {
		name         string
		userID, role int
		allowed      bool
	}{
		{"owner", owner.Id, common.RoleCommonUser, true}, {"another user", other.Id, common.RoleCommonUser, false},
		{"review administrator", admin.Id, common.RoleRootUser, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			router := gin.New()
			router.Use(func(c *gin.Context) { c.Set("id", tc.userID); c.Set("role", tc.role); c.Next() })
			router.GET("/invoice/:id/orders", GetInvoiceOrders)
			recorder := httptest.NewRecorder()
			router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/invoice/%d/orders", application.ID), nil))
			assert.Equal(t, tc.allowed, gjson.Get(recorder.Body.String(), "success").Bool())
			if tc.allowed {
				assert.Equal(t, order.TradeNo, gjson.Get(recorder.Body.String(), "data.orders.0.trade_no").String())
			} else {
				assert.NotContains(t, recorder.Body.String(), order.TradeNo)
			}
		})
	}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("id", owner.Id); c.Set("role", common.RoleCommonUser); c.Next() })
	router.POST("/invoice", CreateUserInvoice)
	router.GET("/invoice/:id/orders", GetInvoiceOrders)
	router.GET("/invoice/orders", GetInvoiceEligibleOrders)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodPost, "/invoice", strings.NewReader(fmt.Sprintf(`{"type":"general","title":"Invoice","order_ids":[%d],"amount_cents":1}`, order.Id))))
	assert.False(t, gjson.Get(recorder.Body.String(), "success").Bool(), "the HTTP path must enforce existing claims")
	var legacy model.InvoiceApplication
	require.NoError(t, db.Where("title = ?", "Legacy invoice").First(&legacy).Error)
	recorder = httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/invoice/%d/orders", legacy.ID), nil))
	require.True(t, gjson.Get(recorder.Body.String(), "success").Bool(), recorder.Body.String())
	assert.True(t, gjson.Get(recorder.Body.String(), "data.legacy").Bool(), recorder.Body.String())
	assert.Empty(t, gjson.Get(recorder.Body.String(), "data.orders").Array())
}

func TestInvoiceOrdersUpgradePreservesHistoryAndConstraints(t *testing.T) {
	db := setupManageUserTestDB(t)
	previous := setting.GetInvoiceSetting()
	t.Cleanup(func() { require.NoError(t, setting.UpdateInvoiceSetting(common.GetJsonString(previous))) })
	// OrderIDs is ignored by GORM, so these two models retain the released schema.
	require.NoError(t, db.AutoMigrate(&model.InvoiceApplication{}, &model.InvoiceFile{}))
	assert.False(t, db.Migrator().HasTable(&model.InvoiceOrder{}))
	assert.False(t, db.Migrator().HasTable(&model.InvoiceOrderClaim{}))
	owner := model.User{Username: "legacy-invoice-owner", AffCode: "legacy-invoice-owner", Email: "legacy@example.com", Role: common.RoleCommonUser}
	require.NoError(t, db.Create(&owner).Error)
	historical := setting.InvoiceSetting{Enabled: true, UserIDs: []int{owner.Id}}
	require.NoError(t, db.Create(&model.Option{Key: setting.InvoiceSettingKey, Value: common.GetJsonString(historical)}).Error)
	require.NoError(t, setting.UpdateInvoiceSetting(common.GetJsonString(historical)))
	old := invoicePaidOrder(t, db, owner.Id, 50000)
	legacy := []model.InvoiceApplication{
		{UserID: owner.Id, Type: model.InvoiceTypeSpecial, AmountCents: 30000, TaxRate: 6, ExtraTaxCents: 1500, TaxPaidConfirmed: true, Title: "历史已开发票", TaxNumber: "00123456", Address: "旧地址", Phone: "00123", BankName: "旧银行", BankAccount: "00012345", Email: owner.Email, Status: model.InvoiceApproved, FileName: "historical.pdf", AdminID: 100, AdminNote: "Issued before order selection", CreatedAt: 100, ReviewedAt: 200},
		{UserID: owner.Id, Type: model.InvoiceTypeGeneral, AmountCents: 20000, TaxRate: 1, Title: "Legacy pending", Email: owner.Email, Status: model.InvoicePending, CreatedAt: 150},
		{UserID: owner.Id, Type: model.InvoiceTypeGeneral, AmountCents: 9000, TaxRate: 1, Title: "Legacy rejected", Email: owner.Email, Status: model.InvoiceRejected, AdminID: 100, AdminNote: "Please correct title", CreatedAt: 120, ReviewedAt: 180},
	}
	require.NoError(t, db.Create(&legacy).Error)
	attachment := model.InvoiceFile{ID: legacy[0].ID, ContentType: "application/pdf", Data: []byte{'%', 'P', 'D', 'F', '-', '1', '.', '4', '\x00', '\xff', '\n'}}
	require.NoError(t, db.Create(&attachment).Error)
	var cutoff model.InvoiceOrderCutover
	var current *model.InvoiceApplication
	var order model.TopUp
	for pass := range 2 {
		require.NoError(t, db.AutoMigrate(&model.InvoiceApplication{}, &model.InvoiceFile{}, &model.InvoiceOrder{}, &model.InvoiceOrderClaim{}, &model.InvoiceOrderCutover{}))
		require.NoError(t, model.InitializeInvoiceOrderCutover(db))
		var actualCutoff model.InvoiceOrderCutover
		require.NoError(t, db.First(&actualCutoff, 1).Error)
		if pass == 0 {
			cutoff = actualCutoff
			assert.Equal(t, old.Id, cutoff.LastTopUpID)
			// Persisted historical permissions must win over later runtime changes.
			require.NoError(t, setting.UpdateInvoiceSetting(`{"enabled":true,"all_users":true}`))
			order = invoicePaidOrder(t, db, owner.Id, 1210)
			var err error
			current, err = model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "New order invoice", OrderIDs: []int{order.Id}})
			require.NoError(t, err)
		} else {
			assert.Equal(t, cutoff, actualCutoff, "startup must not advance the historical cutoff")
		}
		var applications []model.InvoiceApplication
		require.NoError(t, db.Where("id IN ?", []int{legacy[0].ID, legacy[1].ID, legacy[2].ID}).Order("id").Find(&applications).Error)
		assert.Equal(t, legacy, applications, "all released invoice details and states survive migration")
		var file model.InvoiceFile
		require.NoError(t, db.First(&file, attachment.ID).Error)
		assert.Equal(t, attachment, file, "historical attachment bytes and metadata survive migration")
		var legacyLinks, legacyClaims int64
		require.NoError(t, db.Model(&model.InvoiceOrder{}).Where("invoice_id IN ?", []int{legacy[0].ID, legacy[1].ID, legacy[2].ID}).Count(&legacyLinks).Error)
		require.NoError(t, db.Model(&model.InvoiceOrderClaim{}).Where("invoice_id IN ?", []int{legacy[0].ID, legacy[1].ID, legacy[2].ID}).Count(&legacyClaims).Error)
		assert.Zero(t, legacyLinks, "do not backfill historical order associations")
		assert.Zero(t, legacyClaims)
		var links []model.InvoiceOrder
		require.NoError(t, db.Where("invoice_id = ?", current.ID).Find(&links).Error)
		require.Len(t, links, 1)
		assert.Equal(t, order.TradeNo, links[0].TradeNo)
		assert.EqualValues(t, 1210, links[0].AmountCents)
		duplicate := links[0]
		duplicate.ID = 0
		assert.Error(t, db.Create(&duplicate).Error, "invoice/order uniqueness survives each migration")
		assert.Error(t, db.Create(&model.InvoiceOrderClaim{TopUpID: order.Id, InvoiceID: legacy[1].ID}).Error, "live order claim uniqueness survives each migration")
		var claim model.InvoiceOrderClaim
		require.NoError(t, db.First(&claim, "top_up_id = ?", order.Id).Error)
		assert.Equal(t, current.ID, claim.InvoiceID)
		_, err := model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Old order", OrderIDs: []int{old.Id}})
		assert.Error(t, err, "the old invoiced order remains ineligible after every startup")
	}
	router := gin.New()
	router.Use(func(c *gin.Context) { c.Set("id", owner.Id); c.Set("role", owner.Role); c.Next() })
	router.GET("/invoice/:id/file", GetInvoiceFile)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, fmt.Sprintf("/invoice/%d/file", attachment.ID), nil))
	assert.Equal(t, http.StatusOK, recorder.Code)
	assert.Equal(t, attachment.Data, recorder.Body.Bytes())
	assert.Contains(t, recorder.Header().Get("Content-Disposition"), legacy[0].FileName)
}

func TestInvoiceOrdersLegacyCurrencyAndNonFiniteAmounts(t *testing.T) {
	t.Run("only verified CNY or legacy CNY settlements are eligible", func(t *testing.T) {
		db, owner, _, _ := setupInvoiceOrdersTest(t)
		legacyCNY := invoicePaidOrder(t, db, owner.Id, 1234)
		require.NoError(t, db.Model(&legacyCNY).Updates(map[string]any{"invoice_amount_cents": nil, "payment_currency": " cny ", "money": 12.345}).Error)
		foreign := invoicePaidOrder(t, db, owner.Id, 2000)
		require.NoError(t, db.Model(&foreign).Updates(map[string]any{"invoice_amount_cents": nil, "payment_currency": "USD"}).Error)
		foreignLegacyMethod := invoicePaidOrder(t, db, owner.Id, 3000)
		require.NoError(t, db.Model(&foreignLegacyMethod).Updates(map[string]any{"invoice_amount_cents": nil, "payment_currency": " usd ", "payment_provider": ""}).Error)
		verified := invoicePaidOrder(t, db, owner.Id, 1111)
		require.NoError(t, db.Model(&verified).Update("payment_currency", "USD").Error)
		eligible, total, err := model.EligibleInvoiceOrders(db, owner.Id, 0, 20)
		require.NoError(t, err)
		require.Equal(t, 2, total)
		assert.Equal(t, []int{verified.Id, legacyCNY.Id}, []int{eligible[0].TopUpID, eligible[1].TopUpID})
		assert.EqualValues(t, 1235, eligible[1].AmountCents, "legacy CNY settles to rounded integer cents")
		summary, err := model.InvoiceSummaryForUser(db, owner.Id)
		require.NoError(t, err)
		assert.EqualValues(t, 2846, summary.TopUpAmountCents)
		assert.Equal(t, 2, summary.UnverifiedOrders)
		for _, id := range []int{foreign.Id, foreignLegacyMethod.Id} {
			_, err := model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Foreign currency", OrderIDs: []int{id}})
			assert.ErrorContains(t, err, "verified positive CNY")
		}
		application, err := model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Verified CNY", OrderIDs: []int{legacyCNY.Id, verified.Id}})
		require.NoError(t, err)
		assert.EqualValues(t, 2346, application.AmountCents)
	})
	for _, tc := range []struct {
		name  string
		money float64
	}{
		{"NaN", math.NaN()}, {"positive infinity", math.Inf(1)}, {"negative infinity", math.Inf(-1)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, owner, _, _ := setupInvoiceOrdersTest(t)
			order := invoicePaidOrder(t, db, owner.Id, 2500)
			require.NoError(t, db.Model(&order).Update("invoice_amount_cents", nil).Error)
			// SQL engines do not all store IEEE special values. Inject a corrupt
			// legacy amount at the query boundary and exercise the public flows.
			const callback = "invoice-test:legacy-money"
			require.NoError(t, db.Callback().Query().After("gorm:query").Register(callback, func(tx *gorm.DB) {
				if orders, ok := tx.Statement.Dest.(*[]model.TopUp); ok {
					for i := range *orders {
						if (*orders)[i].InvoiceAmountCents == nil {
							(*orders)[i].Money = tc.money
						}
					}
				}
			}))
			t.Cleanup(func() { require.NoError(t, db.Callback().Query().Remove(callback)) })
			var err error
			require.NotPanics(t, func() {
				_, err = model.CreateInvoiceApplication(owner.Id, model.InvoiceApplication{Type: model.InvoiceTypeGeneral, Title: "Invalid legacy amount", OrderIDs: []int{order.Id}})
			})
			assert.ErrorContains(t, err, "invalid historical payment amount")
			require.NotPanics(t, func() { _, _, err = model.EligibleInvoiceOrders(db, owner.Id, 0, 20) })
			assert.ErrorContains(t, err, "invalid historical payment amount")
			require.NotPanics(t, func() { _, err = model.InvoiceSummaryForUser(db, owner.Id) })
			assert.ErrorContains(t, err, "invalid historical payment amount")
		})
	}
}
