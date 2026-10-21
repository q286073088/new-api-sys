package model

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestRecordConsumeLogDoesNotWaitForDatabase(t *testing.T) {
	truncateTables(t)
	InitAsyncConsumeLogger()
	oldExport := common.DataExportEnabled
	common.DataExportEnabled = false
	t.Cleanup(func() { common.DataExportEnabled = oldExport })
	entered, release, returned := make(chan struct{}), make(chan struct{}), make(chan struct{})
	var once sync.Once
	const callback = "test:blocked-consume-log-insert"
	require.NoError(t, LOG_DB.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "logs" {
			close(entered)
			<-release
		}
	}))
	t.Cleanup(func() {
		once.Do(func() { close(release) })
		<-returned
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, StopAsyncConsumeLogger(ctx))
		require.NoError(t, LOG_DB.Callback().Create().Remove(callback))
	})
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	c.Set("username", "original-user")
	c.Set(common.RequestIdKey, "async-original-request")
	go func() {
		RecordConsumeLog(c, 7, RecordConsumeLogParams{ModelName: "test-model", Quota: 10})
		close(returned)
	}()
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("log insert did not reach the database")
	}
	select {
	case <-returned:
	case <-time.After(200 * time.Millisecond):
		t.Fatal("RecordConsumeLog blocked the API response while the log database was slow")
	}
	c.Set("username", "reused-context")
	c.Set(common.RequestIdKey, "reused-request")
	once.Do(func() { close(release) })
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, StopAsyncConsumeLogger(ctx))
	var entry Log
	require.NoError(t, LOG_DB.Where("request_id = ?", "async-original-request").First(&entry).Error)
	require.Equal(t, "original-user", entry.Username)
	require.EqualValues(t, 10, entry.Quota)
}

// Register cleanup before any assertions that could abort a test: the worker
// must stop before a database fixture restores package-global connections.
func startTestConsumeLogger(t *testing.T) {
	t.Helper()
	t.Setenv("ASYNC_CONSUME_LOG_ENABLED", "true")
	InitAsyncConsumeLogger()
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		require.NoError(t, StopAsyncConsumeLogger(ctx))
	})
	require.NotNil(t, asyncConsumeLogger.Load())
}

func TestAsyncConsumeLogDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			// Exercise log writes on the actual dialect's primary connection,
			// not the fixture's otherwise separate SQLite logging database.
			require.NoError(t, DB.AutoMigrate(&Log{}))
			oldLogDB := LOG_DB
			LOG_DB = DB
			common.SetLogDatabaseType(common.MainDatabaseType())
			t.Cleanup(func() { LOG_DB = oldLogDB })
			t.Setenv("ASYNC_CONSUME_LOG_BATCH_SIZE", "16")
			t.Setenv("ASYNC_CONSUME_LOG_FLUSH_INTERVAL_MS", "5000")
			oldExport := common.DataExportEnabled
			common.DataExportEnabled = false
			t.Cleanup(func() { common.DataExportEnabled = oldExport })
			startTestConsumeLogger(t)
			var inserts atomic.Int32
			const callback = "test:async-consume-log-batch-count"
			require.NoError(t, LOG_DB.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
				if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "logs" {
					inserts.Add(1)
				}
			}))
			// This cleanup runs before the fixture; explicit stop below guarantees
			// the callback is not removed while any asynchronous insert is active.
			t.Cleanup(func() {
				ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
				defer cancel()
				require.NoError(t, StopAsyncConsumeLogger(ctx))
				_ = LOG_DB.Callback().Create().Remove(callback)
			})
			for i := range 35 {
				c, _ := gin.CreateTestContext(httptest.NewRecorder())
				c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
				c.Set("username", "snapshot-user")
				c.Set(common.RequestIdKey, fmt.Sprintf("async-matrix-%02d", i))
				c.Set(common.UpstreamRequestIdKey, fmt.Sprintf("provider-%02d", i))
				other := &LogOther{}
				other.SetPublic("original", i)
				RecordConsumeLog(c, 12, RecordConsumeLogParams{ModelName: "test-model", Quota: i + 1, Other: other})
				c.Set("username", "reused")
				other.SetPublic("original", "mutated")
			}
			// A task's refund/audit-like billing record is not sent to the
			// consumption queue; only LogTypeConsume uses the asynchronous path.
			require.NoError(t, DB.Create(&User{Id: 12, Username: "task-user"}).Error)
			RecordTaskBillingLog(RecordTaskBillingLogParams{UserId: 12, LogType: LogTypeRefund, Content: "synchronous-refund", Quota: -7})
			var refund Log
			require.NoError(t, LOG_DB.Where("content = ?", "synchronous-refund").First(&refund).Error)
			RecordTaskBillingLog(RecordTaskBillingLogParams{UserId: 12, LogType: LogTypeConsume, Content: "async-task-consume", Quota: 9})
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			require.NoError(t, StopAsyncConsumeLogger(ctx))
			var entries []Log
			require.NoError(t, LOG_DB.Where("request_id LIKE ?", "async-matrix-%").Order("request_id").Find(&entries).Error)
			require.Len(t, entries, 35)
			for i, entry := range entries {
				require.Equal(t, "snapshot-user", entry.Username)
				require.Equal(t, fmt.Sprintf("provider-%02d", i), entry.UpstreamRequestId)
				require.Equal(t, LogTypeConsume, entry.Type)
				require.Equal(t, i+1, entry.Quota)
				require.NotContains(t, entry.Other, "mutated")
			}
			var taskCount int64
			require.NoError(t, LOG_DB.Model(&Log{}).Where("content = ?", "async-task-consume").Count(&taskCount).Error)
			require.EqualValues(t, 1, taskCount)
			require.EqualValues(t, 4, inserts.Load(), "36 consume logs form 3 batches; the refund stays synchronous")
		})
	}
}

