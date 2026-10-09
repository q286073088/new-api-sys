package model

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const TokenUsageMaxRange = 31 * 24 * 3600
const tokenUsageMaxLogs = 100000

var ErrTokenUsageLimit = errors.New("token usage log limit exceeded")
var ErrTokenUsageRange = errors.New("invalid token usage time range")

// TokenUsagePoint contains only comparable, recorded token usage. Requests with
// missing/estimated/inconsistent cache details are counted separately, not as
// zero-cache requests. All curves and the ratio therefore cover the same sample.
type TokenUsagePoint struct {
	CreatedAt           int64 `json:"created_at"`
	InputUncachedTokens int64 `json:"input_uncached_tokens"`
	OutputTokens        int64 `json:"output_tokens"`
	CacheWriteTokens    int64 `json:"cache_write_tokens"`
	CacheReadTokens     int64 `json:"cache_read_tokens"`
	InputTotalTokens    int64 `json:"input_total_tokens"`
	Requests            int64 `json:"requests"`
	IncludedRequests    int64 `json:"included_requests"`
}

// normalizedLogTokenUsage follows the consume-log semantics, not model names
// or pricing multipliers. A canonical explicit total takes precedence; Claude
// prompt_tokens excludes cache while OpenAI prompt_tokens includes it.
func normalizedLogTokenUsage(log Log) (TokenUsagePoint, bool) {
	var other struct {
		UsageSemantic string `json:"usage_semantic"`
		CacheRead     *int64 `json:"cache_tokens"`
		CacheWrite    *int64 `json:"cache_write_tokens"`
		Creation      int64  `json:"cache_creation_tokens"`
		Creation5m    int64  `json:"cache_creation_tokens_5m"`
		Creation1h    int64  `json:"cache_creation_tokens_1h"`
		InputTotal    *int64 `json:"input_tokens_total"`
		Admin         struct {
			UsagePath string `json:"usage_billing_path"`
		} `json:"admin_info"`
	}
	if common.UnmarshalJsonStr(log.Other, &other) != nil || other.CacheRead == nil ||
		other.Admin.UsagePath == "local" || strings.HasSuffix(other.Admin.UsagePath, "-estimated") {
		return TokenUsagePoint{}, false
	}
	// Bound individual historical quantities to the existing single-request
	// int32 boundary so the bounded aggregation also stays safe in JavaScript.
	values := []int64{int64(log.PromptTokens), int64(log.CompletionTokens), *other.CacheRead, other.Creation, other.Creation5m, other.Creation1h}
	if other.CacheWrite != nil {
		values = append(values, *other.CacheWrite)
	}
	if other.InputTotal != nil {
		values = append(values, *other.InputTotal)
	}
	for _, value := range values {
		if value < 0 || value > 1<<31-1 {
			return TokenUsagePoint{}, false
		}
	}
	write := max(other.Creation, other.Creation5m+other.Creation1h)
	if other.CacheWrite != nil {
		write = *other.CacheWrite
	}
	read := *other.CacheRead
	total := int64(log.PromptTokens)
	switch {
	case other.InputTotal != nil:
		total = *other.InputTotal
	case other.UsageSemantic == "anthropic":
		total += read + write
	case other.UsageSemantic == "" && (other.Creation5m > 0 || other.Creation1h > 0):
		// Legacy Claude-derived logs lack a reliable total/semantic tag.
		return TokenUsagePoint{}, false
	case other.UsageSemantic != "" && other.UsageSemantic != "openai" && other.UsageSemantic != "gemini":
		return TokenUsagePoint{}, false
	}
	if read+write > total {
		return TokenUsagePoint{}, false
	}
	return TokenUsagePoint{
		InputUncachedTokens: total - read - write,
		OutputTokens:        int64(log.CompletionTokens),
		CacheWriteTokens:    write,
		CacheReadTokens:     read,
		InputTotalTokens:    total,
	}, true
}

// GetTokenUsageTrend reads bounded log rows across every supported log database.
// No JSON SQL or schema migration is needed. The caller supplies the authenticated
// user ID for self-service queries; zero is reserved for administrator queries.
func GetTokenUsageTrend(ctx context.Context, start, end int64, userID int, username, modelName string) ([]TokenUsagePoint, error) {
	if start <= 0 || end < start || end-start > TokenUsageMaxRange {
		return nil, ErrTokenUsageRange
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	query := LOG_DB.WithContext(ctx).Model(&Log{}).
		Select("created_at", "prompt_tokens", "completion_tokens", "other").
		Where("type = ? AND created_at >= ? AND created_at <= ?", LogTypeConsume, start, end)
	if userID > 0 {
		query = query.Where("user_id = ?", userID).
			Where("hidden_for_user = ? OR hidden_for_user IS NULL", false)
	} else if username != "" {
		query = query.Where("username = ?", username)
	}
	if modelName != "" {
		query = query.Where("model_name = ?", modelName)
	}
	rows, err := query.Limit(tokenUsageMaxLogs + 1).Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	firstHour := start - start%3600
	points := make([]TokenUsagePoint, (end-firstHour)/3600+1)
	for i := range points {
		points[i].CreatedAt = firstHour + int64(i)*3600
	}
	scanned := 0
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		scanned++
		if scanned > tokenUsageMaxLogs {
			return nil, ErrTokenUsageLimit
		}
		var log Log
		if err := LOG_DB.ScanRows(rows, &log); err != nil {
			return nil, err
		}
		point := &points[(log.CreatedAt-firstHour)/3600]
		point.Requests++
		usage, ok := normalizedLogTokenUsage(log)
		if !ok {
			continue
		}
		point.IncludedRequests++
		point.InputUncachedTokens += usage.InputUncachedTokens
		point.OutputTokens += usage.OutputTokens
		point.CacheReadTokens += usage.CacheReadTokens
		point.CacheWriteTokens += usage.CacheWriteTokens
		point.InputTotalTokens += usage.InputTotalTokens
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return points, nil
}
