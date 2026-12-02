package service

import (
	"context"
	"errors"
	"math"
	"math/rand"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/billingexpr"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	relaytypes "github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/types"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/shopspring/decimal"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	gormlogger "gorm.io/gorm/logger"
)

// Claude Sonnet-style tiered expression: standard vs long-context
const sonnetTieredExpr = `p <= 200000 ? tier("standard", p * 1.5 + c * 7.5) : tier("long_context", p * 3 + c * 11.25)`

// Simple flat expression
const flatExpr = `tier("default", p * 2 + c * 10)`

// Expression with cache tokens
const cacheExpr = `tier("default", p * 2 + c * 10 + cr * 0.2 + cc * 2.5 + cc1h * 4)`

// Expression with request probes
const probeExpr = `param("service_tier") == "fast" ? tier("fast", p * 4 + c * 20) : tier("normal", p * 2 + c * 10)`

const testQuotaPerUnit = 500_000.0

func makeSnapshot(expr string, groupRatio float64, estPrompt, estCompletion int) *billingexpr.BillingSnapshot {
	return &billingexpr.BillingSnapshot{
		BillingMode:               "tiered_expr",
		ExprString:                expr,
		ExprHash:                  billingexpr.ExprHashString(expr),
		GroupRatio:                groupRatio,
		EstimatedPromptTokens:     estPrompt,
		EstimatedCompletionTokens: estCompletion,
		QuotaPerUnit:              testQuotaPerUnit,
	}
}

func makeRelayInfo(expr string, groupRatio float64, estPrompt, estCompletion int) *relaycommon.RelayInfo {
	snap := makeSnapshot(expr, groupRatio, estPrompt, estCompletion)
	cost, trace, _ := billingexpr.RunExpr(expr, billingexpr.TokenParams{P: float64(estPrompt), C: float64(estCompletion)})
	quotaBeforeGroup := cost / 1_000_000 * testQuotaPerUnit
	snap.EstimatedQuotaBeforeGroup = quotaBeforeGroup
	snap.EstimatedQuotaAfterGroup = billingexpr.QuotaRound(quotaBeforeGroup * groupRatio)
	snap.EstimatedTier = trace.MatchedTier
	return &relaycommon.RelayInfo{
		TieredBillingSnapshot: snap,
		FinalPreConsumedQuota: snap.EstimatedQuotaAfterGroup,
	}
}

// ---------------------------------------------------------------------------
// Existing tests (preserved)
// ---------------------------------------------------------------------------

func TestTryTieredSettleUsesFrozenRequestInput(t *testing.T) {
	exprStr := `param("service_tier") == "fast" ? tier("fast", p * 2) : tier("normal", p)`
	relayInfo := &relaycommon.RelayInfo{
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:               "tiered_expr",
			ExprString:                exprStr,
			ExprHash:                  billingexpr.ExprHashString(exprStr),
			GroupRatio:                1.0,
			EstimatedPromptTokens:     100,
			EstimatedCompletionTokens: 0,
			EstimatedQuotaAfterGroup:  50,
			QuotaPerUnit:              testQuotaPerUnit,
		},
		BillingRequestInput: &billingexpr.RequestInput{
			Body: []byte(`{"service_tier":"fast"}`),
		},
	}

	ok, quota, result := TryTieredSettle(relayInfo, billingexpr.TokenParams{P: 100})
	if !ok {
		t.Fatal("expected tiered settle to apply")
	}
	// fast: p*2 = 200; quota = 200 / 1M * 500K = 100
	if quota != 100 {
		t.Fatalf("quota = %d, want 100", quota)
	}
	if result == nil || result.MatchedTier != "fast" {
		t.Fatalf("matched tier = %v, want fast", result)
	}
}

func TestTryTieredSettleFallsBackToFrozenPreConsumeOnExprError(t *testing.T) {
	relayInfo := &relaycommon.RelayInfo{
		FinalPreConsumedQuota: 321,
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:              "tiered_expr",
			ExprString:               `invalid +-+ expr`,
			ExprHash:                 billingexpr.ExprHashString(`invalid +-+ expr`),
			GroupRatio:               1.0,
			EstimatedQuotaAfterGroup: 123,
		},
	}

	ok, quota, result := TryTieredSettle(relayInfo, billingexpr.TokenParams{P: 100})
	if !ok {
		t.Fatal("expected tiered settle to apply")
	}
	if quota != 321 {
		t.Fatalf("quota = %d, want 321", quota)
	}
	if result != nil {
		t.Fatalf("result = %#v, want nil", result)
	}
}

// ---------------------------------------------------------------------------
// Pre-consume vs Post-consume consistency
// ---------------------------------------------------------------------------

func TestTryTieredSettle_PreConsumeMatchesPostConsume(t *testing.T) {
	info := makeRelayInfo(flatExpr, 1.0, 1000, 500)
	params := billingexpr.TokenParams{P: 1000, C: 500}

	ok, quota, _ := TryTieredSettle(info, params)
	if !ok {
		t.Fatal("expected tiered settle")
	}
	// p*2 + c*10 = 7000; quota = 7000 / 1M * 500K = 3500
	if quota != 3500 {
		t.Fatalf("quota = %d, want 3500", quota)
	}
	if quota != info.FinalPreConsumedQuota {
		t.Fatalf("pre-consume %d != post-consume %d", info.FinalPreConsumedQuota, quota)
	}
}

func TestTryTieredSettle_PostConsumeOverPreConsume(t *testing.T) {
	info := makeRelayInfo(flatExpr, 1.0, 1000, 500)
	preConsumed := info.FinalPreConsumedQuota // 3500

	// Actual usage is higher than estimated
	params := billingexpr.TokenParams{P: 2000, C: 1000}
	ok, quota, _ := TryTieredSettle(info, params)
	if !ok {
		t.Fatal("expected tiered settle")
	}
	// p*2 + c*10 = 14000; quota = 14000 / 1M * 500K = 7000
	if quota != 7000 {
		t.Fatalf("quota = %d, want 7000", quota)
	}
	if quota <= preConsumed {
		t.Fatalf("expected supplement: actual %d should > pre-consumed %d", quota, preConsumed)
	}
}

func TestTryTieredSettle_PostConsumeUnderPreConsume(t *testing.T) {
	info := makeRelayInfo(flatExpr, 1.0, 1000, 500)
	preConsumed := info.FinalPreConsumedQuota // 3500

	// Actual usage is lower than estimated
	params := billingexpr.TokenParams{P: 100, C: 50}
	ok, quota, _ := TryTieredSettle(info, params)
	if !ok {
		t.Fatal("expected tiered settle")
	}
	// p*2 + c*10 = 700; quota = 700 / 1M * 500K = 350
	if quota != 350 {
		t.Fatalf("quota = %d, want 350", quota)
	}
	if quota >= preConsumed {
		t.Fatalf("expected refund: actual %d should < pre-consumed %d", quota, preConsumed)
	}
}

// ---------------------------------------------------------------------------
// Tiered boundary conditions
// ---------------------------------------------------------------------------

func TestTryTieredSettle_ExactBoundary(t *testing.T) {
	info := makeRelayInfo(sonnetTieredExpr, 1.0, 200000, 1000)

	// p == 200000 => standard tier (p <= 200000)
	ok, quota, result := TryTieredSettle(info, billingexpr.TokenParams{P: 200000, C: 1000})
	if !ok {
		t.Fatal("expected tiered settle")
	}
	// standard: p*1.5 + c*7.5 = 307500; quota = 307500 / 1M * 500K = 153750
	if quota != 153750 {
		t.Fatalf("quota = %d, want 153750", quota)
	}
	if result.MatchedTier != "standard" {
		t.Fatalf("tier = %s, want standard", result.MatchedTier)
	}
}

func TestTryTieredSettle_BoundaryPlusOne(t *testing.T) {
	info := makeRelayInfo(sonnetTieredExpr, 1.0, 200000, 1000)

	// p == 200001 => crosses to long_context tier
	ok, quota, result := TryTieredSettle(info, billingexpr.TokenParams{P: 200001, C: 1000})
	if !ok {
		t.Fatal("expected tiered settle")
	}
	// long_context: p*3 + c*11.25 = 611253; quota = round(611253 / 1M * 500K) = 305627
	if quota != 305627 {
		t.Fatalf("quota = %d, want 305627", quota)
	}
	if result.MatchedTier != "long_context" {
		t.Fatalf("tier = %s, want long_context", result.MatchedTier)
	}
	if !result.CrossedTier {
		t.Fatal("expected CrossedTier = true")
	}
}

func TestTryTieredSettle_ZeroTokens(t *testing.T) {
	info := makeRelayInfo(flatExpr, 1.0, 0, 0)

	ok, quota, result := TryTieredSettle(info, billingexpr.TokenParams{P: 0, C: 0})
	if !ok {
		t.Fatal("expected tiered settle")
	}
	if quota != 0 {
		t.Fatalf("quota = %d, want 0", quota)
	}
	if result == nil {
		t.Fatal("result should not be nil")
	}
}

func TestTryTieredSettle_HugeTokens(t *testing.T) {
	info := makeRelayInfo(flatExpr, 1.0, 10000000, 5000000)

	ok, quota, _ := TryTieredSettle(info, billingexpr.TokenParams{P: 10000000, C: 5000000})
	if !ok {
		t.Fatal("expected tiered settle")
	}
	// p*2 + c*10 = 70000000; quota = 70000000 / 1M * 500K = 35000000
	if quota != 35000000 {
		t.Fatalf("quota = %d, want 35000000", quota)
	}
}

