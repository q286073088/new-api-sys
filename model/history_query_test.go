package model

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func openHistoryQueryDatabase(t *testing.T, dialect string, separateLog bool) (*gorm.DB, common.DatabaseType) {
	t.Helper()
	envName := "TEST_" + strings.ToUpper(dialect) + "_DSN"
	if separateLog {
		envName = "TEST_LOG_" + strings.ToUpper(dialect) + "_DSN"
	}
	dsn := os.Getenv(envName)
	if dialect == "sqlite" {
		dsn = "local"
		previousPath := common.SQLitePath
		common.SQLitePath = filepath.Join(t.TempDir(), "history.db")
		t.Cleanup(func() { common.SQLitePath = previousPath })
	}
	if dsn == "" {
		t.Skipf("%s is not configured", envName)
	}
	t.Setenv("HISTORY_QUERY_TEST_DSN", dsn)
	db, kind, err := chooseDB("HISTORY_QUERY_TEST_DSN", separateLog)
	require.NoError(t, err)
	tables, err := db.Migrator().GetTables()
	require.NoError(t, err)
	require.Empty(t, tables, "history query tests require an empty disposable database")
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() {
		tables, err := db.Migrator().GetTables()
		if assert.NoError(t, err) {
			for _, table := range tables {
				if table != "sqlite_sequence" {
					assert.NoError(t, db.Migrator().DropTable(table))
				}
			}
		}
		assert.NoError(t, sqlDB.Close())
	})
	var version string
	versionQuery := "SELECT version()"
	if dialect == "sqlite" {
		versionQuery = "SELECT sqlite_version()"
	}
	require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
	t.Logf("%s database: %s (separate log: %t)", dialect, version, separateLog)
	return db, kind
}

type historyLegacyLogIndex struct {
	Id        int   `gorm:"index:idx_created_at_id,priority:1"`
	CreatedAt int64 `gorm:"index:idx_created_at_id,priority:2"`
}

func TestHistoryQueriesDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		for _, upgrade := range []bool{false, true} {
			t.Run(fmt.Sprintf("%s/upgrade_%t", dialect, upgrade), func(t *testing.T) {
				previousDB, previousLogDB := DB, LOG_DB
				previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
				t.Cleanup(func() {
					DB, LOG_DB = previousDB, previousLogDB
					common.SetDatabaseTypes(previousMainType, previousLogType)
					initCol()
				})
				mainDB, kind := openHistoryQueryDatabase(t, dialect, false)
				logDB, _ := openHistoryQueryDatabase(t, dialect, true)
				DB, LOG_DB = mainDB, logDB
				common.SetDatabaseTypes(kind, kind)
				initCol()
				if upgrade {
					// The previous release has the same columns and constraints;
					// remove only the new query indexes to reproduce that schema.
					require.NoError(t, mainDB.AutoMigrate(&Log{}, &Task{}, &Midjourney{}, &SystemTask{}))
					require.NoError(t, logDB.AutoMigrate(&Log{}))
					for _, db := range []*gorm.DB{mainDB, logDB} {
						require.NoError(t, db.Migrator().DropIndex(&Log{}, "idx_logs_user_created_at_id"))
						require.NoError(t, db.Migrator().DropIndex(&Log{}, "idx_created_at_id"))
						require.NoError(t, db.Table("logs").Migrator().CreateIndex(&historyLegacyLogIndex{}, "idx_created_at_id"))
						require.NoError(t, db.Create(&Log{UserId: 7, Content: "preserved log", CreatedAt: 1}).Error)
					}
					for _, item := range []struct {
						model any
						index string
					}{
						{&Task{}, "idx_tasks_submit_time_id"},
						{&Task{}, "idx_tasks_user_id_submit_time_id"},
						{&Midjourney{}, "idx_midjourneys_submit_time_id"},
						{&Midjourney{}, "idx_midjourneys_user_id_submit_time_id"},
						{&SystemTask{}, "idx_system_tasks_type_id"},
						{&SystemTask{}, "idx_system_tasks_type_status_id"},
					} {
						require.NoError(t, mainDB.Migrator().DropIndex(item.model, item.index))
					}
					require.NoError(t, mainDB.Create(&Task{TaskID: "preserved-task", SubmitTime: 1}).Error)
					require.NoError(t, mainDB.Create(&Midjourney{MjId: "preserved-mj", SubmitTime: 1}).Error)
					require.NoError(t, mainDB.Create(&SystemTask{TaskID: "preserved-system", Type: "preserved", Status: SystemTaskStatusSucceeded}).Error)
				}
				for range 2 {
					require.NoError(t, migrateDB())
					require.NoError(t, migrateLOGDB())
				}
				for _, db := range []*gorm.DB{mainDB, logDB} {
					recorder := &migrationSQLRecorder{}
					require.NoError(t, migrateLogQueryIndexes(db.Session(&gorm.Session{Logger: recorder})))
					assert.Empty(t, recorder.schemaMutations(), "correct log indexes must not be rebuilt on subsequent startups")
				}
				for _, item := range []struct {
					model    any
					expected map[string][]string
				}{
					{&Log{}, map[string][]string{"idx_created_at_id": {"created_at", "id"}, "idx_logs_user_created_at_id": {"user_id", "created_at", "id"}, "idx_user_id_id": {"user_id", "id"}}},
					{&Task{}, map[string][]string{"idx_tasks_submit_time_id": {"submit_time", "id"}, "idx_tasks_user_id_submit_time_id": {"user_id", "submit_time", "id"}}},
					{&Midjourney{}, map[string][]string{"idx_midjourneys_submit_time_id": {"submit_time", "id"}, "idx_midjourneys_user_id_submit_time_id": {"user_id", "submit_time", "id"}}},
					{&SystemTask{}, map[string][]string{"idx_system_tasks_type_id": {"type", "id"}, "idx_system_tasks_type_status_id": {"type", "status", "id"}}},
				} {
					indexes, err := mainDB.Migrator().GetIndexes(item.model)
					require.NoError(t, err)
					actual := map[string][]string{}
					for _, index := range indexes {
						actual[index.Name()] = index.Columns()
					}
					for name, columns := range item.expected {
						if dialect == "postgres" {
							// Check the physical definition independently of GetIndexes,
							// whose PostgreSQL result does not preserve index key order.
							var definition string
							require.NoError(t, mainDB.Raw("SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?", name).Scan(&definition).Error)
							assert.Contains(t, definition, "("+strings.Join(columns, ", ")+")", name)
						} else {
							assert.Equal(t, columns, actual[name], name)
						}
					}
				}
				if upgrade {
					for _, db := range []*gorm.DB{mainDB, logDB} {
						var entry Log
						require.NoError(t, db.First(&entry).Error)
						assert.Equal(t, "preserved log", entry.Content)
					}
					assert.Equal(t, "preserved-task", TaskGetAllTasks(0, 1, SyncTaskQueryParams{})[0].TaskID)
					assert.Equal(t, "preserved-mj", GetAllTasks(0, 1, TaskQueryParams{})[0].MjId)
					latest, err := GetLatestSystemTasks([]string{"preserved"})
					require.NoError(t, err)
					require.Contains(t, latest, "preserved")
					assert.Equal(t, "preserved-system", latest["preserved"].TaskID)
					require.Error(t, mainDB.Create(&SystemTask{TaskID: "preserved-system", Type: "another"}).Error, "task id uniqueness survives migration")
				}
				for _, item := range []struct {
					name string
					db   *gorm.DB
				}{{"shared_log", mainDB}, {"separate_log", logDB}} {
					t.Run(item.name, func(t *testing.T) {
						LOG_DB = item.db
						verifyHistoryLogQueries(t)
					})
				}
				verifyHistoryTaskQueries(t)
			})
		}
	}
}

