package middleware

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	"github.com/gin-gonic/gin"
	"github.com/go-redis/redis/v8"
)

const redisRateLimitNamespace = "rateLimit:v2"

// RegistrationSuccessKey is set by the register handler once the account
// exists, so the success-only global window can be charged after the handler
// returns instead of before it runs.
const RegistrationSuccessKey = "registration_succeeded"

// Redis rate limiting intentionally uses a fixed window. The single Lua script
// makes increment, expiry, and the limit decision atomic, while retaining the
// simple fixed-window behavior: traffic at a window boundary can burst up to
// twice the configured limit. Do not replace this with a sliding-window ZSET
// unless that externally visible behavior is intentionally changed.
const redisFixedWindowScript = `
local count = redis.call('INCR', KEYS[1])
if count == 1 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
end
local ttl = redis.call('TTL', KEYS[1])
if ttl < 0 then
  redis.call('EXPIRE', KEYS[1], ARGV[2])
  ttl = redis.call('TTL', KEYS[1])
end
if count > tonumber(ARGV[1]) then
  return {0, count, ttl}
end
return {1, count, ttl}
`

var inMemoryRateLimiter common.InMemoryRateLimiter

var defNext = func(c *gin.Context) {
	c.Next()
}

func redisIPRateLimitKey(mark string, clientIP string) string {
	return fmt.Sprintf("%s:ip:%s:%s", redisRateLimitNamespace, mark, clientIP)
}

func redisUserRateLimitKey(mark string, userID int) string {
	return fmt.Sprintf("%s:user:%s:%d", redisRateLimitNamespace, mark, userID)
}

// redisNetworkRateLimitKey buckets a client address into the delegated prefix
// a single tenant normally controls, so addresses rotating inside one /24
// (IPv4) or /64 (IPv6) share a window. Unparseable addresses fall back to the
// raw value to keep the limiter deterministic.
func redisNetworkRateLimitKey(mark string, clientIP string) string {
	return fmt.Sprintf("%s:network:%s:%s", redisRateLimitNamespace, mark, clientNetworkPrefix(clientIP))
}

// redisGlobalRateLimitKey is deliberately not keyed by node: every gateway
// instance that uses the same Redis shares one budget.
func redisGlobalRateLimitKey(mark string) string {
	return fmt.Sprintf("%s:global:%s", redisRateLimitNamespace, mark)
}

func clientNetworkPrefix(clientIP string) string {
	ip := net.ParseIP(clientIP)
	if ip == nil {
		return clientIP
	}
	if ipv4 := ip.To4(); ipv4 != nil {
		return ipv4.Mask(net.CIDRMask(24, 32)).String() + "/24"
	}
	return ip.Mask(net.CIDRMask(64, 128)).String() + "/64"
}

func redisReplyInteger(value any) (int64, error) {
	switch typed := value.(type) {
	case int64:
		return typed, nil
	case string:
		return strconv.ParseInt(typed, 10, 64)
	case []byte:
		return strconv.ParseInt(string(typed), 10, 64)
	default:
		return 0, fmt.Errorf("unexpected Redis integer reply type %T", value)
	}
}

func redisFixedWindowTake(ctx context.Context, key string, maxRequestNum int, duration int64) (bool, int64, int64, error) {
	if common.RDB == nil {
		return false, 0, 0, errors.New("Redis client is not initialized")
	}
	if key == "" {
		return false, 0, 0, errors.New("rate limit key is empty")
	}
	if maxRequestNum <= 0 {
		return false, 0, 0, errors.New("rate limit maximum must be positive")
	}
	if duration <= 0 {
		return false, 0, 0, errors.New("rate limit duration must be positive")
	}

	values, err := common.RDB.Eval(
		ctx,
		redisFixedWindowScript,
		[]string{key},
		maxRequestNum,
		duration,
	).Slice()
	if err != nil {
		return false, 0, 0, err
	}
	if len(values) != 3 {
		return false, 0, 0, fmt.Errorf("unexpected Redis rate limit reply length %d", len(values))
	}

	allowedValue, err := redisReplyInteger(values[0])
	if err != nil {
		return false, 0, 0, err
	}
	count, err := redisReplyInteger(values[1])
	if err != nil {
		return false, 0, 0, err
	}
	ttlSeconds, err := redisReplyInteger(values[2])
	if err != nil {
		return false, 0, 0, err
	}

	return allowedValue == 1, count, ttlSeconds, nil
}

