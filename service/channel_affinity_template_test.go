package service

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/pkg/cachex"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/samber/hot"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func buildChannelAffinityTemplateContextForTest(meta channelAffinityMeta) *gin.Context {
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	setChannelAffinityContext(ctx, meta)
	return ctx
}

func TestApplyChannelAffinityOverrideTemplate_NoTemplate(t *testing.T) {
	ctx := buildChannelAffinityTemplateContextForTest(channelAffinityMeta{
		RuleName: "rule-no-template",
	})
	base := map[string]any{
		"temperature": 0.7,
	}

	merged, applied := ApplyChannelAffinityOverrideTemplate(ctx, base)
	require.False(t, applied)
	require.Equal(t, base, merged)
}

func TestApplyChannelAffinityOverrideTemplate_MergeTemplate(t *testing.T) {
	ctx := buildChannelAffinityTemplateContextForTest(channelAffinityMeta{
		RuleName: "rule-with-template",
		ParamTemplate: map[string]any{
			"temperature": 0.2,
			"top_p":       0.95,
		},
		UsingGroup:     "default",
		ModelName:      "gpt-4.1",
		RequestPath:    "/v1/responses",
		KeySourceType:  "gjson",
		KeySourcePath:  "prompt_cache_key",
		KeyHint:        "abcd...wxyz",
		KeyFingerprint: "abcd1234",
	})
	base := map[string]any{
		"temperature": 0.7,
		"max_tokens":  2000,
	}

	merged, applied := ApplyChannelAffinityOverrideTemplate(ctx, base)
	require.True(t, applied)
	require.Equal(t, 0.7, merged["temperature"])
	require.Equal(t, 0.95, merged["top_p"])
	require.Equal(t, 2000, merged["max_tokens"])
	require.Equal(t, 0.7, base["temperature"])

	anyInfo, ok := ctx.Get(ginKeyChannelAffinityLogInfo)
	require.True(t, ok)
	info, ok := anyInfo.(map[string]any)
	require.True(t, ok)
	overrideInfoAny, ok := info["override_template"]
	require.True(t, ok)
	overrideInfo, ok := overrideInfoAny.(map[string]any)
	require.True(t, ok)
	require.Equal(t, true, overrideInfo["applied"])
	require.Equal(t, "rule-with-template", overrideInfo["rule_name"])
	require.EqualValues(t, 2, overrideInfo["param_override_keys"])
}

func TestApplyChannelAffinityOverrideTemplate_MergeOperations(t *testing.T) {
	ctx := buildChannelAffinityTemplateContextForTest(channelAffinityMeta{
		RuleName: "rule-with-ops-template",
		ParamTemplate: map[string]any{
			"operations": []map[string]any{
				{
					"mode":  "pass_headers",
					"value": []string{"Originator"},
				},
			},
		},
	})
	base := map[string]any{
		"temperature": 0.7,
		"operations": []map[string]any{
			{
				"path":  "model",
				"mode":  "trim_prefix",
				"value": "openai/",
			},
		},
	}

	merged, applied := ApplyChannelAffinityOverrideTemplate(ctx, base)
	require.True(t, applied)
	require.Equal(t, 0.7, merged["temperature"])

	opsAny, ok := merged["operations"]
	require.True(t, ok)
	ops, ok := opsAny.([]any)
	require.True(t, ok)
	require.Len(t, ops, 2)

	firstOp, ok := ops[0].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "pass_headers", firstOp["mode"])

	secondOp, ok := ops[1].(map[string]any)
	require.True(t, ok)
	require.Equal(t, "trim_prefix", secondOp["mode"])
}

