package model

import (
	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// GetDBTimestamp returns a UNIX timestamp from database time.
// Falls back to application time on error.
func GetDBTimestamp() int64 {
	return getDBTimestampTx(DB)
}

// Use the active transaction to avoid waiting for another pooled connection.
func getDBTimestampTx(tx *gorm.DB) int64 {
	var ts int64
	err := tx.Raw("SELECT " + dbTimestampExpression()).Scan(&ts).Error
	if err != nil || ts <= 0 {
		return common.GetTimestamp()
	}
	return ts
}

// dbTimestampExpression can share an existing read instead of requiring a
// separate round trip. UNIX timestamps are independent of display time zones.
func dbTimestampExpression() string {
	switch {
	case common.UsingMainDatabase(common.DatabaseTypePostgreSQL):
		return "EXTRACT(EPOCH FROM NOW())::bigint"
	case common.UsingMainDatabase(common.DatabaseTypeSQLite):
		return "CAST(strftime('%s','now') AS bigint)"
	default:
		return "UNIX_TIMESTAMP()"
	}
}