func TestTryTieredSettle_CacheTokensAffectSettlement(t *testing.T) {
	info := makeRelayInfo(cacheExpr, 1.0, 1000, 500)

	// Without cache tokens
	ok1, quota1, _ := TryTieredSettle(info, billingexpr.TokenParams{P: 1000, C: 500})
	if !ok1 {
		t.Fatal("expected tiered settle")
	}
	// p*2 + c*10 = 7000; quota = 7000 / 1M * 500K = 3500

	// With cache tokens
	ok2, quota2, _ := TryTieredSettle(info, billingexpr.TokenParams{P: 1000, C: 500, CR: 10000, CC: 5000, CC1h: 2000})
	if !ok2 {
		t.Fatal("expected tiered settle")
	}
	// 2000 + 5000 + 2000 + 12500 + 8000 = 29500; quota = 29500 / 1M * 500K = 14750

	if quota2 <= quota1 {
		t.Fatalf("cache tokens should increase quota: without=%d, with=%d", quota1, quota2)
	}
	if quota1 != 3500 {
		t.Fatalf("no-cache quota = %d, want 3500", quota1)
	}
	if quota2 != 14750 {
		t.Fatalf("cache quota = %d, want 14750", quota2)
	}
}

// ---------------------------------------------------------------------------
// Request probe tests
// ---------------------------------------------------------------------------

func TestTryTieredSettle_RequestProbeInfluencesBilling(t *testing.T) {
	info := makeRelayInfo(probeExpr, 1.0, 1000, 500)
	info.BillingRequestInput = &billingexpr.RequestInput{
		Body: []byte(`{"service_tier":"fast"}`),
	}

	ok, quota, result := TryTieredSettle(info, billingexpr.TokenParams{P: 1000, C: 500})
	if !ok {
		t.Fatal("expected tiered settle")
	}
	// fast: p*4 + c*20 = 14000; quota = 14000 / 1M * 500K = 7000
	if quota != 7000 {
		t.Fatalf("quota = %d, want 7000", quota)
	}
	if result.MatchedTier != "fast" {
		t.Fatalf("tier = %s, want fast", result.MatchedTier)
	}
}

func TestTryTieredSettle_NoRequestInput_FallsBackToDefault(t *testing.T) {
	info := makeRelayInfo(probeExpr, 1.0, 1000, 500)
	// No BillingRequestInput set — param("service_tier") returns nil, not "fast"

	ok, quota, result := TryTieredSettle(info, billingexpr.TokenParams{P: 1000, C: 500})
	if !ok {
		t.Fatal("expected tiered settle")
	}
	// normal: p*2 + c*10 = 7000; quota = 7000 / 1M * 500K = 3500
	if quota != 3500 {
		t.Fatalf("quota = %d, want 3500", quota)
	}
	if result.MatchedTier != "normal" {
		t.Fatalf("tier = %s, want normal", result.MatchedTier)
	}
}

// ---------------------------------------------------------------------------
// Group ratio tests
// ---------------------------------------------------------------------------

type recordingBillingSettler struct {
	preConsumedQuota int
	reserveTargets   []int
	reserveErr       error
}

func (*recordingBillingSettler) Settle(int) error { return nil }

func (*recordingBillingSettler) Refund(*gin.Context) {}

func (*recordingBillingSettler) NeedsRefund() bool { return false }

func (s *recordingBillingSettler) GetPreConsumedQuota() int {
	return s.preConsumedQuota
}

func (s *recordingBillingSettler) Reserve(targetQuota int) error {
	s.reserveTargets = append(s.reserveTargets, targetQuota)
	if s.reserveErr != nil {
		return s.reserveErr
	}
	if targetQuota > s.preConsumedQuota {
		s.preConsumedQuota = targetQuota
	}
	return nil
}

func (s *recordingBillingSettler) ReserveBeforeSubmit(targetQuota int) error {
	return s.Reserve(targetQuota)
}

func TestPrepareTieredBillingForSelectedGroupUpdatesReservation(t *testing.T) {
	const expr = `tier("base", p)`
	billing := &recordingBillingSettler{preConsumedQuota: 50_000}
	relayInfo := &relaycommon.RelayInfo{
		Billing:               billing,
		FinalPreConsumedQuota: 50_000,
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:               "tiered_expr",
			ExprString:                expr,
			ExprHash:                  billingexpr.ExprHashString(expr),
			GroupRatio:                0.10,
			EstimatedQuotaBeforeGroup: 500_000,
			EstimatedQuotaAfterGroup:  50_000,
			QuotaPerUnit:              testQuotaPerUnit,
		},
		PriceData: types.PriceData{
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 0.20},
		},
	}

	require.Nil(t, PrepareTieredBillingForSelectedGroup(nil, relayInfo))
	require.Equal(t, []int{100_000}, billing.reserveTargets)
	assert.Equal(t, 100_000, billing.preConsumedQuota)
	assert.Equal(t, 100_000, relayInfo.FinalPreConsumedQuota)
	assert.Equal(t, 0.20, relayInfo.TieredBillingSnapshot.GroupRatio)
	assert.Equal(t, 100_000, relayInfo.TieredBillingSnapshot.EstimatedQuotaAfterGroup)
}

func TestPrepareTieredBillingForSelectedGroupStartsBillingAfterFreeGroup(t *testing.T) {
	truncate(t)
	gin.SetMode(gin.TestMode)

	const userID = 700
	seedUser(t, userID, 500_000)

	relayInfo := &relaycommon.RelayInfo{
		UserId:          userID,
		IsPlayground:    true,
		ForcePreConsume: true,
		OriginModelName: "gpt-test",
		UserSetting: dto.UserSetting{
			BillingPreference: "wallet_only",
		},
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:               "tiered_expr",
			ExprString:                `tier("base", p)`,
			ExprHash:                  billingexpr.ExprHashString(`tier("base", p)`),
			GroupRatio:                0,
			EstimatedQuotaBeforeGroup: 500_000,
			QuotaPerUnit:              testQuotaPerUnit,
		},
		PriceData: types.PriceData{
			FreeModel:      true,
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 0.20},
		},
	}
	ctx, _ := gin.CreateTestContext(nil)

	require.Nil(t, PrepareTieredBillingForSelectedGroup(ctx, relayInfo))
	require.NotNil(t, relayInfo.Billing)
	assert.False(t, relayInfo.PriceData.FreeModel, "FreeModel must be cleared after switching to a paid group")
	assert.Equal(t, 100_000, relayInfo.FinalPreConsumedQuota)
	assert.Equal(t, 0.20, relayInfo.TieredBillingSnapshot.GroupRatio)
	assert.Equal(t, 100_000, relayInfo.TieredBillingSnapshot.EstimatedQuotaAfterGroup)

	userQuota, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Equal(t, 400_000, userQuota)
}

func TestPrepareTieredBillingForSelectedGroupPaidToFreeKeepsFreeModelFalse(t *testing.T) {
	const expr = `tier("base", p)`
	billing := &recordingBillingSettler{preConsumedQuota: 50_000}
	relayInfo := &relaycommon.RelayInfo{
		Billing:               billing,
		FinalPreConsumedQuota: 50_000,
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:               "tiered_expr",
			ExprString:                expr,
			ExprHash:                  billingexpr.ExprHashString(expr),
			GroupRatio:                0.10,
			EstimatedQuotaBeforeGroup: 500_000,
			EstimatedQuotaAfterGroup:  50_000,
			QuotaPerUnit:              testQuotaPerUnit,
		},
		PriceData: types.PriceData{
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 0},
		},
	}

	require.Nil(t, PrepareTieredBillingForSelectedGroup(nil, relayInfo))

	// Pre-consume did happen under the paid group, so FreeModel stays false;
	// settlement already yields 0 for GroupRatio == 0 and the session refunds.
	assert.False(t, relayInfo.PriceData.FreeModel)
	assert.Empty(t, billing.reserveTargets)
	assert.Equal(t, 50_000, relayInfo.FinalPreConsumedQuota)
}

func TestPrepareTieredBillingForSelectedGroupTopUpArrearsAllowsNegativeBalance(t *testing.T) {
	truncate(t)

	const userID = 701
	// Balance covers the initial 50k pre-consume (already deducted before this
	// test's seed) but not the 50k top-up to the more expensive retry group.
	// The top-up must NOT abort the request: the full delta is deducted, the
	// uncovered 30k becomes arrears (negative balance), mirroring how
	// settlement charges a positive delta unconditionally.
	seedUser(t, userID, 20_000)

	relayInfo := &relaycommon.RelayInfo{
		UserId:                userID,
		IsPlayground:          true,
		FinalPreConsumedQuota: 50_000,
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:               "tiered_expr",
			ExprString:                `tier("base", p)`,
			ExprHash:                  billingexpr.ExprHashString(`tier("base", p)`),
			GroupRatio:                0.10,
			EstimatedQuotaBeforeGroup: 500_000,
			EstimatedQuotaAfterGroup:  50_000,
			QuotaPerUnit:              testQuotaPerUnit,
		},
		PriceData: types.PriceData{
			GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 0.20},
		},
	}
	session := &BillingSession{
		relayInfo:        relayInfo,
		funding:          &WalletFunding{userId: userID, consumed: 50_000},
		preConsumedQuota: 50_000,
	}
	relayInfo.Billing = session

	require.Nil(t, PrepareTieredBillingForSelectedGroup(nil, relayInfo))

	// Full reservation recorded; wallet charged the full delta into arrears.
	assert.Equal(t, 100_000, session.GetPreConsumedQuota())
	assert.Equal(t, 100_000, relayInfo.FinalPreConsumedQuota)
	assert.Equal(t, 100_000, relayInfo.TieredBillingSnapshot.EstimatedQuotaAfterGroup)
	userQuota, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Equal(t, -30_000, userQuota)

	// Settlement still reconciles against the full reservation: actual 80k
	// refunds the 20k over-reserve, landing at seed - (actual - initial) = -10k.
	require.NoError(t, session.Settle(80_000))
	userQuota, err = model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Equal(t, -10_000, userQuota)
}