func TestShouldSkipRetryAfterChannelAffinityFailure(t *testing.T) {
	tests := []struct {
		name string
		ctx  func() *gin.Context
		want bool
	}{
		{
			name: "nil context",
			ctx: func() *gin.Context {
				return nil
			},
			want: false,
		},
		{
			name: "explicit skip retry flag in context",
			ctx: func() *gin.Context {
				ctx := buildChannelAffinityTemplateContextForTest(channelAffinityMeta{
					RuleName:   "rule-explicit-flag",
					SkipRetry:  false,
					UsingGroup: "default",
					ModelName:  "gpt-5",
				})
				ctx.Set(ginKeyChannelAffinitySkipRetry, true)
				return ctx
			},
			want: true,
		},
		{
			name: "fallback to matched rule meta",
			ctx: func() *gin.Context {
				return buildChannelAffinityTemplateContextForTest(channelAffinityMeta{
					RuleName:   "rule-skip-retry",
					SkipRetry:  true,
					UsingGroup: "default",
					ModelName:  "gpt-5",
				})
			},
			want: true,
		},
		{
			name: "no flag and no skip retry meta",
			ctx: func() *gin.Context {
				return buildChannelAffinityTemplateContextForTest(channelAffinityMeta{
					RuleName:   "rule-no-skip-retry",
					SkipRetry:  false,
					UsingGroup: "default",
					ModelName:  "gpt-5",
				})
			},
			want: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, ShouldSkipRetryAfterChannelAffinityFailure(tt.ctx()))
		})
	}
}

func TestExtractChannelAffinityValue_RequestHeader(t *testing.T) {
	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	ctx.Request.Header.Set("X-Affinity-Key", " tenant-123 ")

	value := extractChannelAffinityValue(ctx, operation_setting.ChannelAffinityKeySource{
		Type: "request_header",
		Key:  "X-Affinity-Key",
	})

	require.Equal(t, "tenant-123", value)
}

func TestGetPreferredChannelByAffinity_RequestHeaderKeySource(t *testing.T) {
	gin.SetMode(gin.TestMode)

	rule := operation_setting.ChannelAffinityRule{
		Name:       "header-affinity",
		ModelRegex: []string{"^gpt-.*$"},
		PathRegex:  []string{"/v1/responses"},
		KeySources: []operation_setting.ChannelAffinityKeySource{
			{Type: "request_header", Key: "X-Affinity-Key"},
		},
		IncludeRuleName:  true,
		IncludeModelName: true,
	}

	affinityValue := fmt.Sprintf("header-hit-%d", time.Now().UnixNano())
	cacheKeySuffix := buildChannelAffinityCacheKeySuffix(rule, "gpt-5", "default", affinityValue)

	cache := getChannelAffinityCache()
	require.NoError(t, cache.SetWithTTL(cacheKeySuffix, channelAffinityBinding{ChannelID: 9528}, time.Minute))
	t.Cleanup(func() {
		_, _ = cache.DeleteMany([]string{cacheKeySuffix})
	})

	setting := operation_setting.GetChannelAffinitySetting()
	originalRules := setting.Rules
	setting.Rules = append([]operation_setting.ChannelAffinityRule{rule}, originalRules...)
	t.Cleanup(func() {
		setting.Rules = originalRules
	})

	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
	ctx.Request.Header.Set("X-Affinity-Key", affinityValue)

	channelID, found := GetPreferredChannelByAffinity(ctx, "gpt-5", "default")
	require.True(t, found)
	require.Equal(t, 9528, channelID)

	meta, ok := getChannelAffinityMeta(ctx)
	require.True(t, ok)
	require.Equal(t, "request_header", meta.KeySourceType)
	require.Equal(t, "X-Affinity-Key", meta.KeySourceKey)
	require.Equal(t, buildChannelAffinityKeyHint(affinityValue), meta.KeyHint)
}

func TestClearCurrentChannelAffinityCache(t *testing.T) {
	gin.SetMode(gin.TestMode)

	cacheKeySuffix := fmt.Sprintf("codex cli trace:default:clear-current-%d", time.Now().UnixNano())
	cacheKeyFull := channelAffinityCacheNamespace + ":" + cacheKeySuffix
	cache := getChannelAffinityCache()
	require.NoError(t, cache.SetWithTTL(cacheKeySuffix, channelAffinityBinding{ChannelID: 9527}, time.Minute))
	t.Cleanup(func() {
		_, _ = cache.DeleteMany([]string{cacheKeySuffix})
	})

	ctx := buildChannelAffinityTemplateContextForTest(channelAffinityMeta{
		CacheKey:        cacheKeyFull,
		TTLSeconds:      60,
		RuleName:        "codex cli trace",
		SkipRetry:       true,
		BindingObserved: true,
		ObservedBinding: &channelAffinityBinding{ChannelID: 9527},
	})
	require.True(t, ShouldSkipRetryAfterChannelAffinityFailure(ctx))

	deleted := ClearCurrentChannelAffinityCache(ctx)
	require.True(t, deleted)
	value, found, err := cache.Get(cacheKeySuffix)
	require.NoError(t, err)
	require.True(t, found)
	require.True(t, value.Cleared)
	require.False(t, ShouldSkipRetryAfterChannelAffinityFailure(ctx))
}