func verifyHistoryLogQueries(t *testing.T) {
	t.Helper()
	entries := []Log{
		{Id: 30, UserId: 7, CreatedAt: 100, Content: "lower"},
		{Id: 10, UserId: 7, CreatedAt: 200, Content: "upper"},
		{Id: 20, UserId: 7, CreatedAt: 200, Content: "upper-tie"},
		{Id: 40, UserId: 7, CreatedAt: 99, Content: "before"},
		{Id: 50, UserId: 7, CreatedAt: 201, Content: "after"},
		{Id: 60, UserId: 7, CreatedAt: 150, Content: "hidden", HiddenForUser: true},
		{Id: 70, UserId: 8, CreatedAt: 140, Content: "other user"},
	}
	for i := range entries {
		entries[i].Type, entries[i].ModelName, entries[i].TokenName = LogTypeError, "history-model", "history-token"
		entries[i].Username, entries[i].Group, entries[i].RequestId, entries[i].UpstreamRequestId = "owner", "history-group", "request-7", "upstream-7"
	}
	require.NoError(t, LOG_DB.Create(&entries).Error)
	require.NoError(t, LOG_DB.Model(&Log{}).Where("id = ?", 10).Update("hidden_for_user", nil).Error)
	for page, expected := range []string{"upper-tie", "upper", "lower"} {
		logs, total, err := GetUserLogs(7, LogTypeError, 100, 200, "history-model", "history-token", page, 1, "history-group", "request-7", "upstream-7")
		require.NoError(t, err)
		assert.EqualValues(t, 3, total)
		require.Len(t, logs, 1)
		assert.Equal(t, expected, logs[0].Content)
		assert.Equal(t, page+1, logs[0].Id, "personal logs retain their display ids")
	}
	logs, total, err := GetUserLogs(7, LogTypeUnknown, 100, 200, "history-%", "", 3, 1, "", "", "")
	require.NoError(t, err)
	assert.EqualValues(t, 3, total)
	assert.Empty(t, logs)
	logs, total, err = GetAllLogs(LogTypeError, 100, 200, "history-model", "owner", "history-token", 1, 2, 0, "history-group", "request-7", "upstream-7")
	require.NoError(t, err)
	assert.EqualValues(t, 5, total, "admin count includes hidden entries and other users")
	require.Len(t, logs, 2)
	assert.Equal(t, "upper", logs[0].Content)
	assert.Equal(t, "hidden", logs[1].Content)
	indexes, err := LOG_DB.Migrator().GetIndexes(&Log{})
	require.NoError(t, err)
	actual := map[string][]string{}
	for _, index := range indexes {
		actual[index.Name()] = index.Columns()
	}
	for name, columns := range map[string][]string{
		"idx_created_at_id":           {"created_at", "id"},
		"idx_logs_user_created_at_id": {"user_id", "created_at", "id"},
	} {
		if LOG_DB.Dialector.Name() == "postgres" {
			var definition string
			require.NoError(t, LOG_DB.Raw("SELECT indexdef FROM pg_indexes WHERE schemaname = current_schema() AND indexname = ?", name).Scan(&definition).Error)
			assert.Contains(t, definition, "("+strings.Join(columns, ", ")+")", name)
		} else {
			assert.Equal(t, columns, actual[name], name)
		}
	}
}

func verifyHistoryTaskQueries(t *testing.T) {
	t.Helper()
	for _, row := range []struct {
		id        int64
		owner     int
		timestamp int64
	}{
		{30, 7, 100}, {10, 7, 200}, {20, 7, 200}, {40, 7, 99}, {50, 7, 201}, {60, 8, 150},
	} {
		require.NoError(t, DB.Create(&Task{ID: row.id, UserId: row.owner, SubmitTime: row.timestamp, TaskID: fmt.Sprint(row.id), ChannelId: 2, Action: "history", Status: TaskStatusSuccess, Platform: "history", Data: []byte(`{"private":"snapshot"}`)}).Error)
		require.NoError(t, DB.Create(&Midjourney{Id: int(row.id), UserId: row.owner, SubmitTime: row.timestamp, MjId: fmt.Sprint(row.id), ChannelId: 2}).Error)
	}
	params := SyncTaskQueryParams{StartTimestamp: 100, EndTimestamp: 200, Action: "history", Status: TaskStatusSuccess, Platform: "history"}
	mjParams := TaskQueryParams{StartTimestamp: "100", EndTimestamp: "200"}
	for page, expected := range []int64{20, 10, 30} {
		userTasks := TaskGetAllUserTask(7, page, 1, params)
		require.Len(t, userTasks, 1)
		assert.Equal(t, expected, userTasks[0].ID)
		assert.Zero(t, userTasks[0].ChannelId)
		assert.Empty(t, userTasks[0].Data)
		userMJ := GetAllUserTask(7, page, 1, mjParams)
		require.Len(t, userMJ, 1)
		assert.EqualValues(t, expected, userMJ[0].Id)
	}
	assert.EqualValues(t, 3, TaskCountAllUserTask(7, params))
	assert.EqualValues(t, 3, CountAllUserTask(7, mjParams))
	assert.Empty(t, TaskGetAllUserTask(7, 3, 1, params))
	assert.Empty(t, GetAllUserTask(7, 3, 1, mjParams))
	params.UserID = "7"
	adminTasks := TaskGetAllTasks(1, 2, params)
	require.Len(t, adminTasks, 2)
	assert.EqualValues(t, 10, adminTasks[0].ID)
	assert.EqualValues(t, 30, adminTasks[1].ID)
	assert.Equal(t, 2, adminTasks[0].ChannelId)
	assert.Empty(t, adminTasks[0].Data)
	assert.EqualValues(t, 3, TaskCountAllTasks(params))
	mjTasks := GetAllTasks(1, 2, mjParams)
	require.Len(t, mjTasks, 2)
	assert.Equal(t, 10, mjTasks[0].Id)
	assert.Equal(t, 60, mjTasks[1].Id)
	assert.EqualValues(t, 4, CountAllTasks(mjParams))
}