func TestAsyncConsumeLogFullAndStoppedQueueFallback(t *testing.T) {
	truncateTables(t)
	writer := &consumeLogWriter{db: LOG_DB, queue: make(chan Log, 1), done: make(chan struct{})}
	require.True(t, asyncConsumeLogger.CompareAndSwap(nil, writer))
	t.Cleanup(func() { asyncConsumeLogger.CompareAndSwap(writer, nil) })
	require.NoError(t, recordConsumptionLog(&Log{Type: LogTypeConsume, RequestId: "queue-buffered"}))
	require.NoError(t, recordConsumptionLog(&Log{Type: LogTypeConsume, RequestId: "queue-full-fallback"}))
	var count int64
	require.NoError(t, LOG_DB.Model(&Log{}).Where("request_id = ?", "queue-full-fallback").Count(&count).Error)
	require.EqualValues(t, 1, count)
	writer.mu.Lock()
	writer.closed = true
	close(writer.queue)
	writer.mu.Unlock()
	require.NoError(t, recordConsumptionLog(&Log{Type: LogTypeConsume, RequestId: "queue-stopped-fallback"}))
	require.NoError(t, LOG_DB.Model(&Log{}).Where("request_id = ?", "queue-stopped-fallback").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestAsyncConsumeLogDisabled(t *testing.T) {
	truncateTables(t)
	t.Setenv("ASYNC_CONSUME_LOG_ENABLED", "false")
	InitAsyncConsumeLogger()
	require.Nil(t, asyncConsumeLogger.Load())
	require.NoError(t, recordConsumptionLog(&Log{Type: LogTypeConsume, RequestId: "async-disabled"}))
	var count int64
	require.NoError(t, LOG_DB.Model(&Log{}).Where("request_id = ?", "async-disabled").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestAsyncConsumeLogRetryRollback(t *testing.T) {
	truncateTables(t)
	for _, tc := range []struct {
		name         string
		err          error
		failures     int32
		wantAttempts int32
		wantCount    int64
	}{
		{name: "mysql_deadlock", err: &mysql.MySQLError{Number: 1213}, failures: 2, wantAttempts: 3, wantCount: 2},
		{name: "postgres_deadlock", err: &pgconn.PgError{Code: "40P01"}, failures: 2, wantAttempts: 3, wantCount: 2},
		{name: "postgres_serialization", err: &pgconn.PgError{Code: "40001"}, failures: 1, wantAttempts: 2, wantCount: 2},
		{name: "retry_exhausted", err: &mysql.MySQLError{Number: 1213}, failures: 9, wantAttempts: 3},
		{name: "ambiguous_transport_error", err: errors.New("connection lost"), failures: 9, wantAttempts: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			const callback = "test:async-consume-log-rollback"
			require.NoError(t, LOG_DB.Callback().Create().After("gorm:create").Register(callback, func(tx *gorm.DB) {
				if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "logs" && attempts.Add(1) <= tc.failures {
					_ = tx.AddError(tc.err)
				}
			}))
			t.Cleanup(func() { _ = LOG_DB.Callback().Create().Remove(callback) })
			writer := &consumeLogWriter{db: LOG_DB, batchSize: 2, writeTimeout: time.Second}
			batch := []Log{{Type: LogTypeConsume, RequestId: tc.name + "-a"}, {Type: LogTypeConsume, RequestId: tc.name + "-b"}}
			writer.flush(batch)
			require.Equal(t, tc.wantAttempts, attempts.Load())
			var count int64
			require.NoError(t, LOG_DB.Model(&Log{}).Where("request_id LIKE ?", tc.name+"-%").Count(&count).Error)
			require.Equal(t, tc.wantCount, count)
			require.Zero(t, batch[0].Id, "GORM-assigned IDs from rolled-back attempts must not leak into the queue")
		})
	}
}

func TestAsyncConsumeLogIsolatesInvalidRecord(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			setupReferralDatabase(t, dialect, false)
			require.NoError(t, DB.AutoMigrate(&Log{}))
			if dialect == "sqlite" {
				// SQLite does not enforce varchar lengths. A real ABORT constraint
				// reproduces the atomic statement rejection of MySQL/PostgreSQL.
				require.NoError(t, DB.Exec(`CREATE TRIGGER reject_long_upstream_id BEFORE INSERT ON logs
					WHEN length(NEW.upstream_request_id) > 128
					BEGIN SELECT RAISE(ABORT, 'upstream_request_id too long'); END`).Error)
			}
			batch := []Log{
				{Type: LogTypeConsume, RequestId: "isolate-a", UpstreamRequestId: "good-a", Quota: 11},
				{Type: LogTypeConsume, RequestId: "isolate-bad", UpstreamRequestId: strings.Repeat("x", 129), Quota: 12},
				{Type: LogTypeConsume, RequestId: "isolate-b", UpstreamRequestId: "good-b", Quota: 13},
				{Type: LogTypeConsume, RequestId: "isolate-c", UpstreamRequestId: "good-c", Quota: 14},
			}
			original := append([]Log(nil), batch...)
			writer := &consumeLogWriter{db: DB, batchSize: 4, writeTimeout: 5 * time.Second}
			writer.flush(batch)
			var entries []Log
			require.NoError(t, DB.Order("request_id").Find(&entries).Error)
			require.Len(t, entries, 3)
			for i, want := range []Log{batch[0], batch[2], batch[3]} {
				assert.Equal(t, want.RequestId, entries[i].RequestId)
				assert.Equal(t, want.UpstreamRequestId, entries[i].UpstreamRequestId)
				assert.Equal(t, want.Quota, entries[i].Quota)
			}
			assert.Equal(t, original, batch, "isolation must preserve the queued snapshots")
			writer.flush([]Log{{Type: LogTypeConsume, RequestId: "after-isolation"}})
			var count int64
			require.NoError(t, DB.Model(&Log{}).Count(&count).Error)
			assert.EqualValues(t, 4, count, "a rejected record must not poison subsequent writes")
		})
	}
}