func redisRateLimiter(c *gin.Context, maxRequestNum int, duration int64, mark string) {
	allowed, _, ttlSeconds, err := redisFixedWindowTake(
		c.Request.Context(),
		redisIPRateLimitKey(mark, c.ClientIP()),
		maxRequestNum,
		duration,
	)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("rate limit check failed (mark=%s): %v", mark, err))
		c.Status(http.StatusInternalServerError)
		c.Abort()
		return
	}
	if !allowed {
		writeRateLimited(c, ttlSeconds)
	}
}

func memoryRateLimiter(c *gin.Context, maxRequestNum int, duration int64, mark string) {
	key := mark + c.ClientIP()
	if !inMemoryRateLimiter.Request(key, maxRequestNum, duration) {
		writeRateLimited(c, duration)
		return
	}
}

// writeRateLimited rejects the request with 429 and a Retry-After hint so
// clients can back off instead of treating the rejection as a fatal error.
// The in-memory limiter cannot report the remaining window, so callers
// without a TTL pass the full window duration as a conservative upper bound.
func writeRateLimited(c *gin.Context, retryAfterSeconds int64) {
	if retryAfterSeconds > 0 {
		c.Header("Retry-After", strconv.FormatInt(retryAfterSeconds, 10))
	}
	c.Status(http.StatusTooManyRequests)
	c.Abort()
}

func rateLimitFactory(maxRequestNum int, duration int64, mark string) func(c *gin.Context) {
	if common.RedisEnabled {
		return func(c *gin.Context) {
			redisRateLimiter(c, maxRequestNum, duration, mark)
		}
	}
	// It's safe to call multi times.
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	return func(c *gin.Context) {
		memoryRateLimiter(c, maxRequestNum, duration, mark)
	}
}

func GlobalWebRateLimit() func(c *gin.Context) {
	if common.GlobalWebRateLimitEnable {
		return rateLimitFactory(common.GlobalWebRateLimitNum, common.GlobalWebRateLimitDuration, "GW")
	}
	return defNext
}

func GlobalAPIRateLimit() func(c *gin.Context) {
	if common.GlobalApiRateLimitEnable {
		return rateLimitFactory(common.GlobalApiRateLimitNum, common.GlobalApiRateLimitDuration, "GA")
	}
	return defNext
}

func CriticalRateLimit() func(c *gin.Context) {
	if common.CriticalRateLimitEnable {
		return rateLimitFactory(common.CriticalRateLimitNum, common.CriticalRateLimitDuration, "CT")
	}
	return defNext
}

func UserCriticalRateLimit(scope string) func(c *gin.Context) {
	if !common.CriticalRateLimitEnable {
		return defNext
	}
	return userRateLimitFactory(
		common.CriticalRateLimitNum,
		common.CriticalRateLimitDuration,
		"UC:"+scope,
	)
}

func DownloadRateLimit() func(c *gin.Context) {
	return rateLimitFactory(common.DownloadRateLimitNum, common.DownloadRateLimitDuration, "DW")
}

func UploadRateLimit() func(c *gin.Context) {
	return rateLimitFactory(common.UploadRateLimitNum, common.UploadRateLimitDuration, "UP")
}

