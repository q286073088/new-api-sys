package model

import (
	"bytes"
	"fmt"
	"log"
	"os"
	"testing"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/proto"
	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	gormmysql "gorm.io/driver/mysql"
	gormpostgres "gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 保护契约:数据库驱动错误消息可能内联数据值,非 DEBUG 下日志只保留错误码。
func TestSanitizeDBErrorStripsDriverMessage(t *testing.T) {
	tests := []struct {
		name   string
		err    error
		want   string
		leaked string
	}{
		{
			name:   "mysql duplicate entry",
			err:    &mysql.MySQLError{Number: 1062, Message: "Duplicate entry 'secret-value' for key 'users.idx'"},
			want:   "mysql error 1062",
			leaked: "secret-value",
		},
		{
			name:   "postgres unique violation",
			err:    &pgconn.PgError{Code: "23505", Message: "duplicate key value", Detail: "Key (k)=(secret-value) already exists."},
			want:   "postgres error SQLSTATE 23505",
			leaked: "secret-value",
		},
		{
			name:   "postgres pooler prepared statement conflict gets remediation hint",
			err:    &pgconn.PgError{Severity: "FATAL", Code: "08P01", Message: "prepared statement name is already in use: stmt_secret-value"},
			want:   "postgres error SQLSTATE 08P01: prepared statement conflict with a transaction-pooling proxy (PgBouncer/Neon/Supabase); other clients sharing this database must disable prepared statements, or upgrade PgBouncer to >=1.21 with max_prepared_statements enabled",
			leaked: "secret-value",
		},
		{
			name:   "clickhouse exception",
			err:    &proto.Exception{Code: 241, Message: "Memory limit exceeded while processing 'secret-value'"},
			want:   "clickhouse error 241",
			leaked: "secret-value",
		},
		{
			name:   "wrapped driver error",
			err:    fmt.Errorf("exec failed: %w", &mysql.MySQLError{Number: 1064, Message: "syntax error near 'secret-value'"}),
			want:   "mysql error 1064",
			leaked: "secret-value",
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got := sanitizeDBError(tc.err)
			require.Error(t, got)
			assert.Equal(t, tc.want, got.Error())
			assert.NotContains(t, got.Error(), tc.leaked)
		})
	}
}

func TestSanitizeDBErrorSQLiteDriver(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	execErr := db.Exec("INSERT INTO missing_table (k) VALUES (?)", "secret-value").Error
	require.Error(t, execErr)

	got := sanitizeDBError(execErr)
	assert.Regexp(t, `^sqlite error \d+$`, got.Error())
	assert.NotContains(t, got.Error(), "secret-value")
}

func TestSanitizeDBErrorKeepsNonDriverErrors(t *testing.T) {
	err := fmt.Errorf("dial tcp 127.0.0.1:3306: connect: connection refused")
	assert.Equal(t, err, sanitizeDBError(err))
}

// 保护契约:经 gorm 真实链路,错误日志同时满足 SQL 参数化、驱动错误脱敏、
// 调用点归因到业务代码;DEBUG=true 恢复参数值与错误原文。
func TestGormLoggerEndToEndSanitizedOutput(t *testing.T) {
	previousDebug := common.DebugEnabled
	t.Cleanup(func() { common.DebugEnabled = previousDebug })

	execQuery := func() string {
		var buf bytes.Buffer
		db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: newGormLogger(&buf)})
		require.NoError(t, err)
		db.Exec("SELECT * FROM missing_table WHERE k = ?", "secret-value")
		return buf.String()
	}

	common.DebugEnabled = false
	out := execQuery()
	assert.Contains(t, out, "k = ?")
	assert.NotContains(t, out, "secret-value")
	assert.Contains(t, out, "sqlite error")
	assert.Contains(t, out, "gorm_logger_test.go")

	common.DebugEnabled = true
	debugOut := execQuery()
	assert.Contains(t, debugOut, "secret-value")
	assert.Contains(t, debugOut, "no such table")
}

func TestSQLDiagnosticsPluginRecordsParameterizedQuery(t *testing.T) {
	tests := []struct {
		name    string
		dialect gorm.Dialector
	}{
		{name: "sqlite", dialect: sqlite.Open(":memory:")},
	}
	if dsn := os.Getenv("SQL_DIAGNOSTICS_TEST_MYSQL_DSN"); dsn != "" {
		tests = append(tests, struct {
			name    string
			dialect gorm.Dialector
		}{name: "mysql", dialect: gormmysql.Open(dsn)})
	}
	if dsn := os.Getenv("SQL_DIAGNOSTICS_TEST_POSTGRES_DSN"); dsn != "" {
		tests = append(tests, struct {
			name    string
			dialect gorm.Dialector
		}{name: "postgres", dialect: gormpostgres.Open(dsn)})
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			previousDebug := common.DebugEnabled
			common.DebugEnabled = true
			t.Cleanup(func() { common.DebugEnabled = previousDebug })

			var buf bytes.Buffer
			plugin := &sqlDiagnosticsPlugin{
				databaseRole:  "log",
				slowThreshold: -time.Second,
				logger:        log.New(&buf, "", 0),
			}
			db, err := gorm.Open(test.dialect, &gorm.Config{
				Logger:  logger.Discard,
				Plugins: map[string]gorm.Plugin{plugin.Name(): plugin},
			})
			require.NoError(t, err)
			require.NotNil(t, db.Callback().Query().Get("gorm:query"))
			require.NotNil(t, db.Callback().Row().Get("gorm:row"))
			require.NotNil(t, db.Callback().Raw().Get("gorm:raw"))
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })

			var result []map[string]any
			err = db.Table("sql_diagnostics_probe_absent_20261103").Where("value = ?", "secret-value").Limit(1).Find(&result).Error
			require.Error(t, err)

			out := buf.String()
			assert.Contains(t, out, "SQL_DIAGNOSTICS")
			assert.Contains(t, out, `"database_role":"log"`)
			assert.Contains(t, out, `"database":"`+test.name+`"`)
			assert.Contains(t, out, `"operation":"query"`)
			assert.Contains(t, out, `sql_diagnostics_probe_absent_20261103`)
			assert.Regexp(t, `WHERE value = (\?|\$1)`, out)
			assert.Regexp(t, `"elapsed_ms":[0-9]+`, out)
			assert.NotContains(t, out, "secret-value")

			buf.Reset()
			plugin.slowThreshold = time.Millisecond
			db.Statement.SQL.WriteString("SELECT ? AS value")
			db.Statement.Vars = []any{"secret-value"}
			db.Statement.Settings.Store(sqlDiagnosticsStateKey, sqlDiagnosticsState{started: time.Now().Add(-time.Second)})
			plugin.after("query")(db)
			assert.Contains(t, buf.String(), `"operation":"query"`)
			assert.Contains(t, buf.String(), `"sql":"SELECT ? AS value"`)
			assert.NotContains(t, buf.String(), "secret-value")

			buf.Reset()
			db.Statement.Settings.Store(sqlDiagnosticsStateKey, sqlDiagnosticsState{started: time.Now()})
			plugin.after("query")(db)
			assert.Empty(t, buf.String(), "queries below the slow threshold should not emit diagnostics")
		})
	}
}
