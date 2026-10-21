package model

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
	sqlite "github.com/glebarez/go-sqlite"
	"github.com/go-sql-driver/mysql"
	"github.com/jackc/pgx/v5/pgconn"
	"gorm.io/gorm"
)

// Only immutable consumption-log snapshots enter this queue. Reservations,
// settlement, refunds, audit logs and dashboard accounting stay synchronous.
// The queue is bounded but not durable: SIGKILL or a crash can lose pending logs.
type consumeLogWriter struct {
	db            *gorm.DB
	queue         chan Log
	done          chan struct{}
	mu            sync.RWMutex
	closed        bool
	batchSize     int
	flushInterval time.Duration
	writeTimeout  time.Duration
}

var asyncConsumeLogger atomic.Pointer[consumeLogWriter]

// InitAsyncConsumeLogger is called after databases are initialized, not at
// package initialization, so database migrations and tests keep their lifecycle.
func InitAsyncConsumeLogger() {
	if !common.GetEnvOrDefaultBool("ASYNC_CONSUME_LOG_ENABLED", true) {
		return
	}
	writer := &consumeLogWriter{
		db:            LOG_DB,
		queue:         make(chan Log, max(1, min(common.GetEnvOrDefault("ASYNC_CONSUME_LOG_QUEUE_SIZE", 4096), 65536))),
		done:          make(chan struct{}),
		batchSize:     max(1, min(common.GetEnvOrDefault("ASYNC_CONSUME_LOG_BATCH_SIZE", 64), 256)),
		flushInterval: time.Duration(max(1, min(common.GetEnvOrDefault("ASYNC_CONSUME_LOG_FLUSH_INTERVAL_MS", 100), 5000))) * time.Millisecond,
		writeTimeout:  5 * time.Second,
	}
	if !asyncConsumeLogger.CompareAndSwap(nil, writer) {
		return
	}
	go writer.run()
	common.SysLog(fmt.Sprintf("async consume logs enabled: queue=%d batch=%d flush=%s", cap(writer.queue), writer.batchSize, writer.flushInterval))
}

// StopAsyncConsumeLogger closes admission and drains accepted logs before the
// database is closed. Producers arriving after stop use the synchronous path.
func StopAsyncConsumeLogger(ctx context.Context) error {
	writer := asyncConsumeLogger.Load()
	if writer == nil {
		return nil
	}
	writer.mu.Lock()
	if !writer.closed {
		writer.closed = true
		close(writer.queue)
	}
	writer.mu.Unlock()
	select {
	case <-writer.done:
		asyncConsumeLogger.CompareAndSwap(writer, nil)
		return nil
	case <-ctx.Done():
		return fmt.Errorf("async consume log drain timed out: queued=%d: %w", len(writer.queue), ctx.Err())
	}
}

func (w *consumeLogWriter) enqueue(entry Log) bool {
	w.mu.RLock()
	defer w.mu.RUnlock()
	if w.closed {
		return false
	}
	select {
	case w.queue <- entry:
		return true
	default:
		return false
	}
}

func recordConsumptionLog(entry *Log) error {
	ensureLogRequestId(entry)
	if writer := asyncConsumeLogger.Load(); writer != nil && writer.enqueue(*entry) {
		return nil
	}
	// Disabled, full or stopping: preserve the original synchronous behavior.
	return createLog(entry)
}

func (w *consumeLogWriter) run() {
	defer close(w.done)
	ticker := time.NewTicker(w.flushInterval)
	defer ticker.Stop()
	batch := make([]Log, 0, w.batchSize)
	for {
		select {
		case entry, ok := <-w.queue:
			if !ok {
				if len(batch) > 0 {
					w.flush(batch)
				}
				return
			}
			batch = append(batch, entry)
			if len(batch) >= w.batchSize {
				w.flush(batch)
				batch = batch[:0]
			}
		case <-ticker.C:
			if len(batch) > 0 {
				w.flush(batch)
				batch = batch[:0]
			}
		}
	}
}

func (w *consumeLogWriter) flush(batch []Log) {
	// ClickHouse has no rollback guarantee. Keep its established single-insert
	// path and never blindly retry an ambiguous write or partially written batch.
	if w.db.Dialector.Name() == "clickhouse" {
		for _, entry := range batch {
			ctx, cancel := context.WithTimeout(context.Background(), w.writeTimeout)
			err := w.db.WithContext(ctx).Create(&entry).Error
			cancel()
			if err != nil {
				common.SysError("async consume log write failed; recovery_record=" + common.GetJsonString(entry) + ": " + err.Error())
			}
		}
		return
	}
	var err error
	for attempt := range 3 {
		var rolledBack bool
		err, rolledBack = w.writeBatch(batch)
		if err == nil {
			return
		}
		// Never replay an uncertain commit or a failed rollback: request_id is
		// not unique. Only confirmed rollbacks can be retried or split.
		if !rolledBack {
			break
		}
		if isConsumeLogRecordError(err) && len(batch) > 1 {
			mid := len(batch) / 2
			w.flush(batch[:mid])
			w.flush(batch[mid:])
			return
		}
		var mysqlErr *mysql.MySQLError
		var pgErr *pgconn.PgError
		retryable := errors.As(err, &mysqlErr) && mysqlErr.Number == 1213 ||
			errors.As(err, &pgErr) && (pgErr.Code == "40P01" || pgErr.Code == "40001")
		if !retryable || attempt == 2 {
			break
		}
		time.Sleep(time.Duration(attempt+1) * 50 * time.Millisecond)
	}
	// Report every failed record with its stable request_id for recovery. Do not
	// turn a completed model response into a failure or silently discard it.
	for _, entry := range batch {
		common.SysError("async consume log write failed; recovery_record=" + common.GetJsonString(entry) + ": " + err.Error())
	}
}

// writeBatch reports rollback confirmation separately from the insert error.
// GORM's Transaction helper does not expose rollback failures, and a commit
// error alone cannot establish whether the server persisted the records.
func (w *consumeLogWriter) writeBatch(batch []Log) (error, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), w.writeTimeout)
	defer cancel()
	tx := w.db.WithContext(ctx).Begin()
	if tx.Error != nil {
		return tx.Error, false
	}
	defer tx.Rollback() // Also release the transaction if an insert callback panics.
	// GORM assigns IDs before commit. Each retry or split starts with the
	// original immutable snapshots, never IDs from rolled-back inserts.
	entries := append([]Log(nil), batch...)
	err := tx.Session(&gorm.Session{SkipDefaultTransaction: true}).CreateInBatches(&entries, w.batchSize).Error
	if err != nil {
		// Call the underlying transaction so GORM cannot mix a previous error
		// into the rollback result used to authorize replay.
		rollbackErr := tx.Statement.ConnPool.(gorm.TxCommitter).Rollback()
		if rollbackErr != nil {
			return errors.Join(err, fmt.Errorf("consume log rollback failed: %w", rollbackErr)), false
		}
		return err, true
	}
	return tx.Commit().Error, false
}

// Only driver-identified value/constraint errors qualify for record isolation.
// Unknown, transport, schema and resource errors must not trigger replay.
func isConsumeLogRecordError(err error) bool {
	var mysqlErr *mysql.MySQLError
	if errors.As(err, &mysqlErr) {
		switch mysqlErr.Number {
		case 1048, 1062, 1264, 1366, 1406, 1452, 3819:
			return true
		}
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "22001", "22003", "22P02", "22021", "23502", "23503", "23505", "23514":
			return true
		}
	}
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == 19 // SQLITE_CONSTRAINT, including extended codes.
}