func TestClearChannelAffinityCacheByFingerprint(t *testing.T) {
	cache := getChannelAffinityCache()
	targetSuffix := fmt.Sprintf("delete-test:model:default:session-a-%d", time.Now().UnixNano())
	otherSuffix := fmt.Sprintf("delete-test:model:default:session-b-%d", time.Now().UnixNano())
	require.NoError(t, cache.SetWithTTL(targetSuffix, channelAffinityBinding{ChannelID: 1}, time.Minute))
	require.NoError(t, cache.SetWithTTL(otherSuffix, channelAffinityBinding{ChannelID: 2}, time.Minute))
	t.Cleanup(func() {
		_, _ = cache.DeleteMany([]string{targetSuffix, otherSuffix})
	})

	fingerprint := channelAffinityCacheKeyFingerprint(channelAffinityCacheNamespace + ":" + targetSuffix)
	deleted, err := ClearChannelAffinityCacheByFingerprint(fingerprint)
	require.NoError(t, err)
	assert.True(t, deleted)
	target, targetFound, err := cache.Get(targetSuffix)
	require.NoError(t, err)
	assert.True(t, targetFound)
	assert.True(t, target.Cleared)
	other, otherFound, err := cache.Get(otherSuffix)
	require.NoError(t, err)
	assert.True(t, otherFound)
	assert.Equal(t, 2, other.ChannelID)

	deleted, err = ClearChannelAffinityCacheByFingerprint(fingerprint)
	require.NoError(t, err)
	assert.False(t, deleted, "a missing cache entry is a successful no-op")

	for _, invalid := range []string{"", "abcd", strings.Repeat("z", 64)} {
		_, err := ClearChannelAffinityCacheByFingerprint(invalid)
		assert.Error(t, err)
	}
}

func TestChannelAffinityLogIncludesSafeCacheFingerprint(t *testing.T) {
	secret := "private-session-value"
	cacheKey := channelAffinityCacheNamespace + ":rule:model:default:" + secret
	ctx := buildChannelAffinityTemplateContextForTest(channelAffinityMeta{
		CacheKey:       cacheKey,
		RuleName:       "rule",
		UsingGroup:     "default",
		KeyHint:        secret,
		KeyFingerprint: affinityFingerprint(secret),
	})
	MarkChannelAffinityUsed(ctx, "default", 1)

	other := model.NewLogOther()
	AppendChannelAffinityAdminInfo(ctx, other)
	adminInfo := other.Snapshot()["admin_info"].(map[string]any)
	info := adminInfo["channel_affinity"].(map[string]any)
	assert.Equal(t, channelAffinityCacheKeyFingerprint(cacheKey), info["cache_key_fp"])
	assert.NotContains(t, fmt.Sprint(info), secret)
	assert.NotContains(t, info, "key_hint")
}