func TestBillingSessionReserveWalletTopUpDecrementsBalance(t *testing.T) {
	truncate(t)

	const userID = 702
	seedUser(t, userID, 500_000)

	relayInfo := &relaycommon.RelayInfo{
		UserId:       userID,
		IsPlayground: true,
	}
	session := &BillingSession{
		relayInfo:        relayInfo,
		funding:          &WalletFunding{userId: userID, consumed: 50_000},
		preConsumedQuota: 50_000,
	}

	require.NoError(t, session.Reserve(100_000))

	assert.Equal(t, 100_000, session.GetPreConsumedQuota())
	assert.Equal(t, 100_000, relayInfo.FinalPreConsumedQuota)
	userQuota, err := model.GetUserQuota(userID, false)
	require.NoError(t, err)
	assert.Equal(t, 450_000, userQuota)
}

func TestTryTieredSettleUsesFinalGroupAfterRetry(t *testing.T) {
	const expr = `tier("base", p)`
	tests := []struct {
		name            string
		finalGroupRatio float64
		wantQuota       int
	}{
		{name: "more expensive final group", finalGroupRatio: 0.20, wantQuota: 100_000},
		{name: "free final group", finalGroupRatio: 0, wantQuota: 0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			relayInfo := &relaycommon.RelayInfo{
				Billing:               &recordingBillingSettler{preConsumedQuota: 50_000},
				FinalPreConsumedQuota: 50_000,
				TieredBillingSnapshot: &billingexpr.BillingSnapshot{
					BillingMode:               "tiered_expr",
					ExprString:                expr,
					ExprHash:                  billingexpr.ExprHashString(expr),
					GroupRatio:                0.10,
					EstimatedQuotaBeforeGroup: 500_000,
					EstimatedQuotaAfterGroup:  50_000,
					QuotaPerUnit:              testQuotaPerUnit,
				},
				PriceData: types.PriceData{
					GroupRatioInfo: types.GroupRatioInfo{GroupRatio: tt.finalGroupRatio},
				},
			}

			require.Nil(t, PrepareTieredBillingForSelectedGroup(nil, relayInfo))
			ok, quota, result := TryTieredSettle(relayInfo, billingexpr.TokenParams{P: 1_000_000})

			require.True(t, ok)
			require.NotNil(t, result)
			assert.Equal(t, tt.wantQuota, quota)
			assert.Equal(t, tt.finalGroupRatio, relayInfo.TieredBillingSnapshot.GroupRatio)
			assert.Equal(t, tt.wantQuota, relayInfo.TieredBillingSnapshot.EstimatedQuotaAfterGroup)
		})
	}
}

func TestTryTieredSettle_GroupRatioScaling(t *testing.T) {
	info := makeRelayInfo(flatExpr, 1.5, 1000, 500)

	ok, quota, _ := TryTieredSettle(info, billingexpr.TokenParams{P: 1000, C: 500})
	if !ok {
		t.Fatal("expected tiered settle")
	}
	// exprCost = 7000, quotaBeforeGroup = 3500, afterGroup = round(3500 * 1.5) = 5250
	if quota != 5250 {
		t.Fatalf("quota = %d, want 5250", quota)
	}
}

func TestTryTieredSettle_GroupRatioZero(t *testing.T) {
	info := makeRelayInfo(flatExpr, 0, 1000, 500)

	ok, quota, _ := TryTieredSettle(info, billingexpr.TokenParams{P: 1000, C: 500})
	if !ok {
		t.Fatal("expected tiered settle")
	}
	if quota != 0 {
		t.Fatalf("quota = %d, want 0 (group ratio = 0)", quota)
	}
}

// ---------------------------------------------------------------------------
// Ratio mode (negative tests) — TryTieredSettle must return false
// ---------------------------------------------------------------------------

func TestTryTieredSettle_RatioMode_NilSnapshot(t *testing.T) {
	info := &relaycommon.RelayInfo{
		TieredBillingSnapshot: nil,
	}

	ok, _, _ := TryTieredSettle(info, billingexpr.TokenParams{P: 1000, C: 500})
	if ok {
		t.Fatal("expected TryTieredSettle to return false when snapshot is nil")
	}
}

func TestTryTieredSettle_RatioMode_WrongBillingMode(t *testing.T) {
	info := &relaycommon.RelayInfo{
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode: "ratio",
			ExprString:  flatExpr,
			ExprHash:    billingexpr.ExprHashString(flatExpr),
			GroupRatio:  1.0,
		},
	}

	ok, _, _ := TryTieredSettle(info, billingexpr.TokenParams{P: 1000, C: 500})
	if ok {
		t.Fatal("expected TryTieredSettle to return false for ratio billing mode")
	}
}

func TestTryTieredSettle_RatioMode_EmptyBillingMode(t *testing.T) {
	info := &relaycommon.RelayInfo{
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode: "",
			ExprString:  flatExpr,
			ExprHash:    billingexpr.ExprHashString(flatExpr),
			GroupRatio:  1.0,
		},
	}

	ok, _, _ := TryTieredSettle(info, billingexpr.TokenParams{P: 1000, C: 500})
	if ok {
		t.Fatal("expected TryTieredSettle to return false for empty billing mode")
	}
}

// ---------------------------------------------------------------------------
// Fallback tests
// ---------------------------------------------------------------------------

func TestTryTieredSettle_ErrorFallbackToEstimatedQuotaAfterGroup(t *testing.T) {
	info := &relaycommon.RelayInfo{
		FinalPreConsumedQuota: 0,
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:              "tiered_expr",
			ExprString:               `invalid expr!!!`,
			ExprHash:                 billingexpr.ExprHashString(`invalid expr!!!`),
			GroupRatio:               1.0,
			EstimatedQuotaAfterGroup: 999,
		},
	}

	ok, quota, result := TryTieredSettle(info, billingexpr.TokenParams{P: 100})
	if !ok {
		t.Fatal("expected tiered settle to apply")
	}
	// FinalPreConsumedQuota is 0, should fall back to EstimatedQuotaAfterGroup
	if quota != 999 {
		t.Fatalf("quota = %d, want 999", quota)
	}
	if result != nil {
		t.Fatal("result should be nil on error fallback")
	}
}

// ---------------------------------------------------------------------------
// BuildTieredTokenParams: token normalization and ratio parity tests
// ---------------------------------------------------------------------------

func tieredQuota(exprStr string, usage *dto.Usage, isClaudeSemantic bool, groupRatio float64) float64 {
	usedVars := billingexpr.UsedVars(exprStr)
	params := BuildTieredTokenParams(usage, isClaudeSemantic, usedVars)
	cost, _, _ := billingexpr.RunExpr(exprStr, params)
	return cost / 1_000_000 * testQuotaPerUnit * groupRatio
}

func ratioQuota(usage *dto.Usage, isClaudeSemantic bool, modelRatio, completionRatio, cacheRatio, imageRatio, groupRatio float64) float64 {
	dPromptTokens := decimal.NewFromInt(int64(usage.PromptTokens))
	dCacheTokens := decimal.NewFromInt(int64(usage.PromptTokensDetails.CachedTokens))
	dCcTokens := decimal.NewFromInt(int64(usage.PromptTokensDetails.CachedCreationTokens))
	dImgTokens := decimal.NewFromInt(int64(usage.PromptTokensDetails.ImageTokens))
	dCompletionTokens := decimal.NewFromInt(int64(usage.CompletionTokens))
	dModelRatio := decimal.NewFromFloat(modelRatio)
	dCompletionRatio := decimal.NewFromFloat(completionRatio)
	dCacheRatio := decimal.NewFromFloat(cacheRatio)
	dImageRatio := decimal.NewFromFloat(imageRatio)
	dGroupRatio := decimal.NewFromFloat(groupRatio)

	baseTokens := dPromptTokens
	if !isClaudeSemantic {
		baseTokens = baseTokens.Sub(dCacheTokens)
		baseTokens = baseTokens.Sub(dCcTokens)
		baseTokens = baseTokens.Sub(dImgTokens)
	}

	cachedTokensWithRatio := dCacheTokens.Mul(dCacheRatio)
	imageTokensWithRatio := dImgTokens.Mul(dImageRatio)
	promptQuota := baseTokens.Add(cachedTokensWithRatio).Add(imageTokensWithRatio)
	completionQuota := dCompletionTokens.Mul(dCompletionRatio)
	ratio := dModelRatio.Mul(dGroupRatio)

	result := promptQuota.Add(completionQuota).Mul(ratio)
	f, _ := result.Float64()
	return f
}

func TestBuildTieredTokenParams_GPT_WithCache(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     1000,
		CompletionTokens: 500,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 200,
			TextTokens:   800,
		},
	}
	expr := `tier("base", p * 2.5 + c * 15 + cr * 0.25)`
	got := tieredQuota(expr, usage, false, 1.0)
	// P=800, C=500, CR=200 → (800*2.5 + 500*15 + 200*0.25) * 0.5 = 4775
	want := 4775.0
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("quota = %f, want %f", got, want)
	}
}

func TestBuildTieredTokenParams_GPT_NoCacheVar(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     1000,
		CompletionTokens: 500,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 200,
			TextTokens:   800,
		},
	}
	expr := `tier("base", p * 2.5 + c * 15)`
	got := tieredQuota(expr, usage, false, 1.0)
	// No cr → P=1000 (cache stays in P), C=500 → (1000*2.5 + 500*15) * 0.5 = 5000
	want := 5000.0
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("quota = %f, want %f", got, want)
	}
}

func TestBuildTieredTokenParams_GPT_WithImage(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     1000,
		CompletionTokens: 500,
		PromptTokensDetails: dto.InputTokenDetails{
			ImageTokens: 200,
			TextTokens:  800,
		},
	}
	expr := `tier("base", p * 2 + c * 8 + img * 2.5)`
	got := tieredQuota(expr, usage, false, 1.0)
	// P=800, C=500, Img=200 → (800*2 + 500*8 + 200*2.5) * 0.5 = 3050
	want := 3050.0
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("quota = %f, want %f", got, want)
	}
}

