package model

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"hash/fnv"
	"io"
	"net"
	"strings"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

const subscriptionBillingBudget = 12 * time.Second

type subscriptionDBTraceKey struct{}
type subscriptionTxTraceKey struct{}

type subscriptionDBTrace struct {
	RequestID     string  `json:"request_id"`
	Operation     string  `json:"operation"`
	Node          string  `json:"node"`
	ConnectionID  uint64  `json:"mysql_connection_id,omitempty"`
	ElapsedMS     float64 `json:"elapsed_ms"`
	PoolAcquireMS float64 `json:"pool_acquire_ms"`
	PoolInUse     int     `json:"pool_in_use"`
	PoolIdle      int     `json:"pool_idle"`
	PoolMaxOpen   int     `json:"pool_max_open"`
	// These counters belong to the entire pool, NOT this request.
	PoolWaitCountDelta int64                 `json:"pool_wait_count_delta_global"`
	PoolWaitMSDelta    float64               `json:"pool_wait_ms_delta_global"`
	BackoffMS          float64               `json:"retry_backoff_ms"`
	Error              string                `json:"error_kind,omitempty"`
	Attempts           []subscriptionTxTrace `json:"transactions,omitempty"`
	Truncated          bool                  `json:"transactions_truncated,omitempty"`
	started            time.Time
	pool               *sql.DB
	before             sql.DBStats
}

type subscriptionLockStatement struct {
	Stage     string  `json:"stage"`
	ElapsedMS float64 `json:"elapsed_ms"`
}

type subscriptionTxTrace struct {
	BeginMS float64 `json:"begin_ms"`
	// Includes network/execution/row-lock waiting; it is NOT pure lock wait.
	LockingSQLMS        float64                     `json:"locking_sql_ms"`
	PostLockMS          float64                     `json:"post_lock_ms"`
	FinishMS            float64                     `json:"commit_or_rollback_ms"`
	TotalMS             float64                     `json:"transaction_ms"`
	Error               string                      `json:"error_kind,omitempty"`
	LockStatements      []subscriptionLockStatement `json:"locking_statements,omitempty"`
	QuotaPostLockMS     float64                     `json:"post_quota_lock_ms,omitempty"`
	quotaLockReturnedAt time.Time
	lockReturnedAt      time.Time
}

func subscriptionDurationMS(d time.Duration) float64 { return float64(max(0, d.Microseconds())) / 1000 }

func newSubscriptionDBTrace(db *gorm.DB, requestID, operation string) *subscriptionDBTrace {
	d := &subscriptionDBTrace{RequestID: requestID, Operation: operation, Node: common.NodeName, started: time.Now()}
	d.pool, _ = db.DB()
	if d.pool != nil {
		d.before = d.pool.Stats()
	}
	return d
}