func TestManualChannelAffinityBindingSurvivesInFlightRequestCompletion(t *testing.T) {
	gin.SetMode(gin.TestMode)
	previousDB := model.DB
	previousMain, previousLog := common.MainDatabaseType(), common.LogDatabaseType()
	previousMemory, previousMaster := common.MemoryCacheEnabled, common.IsMasterNode
	previousSQLite := common.SQLitePath
	dsn := os.Getenv("TEST_AFFINITY_DB_DSN")
	if dsn == "" {
		dsn = "local"
	}
	t.Setenv("SQL_DSN", dsn)
	t.Setenv("LOG_SQL_DSN", "")
	common.SQLitePath = t.TempDir() + "/affinity.db"
	common.IsMasterNode = false
	require.NoError(t, model.InitDB())
	db := model.DB
	versionQuery := "SELECT version()"
	if common.MainDatabaseType() == common.DatabaseTypeSQLite {
		versionQuery = "SELECT sqlite_version()"
	}
	var databaseVersion string
	require.NoError(t, db.Raw(versionQuery).Scan(&databaseVersion).Error)
	t.Logf("affinity binding database version: %s", databaseVersion)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}))
	common.MemoryCacheEnabled = true
	t.Cleanup(func() {
		model.DB = previousDB
		common.SetDatabaseTypes(previousMain, previousLog)
		common.MemoryCacheEnabled, common.IsMasterNode = previousMemory, previousMaster
		common.SQLitePath = previousSQLite
		if previousMemory && previousDB != nil {
			model.InitChannelCache()
		}
		connection, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, connection.Close())
	})
	createChannelSelectAutoGroupsChannel(t, db, 9511, "default", "manual-model")
	createChannelSelectAutoGroupsChannel(t, db, 9512, "default", "manual-model")
	createChannelSelectAutoGroupsChannel(t, db, 9513, "vip", "manual-model")
	createChannelSelectAutoGroupsChannel(t, db, 9514, "default", "manual-model")
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 9514).Update("setting", `{"stream_only":true}`).Error)
	model.InitChannelCache()
	setting := operation_setting.GetChannelAffinitySetting()
	require.NotNil(t, setting)
	previousSetting := *setting
	setting.Enabled = true
	setting.SwitchOnSuccess = false
	setting.Rules = []operation_setting.ChannelAffinityRule{{
		Name: "manual-pin", ModelRegex: []string{"^manual-model$"}, IncludeRuleName: true,
		TTLSeconds: 60, SessionMode: "prefer",
		KeySources: []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Session"}},
	}}
	t.Cleanup(func() { *setting = previousSetting })

	request := ChannelAffinityBindingRequest{Model: "manual-model", Group: "default", RequestPath: "/v1/responses", RuleName: "manual-pin", RequestFilters: []dto.ChannelFilter{{Kind: dto.FilterNonStreaming}}}
	originalCache := getChannelAffinityCache()
	for _, backend := range []string{"memory", "redis"} {
		t.Run(backend, func(t *testing.T) {
			config := cachex.HybridCacheConfig[channelAffinityBinding]{
				Namespace:    cachex.Namespace(channelAffinityCacheNamespace),
				RedisCodec:   channelAffinityBindingCodec{},
				RedisEnabled: func() bool { return false },
				Memory: func() *hot.HotCache[string, channelAffinityBinding] {
					return hot.NewHotCache[string, channelAffinityBinding](hot.LRU, 100).Build()
				},
			}
			if backend == "redis" {
				address := os.Getenv("TEST_AFFINITY_REDIS_ADDR")
				password := ""
				if address == "" {
					address = miniredis.RunT(t).Addr()
				} else {
					password = os.Getenv("TEST_AFFINITY_REDIS_PASSWORD")
				}
				client := redis.NewClient(&redis.Options{Addr: address, Password: password})
				t.Cleanup(func() { require.NoError(t, client.Close()) })
				config.Redis = client
				config.RedisEnabled = func() bool { return true }
			}
			channelAffinityCache = cachex.NewHybridCache(config)
			t.Cleanup(func() { channelAffinityCache = originalCache })

			t.Run("eligibility-and-rule-TTL", func(t *testing.T) {
				cache := getChannelAffinityCache()
				suffix := "rule-name-is-not-part-of-this-key"
				fingerprint := channelAffinityCacheKeyFingerprint(channelAffinityCacheNamespace + ":" + suffix)
				require.NoError(t, cache.SetWithTTL(suffix, channelAffinityBinding{ChannelID: 9511}, time.Minute))
				t.Cleanup(func() { _, _ = cache.DeleteMany([]string{suffix}) })
				originalRule := setting.Rules[0]
				setting.Rules[0].IncludeRuleName = false
				t.Cleanup(func() { setting.Rules[0] = originalRule })
				for _, filter := range []dto.ChannelFilter{
					{Kind: dto.FilterNonStreaming},
					{Kind: dto.FilterResponsesWebSocket},
					{Kind: dto.FilterTaskPluginIdentity, TaskPluginKey: "unavailable-plugin"},
				} {
					restricted := request
					restricted.RequestFilters = []dto.ChannelFilter{filter}
					info, found, err := GetChannelAffinityBindingByFingerprint(fingerprint, restricted)
					require.NoError(t, err)
					require.True(t, found)
					for _, option := range info.Channels {
						assert.NotEqual(t, 9514, option.ID, "incompatible channel is not offered")
					}
					updated, err := SetChannelAffinityBindingByFingerprint(fingerprint, 9514, 0, restricted)
					require.Error(t, err)
					assert.False(t, updated)
				}
				missing := request
				missing.RequestFilters = nil
				updated, err := SetChannelAffinityBindingByFingerprint(fingerprint, 9512, 0, missing)
				require.Error(t, err)
				assert.False(t, updated)
				updated, err = SetChannelAffinityBindingByFingerprint(fingerprint, 9512, 0, request)
				require.NoError(t, err)
				require.True(t, updated)
				if backend == "redis" {
					ttl, err := config.Redis.TTL(context.Background(), cache.FullKey(suffix)).Result()
					require.NoError(t, err)
					assert.InDelta(t, 60, ttl.Seconds(), 1, "manual switching uses the rule TTL even without the rule name in the key")
				}
			})

			for _, initialHit := range []bool{true, false} {
				t.Run(fmt.Sprintf("initial_hit=%t", initialHit), func(t *testing.T) {
					cache := getChannelAffinityCache()
					session := fmt.Sprintf("%s-%d", t.Name(), time.Now().UnixNano())
					suffix := "manual-pin:" + session
					otherSuffix := suffix + "-other-session"
					previous := channelAffinityBinding{ChannelID: 9511}
					require.NoError(t, cache.SetWithTTL(otherSuffix, previous, time.Minute))
					if initialHit {
						require.NoError(t, cache.SetWithTTL(suffix, previous, time.Minute))
					}
					t.Cleanup(func() { _, _ = cache.DeleteMany([]string{suffix, otherSuffix}) })

					ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
					ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", nil)
					ctx.Request.Header.Set("X-Session", session)
					_, hit := GetPreferredChannelByAffinity(ctx, "manual-model", "default")
					require.Equal(t, initialHit, hit)
					if !initialHit {
						// Another request creates the binding while this request is still running.
						require.NoError(t, cache.SetWithTTL(suffix, previous, time.Minute))
					}
					fingerprint := channelAffinityCacheKeyFingerprint(channelAffinityCacheNamespace + ":" + suffix)
					info, found, err := GetChannelAffinityBindingByFingerprint(fingerprint, request)
					require.NoError(t, err)
					require.True(t, found)
					assert.Equal(t, 9511, info.ChannelID)
					assert.Equal(t, []ChannelAffinityChannelOption{
						{ID: 9511, Name: "channel-9511", Status: 1},
						{ID: 9512, Name: "channel-9512", Status: 1},
					}, info.Channels)

					updated, err := SetChannelAffinityBindingByFingerprint(fingerprint, 9513, 0, request)
					require.Error(t, err, "a channel in another group is not eligible")
					assert.False(t, updated)
					updated, err = SetChannelAffinityBindingByFingerprint(fingerprint, 9512, 0, request)
					require.NoError(t, err)
					require.True(t, updated)
					assert.False(t, ClearCurrentChannelAffinityCache(ctx), "an older request must not clear a newer manual selection")
					RecordChannelAffinity(ctx, 9511)
					manual := channelAffinityBinding{ChannelID: 9512, Revision: 1, Manual: true}
					current, found, err := cache.Get(suffix)
					require.NoError(t, err)
					require.True(t, found)
					assert.Equal(t, manual, current)
					other, found, err := cache.Get(otherSuffix)
					require.NoError(t, err)
					require.True(t, found)
					assert.Equal(t, previous, other, "another session is unaffected")

					updated, err = SetChannelAffinityBindingByFingerprint(fingerprint, 9511, 0, request)
					require.NoError(t, err)
					assert.False(t, updated, "a stale administrator revision is rejected")
					channelID, hit := GetPreferredChannelByAffinity(ctx, "manual-model", "default")
					require.True(t, hit)
					assert.Equal(t, manual.ChannelID, channelID)
					RecordChannelAffinity(ctx, 9511)
					current, found, err = cache.Get(suffix)
					require.NoError(t, err)
					require.True(t, found)
					assert.Equal(t, manual, current, "successful retries renew the manual selection without changing it")
				})
			}
		})
	}
}