func TestImageCacheBilling(t *testing.T) {
	const expression = `tier("standard", p * 5 + cr * 1.25 + img * 8 + img_cr * 2 + c * 30)`
	for _, tc := range []struct {
		name              string
		details           *dto.CachedTokenDetails
		expression        string
		p, cr, img, imgCR float64
		quota             int
	}{
		{"mixed cache", &dto.CachedTokenDetails{ImageTokens: common.GetPointer(200), TextTokens: common.GetPointer(100)}, expression, 300, 100, 400, 200, 4113},
		{"explicit free image cache price", &dto.CachedTokenDetails{ImageTokens: common.GetPointer(200)}, `tier("standard", p * 5 + cr * 1.25 + img * 8 + img_cr * 0 + c * 30)`, 300, 100, 400, 200, 3913},
		{"explicit zero", &dto.CachedTokenDetails{ImageTokens: common.GetPointer(0)}, expression, 100, 300, 600, 0, 4338},
		{"missing breakdown", nil, expression, 100, 300, 600, 0, 4338},
		{"missing image modality", &dto.CachedTokenDetails{TextTokens: common.GetPointer(100)}, expression, 100, 300, 600, 0, 4338},
		{"negative image count", &dto.CachedTokenDetails{ImageTokens: common.GetPointer(-1)}, expression, 100, 300, 600, 0, 4338},
		{"image count exceeds cache", &dto.CachedTokenDetails{ImageTokens: common.GetPointer(301)}, expression, 100, 300, 600, 0, 4338},
		{"modality sum exceeds cache", &dto.CachedTokenDetails{ImageTokens: common.GetPointer(200), TextTokens: common.GetPointer(101)}, expression, 100, 300, 600, 0, 4338},
		{"old expression unchanged", &dto.CachedTokenDetails{ImageTokens: common.GetPointer(200)}, `p * 5 + cr * 1.25 + img * 8 + c * 30`, 100, 300, 600, 0, 4338},
		{"only image cache separately priced", &dto.CachedTokenDetails{ImageTokens: common.GetPointer(200)}, `p * 5 + img_cr * 2 + c * 30`, 800, 100, 400, 200, 3700},
	} {
		t.Run(tc.name, func(t *testing.T) {
			usage := &dto.Usage{PromptTokens: 1000, CompletionTokens: 100,
				PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 300, ImageTokens: 600, CachedTokensDetails: tc.details}}
			params := BuildTieredTokenParams(usage, false, billingexpr.UsedVars(tc.expression))
			assert.Equal(t, tc.p, params.P)
			assert.Equal(t, tc.cr, params.CR)
			assert.Equal(t, tc.img, params.Img)
			assert.Equal(t, tc.imgCR, params.ImgCR)
			assert.Equal(t, float64(1000), params.Len)
			result, err := billingexpr.ComputeTieredQuota(makeSnapshot(tc.expression, 1, 1000, 100), params)
			require.NoError(t, err)
			assert.Equal(t, tc.quota, result.ActualQuotaAfterGroup)
		})
	}
}

func TestBuildTieredTokenParams_Claude_WithCache(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     800,
		CompletionTokens: 500,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 200,
			TextTokens:   800,
		},
	}
	expr := `tier("base", p * 3 + c * 15 + cr * 0.3)`
	got := tieredQuota(expr, usage, true, 1.0)
	// Claude: P=800 (no subtraction), C=500, CR=200 → (800*3 + 500*15 + 200*0.3) * 0.5 = 4980
	want := 4980.0
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("quota = %f, want %f", got, want)
	}
}

func TestBuildTieredTokenParams_GPT_AudioOutput(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     1000,
		CompletionTokens: 600,
		CompletionTokenDetails: dto.OutputTokenDetails{
			AudioTokens: 100,
			TextTokens:  500,
		},
	}
	expr := `tier("base", p * 2 + c * 10 + ao * 50)`
	got := tieredQuota(expr, usage, false, 1.0)
	// C=600-100=500, AO=100 → (1000*2 + 500*10 + 100*50) * 0.5 = 6000
	want := 6000.0
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("quota = %f, want %f", got, want)
	}
}

func TestBuildTieredTokenParams_GPT_AudioOutputNoVar(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     1000,
		CompletionTokens: 600,
		CompletionTokenDetails: dto.OutputTokenDetails{
			AudioTokens: 100,
			TextTokens:  500,
		},
	}
	expr := `tier("base", p * 2 + c * 10)`
	got := tieredQuota(expr, usage, false, 1.0)
	// No ao → C=600 (audio stays in C) → (1000*2 + 600*10) * 0.5 = 4000
	want := 4000.0
	if math.Abs(got-want) > 0.01 {
		t.Fatalf("quota = %f, want %f", got, want)
	}
}

func TestBuildTieredTokenParams_ParityWithRatio(t *testing.T) {
	// GPT-5.4 prices: input=$2.5, output=$15, cacheRead=$0.25
	// Ratio equivalents: modelRatio=1.25, completionRatio=6, cacheRatio=0.1
	usage := &dto.Usage{
		PromptTokens:     10000,
		CompletionTokens: 2000,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 3000,
			TextTokens:   7000,
		},
	}
	expr := `tier("base", p * 2.5 + c * 15 + cr * 0.25)`

	for _, gr := range []float64{1.0, 1.5, 2.0, 0.5} {
		tq := tieredQuota(expr, usage, false, gr)
		rq := ratioQuota(usage, false, 1.25, 6, 0.1, 0, gr)

		if math.Abs(tq-rq) > 0.01 {
			t.Fatalf("groupRatio=%v: tiered=%f ratio=%f (mismatch)", gr, tq, rq)
		}
	}
}

func TestBuildTieredTokenParams_ParityWithRatio_Image(t *testing.T) {
	// gpt-image-1-mini prices: input=$2, output=$8, image=$2.5
	// Ratio equivalents: modelRatio=1, completionRatio=4, imageRatio=1.25
	usage := &dto.Usage{
		PromptTokens:     5000,
		CompletionTokens: 4000,
		PromptTokensDetails: dto.InputTokenDetails{
			ImageTokens: 1000,
			TextTokens:  4000,
		},
	}
	expr := `tier("base", p * 2 + c * 8 + img * 2.5)`

	tq := tieredQuota(expr, usage, false, 1.0)
	rq := ratioQuota(usage, false, 1.0, 4, 0, 1.25, 1.0)

	if math.Abs(tq-rq) > 0.01 {
		t.Fatalf("tiered=%f ratio=%f (mismatch)", tq, rq)
	}
}

// ---------------------------------------------------------------------------
// BuildTieredTokenParams: Len computation tests
// ---------------------------------------------------------------------------

func TestBuildTieredTokenParams_Len_GPT(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     10000,
		CompletionTokens: 2000,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 3000,
			TextTokens:   7000,
		},
	}
	expr := `tier("base", p * 2.5 + c * 15 + cr * 0.25)`
	usedVars := billingexpr.UsedVars(expr)
	params := BuildTieredTokenParams(usage, false, usedVars)

	// Non-Claude: Len = raw PromptTokens
	if params.Len != 10000 {
		t.Fatalf("Len = %f, want 10000 (raw PromptTokens)", params.Len)
	}
	// P should be reduced by cache
	if params.P != 7000 {
		t.Fatalf("P = %f, want 7000 (PromptTokens - CachedTokens)", params.P)
	}
}

func TestBuildTieredTokenParams_Len_Claude(t *testing.T) {
	usage := &dto.Usage{
		PromptTokens:     5000,
		CompletionTokens: 2000,
		UsageSemantic:    "anthropic",
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 3000,
			TextTokens:   5000,
		},
		ClaudeCacheCreation5mTokens: 1000,
		ClaudeCacheCreation1hTokens: 500,
	}
	expr := `tier("base", p * 3 + c * 15 + cr * 0.3 + cc * 3.75 + cc1h * 6)`
	usedVars := billingexpr.UsedVars(expr)
	params := BuildTieredTokenParams(usage, true, usedVars)

	// Claude: Len = PromptTokens + CachedTokens + CacheCreation5m + CacheCreation1h
	wantLen := float64(5000 + 3000 + 1000 + 500)
	if params.Len != wantLen {
		t.Fatalf("Len = %f, want %f (text + cache read + cache creation)", params.Len, wantLen)
	}
	// Claude: P is not reduced (isClaudeUsageSemantic = true)
	if params.P != 5000 {
		t.Fatalf("P = %f, want 5000 (no subtraction for Claude)", params.P)
	}
}

func TestBuildTieredTokenParams_Len_TierCondition(t *testing.T) {
	// Test that len-based tier conditions work correctly when p is reduced by cache
	usage := &dto.Usage{
		PromptTokens:     300000,
		CompletionTokens: 5000,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens: 250000,
			TextTokens:   50000,
		},
	}
	expr := `len <= 200000 ? tier("standard", p * 3 + c * 15 + cr * 0.3) : tier("long_context", p * 6 + c * 22.5 + cr * 0.6)`
	usedVars := billingexpr.UsedVars(expr)
	params := BuildTieredTokenParams(usage, false, usedVars)

	// Len = 300000 (raw prompt), P = 50000 (300000 - 250000 cache)
	if params.Len != 300000 {
		t.Fatalf("Len = %f, want 300000", params.Len)
	}
	if params.P != 50000 {
		t.Fatalf("P = %f, want 50000", params.P)
	}

	// Run expression: len=300000 > 200000, so long_context tier
	cost, trace, err := billingexpr.RunExpr(expr, params)
	if err != nil {
		t.Fatal(err)
	}
	if trace.MatchedTier != "long_context" {
		t.Fatalf("tier = %s, want long_context (len=300000 but p=50000)", trace.MatchedTier)
	}
	// long_context: 50000*6 + 5000*22.5 + 250000*0.6
	wantCost := 50000.0*6 + 5000*22.5 + 250000*0.6
	if math.Abs(cost-wantCost) > 1e-6 {
		t.Fatalf("cost = %f, want %f", cost, wantCost)
	}
}