func subscriptionDBErrorKind(err error) string {
	if err == nil {
		return ""
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline_exceeded"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	var quotaErr *SubscriptionQuotaError
	if errors.As(err, &quotaErr) || errors.Is(err, errSubscriptionCandidateUnavailable) {
		return "quota_unavailable"
	}
	var me *mysql.MySQLError
	if errors.As(err, &me) {
		switch me.Number {
		case 1205:
			return "mysql_lock_timeout"
		case 1213:
			return "mysql_deadlock"
		case 1062:
			return "duplicate_request"
		}
	}
	var pe *pgconn.PgError
	if errors.As(err, &pe) && pe.Code == "40P01" {
		return "postgres_deadlock"
	}
	return "operation_error"
}

func (d *subscriptionDBTrace) finish(err error) {
	d.ElapsedMS, d.Error = subscriptionDurationMS(time.Since(d.started)), subscriptionDBErrorKind(err)
	if d.pool != nil {
		after := d.pool.Stats()
		d.PoolInUse, d.PoolIdle, d.PoolMaxOpen = after.InUse, after.Idle, after.MaxOpenConnections
		d.PoolWaitCountDelta = max(0, after.WaitCount-d.before.WaitCount)
		d.PoolWaitMSDelta = subscriptionDurationMS(after.WaitDuration - d.before.WaitDuration)
	}
	slowMS := common.GetEnvOrDefault("BILLING_DIAGNOSTICS_SLOW_MS", 500)
	if slowMS < 1 || slowMS > 60000 {
		slowMS = 500
	}
	sample := common.GetEnvOrDefault("BILLING_DIAGNOSTICS_SAMPLE_PERCENT", 1)
	if sample < 0 || sample > 100 {
		sample = 1
	}
	h := fnv.New32a()
	_, _ = h.Write([]byte(d.RequestID + ":" + d.Operation))
	if (err == nil || d.Error == "quota_unavailable") && d.ElapsedMS < float64(slowMS) && len(d.Attempts) <= 1 && int(h.Sum32()%100) >= sample {
		return
	}
	if data, marshalErr := common.Marshal(d); marshalErr == nil {
		common.SysLog("billing_db " + string(data))
	}
}

func withSubscriptionConnection(db *gorm.DB, fn func(*gorm.DB) error) error {
	started := time.Now()
	return db.Connection(func(conn *gorm.DB) error {
		conn = conn.Session(&gorm.Session{NewDB: true})
		if d, ok := conn.Statement.Context.Value(subscriptionDBTraceKey{}).(*subscriptionDBTrace); ok {
			d.PoolAcquireMS += subscriptionDurationMS(time.Since(started))
		}
		return fn(conn)
	})
}

// subscriptionTransaction times BEGIN and COMMIT/ROLLBACK separately without
// issuing diagnostic SQL or changing transaction ownership.
func subscriptionTransaction(db *gorm.DB, opts *sql.TxOptions, fn func(*gorm.DB) error) error {
	d, ok := db.Statement.Context.Value(subscriptionDBTraceKey{}).(*subscriptionDBTrace)
	if !ok {
		return db.Transaction(fn, opts)
	}
	started := time.Now()
	timing := subscriptionTxTrace{}
	var bodyDone time.Time
	err := db.Transaction(func(tx *gorm.DB) error {
		timing.BeginMS = subscriptionDurationMS(time.Since(started))
		tx = tx.WithContext(context.WithValue(tx.Statement.Context, subscriptionTxTraceKey{}, &timing))
		err := fn(tx)
		bodyDone = time.Now()
		return err
	}, opts)
	finished := time.Now()
	timing.TotalMS, timing.Error = subscriptionDurationMS(finished.Sub(started)), subscriptionDBErrorKind(err)
	if !bodyDone.IsZero() {
		timing.FinishMS = subscriptionDurationMS(finished.Sub(bodyDone))
	}
	if !timing.quotaLockReturnedAt.IsZero() {
		timing.QuotaPostLockMS = subscriptionDurationMS(finished.Sub(timing.quotaLockReturnedAt))
	}
	if !timing.lockReturnedAt.IsZero() {
		timing.PostLockMS = subscriptionDurationMS(finished.Sub(timing.lockReturnedAt))
	}
	if len(d.Attempts) < 16 {
		d.Attempts = append(d.Attempts, timing)
	} else {
		d.Truncated = true
	}
	return err
}

func traceSubscriptionLock(tx *gorm.DB, stage string) func(bool) {
	timing, ok := tx.Statement.Context.Value(subscriptionTxTraceKey{}).(*subscriptionTxTrace)
	if !ok {
		return func(bool) {}
	}
	started := time.Now()
	var probe *time.Timer
	if d, ok := tx.Statement.Context.Value(subscriptionDBTraceKey{}).(*subscriptionDBTrace); ok && d.ConnectionID != 0 {
		// No extra SQL on the normal path. Probe at most one slow lock statement
		// per node at a time, using a separate connection and a small deadline.
		connectionID, requestID, operation := d.ConnectionID, d.RequestID, d.Operation
		probe = time.AfterFunc(500*time.Millisecond, func() { probeSubscriptionLock(d.pool, connectionID, requestID, operation, stage) })
	}
	return func(acquired bool) {
		if probe != nil {
			probe.Stop()
		}
		elapsed := subscriptionDurationMS(time.Since(started))
		timing.LockingSQLMS += elapsed
		if len(timing.LockStatements) < 8 {
			timing.LockStatements = append(timing.LockStatements, subscriptionLockStatement{Stage: stage, ElapsedMS: elapsed})
		}
		if acquired && stage == "subscription_quota" && timing.quotaLockReturnedAt.IsZero() {
			timing.quotaLockReturnedAt = time.Now()
		}
		if acquired && timing.lockReturnedAt.IsZero() {
			timing.lockReturnedAt = time.Now()
		}
	}
}

// Every attempt uses the original deadline; neither sleeping nor starting a new
// candidate grants another budget. Only errors from rolled-back transactions retry.
func waitForSubscriptionRetry(ctx context.Context, delay time.Duration) error {
	started := time.Now()
	timer := time.NewTimer(delay)
	defer timer.Stop()
	defer func() {
		if d, ok := ctx.Value(subscriptionDBTraceKey{}).(*subscriptionDBTrace); ok {
			d.BackoffMS += subscriptionDurationMS(time.Since(started))
		}
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return ctx.Err()
	}
}

var subscriptionLockProbeGate = make(chan struct{}, 1)
var subscriptionLockProbeUnavailableUntil atomic.Int64
var subscriptionLockProbeLastAt atomic.Int64

// INNODB_TRX is available on MySQL 5.7 and 8.x. The server's wait-start timestamp
// has second resolution; this snapshot is evidence of an observed row-lock wait,
// not an exact per-statement wait duration. It never runs inside the billing tx.
func probeSubscriptionLock(pool *sql.DB, connectionID uint64, requestID, operation, stage string) {
	if pool == nil || time.Now().Unix() < subscriptionLockProbeUnavailableUntil.Load() {
		return
	}
	stats := pool.Stats()
	if stats.MaxOpenConnections > 0 && stats.InUse >= stats.MaxOpenConnections {
		return
	}
	select {
	case subscriptionLockProbeGate <- struct{}{}:
	default:
		return
	}
	defer func() { <-subscriptionLockProbeGate }()
	now := time.Now().UnixNano()
	previous := subscriptionLockProbeLastAt.Load()
	if now-previous < int64(time.Second) || !subscriptionLockProbeLastAt.CompareAndSwap(previous, now) {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	var transactionID string
	var waitSeconds, transactionSeconds, rowsLocked int64
	err := pool.QueryRowContext(ctx, `SELECT trx_id,
		TIMESTAMPDIFF(SECOND, trx_wait_started, CURRENT_TIMESTAMP),
		TIMESTAMPDIFF(SECOND, trx_started, CURRENT_TIMESTAMP), trx_rows_locked
		FROM information_schema.innodb_trx
		WHERE trx_mysql_thread_id = ? AND trx_wait_started IS NOT NULL LIMIT 1`, connectionID).
		Scan(&transactionID, &waitSeconds, &transactionSeconds, &rowsLocked)
	if errors.Is(err, sql.ErrNoRows) {
		return
	}
	if err != nil {
		subscriptionLockProbeUnavailableUntil.Store(time.Now().Add(time.Minute).Unix())
	}
	event := map[string]any{"request_id": requestID, "operation": operation, "stage": stage,
		"mysql_connection_id": connectionID, "observed_at": common.DiagnosticTime(time.Now()), "node": common.NodeName}
	if err == nil {
		event["transaction_id"], event["observed_wait_seconds"] = transactionID, waitSeconds
		event["transaction_age_seconds"], event["rows_locked"] = transactionSeconds, rowsLocked
	} else {
		event["probe_error_kind"] = subscriptionDBErrorKind(err)
	}
	if data, marshalErr := common.Marshal(event); marshalErr == nil {
		common.SysLog("billing_lock_wait " + string(data))
	}
}

// IsTemporaryBillingError classifies infrastructure failures without treating
// quota, schema and ownership errors as a reason to retry.
func IsTemporaryBillingError(err error) bool {
	if err == nil || errors.Is(err, context.Canceled) {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, driver.ErrBadConn) || errors.Is(err, sql.ErrConnDone) || errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF) {
		return true
	}
	var networkError net.Error
	if errors.As(err, &networkError) {
		return true
	}
	var mysqlError *mysql.MySQLError
	if errors.As(err, &mysqlError) {
		switch mysqlError.Number {
		case 1040, 1053, 1205, 1213, 2006, 2013:
			return true
		}
	}
	var postgresError *pgconn.PgError
	if errors.As(err, &postgresError) {
		return strings.HasPrefix(postgresError.Code, "08") || postgresError.Code == "40P01" || postgresError.Code == "40001" || postgresError.Code == "53300" || postgresError.Code == "57P01"
	}
	return false
}
