package model

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2/lib/proto"
	"github.com/QuantumNous/new-api/common"
	sqlitedriver "github.com/glebarez/go-sqlite"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

const (
	defaultSlowThresholdMs      = 200
	maxSlowThresholdMs          = 60 * 60 * 1000
	defaultSQLDiagnosticsSlowMs = 200
	maxSQLDiagnosticsSQLLength  = 4096
	sqlDiagnosticsStateKey      = "new-api:sql-diagnostics"
)

func newGormConfig(prepareStmt bool, databaseRole string) *gorm.Config {
	return &gorm.Config{
		PrepareStmt: prepareStmt,
		Logger:      newGormLogger(os.Stdout),
		Plugins: map[string]gorm.Plugin{
			"sql_diagnostics": newSQLDiagnosticsPlugin(os.Stdout, databaseRole),
		},
	}
}

type sqlDiagnosticsState struct {
	started time.Time
	pool    *sql.DB
	before  sql.DBStats
}

type sqlDiagnosticsPlugin struct {
	databaseRole  string
	slowThreshold time.Duration
	logger        *log.Logger
}

// Query elapsed_ms includes connection acquisition and result scanning, not just server execution.
// Row callbacks are lazy and can finish before the caller scans the returned row.
type sqlDiagnosticsEvent struct {
	DatabaseRole string  `json:"database_role"`
	Database     string  `json:"database"`
	Operation    string  `json:"operation"`
	ElapsedMS    float64 `json:"elapsed_ms"`
	// Pool wait deltas are global to this pool and may include concurrent queries.
	PoolWaitCountDeltaGlobal int64   `json:"pool_wait_count_delta_global"`
	PoolWaitMSDeltaGlobal    float64 `json:"pool_wait_ms_delta_global"`
	PoolInUse                int     `json:"pool_in_use"`
	PoolIdle                 int     `json:"pool_idle"`
	PoolMaxOpen              int     `json:"pool_max_open"`
	Rows                     int64   `json:"rows"`
	ErrorKind                string  `json:"error_kind,omitempty"`
	SQL                      string  `json:"sql"`
	SQLTruncated             bool    `json:"sql_truncated,omitempty"`
}

func newSQLDiagnosticsPlugin(w io.Writer, databaseRole string) *sqlDiagnosticsPlugin {
	slowThresholdMs := common.GetEnvOrDefault("SQL_DIAGNOSTICS_SLOW_THRESHOLD_MS", defaultSQLDiagnosticsSlowMs)
	if slowThresholdMs < 0 || slowThresholdMs > maxSlowThresholdMs {
		common.SysError(fmt.Sprintf("invalid SQL_DIAGNOSTICS_SLOW_THRESHOLD_MS %d (allowed 0-%d, 0 disables diagnostics), using default %d", slowThresholdMs, maxSlowThresholdMs, defaultSQLDiagnosticsSlowMs))
		slowThresholdMs = defaultSQLDiagnosticsSlowMs
	}
	return &sqlDiagnosticsPlugin{
		databaseRole:  databaseRole,
		slowThreshold: time.Duration(slowThresholdMs) * time.Millisecond,
		logger:        log.New(w, "\r\n", log.LstdFlags),
	}
}

func (p *sqlDiagnosticsPlugin) Name() string { return "sql_diagnostics" }

func (p *sqlDiagnosticsPlugin) Initialize(db *gorm.DB) error {
	if err := db.Callback().Query().Before("gorm:query").Register("sql_diagnostics:query:before", p.before); err != nil {
		return err
	}
	if err := db.Callback().Query().After("gorm:query").Register("sql_diagnostics:query:after", p.after("query")); err != nil {
		return err
	}
	if err := db.Callback().Row().Before("gorm:row").Register("sql_diagnostics:row:before", p.before); err != nil {
		return err
	}
	if err := db.Callback().Row().After("gorm:row").Register("sql_diagnostics:row:after", p.after("row")); err != nil {
		return err
	}
	if err := db.Callback().Raw().Before("gorm:raw").Register("sql_diagnostics:raw:before", p.before); err != nil {
		return err
	}
	if err := db.Callback().Raw().After("gorm:raw").Register("sql_diagnostics:raw:after", p.after("raw")); err != nil {
		return err
	}
	if err := db.Callback().Create().Before("gorm:create").Register("sql_diagnostics:create:before", p.before); err != nil {
		return err
	}
	if err := db.Callback().Create().After("gorm:create").Register("sql_diagnostics:create:after", p.after("create")); err != nil {
		return err
	}
	if err := db.Callback().Update().Before("gorm:update").Register("sql_diagnostics:update:before", p.before); err != nil {
		return err
	}
	if err := db.Callback().Update().After("gorm:update").Register("sql_diagnostics:update:after", p.after("update")); err != nil {
		return err
	}
	if err := db.Callback().Delete().Before("gorm:delete").Register("sql_diagnostics:delete:before", p.before); err != nil {
		return err
	}
	return db.Callback().Delete().After("gorm:delete").Register("sql_diagnostics:delete:after", p.after("delete"))
}

func (p *sqlDiagnosticsPlugin) before(db *gorm.DB) {
	if p.slowThreshold == 0 || db.Statement == nil {
		return
	}
	state := sqlDiagnosticsState{started: time.Now()}
	state.pool, _ = db.DB()
	if state.pool != nil {
		state.before = state.pool.Stats()
	}
	db.Statement.Settings.Store(sqlDiagnosticsStateKey, state)
}