func TestChannelAffinityHitCodexTemplatePassHeadersEffective(t *testing.T) {
	gin.SetMode(gin.TestMode)

	setting := operation_setting.GetChannelAffinitySetting()
	require.NotNil(t, setting)

	var codexRule *operation_setting.ChannelAffinityRule
	for i := range setting.Rules {
		rule := &setting.Rules[i]
		if strings.EqualFold(strings.TrimSpace(rule.Name), "codex cli trace") {
			codexRule = rule
			break
		}
	}
	require.NotNil(t, codexRule)

	affinityValue := fmt.Sprintf("pc-hit-%d", time.Now().UnixNano())
	cacheKeySuffix := buildChannelAffinityCacheKeySuffix(*codexRule, "gpt-5", "default", affinityValue)

	cache := getChannelAffinityCache()
	require.NoError(t, cache.SetWithTTL(cacheKeySuffix, channelAffinityBinding{ChannelID: 9527}, time.Minute))
	t.Cleanup(func() {
		_, _ = cache.DeleteMany([]string{cacheKeySuffix})
	})

	rec := httptest.NewRecorder()
	ctx, _ := gin.CreateTestContext(rec)
	ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/responses", strings.NewReader(fmt.Sprintf(`{"prompt_cache_key":"%s"}`, affinityValue)))
	ctx.Request.Header.Set("Content-Type", "application/json")

	channelID, found := GetPreferredChannelByAffinity(ctx, "gpt-5", "default")
	require.True(t, found)
	require.Equal(t, 9527, channelID)

	baseOverride := map[string]any{
		"temperature": 0.2,
	}
	mergedOverride, applied := ApplyChannelAffinityOverrideTemplate(ctx, baseOverride)
	require.True(t, applied)
	require.Equal(t, 0.2, mergedOverride["temperature"])

	info := &relaycommon.RelayInfo{
		RequestHeaders: map[string]string{
			"Originator": "Codex CLI",
			"Session_id": "sess-123",
			"User-Agent": "codex-cli-test",
		},
		ChannelMeta: &relaycommon.ChannelMeta{
			ParamOverride: mergedOverride,
			HeadersOverride: map[string]any{
				"X-Static": "legacy-static",
			},
		},
	}

	_, err := relaycommon.ApplyParamOverrideWithRelayInfo([]byte(`{"model":"gpt-5"}`), info)
	require.NoError(t, err)
	require.True(t, info.UseRuntimeHeadersOverride)

	require.Equal(t, "legacy-static", info.RuntimeHeadersOverride["x-static"])
	require.Equal(t, "Codex CLI", info.RuntimeHeadersOverride["originator"])
	require.Equal(t, "sess-123", info.RuntimeHeadersOverride["session_id"])
	require.Equal(t, "codex-cli-test", info.RuntimeHeadersOverride["user-agent"])

	_, exists := info.RuntimeHeadersOverride["x-codex-beta-features"]
	require.False(t, exists)
	_, exists = info.RuntimeHeadersOverride["x-codex-turn-metadata"]
	require.False(t, exists)
}