const complexTieredExpr = `p <= 200000 ? tier("standard", p * 3 + c * 15 + cr * 0.3 + cc * 3.75 + cc1h * 6 + img * 3 + img_o * 30 + ai * 10 + ao * 40) : tier("long_context", p * 6 + c * 22.5 + cr * 0.6 + cc * 7.5 + cc1h * 12 + img * 6 + img_o * 60 + ai * 20 + ao * 80)`

func randomUsage(rng *rand.Rand) *dto.Usage {
	cacheRead := int(rng.Float64() * 50000)
	cacheCreate := int(rng.Float64() * 10000)
	imgIn := int(rng.Float64() * 5000)
	audioIn := int(rng.Float64() * 3000)
	prompt := int(rng.Float64()*300000) + cacheRead + cacheCreate + imgIn + audioIn

	imgOut := int(rng.Float64() * 2000)
	audioOut := int(rng.Float64() * 1000)
	completion := int(rng.Float64()*50000) + imgOut + audioOut

	return &dto.Usage{
		PromptTokens:     prompt,
		CompletionTokens: completion,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         cacheRead,
			CachedCreationTokens: cacheCreate,
			ImageTokens:          imgIn,
			AudioTokens:          audioIn,
			TextTokens:           prompt - cacheRead - cacheCreate - imgIn - audioIn,
		},
		CompletionTokenDetails: dto.OutputTokenDetails{
			ImageTokens: imgOut,
			AudioTokens: audioOut,
			TextTokens:  completion - imgOut - audioOut,
		},
	}
}

func BenchmarkTieredBilling_ComplexExpr(b *testing.B) {
	rng := rand.New(rand.NewSource(42))
	usedVars := billingexpr.UsedVars(complexTieredExpr)
	usages := make([]*dto.Usage, 1000)
	for i := range usages {
		usages[i] = randomUsage(rng)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		usage := usages[i%len(usages)]
		params := BuildTieredTokenParams(usage, false, usedVars)
		billingexpr.RunExpr(complexTieredExpr, params)
	}
}

func BenchmarkRatioBilling_Equivalent(b *testing.B) {
	rng := rand.New(rand.NewSource(42))
	usages := make([]*dto.Usage, 1000)
	for i := range usages {
		usages[i] = randomUsage(rng)
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		usage := usages[i%len(usages)]
		ratioQuota(usage, false, 1.5, 5.0, 0.1, 1.0, 1.5)
	}
}

func BenchmarkTieredBilling_Parallel(b *testing.B) {
	usedVars := billingexpr.UsedVars(complexTieredExpr)

	b.RunParallel(func(pb *testing.PB) {
		rng := rand.New(rand.NewSource(rand.Int63()))
		for pb.Next() {
			usage := randomUsage(rng)
			params := BuildTieredTokenParams(usage, false, usedVars)
			billingexpr.RunExpr(complexTieredExpr, params)
		}
	})
}

func BenchmarkRatioBilling_Parallel(b *testing.B) {
	b.RunParallel(func(pb *testing.PB) {
		rng := rand.New(rand.NewSource(rand.Int63()))
		for pb.Next() {
			usage := randomUsage(rng)
			ratioQuota(usage, false, 1.5, 5.0, 0.1, 1.0, 1.5)
		}
	})
}

func TestSamePriceCacheReadsRemainInInput(t *testing.T) {
	for _, tc := range []struct {
		name        string
		usage       dto.Usage
		extra       string
		input, cost float64
	}{
		{"openai", dto.Usage{PromptTokens: 1000, CompletionTokens: 100, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 200}}, "", 1000, 72000},
		{"anthropic", dto.Usage{PromptTokens: 800, CompletionTokens: 100, UsageSemantic: "anthropic", PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 200}}, "", 1000, 72000},
		{"anthropic mixed cache TTLs", dto.Usage{PromptTokens: 750, CompletionTokens: 100, UsageSemantic: "anthropic", ClaudeCacheCreation5mTokens: 30, ClaudeCacheCreation1hTokens: 20, PromptTokensDetails: dto.InputTokenDetails{CachedTokens: 200, CachedCreationTokens: 50}}, " + cc * 75 + cc1h * 120", 950, 73650},
	} {
		t.Run(tc.name, func(t *testing.T) {
			merged := `tier("base", p * 60 + c * 120` + tc.extra + `)`
			separate := `tier("base", p * 60 + c * 120 + cr * 60` + tc.extra + `)`
			params := BuildTieredTokenParams(&tc.usage, tc.usage.UsageSemantic == "anthropic", billingexpr.UsedVars(merged))
			assert.Equal(t, tc.input, params.P)
			cost, _, err := billingexpr.RunExpr(merged, params)
			require.NoError(t, err)
			assert.Equal(t, tc.cost, cost)
			separateParams := BuildTieredTokenParams(&tc.usage, tc.usage.UsageSemantic == "anthropic", billingexpr.UsedVars(separate))
			previousCost, _, err := billingexpr.RunExpr(separate, separateParams)
			require.NoError(t, err)
			assert.Equal(t, previousCost, cost, "folding cache reads into input must preserve the charge")
			assert.Equal(t, separateParams.Len, params.Len, "tier conditions keep the full context length")
		})
	}
}

// Count synchronous database round trips at the real billing entry point. A
// rejected subscription must not debit/refund a token before wallet fallback.
type billingSQLRecorder struct {
	gormlogger.Interface
	subscriptionReads int
	tokenWrites       int
}

func (r *billingSQLRecorder) Trace(_ context.Context, _ time.Time, query func() (string, int64), _ error) {
	sql, _ := query()
	sql = strings.ToLower(strings.TrimSpace(sql))
	if strings.HasPrefix(sql, "select") && (strings.Contains(sql, "subscription") || strings.Contains(sql, "unix_timestamp") || strings.Contains(sql, "extract(epoch") || strings.Contains(sql, "strftime")) {
		r.subscriptionReads++
	}
	if strings.HasPrefix(sql, "update") && strings.Contains(sql, "tokens") {
		r.tokenWrites++
	}
}

func setupBillingDatabase(t *testing.T, dialect string) {
	t.Helper()
	var driver gorm.Dialector
	kind := common.DatabaseTypeSQLite
	switch dialect {
	case "sqlite":
		driver = sqlite.Open(filepath.Join(t.TempDir(), "billing.db"))
	case "mysql", "postgres":
		dsn := os.Getenv("TEST_" + strings.ToUpper(dialect) + "_DSN")
		if dsn == "" {
			t.Skip("set TEST_" + strings.ToUpper(dialect) + "_DSN for the real database matrix")
		}
		if dialect == "mysql" {
			driver, kind = mysql.Open(dsn), common.DatabaseTypeMySQL
		} else {
			driver, kind = postgres.Open(dsn), common.DatabaseTypePostgreSQL
		}
	}
	db, err := gorm.Open(driver, &gorm.Config{PrepareStmt: true})
	require.NoError(t, err)
	tables, err := db.Migrator().GetTables()
	require.NoError(t, err)
	require.Empty(t, tables, "billing tests require an empty disposable database")
	sqlDB, err := db.DB()
	require.NoError(t, err)
	// Also catch accidental requests for a second pooled connection while a
	// subscription reservation already owns the only connection.
	sqlDB.SetMaxOpenConns(1)
	previousDB := model.DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	model.DB = db
	common.SetDatabaseTypes(kind, previousLog)
	t.Cleanup(func() {
		for _, table := range []any{&model.SystemTask{}, &model.SubscriptionPreConsumeRecord{}, &model.UserSubscription{}, &model.SubscriptionPlan{}, &model.Token{}, &model.User{}} {
			assert.NoError(t, db.Migrator().DropTable(table))
		}
		assert.NoError(t, sqlDB.Close())
		model.DB = previousDB
		common.SetDatabaseTypes(previousMain, previousLog)
	})
	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Token{}, &model.SubscriptionPlan{}, &model.UserSubscription{}, &model.SubscriptionPreConsumeRecord{}, &model.SystemTask{}))
}

func TestSubscriptionBillingRoundTrips(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupBillingDatabase(t, dialect)
			for _, tc := range []struct {
				name, group, preference, source string
				subs, wantWrites, wantReads     int
				overflow, unlimited, available  bool
			}{
				{name: "no subscriptions", wantWrites: 1, wantReads: 1},
				{name: "no subscriptions auto group", group: "auto", wantWrites: 1, wantReads: 1},
				{name: "two exhausted subscriptions", subs: 2, overflow: true, wantWrites: 1, wantReads: 1},
				{name: "unlimited token", subs: 2, overflow: true, unlimited: true, wantWrites: 1, wantReads: 1},
				{name: "overflow forbidden", subs: 2, wantReads: 1},
				{name: "outside subscription group", group: "default", subs: 2, wantWrites: 1, wantReads: 1},
				{name: "subscription only exhausted", preference: "subscription_only", subs: 2, overflow: true, wantReads: 1},
				{name: "wallet only", preference: "wallet_only", subs: 2, wantWrites: 1},
				{name: "available subscription", available: true, subs: 2, wantWrites: 1, wantReads: 3, source: BillingSourceSubscription},
			} {
				t.Run(tc.name, func(t *testing.T) {
					const userID = 8930
					seedUser(t, userID, 1000)
					seedToken(t, userID, userID, "round-trip-token", 1000)
					plan := model.SubscriptionPlan{Title: tc.name, AllowedGroups: model.SubscriptionAllowedGroups{"vip"}}
					require.NoError(t, model.DB.Create(&plan).Error)
					for range tc.subs {
						sub := model.UserSubscription{UserId: userID, PlanId: plan.Id, Status: "active", AmountTotal: 100, AmountUsed: 100, EndTime: common.GetTimestamp() + 3600, AllowWalletOverflow: tc.overflow}
						if tc.available {
							sub.AmountUsed = 0
						}
						require.NoError(t, model.DB.Create(&sub).Error)
					}
					db := model.DB
					t.Cleanup(func() {
						model.DB = db
						for _, table := range []string{"subscription_pre_consume_records", "user_subscriptions", "subscription_plans", "tokens", "users"} {
							require.NoError(t, db.Exec("DELETE FROM "+table).Error)
						}
					})
					recorder := &billingSQLRecorder{Interface: gormlogger.Default}
					model.DB = db.Session(&gorm.Session{Logger: recorder})
					c, _ := gin.CreateTestContext(httptest.NewRecorder())
					info := &relaycommon.RelayInfo{UserId: userID, TokenId: userID, TokenKey: "round-trip-token", TokenUnlimited: tc.unlimited, UsingGroup: "vip", RequestId: tc.name, ForcePreConsume: true}
					info.UserSetting.BillingPreference = "subscription_first"
					if tc.group != "" {
						info.UsingGroup = tc.group
					}
					if tc.preference != "" {
						info.UserSetting.BillingPreference = tc.preference
					}
					session, apiErr := NewBillingSession(c, info, 10)
					assert.Equal(t, tc.wantReads, recorder.subscriptionReads, "subscription reads must fit the synchronous round-trip budget")
					assert.Equal(t, tc.wantWrites, recorder.tokenWrites, "only the chosen funding source may pre-consume token quota")
					model.DB = db
					if tc.wantWrites == 0 {
						require.NotNil(t, apiErr)
						assert.Equal(t, 403, apiErr.StatusCode)
					} else {
						require.Nil(t, apiErr)
						wantSource := tc.source
						if wantSource == "" {
							wantSource = BillingSourceWallet
						}
						assert.Equal(t, wantSource, info.BillingSource)
						require.NoError(t, session.Settle(7))
					}
					var user model.User
					var token model.Token
					require.NoError(t, db.First(&user, userID).Error)
					require.NoError(t, db.First(&token, userID).Error)
					wantBalance := 1000
					if tc.wantWrites > 0 {
						wantBalance -= 7
					}
					wantUserBalance := wantBalance
					if tc.source == BillingSourceSubscription {
						wantUserBalance = 1000
					}
					assert.Equal(t, wantUserBalance, user.Quota)
					assert.Equal(t, wantBalance, token.RemainQuota)
				})
			}
		})
	}
}