// userRateLimitFactory creates a rate limiter keyed by authenticated user ID
// instead of client IP, making it resistant to proxy rotation attacks.
// Must be used AFTER authentication middleware (UserAuth).
func userRateLimitFactory(maxRequestNum int, duration int64, mark string) func(c *gin.Context) {
	if common.RedisEnabled {
		return func(c *gin.Context) {
			userID := c.GetInt("id")
			if userID == 0 {
				c.Status(http.StatusUnauthorized)
				c.Abort()
				return
			}
			userRedisRateLimiter(c, maxRequestNum, duration, redisUserRateLimitKey(mark, userID))
		}
	}
	// It's safe to call multi times.
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	return func(c *gin.Context) {
		userID := c.GetInt("id")
		if userID == 0 {
			c.Status(http.StatusUnauthorized)
			c.Abort()
			return
		}
		key := fmt.Sprintf("%s:user:%d", mark, userID)
		if !inMemoryRateLimiter.Request(key, maxRequestNum, duration) {
			writeRateLimited(c, duration)
			return
		}
	}
}

// userRedisRateLimiter is like redisRateLimiter but accepts a pre-built key
// (to support user-ID-based keys).
func userRedisRateLimiter(c *gin.Context, maxRequestNum int, duration int64, key string) {
	allowed, _, ttlSeconds, err := redisFixedWindowTake(c.Request.Context(), key, maxRequestNum, duration)
	if err != nil {
		logger.LogError(c.Request.Context(), fmt.Sprintf("rate limit check failed (key=%s): %v", key, err))
		c.Status(http.StatusInternalServerError)
		c.Abort()
		return
	}
	if !allowed {
		writeRateLimited(c, ttlSeconds)
	}
}

// RegistrationRateLimit caps account creation independently of the client
// address. The per-IP critical limit already guards a single source, but a
// botnet can rotate addresses inside one delegated prefix, so a network window
// and a node-wide window both have to pass before registration is attempted.
//
// The two windows count different things on purpose. A network window charges
// every attempt, so probing addresses inside a prefix costs the prefix its
// allowance. The node-wide window charges only completed registrations, so an
// attacker cannot spend the shared budget with requests that create no account
// and lock out legitimate sign-ups.
func RegistrationRateLimit() func(c *gin.Context) {
	attemptWindows := make([]registrationWindow, 0, 1)
	if common.RegistrationNetworkRateLimitEnable {
		attemptWindows = append(attemptWindows, registrationWindow{
			key: func(c *gin.Context) string {
				return redisNetworkRateLimitKey("RN", c.ClientIP())
			},
			limit: common.RegistrationNetworkRateLimitNum,
			ttl:   common.RegistrationNetworkRateLimitDuration,
		})
	}
	completionWindow := registrationWindow{
		key:   func(*gin.Context) string { return redisGlobalRateLimitKey("RG") },
		limit: common.RegistrationGlobalRateLimitNum,
		ttl:   common.RegistrationGlobalRateLimitDuration,
	}
	if len(attemptWindows) == 0 && !common.RegistrationGlobalRateLimitEnable {
		return defNext
	}
	inMemoryRateLimiter.Init(common.RateLimitKeyExpirationDuration)
	return func(c *gin.Context) {
		for _, window := range attemptWindows {
			allowed, ttlSeconds, err := takeWindow(c, window.key(c), window.limit, window.ttl)
			if err != nil {
				rejectRegistration(c, err)
				return
			}
			if !allowed {
				writeRateLimited(c, ttlSeconds)
				return
			}
		}
		if !common.RegistrationGlobalRateLimitEnable {
			c.Next()
			return
		}
		allowed, ttlSeconds, err := inspectWindow(c, completionWindow.key(c), completionWindow.limit, completionWindow.ttl)
		if err != nil {
			rejectRegistration(c, err)
			return
		}
		if !allowed {
			writeRateLimited(c, ttlSeconds)
			return
		}
		c.Next()
		// Record the account only after the handler succeeded. Both Redis paths
		// run here so a completion is counted exactly once per created account.
		if c.Writer.Status() == http.StatusOK && registrationSucceeded(c) {
			recordRegistrationCompletion(c, completionWindow)
		}
	}
}

