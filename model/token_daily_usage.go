package model

import (
	"cmp"
	"context"
	"slices"
	"time"
)

// TokenDailyUsage reports persisted dashboard usage, without recalculating billing.
type TokenDailyUsage struct {
	Date      string `json:"date"`
	TokenID   int    `json:"token_id"`
	TokenName string `json:"token_name"`
	Count     int64  `json:"count"`
	TokenUsed int64  `json:"token_used"`
	Quota     int64  `json:"quota"`
}

// GetTokenDailyUsage always scopes the aggregate and token-name lookup to its
// owner. Aggregate hours in SQL first, then bucket days independently of SQL
// dialect and the database/session timezone. Shanghai has a fixed UTC+8 offset
// for the supported reporting dates.
func GetTokenDailyUsage(ctx context.Context, userID int, start, end int64, tokenIDs []int) ([]TokenDailyUsage, error) {
	if userID <= 0 || start <= 0 || end < start || end-start >= TokenUsageMaxRange {
		return nil, ErrTokenUsageRange
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	query := DB.WithContext(ctx).Model(&QuotaData{}).
		Select("created_at, token_id, COALESCE(SUM(count), 0) AS count, COALESCE(SUM(token_used), 0) AS token_used, COALESCE(SUM(quota), 0) AS quota").
		Where("user_id = ? AND created_at >= ? AND created_at <= ? AND token_id > 0", userID, start, end)
	if len(tokenIDs) > 0 {
		query = query.Where("token_id IN ?", tokenIDs)
	}
	rows, err := query.Group("created_at, token_id").Rows()
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	type dailyKey struct {
		date    string
		tokenID int
	}
	daily := make(map[dailyKey]*TokenDailyUsage)
	location := time.FixedZone("Asia/Shanghai", 8*60*60)
	for rows.Next() {
		var createdAt int64
		var row TokenDailyUsage
		if err := rows.Scan(&createdAt, &row.TokenID, &row.Count, &row.TokenUsed, &row.Quota); err != nil {
			return nil, err
		}
		if row.Count == 0 && row.TokenUsed == 0 && row.Quota == 0 {
			continue
		}
		row.Date = time.Unix(createdAt, 0).In(location).Format(time.DateOnly)
		key := dailyKey{row.Date, row.TokenID}
		if current := daily[key]; current != nil {
			current.Count += row.Count
			current.TokenUsed += row.TokenUsed
			current.Quota += row.Quota
		} else {
			daily[key] = &row
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	// Release the connection before resolving names, including on single-connection pools.
	if err := rows.Close(); err != nil {
		return nil, err
	}
	result := make([]TokenDailyUsage, 0, len(daily))
	nameIDs := make([]int, 0)
	seen := make(map[int]bool)
	for _, row := range daily {
		result = append(result, *row)
		if !seen[row.TokenID] {
			nameIDs = append(nameIDs, row.TokenID)
			seen[row.TokenID] = true
		}
	}
	names := make(map[int]string, len(nameIDs))
	// Bound IN lists for accounts with many keys; never load key material.
	for batch := range slices.Chunk(nameIDs, 500) {
		var tokens []struct {
			Id   int
			Name string
		}
		if err := DB.WithContext(ctx).Model(&Token{}).Select("id", "name").
			Where("user_id = ? AND id IN ?", userID, batch).Find(&tokens).Error; err != nil {
			return nil, err
		}
		for _, token := range tokens {
			names[token.Id] = token.Name
		}
	}
	for i := range result {
		result[i].TokenName = names[result[i].TokenID]
	}
	slices.SortFunc(result, func(a, b TokenDailyUsage) int {
		if order := cmp.Compare(b.Date, a.Date); order != 0 {
			return order
		}
		if order := cmp.Compare(b.Quota, a.Quota); order != 0 {
			return order
		}
		return cmp.Compare(a.TokenID, b.TokenID)
	})
	return result, nil
}
