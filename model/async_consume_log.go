package model

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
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
		// GORM assigns IDs before commit; never reuse them after rollback.
		entries := append([]Log(nil), batch...)
		ctx, cancel := context.WithTimeout(context.Background(), w.writeTimeout)
		err = w.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			return tx.CreateInBatches(&entries, w.batchSize).Error
		})
		cancel()
		if err == nil {
			return
		}
		// These errors guarantee the transaction did not commit. Transport and
		// commit errors are not retried: logs.request_id is not a unique key.
		var mysqlErr *mysql.MySQLError
		var pgErr *pgconn.PgError
		rolledBack := errors.As(err, &mysqlErr) && mysqlErr.Number == 1213 ||
			errors.As(err, &pgErr) && (pgErr.Code == "40P01" || pgErr.Code == "40001")
		if !rolledBack || attempt == 2 {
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