// registrationWindow describes one fixed window applied to registrations.
type registrationWindow struct {
	key   func(*gin.Context) string
	limit int
	ttl   int64
}

// takeWindow charges one attempt to the key and reports whether it fits.
func takeWindow(c *gin.Context, key string, maxRequests int, duration int64) (bool, int64, error) {
	if common.RedisEnabled {
		allowed, _, ttlSeconds, err := redisFixedWindowTake(c.Request.Context(), key, maxRequests, duration)
		return allowed, ttlSeconds, err
	}
	return inMemoryRateLimiter.Request(key, maxRequests, duration), duration, nil
}

// inspectWindow checks the key's current count without charging it, so a
// success-only budget can reject a request before the handler runs.
func inspectWindow(c *gin.Context, key string, maxRequests int, duration int64) (bool, int64, error) {
	if !common.RedisEnabled {
		return inMemoryRateLimiter.Count(key, duration) < maxRequests, duration, nil
	}
	count, ttlSeconds, existed, err := redisWindowCount(c.Request.Context(), key)
	if err != nil {
		return false, 0, err
	}
	if !existed || ttlSeconds <= 0 {
		return true, duration, nil
	}
	if ttlSeconds > duration {
		ttlSeconds = duration
	}
	return count < int64(maxRequests), ttlSeconds, nil
}

// recordRegistrationCompletion charges the shared window once per created
// account. A Redis failure here only undercounts the budget, so it is logged
// instead of failing a registration that already succeeded.
func recordRegistrationCompletion(c *gin.Context, window registrationWindow) {
	key := window.key(c)
	if common.RedisEnabled {
		if _, _, _, err := redisFixedWindowTake(c.Request.Context(), key, window.limit, window.ttl); err != nil {
			logger.LogError(c.Request.Context(), fmt.Sprintf("failed to record registration completion: %v", err))
		}
		return
	}
	inMemoryRateLimiter.Record(key, window.ttl)
}

// redisWindowCount reads a fixed-window counter without incrementing it.
func redisWindowCount(ctx context.Context, key string) (int64, int64, bool, error) {
	if common.RDB == nil {
		return 0, 0, false, errors.New("Redis client is not initialized")
	}
	value, err := common.RDB.Get(ctx, key).Result()
	if errors.Is(err, redis.Nil) {
		return 0, 0, false, nil
	}
	if err != nil {
		return 0, 0, false, err
	}
	count, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return 0, 0, false, fmt.Errorf("unexpected Redis counter value %q for %s: %w", value, key, err)
	}
	ttl, err := common.RDB.TTL(ctx, key).Result()
	if err != nil {
		return 0, 0, false, err
	}
	return count, int64(ttl.Seconds()), true, nil
}

func rejectRegistration(c *gin.Context, err error) {
	logger.LogError(c.Request.Context(), fmt.Sprintf("registration rate limit check failed: %v", err))
	c.Status(http.StatusInternalServerError)
	c.Abort()
}

// registrationSucceeded distinguishes a created account from a handled error:
// the register endpoint answers 200 with success=false for rejected input.
func registrationSucceeded(c *gin.Context) bool {
	value, ok := c.Get(RegistrationSuccessKey)
	succeeded, _ := value.(bool)
	return ok && succeeded
}

// SearchRateLimit returns a per-user rate limiter for search endpoints.
// Configurable via SEARCH_RATE_LIMIT_ENABLE / SEARCH_RATE_LIMIT / SEARCH_RATE_LIMIT_DURATION.
func SearchRateLimit() func(c *gin.Context) {
	if !common.SearchRateLimitEnable {
		return defNext
	}
	return userRateLimitFactory(common.SearchRateLimitNum, common.SearchRateLimitDuration, "SR")
}