func TestMidjourneyPolicyAcceptance(t *testing.T) {
	for _, tc := range []struct {
		name       string
		status     int
		code       int
		properties map[string]any
		requestErr error
		accepted   bool
		reason     string
	}{
		{name: "submitted", status: 200, code: 1, accepted: true},
		{name: "existing task", status: 200, code: 21, accepted: true},
		{name: "queued", status: 200, code: 22, accepted: true},
		{name: "HTTP 200 with rejected prompt", status: 200, code: 24, reason: "non_retryable_error"},
		{name: "failed existing task", status: 200, code: 21, properties: map[string]any{"status": "FAILURE"}, reason: "task_accepted"},
		{name: "HTTP failure", status: 502, code: 1, reason: "non_retryable_error"},
		{name: "ambiguous transport failure", status: 502, requestErr: errors.New("connection reset"), reason: "non_retryable_error"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			ctx.Request = httptest.NewRequest(http.MethodPost, "/mj/submit/imagine", strings.NewReader(`{}`))
			ctx.Set("channel_id", 7)
			state := RequestPolicy(ctx)
			state.BeginAttempt(&model.Channel{Id: 7}, "default")
			response := &dto.MidjourneyResponseWithStatusCode{StatusCode: tc.status, Response: dto.MidjourneyResponse{Code: tc.code, Properties: tc.properties}}
			accepted := RecordMidjourneyPolicyResponse(ctx, response, tc.requestErr)
			assert.Equal(t, tc.accepted, accepted)
			assert.False(t, state.Successful, "acceptance alone must not bind before local processing finishes")
			if accepted {
				MarkRequestPolicySuccess(ctx, nil)
				assert.True(t, state.Successful)
				return
			}
			events := state.Events()
			require.Len(t, events, 3)
			assert.Equal(t, PolicyDecision{Action: "failure", Reason: "upstream_failure", Source: "upstream"}, events[1].Decision)
			assert.Equal(t, tc.status, events[1].Status)
			assert.Equal(t, PolicyDecision{Action: "stop", Reason: tc.reason, Source: "system"}, events[2].Decision, "submissions are never replayed")
		})
	}
}