func TestSubscriptionPreparationLifecycle(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupBillingDatabase(t, dialect)
			for _, scenario := range []string{"last quota idempotency", "refunded request", "settled request", "quota taken", "plan group changed", "expired", "reset changed", "reset already due", "token insufficient", "ledger write failed", "snapshot read failed"} {
				t.Run(scenario, func(t *testing.T) {
					const userID = 8940
					seedUser(t, userID, 1000)
					seedToken(t, userID, userID, "preparation-token", 1000)
					now := model.GetDBTimestamp()
					plan := model.SubscriptionPlan{Title: scenario, AllowedGroups: model.SubscriptionAllowedGroups{"vip"}, QuotaResetPeriod: model.SubscriptionResetCustom, QuotaResetCustomSeconds: 3600}
					require.NoError(t, model.DB.Create(&plan).Error)
					sub := model.UserSubscription{UserId: userID, PlanId: plan.Id, Status: "active", AmountTotal: 100, AmountUsed: 90, StartTime: now - 7200, LastResetTime: now - 1800, NextResetTime: now + 1800, EndTime: now + 7200, AllowWalletOverflow: true}
					if scenario == "reset already due" {
						sub.AmountUsed, sub.LastResetTime, sub.NextResetTime = 100, now-3601, now-1
					}
					require.NoError(t, model.DB.Create(&sub).Error)
					db := model.DB
					t.Cleanup(func() {
						for _, table := range []string{"subscription_pre_consume_records", "user_subscriptions", "subscription_plans", "tokens", "users"} {
							require.NoError(t, db.Exec("DELETE FROM "+table).Error)
						}
					})

					if scenario == "token insufficient" || scenario == "ledger write failed" || scenario == "snapshot read failed" {
						failureInjected := false
						if scenario == "token insufficient" {
							require.NoError(t, db.Model(&model.Token{}).Where("id = ?", userID).Update("remain_quota", 0).Error)
						} else if scenario == "ledger write failed" {
							const callback = "test:billing-ledger-failure"
							require.NoError(t, db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
								if tx.Statement.Table == "subscription_pre_consume_records" {
									failureInjected = true
									tx.AddError(errors.New("ledger unavailable"))
								}
							}))
							t.Cleanup(func() { require.NoError(t, db.Callback().Create().Remove(callback)) })
						} else {
							const callback = "test:billing-snapshot-failure"
							require.NoError(t, db.Callback().Row().Before("gorm:row").Register(callback, func(tx *gorm.DB) {
								if tx.Statement.TableExpr != nil && strings.Contains(tx.Statement.TableExpr.SQL, "AS clock") {
									failureInjected = true
									tx.AddError(errors.New("snapshot unavailable"))
								}
							}))
							t.Cleanup(func() { require.NoError(t, db.Callback().Row().Remove(callback)) })
						}
						c, _ := gin.CreateTestContext(httptest.NewRecorder())
						info := &relaycommon.RelayInfo{UserId: userID, TokenId: userID, TokenKey: "preparation-token", UsingGroup: "vip", RequestId: scenario, ForcePreConsume: true}
						info.UserSetting.BillingPreference = "subscription_first"
						_, apiErr := NewBillingSession(c, info, 10)
						require.NotNil(t, apiErr, "database failures must never silently charge the wallet")
						if scenario == "token insufficient" {
							assert.ErrorContains(t, apiErr, "token quota is not enough")
						} else {
							assert.True(t, failureInjected)
						}
						var user model.User
						var token model.Token
						require.NoError(t, db.First(&user, userID).Error)
						require.NoError(t, db.First(&token, userID).Error)
						assert.Equal(t, 1000, user.Quota)
						wantToken := 1000
						if scenario == "token insufficient" {
							wantToken = 0
						}
						assert.Equal(t, wantToken, token.RemainQuota)
						require.NoError(t, db.First(&sub, sub.Id).Error)
						assert.EqualValues(t, 90, sub.AmountUsed)
						return
					}

					prepared, err := model.PrepareUserSubscriptionPreConsume(scenario, userID, "vip", 10)
					require.NoError(t, err)
					wantUsed := int64(100)
					switch scenario {
					case "last quota idempotency", "refunded request", "settled request":
						_, err = prepared.PreConsume()
						require.NoError(t, err)
						prepared, err = model.PrepareUserSubscriptionPreConsume(scenario, userID, "vip", 10)
						require.NoError(t, err, "the existing reservation wins even when no subscription quota remains")
						_, ownershipErr := model.PrepareUserSubscriptionPreConsume(scenario, userID+1, "vip", 10)
						require.Error(t, ownershipErr)
						if scenario == "refunded request" {
							require.NoError(t, model.RefundSubscriptionPreConsume(scenario))
							wantUsed = 90
						} else if scenario == "settled request" {
							require.NoError(t, model.SettleSubscriptionPreConsume(scenario, 10))
						}
					case "quota taken":
						_, err = model.PreConsumeUserSubscription("competing-request", userID, "vip", 10)
						require.NoError(t, err)
					case "plan group changed":
						require.NoError(t, db.Model(&plan).Update("allowed_groups", model.SubscriptionAllowedGroups{"other"}).Error)
						wantUsed = 90
					case "expired":
						require.NoError(t, db.Model(&sub).Update("end_time", now-1).Error)
						wantUsed = 90
					case "reset changed":
						require.NoError(t, db.Model(&sub).Updates(map[string]any{"amount_used": 20, "last_reset_time": now - 3601, "next_reset_time": now - 1}).Error)
						wantUsed = 10
					case "reset already due":
						wantUsed = 10
					}
					result, err := prepared.PreConsume()
					switch scenario {
					case "refunded request", "settled request":
						require.Error(t, err, "a terminal ledger record must not be revived after preparation")
					case "quota taken", "plan group changed", "expired":
						var unavailable *model.SubscriptionQuotaError
						require.ErrorAs(t, err, &unavailable)
						assert.True(t, unavailable.AllowWallet)
					default:
						require.NoError(t, err)
						assert.EqualValues(t, 10, result.PreConsumed)
					}
					require.NoError(t, db.First(&sub, sub.Id).Error)
					assert.Equal(t, wantUsed, sub.AmountUsed)
					if strings.HasPrefix(scenario, "reset") {
						assert.EqualValues(t, 1, sub.QuotaResetVersion)
						assert.Greater(t, sub.NextResetTime, now)
					}
				})
			}
		})
	}
}