func TestAsyncConsumeLogSplitDiscardsRollbackIDs(t *testing.T) {
	truncateTables(t)
	var attempts int
	const callback = "test:async-consume-log-split-ids"
	require.NoError(t, LOG_DB.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "logs" {
			for _, entry := range tx.Statement.Dest.([]Log) {
				assert.Zero(t, entry.Id, "rolled-back IDs must not be reused by split inserts")
			}
		}
	}))
	t.Cleanup(func() { _ = LOG_DB.Callback().Create().Remove(callback) })
	const failCallback = "test:async-consume-log-split-after-insert"
	require.NoError(t, LOG_DB.Callback().Create().After("gorm:create").Register(failCallback, func(tx *gorm.DB) {
		if tx.Statement.Schema == nil || tx.Statement.Schema.Table != "logs" {
			return
		}
		attempts++
		if attempts == 1 {
			for _, entry := range tx.Statement.Dest.([]Log) {
				assert.NotZero(t, entry.Id, "the failed attempt must actually assign IDs")
			}
			_ = tx.AddError(&mysql.MySQLError{Number: 1406})
		}
	}))
	t.Cleanup(func() { _ = LOG_DB.Callback().Create().Remove(failCallback) })
	batch := []Log{{Type: LogTypeConsume, RequestId: "split-id-a"}, {Type: LogTypeConsume, RequestId: "split-id-b"}}
	writer := &consumeLogWriter{db: LOG_DB, batchSize: 2, writeTimeout: time.Second}
	writer.flush(batch)
	assert.Equal(t, 3, attempts)
	var entries []Log
	require.NoError(t, LOG_DB.Where("request_id LIKE ?", "split-id-%").Find(&entries).Error)
	assert.Len(t, entries, 2)
	assert.Zero(t, batch[0].Id)
	assert.Zero(t, batch[1].Id)
}