func TestSessionRulesInheritOrOverrideGlobalDefault(t *testing.T) {
	setting := operation_setting.GetChannelAffinitySetting()
	previous := *setting
	t.Cleanup(func() { *setting = previous })
	for _, globalMode := range []string{"", "off", "prefer", "strict"} {
		for _, tc := range []struct {
			name, mode, expected string
			skipRetry            bool
		}{
			{name: "inherit", mode: "inherit", expected: globalMode},
			{name: "override-strict", mode: "strict", expected: "strict"},
			{name: "override-prefer", mode: "prefer", expected: "prefer", skipRetry: true},
			{name: "override-off", mode: "off", expected: "off", skipRetry: true},
			{name: "legacy-strict", expected: "strict", skipRetry: true},
			{name: "legacy-prefer", expected: "prefer"},
		} {
			t.Run(globalMode+"/"+tc.name, func(t *testing.T) {
				expected := tc.expected
				if expected == "" {
					expected = "prefer"
				}
				source := "session_rule"
				if tc.mode == "inherit" {
					source = "global"
				}
				rule := operation_setting.ChannelAffinityRule{
					Name: tc.name, ModelRegex: []string{"^test-model$"},
					KeySources:  []operation_setting.ChannelAffinityKeySource{{Type: "request_header", Key: "X-Session"}},
					SessionMode: tc.mode, SkipRetryOnFailure: tc.skipRetry,
					ParamOverrideTemplate: map[string]any{"temperature": 0}, IncludeRuleName: true,
				}
				encoded, err := common.Marshal([]operation_setting.ChannelAffinityRule{rule})
				require.NoError(t, err)
				snapshot, err := model.BuildRequestPolicy(map[string]string{"RetryTimes": "2", "channel_affinity_setting.enabled": "true", "channel_affinity_setting.session_mode": globalMode, "channel_affinity_setting.rules": string(encoded)})
				require.NoError(t, err)
				*setting = snapshot.Affinity
				key := t.Name()
				cacheKey := buildChannelAffinityCacheKeySuffix(rule, "test-model", "default", key)
				cache := getChannelAffinityCache()
				require.NoError(t, cache.SetWithTTL(cacheKey, channelAffinityBinding{ChannelID: 1}, time.Minute))
				t.Cleanup(func() { _, err := cache.DeleteMany([]string{cacheKey}); assert.NoError(t, err) })
				ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
				ctx.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
				ctx.Request.Header.Set("X-Session", key)
				state := RequestPolicy(ctx)
				channelID, found := GetPreferredChannelByAffinity(ctx, "test-model", "default")
				assert.Equal(t, expected != "off", found)
				if found {
					assert.Equal(t, 1, channelID)
				}
				assert.Equal(t, expected, state.SessionMode)
				assert.Equal(t, source, state.SessionModeSource)
				assert.Equal(t, expected == "strict", ShouldSkipRetryAfterChannelAffinityFailure(ctx))
				decision := DecideRelayRetry(ctx, types.NewOpenAIError(errors.New("upstream"), types.ErrorCodeBadResponseStatusCode, http.StatusTooManyRequests), 2)
				if expected == "strict" {
					assert.Equal(t, PolicyDecision{Action: "stop", Reason: "strict_session", Source: source}, decision)
				} else {
					assert.Equal(t, "retry", decision.Action)
				}
				events := state.Events()
				require.Len(t, events, 1)
				assert.Equal(t, PolicyDecision{Action: "match", Reason: "session_rule_matched", Source: "session_rule"}, events[0].Decision)
				assert.Equal(t, tc.name, events[0].Rule)
				transformed, applied := ApplyChannelAffinityOverrideTemplate(ctx, nil)
				assert.True(t, applied, "session behavior does not disable request transforms")
				assert.EqualValues(t, 0, transformed["temperature"])
				if expected == "off" {
					ctx.Set("channel_id", 9)
					RecordChannelAffinity(ctx, 9)
					cached, found, err := cache.Get(cacheKey)
					require.NoError(t, err)
					assert.True(t, found)
					assert.Equal(t, 1, cached.ChannelID, "off does not refresh session bindings")
					_, err = cache.DeleteMany([]string{cacheKey})
					require.NoError(t, err)
					RecordChannelAffinity(ctx, 9)
					_, found, err = cache.Get(cacheKey)
					require.NoError(t, err)
					assert.False(t, found, "off does not establish session bindings")
				}
			})
		}
	}
}

