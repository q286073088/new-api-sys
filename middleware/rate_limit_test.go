package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/alicebob/miniredis/v2"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func useRateLimitMiniRedis(t *testing.T) (*miniredis.Miniredis, *redis.Client) {
	t.Helper()

	previousRedisEnabled := common.RedisEnabled
	previousRedisClient := common.RDB
	redisServer := miniredis.RunT(t)
	redisClient := redis.NewClient(&redis.Options{Addr: redisServer.Addr()})
	require.NoError(t, redisClient.Ping(context.Background()).Err())

	common.RedisEnabled = true
	common.RDB = redisClient
	t.Cleanup(func() {
		_ = redisClient.Close()
		common.RedisEnabled = previousRedisEnabled
		common.RDB = previousRedisClient
	})

	return redisServer, redisClient
}

func performRateLimitRequest(router http.Handler, path string, remoteAddr string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, path, nil)
	request.RemoteAddr = remoteAddr
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestRedisIPRateLimiterThresholdTTLAndNamespace(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redisServer, _ := useRateLimitMiniRedis(t)

	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.GET("/limited", rateLimitFactory(2, 37, "TEST"), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	remoteAddr := "192.0.2.10:12345"
	legacyKey := "rateLimit:TEST192.0.2.10"
	_, err := redisServer.Push(legacyKey, "legacy-list-entry")
	require.NoError(t, err)
	assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/limited", remoteAddr).Code)
	assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/limited", remoteAddr).Code)
	limitedResponse := performRateLimitRequest(router, "/limited", remoteAddr)
	assert.Equal(t, http.StatusTooManyRequests, limitedResponse.Code)
	assert.Equal(t, "37", limitedResponse.Header().Get("Retry-After"))

	key := redisIPRateLimitKey("TEST", "192.0.2.10")
	count, err := redisServer.Get(key)
	require.NoError(t, err)
	assert.Equal(t, "3", count)
	assert.Equal(t, 37*time.Second, redisServer.TTL(key))
	assert.True(t, redisServer.Exists(legacyKey), "the v2 counter must not touch an old list key")
}

func TestRedisUserRateLimiterUsesSharedFixedWindow(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redisServer, _ := useRateLimitMiniRedis(t)

	router := gin.New()
	router.GET(
		"/limited",
		func(c *gin.Context) { c.Set("id", 42) },
		userRateLimitFactory(1, 23, "USER"),
		func(c *gin.Context) { c.Status(http.StatusNoContent) },
	)

	assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/limited", "192.0.2.20:12345").Code)
	assert.Equal(t, http.StatusTooManyRequests, performRateLimitRequest(router, "/limited", "198.51.100.20:12345").Code)

	key := redisUserRateLimitKey("USER", 42)
	assert.True(t, redisServer.Exists(key))
	assert.Equal(t, 23*time.Second, redisServer.TTL(key))
}

func TestRedisEmailVerificationRateLimiterPreservesResponseAndTTL(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redisServer, _ := useRateLimitMiniRedis(t)

	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.GET("/verify", EmailVerificationRateLimit(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	remoteAddr := "192.0.2.30:12345"
	assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/verify", remoteAddr).Code)
	assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/verify", remoteAddr).Code)
	response := performRateLimitRequest(router, "/verify", remoteAddr)
	assert.Equal(t, http.StatusTooManyRequests, response.Code)
	assert.JSONEq(t, `{"success":false,"message":"发送过于频繁，请等待 30 秒后再试"}`, response.Body.String())

	key := redisIPRateLimitKey(EmailVerificationRateLimitMark, "192.0.2.30")
	assert.True(t, redisServer.Exists(key))
	assert.Equal(t, time.Duration(EmailVerificationDuration)*time.Second, redisServer.TTL(key))
}

func TestRedisFixedWindowIsAtomicUnderConcurrency(t *testing.T) {
	redisServer, _ := useRateLimitMiniRedis(t)
	const (
		requestCount = 20
		maximumCount = 7
		duration     = int64(41)
	)
	key := redisIPRateLimitKey("CONCURRENT", "192.0.2.40")

	var allowedCount atomic.Int64
	errorsFound := make(chan error, requestCount)
	var waitGroup sync.WaitGroup
	waitGroup.Add(requestCount)
	for range requestCount {
		go func() {
			defer waitGroup.Done()
			allowed, _, _, err := redisFixedWindowTake(context.Background(), key, maximumCount, duration)
			if err != nil {
				errorsFound <- err
				return
			}
			if allowed {
				allowedCount.Add(1)
			}
		}()
	}
	waitGroup.Wait()
	close(errorsFound)
	for err := range errorsFound {
		require.NoError(t, err)
	}

	assert.Equal(t, int64(maximumCount), allowedCount.Load())
	count, err := redisServer.Get(key)
	require.NoError(t, err)
	assert.Equal(t, "20", count)
	assert.Equal(t, time.Duration(duration)*time.Second, redisServer.TTL(key))
}

func TestRedisFixedWindowResetsAtBoundary(t *testing.T) {
	redisServer, _ := useRateLimitMiniRedis(t)
	const duration = int64(10)
	key := redisIPRateLimitKey("BOUNDARY", "192.0.2.50")

	for range 2 {
		allowed, _, _, err := redisFixedWindowTake(context.Background(), key, 2, duration)
		require.NoError(t, err)
		assert.True(t, allowed)
	}
	allowed, _, _, err := redisFixedWindowTake(context.Background(), key, 2, duration)
	require.NoError(t, err)
	assert.False(t, allowed)

	// This reset is intentional fixed-window behavior. A client can consume one
	// full allowance immediately before and another immediately after a boundary.
	redisServer.FastForward(time.Duration(duration) * time.Second)
	for range 2 {
		allowed, _, _, err = redisFixedWindowTake(context.Background(), key, 2, duration)
		require.NoError(t, err)
		assert.True(t, allowed)
	}
}

func TestRedisFixedWindowRepairsCounterWithoutTTL(t *testing.T) {
	redisServer, _ := useRateLimitMiniRedis(t)
	const duration = int64(29)
	key := redisIPRateLimitKey("MISSING-TTL", "192.0.2.51")
	redisServer.Set(key, "5")

	allowed, count, ttl, err := redisFixedWindowTake(context.Background(), key, 3, duration)
	require.NoError(t, err)
	assert.False(t, allowed)
	assert.Equal(t, int64(6), count)
	assert.Equal(t, duration, ttl)
	assert.Equal(t, time.Duration(duration)*time.Second, redisServer.TTL(key))

	redisServer.FastForward(time.Duration(duration) * time.Second)
	assert.False(t, redisServer.Exists(key), "a recovered counter must not remain permanently rate-limited")
}

func TestRedisFailurePolicies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, redisClient := useRateLimitMiniRedis(t)
	require.NoError(t, redisClient.Close())

	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.GET("/ip", rateLimitFactory(1, 30, "FAIL-IP"), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})
	router.GET(
		"/user",
		func(c *gin.Context) { c.Set("id", 7) },
		userRateLimitFactory(1, 30, "FAIL-USER"),
		func(c *gin.Context) { c.Status(http.StatusNoContent) },
	)
	router.GET("/email", EmailVerificationRateLimit(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	ipResponse := performRateLimitRequest(router, "/ip", "192.0.2.60:12345")
	assert.Equal(t, http.StatusInternalServerError, ipResponse.Code)
	assert.Empty(t, ipResponse.Body.String())
	userResponse := performRateLimitRequest(router, "/user", "192.0.2.61:12345")
	assert.Equal(t, http.StatusInternalServerError, userResponse.Code)
	assert.Empty(t, userResponse.Body.String())
	assert.Equal(t, http.StatusNoContent, performRateLimitRequest(router, "/email", "192.0.2.62:12345").Code)
}

func performRegistrationRequest(router http.Handler, path string, remoteAddr string) *httptest.ResponseRecorder {
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodPost, path, nil)
	request.RemoteAddr = remoteAddr
	router.ServeHTTP(recorder, request)
	return recorder
}

func TestRegistrationRateLimitBucketsRotatingAddressesByNetwork(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redisServer, _ := useRateLimitMiniRedis(t)
	previousNetwork, previousGlobal := common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable
	previousNetworkNum, previousNetworkDuration := common.RegistrationNetworkRateLimitNum, common.RegistrationNetworkRateLimitDuration
	common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable = true, false
	common.RegistrationNetworkRateLimitNum, common.RegistrationNetworkRateLimitDuration = 2, 900
	t.Cleanup(func() {
		common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable = previousNetwork, previousGlobal
		common.RegistrationNetworkRateLimitNum, common.RegistrationNetworkRateLimitDuration = previousNetworkNum, previousNetworkDuration
	})

	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.POST("/register", RegistrationRateLimit(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	// A botnet rotating inside one /24 must share a single window; a different
	// prefix keeps its own allowance.
	assert.Equal(t, http.StatusNoContent, performRegistrationRequest(router, "/register", "198.51.100.10:1000").Code, "first address in the prefix")
	assert.Equal(t, http.StatusNoContent, performRegistrationRequest(router, "/register", "198.51.100.11:1000").Code)
	limited := performRegistrationRequest(router, "/register", "198.51.100.12:1000")
	assert.Equal(t, http.StatusTooManyRequests, limited.Code)
	assert.Equal(t, "900", limited.Header().Get("Retry-After"))
	assert.Equal(t, http.StatusNoContent, performRegistrationRequest(router, "/register", "198.51.101.10:1000").Code)

	key := redisNetworkRateLimitKey("RN", "198.51.100.10")
	count, err := redisServer.Get(key)
	require.NoError(t, err)
	assert.Equal(t, "3", count, "rejected attempts stay charged to the prefix")
}

func TestRegistrationRateLimitCapsNodeWideVolume(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redisServer, _ := useRateLimitMiniRedis(t)
	previousNetwork, previousGlobal := common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable
	previousGlobalNum, previousGlobalDuration := common.RegistrationGlobalRateLimitNum, common.RegistrationGlobalRateLimitDuration
	common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable = false, true
	common.RegistrationGlobalRateLimitNum, common.RegistrationGlobalRateLimitDuration = 2, 600
	t.Cleanup(func() {
		common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable = previousNetwork, previousGlobal
		common.RegistrationGlobalRateLimitNum, common.RegistrationGlobalRateLimitDuration = previousGlobalNum, previousGlobalDuration
	})

	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.POST("/register", RegistrationRateLimit(), func(c *gin.Context) {
		// Succeed only when the test supplies a new account name, mirroring the
		// API's 200-with-success=false rejection contract.
		if c.Query("create") != "" {
			c.Set(RegistrationSuccessKey, true)
		}
		c.Status(http.StatusOK)
	})

	for i, address := range []string{"203.0.113.1:1000", "203.0.113.2:1000", "203.0.113.3:1000"} {
		assert.Equal(t, http.StatusOK, performRegistrationRequest(router, "/register", address).Code, "attempt %d", i)
	}
	assert.False(t, redisServer.Exists(redisGlobalRateLimitKey("RG")), "attempts that create no account must not spend the shared budget")

	assert.Equal(t, http.StatusOK, performRegistrationRequest(router, "/register?create=1", "203.0.113.4:1000").Code)
	assert.Equal(t, http.StatusOK, performRegistrationRequest(router, "/register?create=1", "203.0.113.5:1000").Code)
	assert.Equal(t, http.StatusTooManyRequests, performRegistrationRequest(router, "/register?create=1", "203.0.113.6:1000").Code)
	count, err := redisServer.Get(redisGlobalRateLimitKey("RG"))
	require.NoError(t, err)
	assert.Equal(t, "2", count, "checking the shared budget must not charge it")
}

func TestRegistrationRateLimitRejectsBeforeChargingSharedBudget(t *testing.T) {
	gin.SetMode(gin.TestMode)
	redisServer, _ := useRateLimitMiniRedis(t)
	previousNetwork, previousGlobal := common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable
	previousGlobalNum, previousGlobalDuration := common.RegistrationGlobalRateLimitNum, common.RegistrationGlobalRateLimitDuration
	common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable = false, true
	common.RegistrationGlobalRateLimitNum, common.RegistrationGlobalRateLimitDuration = 1, 600
	t.Cleanup(func() {
		common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable = previousNetwork, previousGlobal
		common.RegistrationGlobalRateLimitNum, common.RegistrationGlobalRateLimitDuration = previousGlobalNum, previousGlobalDuration
	})

	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.POST("/register", RegistrationRateLimit(), func(c *gin.Context) {
		c.Set(RegistrationSuccessKey, true)
		c.Status(http.StatusOK)
	})

	assert.Equal(t, http.StatusOK, performRegistrationRequest(router, "/register", "203.0.113.20:1000").Code)
	rejected := performRegistrationRequest(router, "/register", "203.0.113.21:1000")
	assert.Equal(t, http.StatusTooManyRequests, rejected.Code)
	assert.Equal(t, "600", rejected.Header().Get("Retry-After"))
	count, err := redisServer.Get(redisGlobalRateLimitKey("RG"))
	require.NoError(t, err)
	assert.Equal(t, "1", count, "a rejected request must not extend the window")
}

func TestRegistrationRateLimitDisabledSkipsChecks(t *testing.T) {
	gin.SetMode(gin.TestMode)
	_, redisClient := useRateLimitMiniRedis(t)
	require.NoError(t, redisClient.Close())
	previousNetwork, previousGlobal := common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable
	common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable = false, false
	t.Cleanup(func() {
		common.RegistrationNetworkRateLimitEnable, common.RegistrationGlobalRateLimitEnable = previousNetwork, previousGlobal
	})

	router := gin.New()
	require.NoError(t, router.SetTrustedProxies(nil))
	router.POST("/register", RegistrationRateLimit(), func(c *gin.Context) {
		c.Status(http.StatusNoContent)
	})

	// Neither window is configured, so a broken Redis must not surface as an
	// error on an endpoint that performs no registration limiting.
	assert.Equal(t, http.StatusNoContent, performRegistrationRequest(router, "/register", "203.0.113.9:1000").Code)
}

func TestClientNetworkPrefixGroupsDelegatedRanges(t *testing.T) {
	assert.Equal(t, "198.51.100.0/24", clientNetworkPrefix("198.51.100.77"))
	assert.Equal(t, "2001:db8::/64", clientNetworkPrefix("2001:db8::1"))
	assert.Equal(t, "not-an-ip", clientNetworkPrefix("not-an-ip"))
}