// Faults are injected after real SQLite commit/rollback, so these tests protect
// persisted outcomes when the caller cannot establish the transaction result.
type consumeLogFaultPool struct {
	gorm.ConnPool
	commitErr   error
	rollbackErr error
	begins      int
}

func (p *consumeLogFaultPool) BeginTx(ctx context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	p.begins++
	var conn gorm.ConnPool
	var err error
	switch beginner := p.ConnPool.(type) {
	case gorm.TxBeginner:
		conn, err = beginner.BeginTx(ctx, opts)
	case gorm.ConnPoolBeginner:
		conn, err = beginner.BeginTx(ctx, opts)
	default:
		return nil, gorm.ErrInvalidTransaction
	}
	if err != nil {
		return nil, err
	}
	return &consumeLogFaultTx{ConnPool: conn, TxCommitter: conn.(gorm.TxCommitter), pool: p}, nil
}

type consumeLogFaultTx struct {
	gorm.ConnPool
	gorm.TxCommitter
	pool *consumeLogFaultPool
}

func (tx *consumeLogFaultTx) Commit() error {
	if err := tx.TxCommitter.Commit(); err != nil {
		return err
	}
	return tx.pool.commitErr
}

func (tx *consumeLogFaultTx) Rollback() error {
	if err := tx.TxCommitter.Rollback(); err != nil {
		return err
	}
	return tx.pool.rollbackErr
}

func TestAsyncConsumeLogUncertainTransactionDoesNotReplay(t *testing.T) {
	for _, tc := range []struct {
		name        string
		commitErr   error
		rollbackErr error
		insertErr   error
		wantCount   int64
	}{
		{name: "commit_transport", commitErr: errors.New("connection lost after commit"), wantCount: 2},
		{name: "commit_record_error", commitErr: &mysql.MySQLError{Number: 1406}, wantCount: 2},
		{name: "commit_deadlock", commitErr: &mysql.MySQLError{Number: 1213}, wantCount: 2},
		{name: "rollback_transport", rollbackErr: errors.New("connection lost during rollback"), insertErr: &mysql.MySQLError{Number: 1406}},
		{name: "rollback_deadlock", rollbackErr: errors.New("connection lost during rollback"), insertErr: &mysql.MySQLError{Number: 1213}},
		{name: "unknown_insert_error", insertErr: errors.New("connection lost during insert")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			truncateTables(t)
			db := LOG_DB.Session(&gorm.Session{NewDB: true, Context: context.Background()})
			pool := &consumeLogFaultPool{ConnPool: db.Statement.ConnPool, commitErr: tc.commitErr, rollbackErr: tc.rollbackErr}
			db.Statement.ConnPool = pool
			var inserts int
			const callback = "test:async-consume-log-uncertain-transaction"
			require.NoError(t, db.Callback().Create().After("gorm:create").Register(callback, func(tx *gorm.DB) {
				if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "logs" {
					inserts++
					if tc.insertErr != nil {
						_ = tx.AddError(tc.insertErr)
					}
				}
			}))
			t.Cleanup(func() { _ = db.Callback().Create().Remove(callback) })
			writer := &consumeLogWriter{db: db, batchSize: 2, writeTimeout: time.Second}
			writer.flush([]Log{{Type: LogTypeConsume, RequestId: tc.name + "-a"}, {Type: LogTypeConsume, RequestId: tc.name + "-b"}})
			assert.Equal(t, 1, pool.begins, "uncertain transactions must not be retried or split")
			assert.Equal(t, 1, inserts)
			var count int64
			require.NoError(t, LOG_DB.Model(&Log{}).Count(&count).Error)
			assert.Equal(t, tc.wantCount, count)
		})
	}
}