func TestSubscriptionGroupsBillingPreference(t *testing.T) {
	require.NoError(t, model.DB.AutoMigrate(&model.SubscriptionPlan{}, &model.SubscriptionPreConsumeRecord{}))
	for _, tc := range []struct {
		name, preference, group, source string
		amount                          int64
		overflow, reject                bool
	}{
		{"matching subscription", "subscription_first", "vip", BillingSourceSubscription, 100, true, false},
		{"outside uses wallet", "subscription_first", "default", BillingSourceWallet, 100, false, false},
		{"subscription only rejects outside", "subscription_only", "default", "", 100, true, true},
		{"exhausted allows wallet", "subscription_first", "vip", BillingSourceWallet, 5, true, false},
		{"exhausted disallows wallet", "subscription_first", "vip", "", 5, false, true},
		{"wallet only", "wallet_only", "vip", BillingSourceWallet, 100, false, false},
		{"wallet first", "wallet_first", "vip", BillingSourceWallet, 100, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			truncate(t)
			seedUser(t, 8901, 1000)
			plan := &model.SubscriptionPlan{Title: tc.name, AllowedGroups: model.SubscriptionAllowedGroups{"vip", "backup"}}
			require.NoError(t, model.DB.Create(plan).Error)
			t.Cleanup(func() {
				model.DB.Delete(plan)
				model.DB.Where("user_id = ?", 8901).Delete(&model.SubscriptionPreConsumeRecord{})
				model.InvalidateSubscriptionPlanCache(plan.Id)
			})
			sub := &model.UserSubscription{UserId: 8901, PlanId: plan.Id, AmountTotal: tc.amount, Status: "active", EndTime: common.GetTimestamp() + 3600, AllowWalletOverflow: tc.overflow}
			require.NoError(t, model.DB.Create(sub).Error)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			info := &relaycommon.RelayInfo{UserId: 8901, UsingGroup: tc.group, RequestId: tc.name, IsPlayground: true, ForcePreConsume: true}
			info.UserSetting.BillingPreference = tc.preference
			session, apiErr := NewBillingSession(c, info, 10)
			if tc.reject {
				require.NotNil(t, apiErr)
				assert.Equal(t, 403, apiErr.StatusCode)
				require.NoError(t, model.DB.First(sub, sub.Id).Error)
				assert.Zero(t, sub.AmountUsed)
				balance, err := model.GetUserQuota(8901, false)
				require.NoError(t, err)
				assert.Equal(t, 1000, balance)
				return
			}
			require.Nil(t, apiErr)
			assert.Equal(t, tc.source, info.BillingSource)
			if tc.source == BillingSourceSubscription {
				require.NoError(t, model.DB.Model(plan).Update("allowed_groups", model.SubscriptionAllowedGroups{"new"}).Error)
				info.UsingGroup = "backup"
				require.Nil(t, ValidateSubscriptionBillingGroup(info))
				info.UsingGroup = "default"
				require.NotNil(t, ValidateSubscriptionBillingGroup(info))
				assert.False(t, subscriptionRequestAllowsGroup(c, "default"))
				assert.True(t, subscriptionRequestAllowsGroup(c, "backup"))
			}
			require.NoError(t, session.Settle(7))
			require.NoError(t, session.Settle(7))
			require.NoError(t, model.DB.First(sub, sub.Id).Error)
			balance, err := model.GetUserQuota(8901, false)
			require.NoError(t, err)
			if tc.source == BillingSourceSubscription {
				assert.EqualValues(t, 7, sub.AmountUsed)
				assert.Equal(t, 1000, balance)
			} else {
				assert.Zero(t, sub.AmountUsed)
				assert.Equal(t, 993, balance)
			}
		})
	}
}

func TestSubscriptionBillingSessionAccounting(t *testing.T) {
	require.NoError(t, model.DB.AutoMigrate(&model.SubscriptionPlan{}, &model.SubscriptionPreConsumeRecord{}))
	for _, scenario := range []string{"completed over limit", "zero delta terminal", "reserve rollback", "refund extra once", "task final correction", "task correction after reset", "unledgered task correction after reset", "task finishes before submit settles", "task refunds before submit settles", "legacy task correction"} {
		t.Run(scenario, func(t *testing.T) {
			truncate(t)
			const userID = 8910
			seedUser(t, userID, 1000)
			plan := &model.SubscriptionPlan{Title: scenario}
			require.NoError(t, model.DB.Create(plan).Error)
			t.Cleanup(func() {
				model.DB.Delete(plan)
				model.DB.Where("user_id = ?", userID).Delete(&model.SubscriptionPreConsumeRecord{})
				model.InvalidateSubscriptionPlanCache(plan.Id)
			})
			sub := &model.UserSubscription{UserId: userID, PlanId: plan.Id, AmountTotal: 100, Status: "active", EndTime: common.GetTimestamp() + 3600}
			require.NoError(t, model.DB.Create(sub).Error)
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			info := &relaycommon.RelayInfo{UserId: userID, UsingGroup: "default", RequestId: scenario, IsPlayground: true, ForcePreConsume: true}
			if scenario == "task finishes before submit settles" || scenario == "task refunds before submit settles" {
				seedToken(t, 8910, userID, "early-task-token", 1000)
				info.IsPlayground, info.TokenId, info.TokenKey = false, 8910, "early-task-token"
			}
			info.UserSetting.BillingPreference = "subscription_only"
			session, apiErr := NewBillingSession(c, info, 10)
			require.Nil(t, apiErr)
			want := int64(10)
			switch scenario {
			case "completed over limit":
				_, err := model.PreConsumeUserSubscription("competitor", userID, "default", 90)
				require.NoError(t, err)
				require.NoError(t, session.Settle(20), "completed consumption must be charged even while another request holds quota")
				require.NoError(t, session.Settle(20))
				_, err = model.PreConsumeUserSubscription("over-limit", userID, "default", 1)
				require.Error(t, err, "over-limit settlement must not admit new requests")
				require.NoError(t, model.RefundSubscriptionPreConsume("competitor"))
				want = 20
			case "zero delta terminal":
				require.NoError(t, session.Settle(10))
				require.NoError(t, model.RefundSubscriptionPreConsume(info.RequestId))
				assert.False(t, session.NeedsRefund())
			case "reserve rollback":
				seedToken(t, 8910, userID, "reserve-rollback-token", 0)
				info.IsPlayground, info.TokenId, info.TokenKey = false, 8910, "reserve-rollback-token"
				require.Error(t, session.Reserve(30))
				assert.Equal(t, 10, session.GetPreConsumedQuota())
				var record model.SubscriptionPreConsumeRecord
				require.NoError(t, model.DB.Where("request_id = ?", info.RequestId).First(&record).Error)
				assert.EqualValues(t, 10, record.PreConsumed)
				info.IsPlayground = true
				require.NoError(t, session.Settle(15))
				want = 15
			case "refund extra once":
				require.NoError(t, session.Reserve(30))
				_, err := model.PreConsumeUserSubscription("competitor", userID, "default", 40)
				require.NoError(t, err)
				session.Refund(c)
				session.Refund(c)
				require.Eventually(t, func() bool {
					var record model.SubscriptionPreConsumeRecord
					return model.DB.Where("request_id = ?", info.RequestId).First(&record).Error == nil && record.Status == "refunded"
				}, 2*time.Second, 10*time.Millisecond)
				require.Error(t, session.Settle(20), "refund must be terminal")
				want = 40
			case "task final correction", "task correction after reset":
				require.NoError(t, session.Reserve(30))
				require.NoError(t, session.Settle(25))
				task := makeTask(userID, 0, 25, 0, BillingSourceSubscription, sub.Id)
				task.PrivateData.Execution = &model.TaskExecutionSnapshot{RequestID: info.RequestId}
				if scenario == "task correction after reset" {
					require.NoError(t, model.DB.First(sub, sub.Id).Error)
					currentCycleUsed := int64(40)
					require.NoError(t, model.DB.Model(sub).Updates(map[string]any{
						"quota_reset_version": sub.QuotaResetVersion + 1,
						"amount_used":         currentCycleUsed,
						"amount_used_total":   sub.AmountUsedTotal + currentCycleUsed,
					}).Error)
				}
				require.NoError(t, taskAdjustFunding(task, 95))
				require.NoError(t, taskAdjustFunding(task, 95), "repeating an absolute final charge must not double charge")
				task.Quota = 120
				require.NoError(t, taskAdjustFunding(task, -120))
				task.Quota = 25
				require.Error(t, taskAdjustFunding(task, 95), "a stale correction must not recharge a refunded task")
				want = 0
				if scenario == "task correction after reset" {
					want = 40
				}
			case "unledgered task correction after reset":
				task := model.InitTask(constant.TaskPlatformSuno, info)
				require.NotNil(t, task.PrivateData.SubscriptionQuotaResetVersion)
				task.Quota = 10
				task.PrivateData.BillingSource = BillingSourceSubscription
				task.PrivateData.SubscriptionId = sub.Id
				require.NoError(t, model.DB.Create(task).Error)
				var stored model.Task
				require.NoError(t, model.DB.First(&stored, task.ID).Error)
				require.NotNil(t, stored.PrivateData.SubscriptionQuotaResetVersion)
				require.NoError(t, session.Settle(10))
				require.NoError(t, model.DB.First(sub, sub.Id).Error)
				require.NoError(t, model.DB.Model(sub).Updates(map[string]any{
					"quota_reset_version": sub.QuotaResetVersion + 1,
					"amount_used":         0,
				}).Error)
				require.NoError(t, model.PostConsumeUserSubscriptionDelta(sub.Id, 40))
				require.NoError(t, taskAdjustFunding(&stored, -10))
				want = 40
			case "task finishes before submit settles", "task refunds before submit settles":
				require.NoError(t, session.Reserve(30))
				task := makeTask(userID, 0, 25, 0, BillingSourceSubscription, sub.Id)
				task.PrivateData.Execution = &model.TaskExecutionSnapshot{RequestID: info.RequestId}
				actual := 15
				if scenario == "task refunds before submit settles" {
					actual = 0
				}
				require.NoError(t, taskAdjustFunding(task, actual-task.Quota))
				task.PrivateData.TokenId = info.TokenId
				taskAdjustTokenQuota(c, task, actual-task.Quota)
				require.NoError(t, session.Settle(25), "late submit settlement must preserve task final consumption")
				require.NoError(t, model.RefundSubscriptionPreConsume(info.RequestId))
				assert.Equal(t, 1000-actual, getTokenRemainQuota(t, info.TokenId), "task and submit token deltas must both be applied")
				want = int64(actual)
			case "legacy task correction":
				// The old release already applied the submit delta but left the
				// reservation record in consumed state with its initial amount.
				require.NoError(t, model.DB.Model(&model.SubscriptionPreConsumeRecord{}).Where("request_id = ?", info.RequestId).Update("lifecycle_version", 0).Error)
				require.NoError(t, model.PostConsumeUserSubscriptionDelta(sub.Id, 15))
				task := makeTask(userID, 0, 25, 0, BillingSourceSubscription, sub.Id)
				task.PrivateData.Execution = &model.TaskExecutionSnapshot{RequestID: info.RequestId}
				require.NoError(t, taskAdjustFunding(task, -25))
				want = 0
			}
			require.NoError(t, model.DB.First(sub, sub.Id).Error)
			assert.Equal(t, want, sub.AmountUsed)
			balance, err := model.GetUserQuota(userID, false)
			require.NoError(t, err)
			assert.Equal(t, 1000, balance, "subscription settlement must never silently charge the wallet")
		})
	}
}