func TestChannelAffinityExpiredBindingRenewsAfterSuccess(t *testing.T) {
	originalCache := getChannelAffinityCache()
	setting := operation_setting.GetChannelAffinitySetting()
	previous := *setting
	setting.Enabled, setting.SwitchOnSuccess = true, false
	t.Cleanup(func() { channelAffinityCache = originalCache; *setting = previous })
	server := miniredis.RunT(t)
	client := redis.NewClient(&redis.Options{Addr: server.Addr()})
	t.Cleanup(func() { require.NoError(t, client.Close()) })
	channelAffinityCache = cachex.NewHybridCache(cachex.HybridCacheConfig[channelAffinityBinding]{Namespace: cachex.Namespace(channelAffinityCacheNamespace), Redis: client, RedisCodec: channelAffinityBindingCodec{}})
	initial := channelAffinityBinding{ChannelID: 42}
	for _, cleared := range []bool{false, true} {
		t.Run(fmt.Sprintf("cleared=%t", cleared), func(t *testing.T) {
			const suffix = "lifecycle-session"
			require.NoError(t, channelAffinityCache.SetWithTTL(suffix, initial, time.Minute))
			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			setChannelAffinityContext(ctx, channelAffinityMeta{CacheKey: channelAffinityCacheNamespace + ":" + suffix, TTLSeconds: 60, BindingObserved: true, ObservedBinding: &initial})
			RequestPolicy(ctx).SessionMode = "prefer"
			if cleared {
				deleted, err := ClearChannelAffinityCacheByFingerprint(channelAffinityCacheKeyFingerprint(channelAffinityCacheNamespace + ":" + suffix))
				require.NoError(t, err)
				require.True(t, deleted)
			} else {
				server.FastForward(61 * time.Second)
			}
			RecordChannelAffinity(ctx, 42)
			current, found, err := channelAffinityCache.Get(suffix)
			require.NoError(t, err)
			require.True(t, found)
			assert.Equal(t, cleared, current.Cleared)
			if !cleared {
				assert.Equal(t, 42, current.ChannelID)
			}
		})
	}
}