func (p *sqlDiagnosticsPlugin) after(operation string) func(*gorm.DB) {
	return func(db *gorm.DB) {
		if db.Statement == nil {
			return
		}
		value, ok := db.Statement.Settings.LoadAndDelete(sqlDiagnosticsStateKey)
		if !ok {
			return
		}
		state, ok := value.(sqlDiagnosticsState)
		if !ok {
			return
		}
		elapsed := time.Since(state.started)
		if elapsed < p.slowThreshold {
			return
		}

		event := sqlDiagnosticsEvent{
			DatabaseRole: p.databaseRole,
			Database:     db.Dialector.Name(),
			Operation:    operation,
			ElapsedMS:    float64(elapsed.Microseconds()) / 1000,
			Rows:         db.RowsAffected,
			ErrorKind:    sqlDiagnosticsErrorKind(db.Error),
			SQL:          strings.TrimSpace(db.Statement.SQL.String()),
		}
		if len([]rune(event.SQL)) > maxSQLDiagnosticsSQLLength {
			event.SQL = string([]rune(event.SQL)[:maxSQLDiagnosticsSQLLength])
			event.SQLTruncated = true
		}
		if state.pool != nil {
			after := state.pool.Stats()
			event.PoolWaitCountDeltaGlobal = max(0, after.WaitCount-state.before.WaitCount)
			event.PoolWaitMSDeltaGlobal = float64(max(0, (after.WaitDuration-state.before.WaitDuration).Microseconds())) / 1000
			event.PoolInUse = after.InUse
			event.PoolIdle = after.Idle
			event.PoolMaxOpen = after.MaxOpenConnections
		}
		if data, err := common.Marshal(event); err == nil {
			p.logger.Printf("SQL_DIAGNOSTICS %s", data)
		}
	}
}

func sqlDiagnosticsErrorKind(err error) string {
	if err == nil {
		return ""
	}
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "context_deadline_exceeded"
	case errors.Is(err, context.Canceled):
		return "context_canceled"
	case errors.Is(err, driver.ErrBadConn):
		return "bad_connection"
	}
	var networkError net.Error
	if errors.As(err, &networkError) {
		return "network_error"
	}
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		return fmt.Sprintf("mysql_error_%d", mysqlErr.Number)
	}
	var postgresErr *pgconn.PgError
	if errors.As(err, &postgresErr) {
		return "postgres_error_" + postgresErr.Code
	}
	var clickHouseErr *proto.Exception
	if errors.As(err, &clickHouseErr) {
		return fmt.Sprintf("clickhouse_error_%d", clickHouseErr.Code)
	}
	var sqliteErr *sqlitedriver.Error
	if errors.As(err, &sqliteErr) {
		return fmt.Sprintf("sqlite_error_%d", sqliteErr.Code())
	}
	return "database_error"
}

func newGormLogger(w io.Writer) logger.Interface {
	slowThresholdMs := common.GetEnvOrDefault("SQL_SLOW_THRESHOLD_MS", defaultSlowThresholdMs)
	if slowThresholdMs < 0 || slowThresholdMs > maxSlowThresholdMs {
		common.SysError(fmt.Sprintf("invalid SQL_SLOW_THRESHOLD_MS %d (allowed 0-%d, 0 disables slow query log), using default %d", slowThresholdMs, maxSlowThresholdMs, defaultSlowThresholdMs))
		slowThresholdMs = defaultSlowThresholdMs
	}
	// 在 Writer 层脱敏而非包装 logger.Interface:后者会让 gorm 的 FileWithLineNum
	// 把所有 SQL 日志的调用点归因到包装层自身,且需转发 ParamsFilter 类型断言。
	return logger.New(&sanitizedLogWriter{delegate: log.New(w, "\r\n", log.LstdFlags)}, logger.Config{
		SlowThreshold:             time.Duration(slowThresholdMs) * time.Millisecond,
		LogLevel:                  logger.Warn,
		IgnoreRecordNotFoundError: true,
		ParameterizedQueries:      !common.DebugEnabled,
		Colorful:                  true,
	})
}

// ParameterizedQueries 只过滤 SQL 字符串,驱动错误消息(如 MySQL 1062)同样会
// 内联数据值,在这里收敛为错误码;DEBUG=true 保留原文。
type sanitizedLogWriter struct {
	delegate *log.Logger
}

func (s *sanitizedLogWriter) Printf(format string, args ...any) {
	if !common.DebugEnabled {
		for i, arg := range args {
			if err, ok := arg.(error); ok {
				args[i] = sanitizeDBError(err)
			}
		}
	}
	s.delegate.Printf(format, args...)
}

// 只收敛数据库服务端生成的驱动错误(消息可能内联数据值);网络/上下文等
// 其它错误不含查询数据,原样保留以便排障。
func sanitizeDBError(err error) error {
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		return fmt.Errorf("mysql error %d", mysqlErr.Number)
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		// 08P01 是 PgBouncer 对同连接重名 Parse 的 FATAL,42P05 是原生 PostgreSQL 的
		// duplicate_prepared_statement;都指向预处理语句与事务池代理不兼容。
		if pgErr.Code == "08P01" || pgErr.Code == "42P05" {
			return fmt.Errorf("postgres error SQLSTATE %s: prepared statement conflict with a transaction-pooling proxy (PgBouncer/Neon/Supabase); other clients sharing this database must disable prepared statements, or upgrade PgBouncer to >=1.21 with max_prepared_statements enabled", pgErr.Code)
		}
		return fmt.Errorf("postgres error SQLSTATE %s", pgErr.Code)
	}
	var chErr *proto.Exception
	if errors.As(err, &chErr) {
		return fmt.Errorf("clickhouse error %d", chErr.Code)
	}
	var sqliteErr *sqlitedriver.Error
	if errors.As(err, &sqliteErr) {
		return fmt.Errorf("sqlite error %d", sqliteErr.Code())
	}
	return err
}