func TestSubscriptionGroupsAutoRetryKeepsScopeAndModelPermissions(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	createChannelSelectAutoGroupsChannel(t, db, 301, "vip", "available-model")
	createChannelSelectAutoGroupsChannel(t, db, 302, "default", "available-model")
	createChannelSelectAutoGroupsChannel(t, db, 303, "default", "available-model")
	model.InitChannelCache()
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
	common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, []string{"vip", "default"})
	c.Set(subscriptionGroupScopeKey, model.SubscriptionAllowedGroups{"default"})
	retry := &RetryParam{Ctx: c, TokenGroup: "auto", ModelName: "available-model", Retry: common.GetPointer(0)}
	channel, group, err := CacheGetRandomSatisfiedChannel(retry)
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.Contains(t, []int{302, 303}, channel.Id)
	assert.Equal(t, "default", group)
	firstChannelID := channel.Id
	retry.MarkAttemptedChannel(channel.Id)
	retry.IncreaseRetry()
	channel, group, err = CacheGetRandomSatisfiedChannel(retry)
	require.NoError(t, err)
	require.NotNil(t, channel)
	assert.NotEqual(t, firstChannelID, channel.Id)
	assert.Equal(t, "default", group)
	retry.MarkAttemptedChannel(channel.Id)
	retry.IncreaseRetry()
	// A permitted group does not make models without a channel available.
	retry.ModelName = "unavailable-model"
	channel, group, err = CacheGetRandomSatisfiedChannel(retry)
	require.NoError(t, err)
	assert.Nil(t, channel)
	assert.Equal(t, "default", group)
	assert.Equal(t, 2.0, ratio_setting.GetGroupRatio("vip"))
}

func TestBuildTieredTokenParams_ClaudeCacheSplitAndFallback(t *testing.T) {
	// 未完整拆分 5m/1h 的 Claude 缓存写入，差额应归入 5m 计费；
	// 表达式未配置 cc / cc1h 时按 Anthropic 1.25x / 2x（或 1h=1.6x 5m）回退，不可少计费。
	usage := &dto.Usage{
		PromptTokens:                100,
		CompletionTokens:            20,
		ClaudeCacheCreation5mTokens: 30,
		ClaudeCacheCreation1hTokens: 20,
		PromptTokensDetails: dto.InputTokenDetails{
			CachedTokens:         10,
			CachedCreationTokens: 90, // 还有 40 未标注 5m/1h
		},
		UsageSemantic: "anthropic",
	}

	paramsWithBoth := BuildTieredTokenParams(usage, true, map[string]bool{"cr": true, "cc": true, "cc1h": true})
	assert.Equal(t, 100.0, paramsWithBoth.P)
	assert.Equal(t, 70.0, paramsWithBoth.CC)   // 30 + (90 - 30 - 20)
	assert.Equal(t, 20.0, paramsWithBoth.CC1h) // 20
	assert.Equal(t, 200.0, paramsWithBoth.Len)

	paramsWithoutCC1h := BuildTieredTokenParams(usage, true, map[string]bool{"cr": true, "cc": true})
	assert.Equal(t, 100.0, paramsWithoutCC1h.P)
	assert.Equal(t, 0.0, paramsWithoutCC1h.CC1h)
	assert.InDelta(t, 70.0+20.0*types.ClaudeCacheCreation1hMultiplier, paramsWithoutCC1h.CC, 1e-6)

	paramsWithoutCCOnly := BuildTieredTokenParams(usage, true, map[string]bool{"cr": true, "cc1h": true})
	assert.Equal(t, 0.0, paramsWithoutCCOnly.CC)
	assert.Equal(t, 20.0, paramsWithoutCCOnly.CC1h)
	assert.InDelta(t, 100.0+70.0*types.ClaudeCacheCreation5mMultiplier, paramsWithoutCCOnly.P, 1e-6)

	paramsWithoutBoth := BuildTieredTokenParams(usage, true, map[string]bool{"cr": true})
	assert.Equal(t, 0.0, paramsWithoutBoth.CC)
	assert.Equal(t, 0.0, paramsWithoutBoth.CC1h)
	assert.InDelta(t, 100.0+70.0*types.ClaudeCacheCreation5mMultiplier+20.0*types.ClaudeCacheCreation1hInputMultiplier, paramsWithoutBoth.P, 1e-6)

	// 当 isClaudeUsageSemantic=true 但 UsageSemantic 未显式填充时，同样拆分并计费 5m/1h
	usageWithoutSemantic := *usage
	usageWithoutSemantic.UsageSemantic = ""
	paramsInferredClaude := BuildTieredTokenParams(&usageWithoutSemantic, true, map[string]bool{"cr": true, "cc": true, "cc1h": true})
	assert.Equal(t, 70.0, paramsInferredClaude.CC)
	assert.Equal(t, 20.0, paramsInferredClaude.CC1h)
	assert.Equal(t, 200.0, paramsInferredClaude.Len)
}

func TestRealtimeWssTieredAudioBillingAvoidsDoubleChargeAndLegacyClamp(t *testing.T) {
	c, info := billingFailureFixture(t)
	previousLogConsume := common.LogConsumeEnabled
	common.LogConsumeEnabled = false
	t.Cleanup(func() { common.LogConsumeEnabled = previousLogConsume })
	info.ChannelMeta = &relaycommon.ChannelMeta{ChannelId: 1}
	info.OriginModelName = "gpt-realtime"
	info.ForcePreConsume = true
	// Extreme legacy model ratio would overflow calculateAudioQuota if run,
	// verifying PostWssConsumeQuota skips legacy calculation when tieredOk=true.
	info.PriceData = types.PriceData{
		ModelRatio:     1e300,
		GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 1},
	}
	const expr = `tier("base", p * 4 + cr * 0.4 + ai * 32 + c * 16 + ao * 64)`
	info.TieredBillingSnapshot = &billingexpr.BillingSnapshot{
		BillingMode:  "tiered_expr",
		ModelName:    "gpt-realtime",
		ExprString:   expr,
		ExprHash:     billingexpr.ExprHashString(expr),
		GroupRatio:   1,
		QuotaPerUnit: common.QuotaPerUnit,
		ExprVersion:  billingexpr.ExprVersion(expr),
	}

	require.Nil(t, PreConsumeBilling(c, 0, info))

	// Turn 1: Input=1000 (text=200, cached=300, audio=500), Output=200 (text=100, audio=100)
	// Cost USD/1M = (200*4 + 300*0.4 + 500*32 + 100*16 + 100*64) = 800 + 120 + 16000 + 1600 + 6400 = 24920
	// Quota = round(24920 / 1e6 * 500000) = 12460 -> exceeds 1000 wallet, must fail atomically.
	// Use smaller counts so Turn 1 fits in 1000 wallet:
	// Input=20 (text=4, cached=6, audio=10), Output=4 (text=2, audio=2)
	// Cost = 16 + 2.4 + 320 + 32 + 128 = 498.4 -> Quota = round(498.4 * 0.5) = 249
	turn1 := &dto.RealtimeUsage{
		TotalTokens:  24,
		InputTokens:  20,
		OutputTokens: 4,
		InputTokenDetails: dto.InputTokenDetails{
			TextTokens:   4,
			CachedTokens: 6,
			AudioTokens:  10,
		},
		OutputTokenDetails: dto.OutputTokenDetails{
			TextTokens:  2,
			AudioTokens: 2,
		},
	}
	require.NoError(t, PreWssConsumeQuota(c, info, turn1))
	assert.Equal(t, 249, info.Billing.GetPreConsumedQuota())

	// Turn 2 exceeds remaining 751 wallet -> rejected atomically without overdraft.
	turn2TooBig := &dto.RealtimeUsage{
		TotalTokens:  100,
		InputTokens:  100,
		OutputTokens: 0,
		InputTokenDetails: dto.InputTokenDetails{
			AudioTokens: 100,
		},
	}
	require.Error(t, PreWssConsumeQuota(c, info, turn2TooBig))
	assert.Equal(t, 249, info.Billing.GetPreConsumedQuota())

	// Final settlement of Turn 1 must NOT double-charge and must NOT set QuotaClamp.
	PostWssConsumeQuota(c, info, "gpt-realtime", turn1, "")
	assert.Nil(t, info.QuotaClamp)
	wallet, err := model.GetUserQuota(info.UserId, false)
	require.NoError(t, err)
	assert.Equal(t, 1000-249, wallet, "Realtime WS must charge Turn 1 exactly once")
	assert.Equal(t, 1000-249, getTokenRemainQuota(t, info.TokenId))
}

func TestPrepareTieredBillingForSelectedGroupPreservesAPIError(t *testing.T) {
	forbiddenErr := relaytypes.NewErrorWithStatusCode(
		errors.New("insufficient"),
		relaytypes.ErrorCodeInsufficientUserQuota,
		http.StatusForbidden,
		relaytypes.ErrOptionWithSkipRetry(),
	)
	relayInfo := &relaycommon.RelayInfo{
		Billing: &recordingBillingSettler{preConsumedQuota: 10, reserveErr: forbiddenErr},
		TieredBillingSnapshot: &billingexpr.BillingSnapshot{
			BillingMode:               "tiered_expr",
			ExprString:                `tier("base", p)`,
			GroupRatio:                1,
			EstimatedQuotaBeforeGroup: 10,
			EstimatedQuotaAfterGroup:  10,
		},
		PriceData: types.PriceData{GroupRatioInfo: types.GroupRatioInfo{GroupRatio: 2}},
	}
	apiErr := PrepareTieredBillingForSelectedGroup(nil, relayInfo)
	require.NotNil(t, apiErr)
	assert.Equal(t, http.StatusForbidden, apiErr.StatusCode)
	assert.Equal(t, relaytypes.ErrorCodeInsufficientUserQuota, apiErr.GetErrorCode())
}