func TestAsyncConsumeLogConcurrentStop(t *testing.T) {
	truncateTables(t)
	t.Setenv("ASYNC_CONSUME_LOG_BATCH_SIZE", "16")
	startTestConsumeLogger(t)
	writer := asyncConsumeLogger.Load()
	var wg sync.WaitGroup
	failures := make(chan error, 80)
	for i := range 80 {
		wg.Go(func() {
			failures <- recordConsumptionLog(&Log{Type: LogTypeConsume, RequestId: fmt.Sprintf("stop-race-%03d", i)})
		})
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, StopAsyncConsumeLogger(ctx))
	wg.Wait()
	close(failures)
	for err := range failures {
		require.NoError(t, err)
	}
	require.False(t, writer.enqueue(Log{RequestId: "closed"}))
	var count int64
	require.NoError(t, LOG_DB.Model(&Log{}).Where("request_id LIKE ?", "stop-race-%").Count(&count).Error)
	require.EqualValues(t, 80, count, "accepted and fallback writes must both survive concurrent stop")
}

func TestRecordConsumeLogPreservesAccountingAndDisableSwitch(t *testing.T) {
	truncateTables(t)
	oldEnabled, oldExport := common.LogConsumeEnabled, common.DataExportEnabled
	common.DataExportEnabled = true
	CacheQuotaDataLock.Lock()
	oldCache := CacheQuotaData
	CacheQuotaData = make(map[string]*QuotaData)
	CacheQuotaDataLock.Unlock()
	t.Cleanup(func() {
		common.LogConsumeEnabled, common.DataExportEnabled = oldEnabled, oldExport
		CacheQuotaDataLock.Lock()
		CacheQuotaData = oldCache
		CacheQuotaDataLock.Unlock()
	})
	t.Setenv("ASYNC_CONSUME_LOG_FLUSH_INTERVAL_MS", "5000")
	startTestConsumeLogger(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest("POST", "/v1/chat/completions", nil)
	c.Set("username", "accounting-user")
	c.Set(common.RequestIdKey, "accounting-once")
	params := RecordConsumeLogParams{ModelName: "accounting-model", Quota: 10, PromptTokens: 2, CompletionTokens: 3}
	common.LogConsumeEnabled = false
	RecordConsumeLog(c, 7, params)
	require.Empty(t, CacheQuotaData)
	require.Zero(t, len(asyncConsumeLogger.Load().queue))
	common.LogConsumeEnabled = true
	RecordConsumeLog(c, 7, params)
	CacheQuotaDataLock.Lock()
	var beforeDrain []QuotaData
	for _, entry := range CacheQuotaData {
		beforeDrain = append(beforeDrain, *entry)
	}
	CacheQuotaDataLock.Unlock()
	require.Len(t, beforeDrain, 1, "dashboard accounting must be immediately available")
	require.Equal(t, 1, beforeDrain[0].Count)
	require.Equal(t, 10, beforeDrain[0].Quota)
	require.Equal(t, 5, beforeDrain[0].TokenUsed)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, StopAsyncConsumeLogger(ctx))
	var count int64
	require.NoError(t, LOG_DB.Model(&Log{}).Where("request_id = ?", "accounting-once").Count(&count).Error)
	require.EqualValues(t, 1, count)
	CacheQuotaDataLock.Lock()
	var afterDrain []QuotaData
	for _, entry := range CacheQuotaData {
		afterDrain = append(afterDrain, *entry)
	}
	CacheQuotaDataLock.Unlock()
	require.Equal(t, beforeDrain, afterDrain, "flushing logs must not count usage twice")
}

func TestAsyncConsumeLogStopDeadline(t *testing.T) {
	truncateTables(t)
	t.Setenv("ASYNC_CONSUME_LOG_BATCH_SIZE", "1")
	startTestConsumeLogger(t)
	writer := asyncConsumeLogger.Load()
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	const callback = "test:async-consume-log-stop-deadline"
	require.NoError(t, LOG_DB.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Schema != nil && tx.Statement.Schema.Table == "logs" {
			close(entered)
			<-release
		}
	}))
	t.Cleanup(func() {
		once.Do(func() { close(release) })
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		require.NoError(t, StopAsyncConsumeLogger(ctx))
		require.NoError(t, LOG_DB.Callback().Create().Remove(callback))
	})
	require.NoError(t, recordConsumptionLog(&Log{Type: LogTypeConsume, RequestId: "stop-deadline"}))
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		t.Fatal("log insert did not reach the database")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	require.ErrorIs(t, StopAsyncConsumeLogger(ctx), context.DeadlineExceeded)
	require.Same(t, writer, asyncConsumeLogger.Load(), "timed-out worker must remain tracked until drained")
	require.False(t, writer.enqueue(Log{RequestId: "rejected-after-stop"}))
	once.Do(func() { close(release) })
	drainCtx, drainCancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer drainCancel()
	require.NoError(t, StopAsyncConsumeLogger(drainCtx))
	require.Nil(t, asyncConsumeLogger.Load())
	var count int64
	require.NoError(t, LOG_DB.Model(&Log{}).Where("request_id = ?", "stop-deadline").Count(&count).Error)
	require.EqualValues(t, 1, count)
}

func TestAsyncConsumeLogClickHouse(t *testing.T) {
	if testing.Short() {
		t.Skip("real ClickHouse integration")
	}
	if os.Getenv("TEST_CLICKHOUSE_DSN") == "" {
		t.Skip("set TEST_CLICKHOUSE_DSN for a real disposable ClickHouse log database")
	}
	setupReferralDatabase(t, "sqlite", false)
	t.Setenv("LOG_SQL_CLICKHOUSE_TTL_DAYS", "0")
	db, kind, err := chooseDB("TEST_CLICKHOUSE_DSN", true)
	if kind != common.DatabaseTypeClickHouse {
		t.Skip("set TEST_CLICKHOUSE_DSN for a real disposable ClickHouse log database")
	}
	require.NoError(t, err)
	var tables []string
	require.NoError(t, db.Raw("SHOW TABLES").Scan(&tables).Error)
	require.Empty(t, tables, "ClickHouse tests require an empty disposable database")
	oldLogDB := LOG_DB
	LOG_DB = db
	common.SetLogDatabaseType(kind)
	t.Cleanup(func() {
		require.NoError(t, db.Exec("DROP TABLE IF EXISTS logs").Error)
		LOG_DB = oldLogDB
		sqlDB, err := db.DB()
		require.NoError(t, err)
		require.NoError(t, sqlDB.Close())
	})
	require.NoError(t, migrateClickHouseLogDB())
	var version string
	require.NoError(t, db.Raw("SELECT version()").Scan(&version).Error)
	t.Logf("ClickHouse %s", version)
	startTestConsumeLogger(t)
	for i := range 3 {
		require.NoError(t, recordConsumptionLog(&Log{Type: LogTypeConsume, RequestId: fmt.Sprintf("clickhouse-async-%d", i), Quota: i + 1, CreatedAt: common.GetTimestamp()}))
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	require.NoError(t, StopAsyncConsumeLogger(ctx))
	var entries []Log
	require.NoError(t, db.Where("request_id LIKE ?", "clickhouse-async-%").Order("request_id").Find(&entries).Error)
	require.Len(t, entries, 3)
	for i, entry := range entries {
		require.Equal(t, i+1, entry.Quota)
	}
}
