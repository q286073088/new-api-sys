package model

import (
	"context"
	"os"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestSystemTaskHistoryDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var dialector gorm.Dialector
			switch dialect {
			case "sqlite":
				dialector = sqlite.Open(":memory:")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				dialector = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				dialector = postgres.Open(dsn)
			}
			db, err := gorm.Open(dialector, &gorm.Config{PrepareStmt: dialect != "postgres", NamingStrategy: schema.NamingStrategy{TablePrefix: "history_test_"}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			previousDB, previousLogDB := DB, LOG_DB
			previousMainType, previousLogType := common.MainDatabaseType(), common.LogDatabaseType()
			DB, LOG_DB = db, db
			common.SetDatabaseTypes(common.DatabaseType(dialect), common.DatabaseType(dialect))
			initCol()
			t.Cleanup(func() {
				DB, LOG_DB = previousDB, previousLogDB
				common.SetDatabaseTypes(previousMainType, previousLogType)
				initCol()
				require.NoError(t, db.Migrator().DropTable(&SystemTask{}, &Option{}, &Channel{}, &Ability{}, &User{}, "logs"))
				require.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&SystemTask{}, &Option{}, &Channel{}, &Ability{}, &User{}))
			require.NoError(t, db.Table("logs").AutoMigrate(&Log{}))
			var version string
			versionQuery := "SELECT version()"
			if dialect == "sqlite" {
				versionQuery = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Logf("database version: %s", version)

			wecomURL := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=wecom-test-key"
			dingtalkURL := "https://oapi.dingtalk.com/robot/send?access_token=dingtalk-test-token"
			enabled := true
			secret := "SECtest-signing-secret"
			saved, err := SaveBusinessReportNotificationConfig(BusinessReportNotificationPatch{
				WeComEnabled: &enabled, WeComWebhook: &wecomURL,
				DingTalkEnabled: &enabled, DingTalkWebhook: &dingtalkURL, DingTalkSecret: &secret,
			})
			require.NoError(t, err)
			assert.True(t, saved.Masked()["wecom_webhook_configured"])
			assert.True(t, saved.Masked()["dingtalk_secret_configured"])
			updated, err := SaveBusinessReportNotificationConfig(BusinessReportNotificationPatch{WeComEnabled: &enabled})
			require.NoError(t, err)
			assert.Equal(t, wecomURL, updated.WeComWebhook, "omitted credentials remain configured")
			assert.Equal(t, secret, updated.DingTalkSecret)
			invalidURL := "https://example.org/cgi-bin/webhook/send?key=secret"
			_, err = SaveBusinessReportNotificationConfig(BusinessReportNotificationPatch{WeComWebhook: &invalidURL})
			require.Error(t, err, "custom hosts must not be accepted as robot destinations")
			persisted, err := GetBusinessReportNotificationConfig()
			require.NoError(t, err)
			assert.Equal(t, wecomURL, persisted.WeComWebhook, "invalid updates roll back the transaction")
			summary, err := common.Marshal(persisted.Masked())
			require.NoError(t, err)
			assert.NotContains(t, string(summary), "wecom-test-key", "API summaries must never expose webhook tokens")

			alertURL := "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=separate-alert-key"
			alertConfig, err := SaveChannelAlertNotificationConfig(ChannelAlertNotificationPatch{WeComEnabled: &enabled, WeComWebhook: &alertURL})
			require.NoError(t, err)
			assert.True(t, alertConfig.Masked()["wecom_webhook_configured"])
			alertConfig, err = SaveChannelAlertNotificationConfig(ChannelAlertNotificationPatch{WeComEnabled: &enabled})
			require.NoError(t, err)
			assert.Equal(t, alertURL, alertConfig.WeComWebhook, "omitted alert credentials are preserved")
			_, err = SaveChannelAlertNotificationConfig(ChannelAlertNotificationPatch{WeComWebhook: &invalidURL})
			require.Error(t, err)
			alertConfig, err = GetChannelAlertNotificationConfig()
			require.NoError(t, err)
			assert.Equal(t, alertURL, alertConfig.WeComWebhook)
			summary, err = common.Marshal(alertConfig.Masked())
			require.NoError(t, err)
			assert.NotContains(t, string(summary), "separate-alert-key")
			emptyURL := ""
			alertConfig, err = SaveChannelAlertNotificationConfig(ChannelAlertNotificationPatch{WeComWebhook: &emptyURL})
			require.NoError(t, err)
			assert.False(t, alertConfig.Masked()["wecom_webhook_configured"])
			weeklyConfig, err := GetBusinessReportNotificationConfig()
			require.NoError(t, err)
			assert.Equal(t, wecomURL, weeklyConfig.WeComWebhook, "clearing alert settings never changes weekly reports")

			logs := []Log{
				{UserId: 1, Type: LogTypeConsume, Quota: 900, CreatedAt: 100},
				{UserId: 1, Type: LogTypeRefund, Quota: -100, CreatedAt: 110},
				{UserId: 2, Type: LogTypeConsume, Quota: 1200, CreatedAt: 120, ModelName: "image-task"},
				{UserId: 2, Type: LogTypeRefund, Quota: 100, CreatedAt: 130},
				{UserId: 3, Type: LogTypeConsume, Quota: 1000, CreatedAt: 140, ModelName: "video-task"},
				{UserId: 4, Type: LogTypeConsume, Quota: 700, CreatedAt: 150},
				{UserId: 5, Type: LogTypeConsume, Quota: 500, CreatedAt: 160},
				{UserId: 6, Type: LogTypeConsume, Quota: 9000, CreatedAt: 99},
				{UserId: 7, Type: LogTypeConsume, Quota: 9000, CreatedAt: 200},
				{UserId: 8, Type: LogTypeTopup, Quota: 9000, CreatedAt: 150},
			}
			require.NoError(t, db.Table("logs").Create(&logs).Error)
			spend, err := QueryUserSpendAggregates(context.Background(), 100, 200, 500)
			require.NoError(t, err)
			assert.Equal(t, []UserSpendAggregate{{UserID: 2, Quota: 1100}, {UserID: 3, Quota: 1000}, {UserID: 1, Quota: 800}}, spend,
				"only the three highest settled net spenders within the window are returned")
			spend, err = QueryUserSpendAggregates(context.Background(), 100, 200, 1100)
			require.NoError(t, err)
			assert.Empty(t, spend, "spend equal to the threshold does not alert")

			autoBan := 1
			guardedChannel := Channel{Id: 75, Name: "guarded", Status: common.ChannelStatusEnabled, Key: "fixture-key", AutoBan: &autoBan}
			require.NoError(t, db.Create(&guardedChannel).Error)
			states, err := LoadChannelAlertDisableStates(context.Background(), []int{75})
			require.NoError(t, err)
			require.Contains(t, states, 75)
			assert.False(t, AutoDisableChannelForAlert(context.Background(), states[75], "", "errors", func() bool { return false }),
				"incomplete monitor samples cannot change channel state")
			reloaded, err := GetChannelById(75, true)
			require.NoError(t, err)
			assert.Equal(t, common.ChannelStatusEnabled, reloaded.Status)
			assert.True(t, AutoDisableChannelForAlert(context.Background(), states[75], "", "errors", func() bool { return true }))
			reloaded, err = GetChannelById(75, true)
			require.NoError(t, err)
			assert.Equal(t, common.ChannelStatusAutoDisabled, reloaded.Status)
			require.NoError(t, db.Model(&Channel{}).Where("id = ?", 75).Update("status", common.ChannelStatusManuallyDisabled).Error)
			assert.False(t, AutoDisableChannelForAlert(context.Background(), states[75], "", "errors", func() bool { return true }))
			assert.False(t, UpdateChannelStatus(75, "", common.ChannelStatusAutoDisabled, "errors"), "manual disabling is never overwritten")
			require.NoError(t, db.Where("id = ?", 75).Delete(&Channel{}).Error)
			multiChannel := Channel{Id: 76, Name: "multi-key", Status: common.ChannelStatusEnabled, Key: "failed-key\nhealthy-key\nmanual-key", AutoBan: &autoBan,
				ChannelInfo: ChannelInfo{IsMultiKey: true, MultiKeySize: 3, MultiKeyStatusList: map[int]int{2: common.ChannelStatusManuallyDisabled}}}
			require.NoError(t, db.Create(&multiChannel).Error)
			states, err = LoadChannelAlertDisableStates(context.Background(), []int{76})
			require.NoError(t, err)
			assert.True(t, AutoDisableChannelForAlert(context.Background(), states[76], "failed-key", "errors", func() bool { return true }))
			reloaded, err = GetChannelById(76, true)
			require.NoError(t, err)
			assert.Equal(t, common.ChannelStatusEnabled, reloaded.Status, "healthy keys keep the multi-key channel available")
			assert.Equal(t, common.ChannelStatusAutoDisabled, reloaded.ChannelInfo.MultiKeyStatusList[0])
			assert.Equal(t, common.ChannelStatusManuallyDisabled, reloaded.ChannelInfo.MultiKeyStatusList[2])
			assert.False(t, UpdateChannelStatus(76, "manual-key", common.ChannelStatusAutoDisabled, "errors"))
			require.NoError(t, db.Where("id = ?", 76).Delete(&Channel{}).Error)

			tasks := []SystemTask{
				{TaskID: "model-failed-old", Type: SystemTaskTypeModelUpdate, Status: SystemTaskStatusFailed},
				{TaskID: "model-success", Type: SystemTaskTypeModelUpdate, Status: SystemTaskStatusSucceeded},
				{TaskID: "channel-failed", Type: SystemTaskTypeChannelTest, Status: SystemTaskStatusFailed},
				{TaskID: "model-failed-recent", Type: SystemTaskTypeModelUpdate, Status: SystemTaskStatusFailed},
				{TaskID: "model-latest", Type: SystemTaskTypeModelUpdate, Status: SystemTaskStatusSucceeded},
				{TaskID: "channel-pending", Type: SystemTaskTypeChannelTest, Status: SystemTaskStatusPending},
				{TaskID: "channel-running", Type: SystemTaskTypeChannelTest, Status: SystemTaskStatusRunning},
				{TaskID: "log-only-history", Type: SystemTaskTypeLogCleanup, Status: SystemTaskStatusSucceeded},
			}
			require.NoError(t, db.Create(&tasks).Error)
			filter := SystemTaskFilter{Scope: "history", Type: SystemTaskTypeModelUpdate, Status: SystemTaskStatusFailed}
			page, total, err := ListSystemTasks(filter, 1, 1)
			require.NoError(t, err)
			assert.EqualValues(t, 2, total)
			require.Len(t, page, 1)
			assert.Equal(t, "model-failed-old", page[0].TaskID)
			page, total, err = ListSystemTasks(filter, 2, 1)
			require.NoError(t, err)
			assert.EqualValues(t, 2, total)
			assert.Empty(t, page)

			page, total, err = ListSystemTasks(SystemTaskFilter{Scope: "history", ExcludeType: SystemTaskTypeModelUpdate}, 0, 20)
			require.NoError(t, err)
			assert.EqualValues(t, 2, total, "exclude_type hides only the requested type")
			excludedIDs := make([]string, 0, len(page))
			for _, task := range page {
				excludedIDs = append(excludedIDs, task.TaskID)
			}
			assert.ElementsMatch(t, []string{"channel-failed", "log-only-history"}, excludedIDs)

			page, total, err = ListSystemTasks(SystemTaskFilter{Scope: "history", Type: SystemTaskTypeChannelTest, ExcludeType: SystemTaskTypeChannelTest}, 0, 20)
			require.NoError(t, err)
			assert.EqualValues(t, 1, total, "type wins over exclude_type so a type stays addressable")
			require.Len(t, page, 1)
			assert.Equal(t, "channel-failed", page[0].TaskID)

			active, total, err := ListSystemTasks(SystemTaskFilter{Scope: "active"}, 0, 20)
			require.NoError(t, err)
			assert.EqualValues(t, 2, total)
			require.Len(t, active, 2)
			assert.Equal(t, "channel-running", active[0].TaskID)
			assert.Equal(t, "channel-pending", active[1].TaskID)

			deleted, err := DeleteSystemTaskHistory(filter)
			require.NoError(t, err)
			assert.EqualValues(t, 2, deleted)
			_, total, err = ListSystemTasks(SystemTaskFilter{Scope: "history"}, 0, 20)
			require.NoError(t, err)
			assert.EqualValues(t, 4, total, "other types and statuses are untouched")

			deleted, err = DeleteSystemTaskHistory(SystemTaskFilter{Scope: "active", Status: SystemTaskStatusRunning})
			require.NoError(t, err)
			assert.Zero(t, deleted, "caller cannot override the terminal-status restriction")
			deleted, err = DeleteSystemTaskHistory(SystemTaskFilter{})
			require.NoError(t, err)
			assert.EqualValues(t, 2, deleted)
			remaining, total, err := ListSystemTasks(SystemTaskFilter{}, 0, 100)
			require.NoError(t, err)
			assert.EqualValues(t, 4, total)
			var remainingIDs []string
			for _, task := range remaining {
				remainingIDs = append(remainingIDs, task.TaskID)
			}
			assert.ElementsMatch(t, []string{"model-latest", "channel-pending", "channel-running", "log-only-history"}, remainingIDs)
			latest, err := GetLatestSystemTasks([]string{SystemTaskTypeModelUpdate, SystemTaskTypeChannelTest, SystemTaskTypeLogCleanup, SystemTaskTypeModelUpdate, "missing"})
			require.NoError(t, err)
			require.Len(t, latest, 3)
			assert.Equal(t, "model-latest", latest[SystemTaskTypeModelUpdate].TaskID)
			assert.Equal(t, "channel-running", latest[SystemTaskTypeChannelTest].TaskID)
			assert.Equal(t, "log-only-history", latest[SystemTaskTypeLogCleanup].TaskID)
			pending, err := FindEarliestPendingSystemTasks([]string{SystemTaskTypeChannelTest, SystemTaskTypeChannelTest, SystemTaskTypeModelUpdate, "missing"})
			require.NoError(t, err)
			require.Len(t, pending, 1)
			assert.Equal(t, "channel-pending", pending[SystemTaskTypeChannelTest].TaskID)
			emptyLatest, err := GetLatestSystemTasks(nil)
			require.NoError(t, err)
			assert.Empty(t, emptyLatest)
			emptyPending, err := FindEarliestPendingSystemTasks(nil)
			require.NoError(t, err)
			assert.Empty(t, emptyPending)
			boundaryTasks := []SystemTask{
				{TaskID: "boundary-first", Type: "boundary", Status: SystemTaskStatusPending},
				{TaskID: "boundary-finished", Type: "boundary", Status: SystemTaskStatusSucceeded},
				{TaskID: "boundary-second", Type: "boundary", Status: SystemTaskStatusPending},
				{TaskID: "boundary-latest", Type: "boundary", Status: SystemTaskStatusRunning},
				{TaskID: "finished-only", Type: "finished", Status: SystemTaskStatusSucceeded},
			}
			require.NoError(t, db.Create(&boundaryTasks).Error)
			latest, err = GetLatestSystemTasks([]string{"boundary"})
			require.NoError(t, err)
			require.Len(t, latest, 1)
			assert.Equal(t, "boundary-latest", latest["boundary"].TaskID)
			pending, err = FindEarliestPendingSystemTasks([]string{"boundary", "finished", "missing", "boundary"})
			require.NoError(t, err)
			require.Len(t, pending, 1)
			assert.Equal(t, "boundary-first", pending["boundary"].TaskID)
			pending, err = FindEarliestPendingSystemTasks([]string{"finished"})
			require.NoError(t, err)
			assert.Empty(t, pending)
			require.NoError(t, db.Where("type IN ?", []string{"boundary", "finished"}).Delete(&SystemTask{}).Error)
			deleted, err = DeleteSystemTaskHistory(SystemTaskFilter{})
			require.NoError(t, err)
			assert.Zero(t, deleted, "repeated cleanup preserves the scheduler's latest runs")

			channel := Channel{Id: 41, Name: "alert-channel"}
			require.NoError(t, db.Create(&channel).Error)
			names, err := GetChannelNameMap([]int{41, 999})
			require.NoError(t, err)
			assert.Equal(t, "alert-channel", names[41], "missing ids are simply absent")
			assert.NotContains(t, names, 999)
			empty, err := GetChannelNameMap(nil)
			require.NoError(t, err)
			assert.Empty(t, empty)
			require.NoError(t, db.Where("id = ?", 41).Delete(&Channel{}).Error)

			oldRun := SystemTask{TaskID: "latency-old", Type: SystemTaskTypeChannelLatency, Status: SystemTaskStatusSucceeded, UpdatedAt: 1000}
			recentRun := SystemTask{TaskID: "latency-recent", Type: SystemTaskTypeChannelLatency, Status: SystemTaskStatusSucceeded, UpdatedAt: 5000}
			activeRun := SystemTask{TaskID: "latency-active", Type: SystemTaskTypeChannelLatency, Status: SystemTaskStatusRunning, UpdatedAt: 1000}
			require.NoError(t, db.Create(&[]SystemTask{oldRun, recentRun, activeRun}).Error)
			deleted, err = DeleteSystemTaskHistoryBefore(SystemTaskTypeChannelLatency, 2000)
			require.NoError(t, err)
			assert.EqualValues(t, 1, deleted, "only expired finished runs of the requested type are pruned")
			var prunedRuns []SystemTask
			require.NoError(t, db.Where("type = ?", SystemTaskTypeChannelLatency).Order("id").Find(&prunedRuns).Error)
			require.Len(t, prunedRuns, 2)
			assert.Equal(t, "latency-recent", prunedRuns[0].TaskID)
			assert.Equal(t, "latency-active", prunedRuns[1].TaskID)
			deleted, err = DeleteSystemTaskHistoryBefore(SystemTaskTypeChannelLatency, 2000)
			require.NoError(t, err)
			assert.Zero(t, deleted, "pruning is idempotent")
			deleted, err = DeleteSystemTaskHistory(SystemTaskFilter{ExcludeType: SystemTaskTypeChannelLatency})
			require.NoError(t, err)
			assert.Zero(t, deleted, "cleanup skips the excluded type the panel owns")
			require.NoError(t, db.Where("type = ?", SystemTaskTypeChannelLatency).Delete(&SystemTask{}).Error)
		})
	}
}

func TestChannelAlertSpendQueryClickHouse(t *testing.T) {
	if os.Getenv("TEST_CLICKHOUSE_DSN") == "" {
		t.Skip("set TEST_CLICKHOUSE_DSN to an empty disposable ClickHouse database")
	}
	db, kind, err := chooseDB("TEST_CLICKHOUSE_DSN", true)
	require.NoError(t, err)
	require.Equal(t, common.DatabaseTypeClickHouse, kind)
	var tables []string
	require.NoError(t, db.Raw("SHOW TABLES").Scan(&tables).Error)
	require.Empty(t, tables, "ClickHouse tests require an empty disposable database")
	previousLogDB, previousLogType := LOG_DB, common.LogDatabaseType()
	LOG_DB = db
	common.SetLogDatabaseType(kind)
	initCol()
	t.Cleanup(func() {
		assert.NoError(t, db.Exec("DROP TABLE IF EXISTS logs").Error)
		sqlDB, err := db.DB()
		if assert.NoError(t, err) {
			assert.NoError(t, sqlDB.Close())
		}
		LOG_DB = previousLogDB
		common.SetLogDatabaseType(previousLogType)
		initCol()
	})
	var version string
	require.NoError(t, db.Raw("SELECT version()").Scan(&version).Error)
	t.Logf("ClickHouse %s", version)
	require.NoError(t, migrateClickHouseLogDB())
	logs := []Log{
		{UserId: 11, Type: LogTypeConsume, Quota: 1200, CreatedAt: 120},
		{UserId: 11, Type: LogTypeRefund, Quota: -200, CreatedAt: 130},
		{UserId: 12, Type: LogTypeConsume, Quota: 900, CreatedAt: 140},
		{UserId: 13, Type: LogTypeConsume, Quota: 1000, CreatedAt: 150},
		{UserId: 14, Type: LogTypeConsume, Quota: 700, CreatedAt: 160},
	}
	for i := range logs {
		require.NoError(t, createLog(&logs[i]))
	}
	results, err := QueryUserSpendAggregates(context.Background(), 100, 200, 500)
	require.NoError(t, err)
	assert.Equal(t, []UserSpendAggregate{{UserID: 11, Quota: 1000}, {UserID: 13, Quota: 1000}, {UserID: 12, Quota: 900}}, results)
}

type testSystemTaskPayload struct {
	TargetTimestamp int64 `json:"target_timestamp"`
	BatchSize       int   `json:"batch_size"`
}

type testSystemTaskState struct {
	Total     int64 `json:"total"`
	Processed int64 `json:"processed"`
	Progress  int   `json:"progress"`
	Remaining int64 `json:"remaining"`
}

func createLegacyPendingSystemTask(t *testing.T, taskType string) *SystemTask {
	t.Helper()
	taskID, err := GenerateSystemTaskID()
	require.NoError(t, err)
	task := &SystemTask{
		TaskID: taskID,
		Type:   taskType,
		Status: SystemTaskStatusPending,
	}
	require.NoError(t, DB.Create(task).Error)
	return task
}

func TestSystemTaskCreateAndActiveLifecycle(t *testing.T) {
	truncateTables(t)

	payload := testSystemTaskPayload{TargetTimestamp: 1000, BatchSize: 100}
	state := testSystemTaskState{}
	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, payload, state)
	require.NoError(t, err)
	require.NotNil(t, task.ActiveKey)
	assert.Equal(t, SystemTaskTypeLogCleanup, *task.ActiveKey)

	var decodedPayload testSystemTaskPayload
	require.NoError(t, task.DecodePayload(&decodedPayload))
	assert.Equal(t, payload, decodedPayload)

	activeTask, err := GetActiveSystemTask(SystemTaskTypeLogCleanup)
	require.NoError(t, err)
	require.NotNil(t, activeTask)
	assert.Equal(t, task.TaskID, activeTask.TaskID)

	runnerID := "runner-a"
	claimedTask, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	err = FinishSystemTask(claimedTask.TaskID, runnerID, SystemTaskStatusSucceeded, map[string]int64{"deleted_count": 0}, "")
	require.NoError(t, err)

	finishedTask, err := GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, finishedTask)
	assert.Nil(t, finishedTask.ActiveKey)

	activeTask, err = GetActiveSystemTask(SystemTaskTypeLogCleanup)
	require.NoError(t, err)
	require.Nil(t, activeTask)

	_, err = CreateSystemTask(SystemTaskTypeLogCleanup, payload, state)
	require.NoError(t, err)
}

func TestSystemTaskActiveKeyPreventsDuplicateActiveRun(t *testing.T) {
	truncateTables(t)

	payload := testSystemTaskPayload{TargetTimestamp: 1000, BatchSize: 100}
	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, payload, testSystemTaskState{})
	require.NoError(t, err)
	_, err = CreateSystemTask(SystemTaskTypeLogCleanup, payload, testSystemTaskState{})
	require.Error(t, err)

	activeTask, err := GetActiveSystemTask(SystemTaskTypeLogCleanup)
	require.NoError(t, err)
	require.NotNil(t, activeTask)
	assert.Equal(t, task.TaskID, activeTask.TaskID)
}

func TestSystemTaskLockPreventsConcurrentClaim(t *testing.T) {
	truncateTables(t)

	payload := testSystemTaskPayload{TargetTimestamp: 1000, BatchSize: 100}
	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, payload, testSystemTaskState{})
	require.NoError(t, err)
	secondTask := createLegacyPendingSystemTask(t, SystemTaskTypeLogCleanup)

	claimedTask, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	_, claimed, err = ClaimSystemTask(secondTask.ID, SystemTaskTypeLogCleanup, "runner-b", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.False(t, claimed)

	assert.Equal(t, "runner-a", claimedTask.LockedBy)

	reloadedSecond, err := GetSystemTaskByTaskID(secondTask.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloadedSecond)
	assert.Equal(t, SystemTaskStatusPending, reloadedSecond.Status)
}

func TestExpiredSystemTaskLockFailsOldRunAndClaimsLegacyPendingRun(t *testing.T) {
	truncateTables(t)

	first, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)
	_, claimed, err := ClaimSystemTask(first.ID, SystemTaskTypeLogCleanup, "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	require.NoError(t, DB.Model(&SystemTaskLock{}).
		Where("task_id = ?", first.TaskID).
		Update("locked_until", common.GetTimestamp()-1).Error)

	second := createLegacyPendingSystemTask(t, SystemTaskTypeLogCleanup)
	claimedTask, claimed, err := ClaimSystemTask(second.ID, SystemTaskTypeLogCleanup, "runner-b", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	assert.Equal(t, second.TaskID, claimedTask.TaskID)
	assert.Equal(t, "runner-b", claimedTask.LockedBy)

	reloadedFirst, err := GetSystemTaskByTaskID(first.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloadedFirst)
	assert.Equal(t, SystemTaskStatusFailed, reloadedFirst.Status)
	assert.Equal(t, "task lease expired", reloadedFirst.Error)
	assert.Nil(t, reloadedFirst.ActiveKey)
}

func TestExpireStaleSystemTaskLockFailsOldRunAndAllowsNewRun(t *testing.T) {
	truncateTables(t)

	first, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)
	_, claimed, err := ClaimSystemTask(first.ID, SystemTaskTypeLogCleanup, "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	require.NoError(t, DB.Model(&SystemTaskLock{}).
		Where("task_id = ?", first.TaskID).
		Update("locked_until", common.GetTimestamp()-1).Error)

	require.NoError(t, ExpireStaleSystemTaskLocks(common.GetTimestamp()))

	reloadedFirst, err := GetSystemTaskByTaskID(first.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloadedFirst)
	assert.Equal(t, SystemTaskStatusFailed, reloadedFirst.Status)
	assert.Equal(t, "task lease expired", reloadedFirst.Error)
	assert.Nil(t, reloadedFirst.ActiveKey)

	var lockCount int64
	require.NoError(t, DB.Model(&SystemTaskLock{}).Where("task_id = ?", first.TaskID).Count(&lockCount).Error)
	assert.Equal(t, int64(0), lockCount)

	second, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)
	require.NotEqual(t, first.TaskID, second.TaskID)
}

func TestFindEarliestPendingSystemTasks(t *testing.T) {
	truncateTables(t)

	empty, err := FindEarliestPendingSystemTasks(nil)
	require.NoError(t, err)
	assert.Empty(t, empty)

	firstA, err := CreateSystemTask("type_a", nil, nil)
	require.NoError(t, err)
	ignoredB, err := CreateSystemTask("type_b", nil, nil)
	require.NoError(t, err)
	_, claimed, err := ClaimSystemTask(ignoredB.ID, "type_b", "runner-b", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, FinishSystemTask(ignoredB.TaskID, "runner-b", SystemTaskStatusFailed, nil, "failed"))
	firstB, err := CreateSystemTask("type_b", nil, nil)
	require.NoError(t, err)
	ignoredC, err := CreateSystemTask("type_c", nil, nil)
	require.NoError(t, err)
	_, claimed, err = ClaimSystemTask(ignoredC.ID, "type_c", "runner-c", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, FinishSystemTask(ignoredC.TaskID, "runner-c", SystemTaskStatusFailed, nil, "failed"))

	tasks, err := FindEarliestPendingSystemTasks([]string{"type_a", "type_b", "type_c", "missing"})
	require.NoError(t, err)
	require.Len(t, tasks, 2)
	assert.Equal(t, firstA.TaskID, tasks["type_a"].TaskID)
	assert.Equal(t, firstB.TaskID, tasks["type_b"].TaskID)
	assert.Nil(t, tasks["type_c"])
	assert.Nil(t, tasks["missing"])
}

func TestGetLatestSystemTask(t *testing.T) {
	truncateTables(t)

	latest, err := GetLatestSystemTask(SystemTaskTypeChannelTest)
	require.NoError(t, err)
	require.Nil(t, latest)

	first, err := CreateSystemTask(SystemTaskTypeChannelTest, nil, nil)
	require.NoError(t, err)

	runnerID := "runner-a"
	_, claimed, err := ClaimSystemTask(first.ID, SystemTaskTypeChannelTest, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, FinishSystemTask(first.TaskID, runnerID, SystemTaskStatusSucceeded, nil, ""))

	second, err := CreateSystemTask(SystemTaskTypeChannelTest, nil, nil)
	require.NoError(t, err)

	latest, err = GetLatestSystemTask(SystemTaskTypeChannelTest)
	require.NoError(t, err)
	require.NotNil(t, latest)
	assert.Equal(t, second.TaskID, latest.TaskID)
}

func TestGetLatestSystemTasks(t *testing.T) {
	truncateTables(t)

	empty, err := GetLatestSystemTasks(nil)
	require.NoError(t, err)
	assert.Empty(t, empty)

	firstA, err := CreateSystemTask("type_a", nil, nil)
	require.NoError(t, err)
	firstB, err := CreateSystemTask("type_b", nil, nil)
	require.NoError(t, err)
	_, claimed, err := ClaimSystemTask(firstA.ID, "type_a", "runner-a", common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)
	require.NoError(t, FinishSystemTask(firstA.TaskID, "runner-a", SystemTaskStatusSucceeded, nil, ""))
	secondA, err := CreateSystemTask("type_a", nil, nil)
	require.NoError(t, err)

	tasks, err := GetLatestSystemTasks([]string{"type_a", "type_b", "missing"})
	require.NoError(t, err)
	require.Len(t, tasks, 2)
	assert.NotEqual(t, firstA.TaskID, tasks["type_a"].TaskID)
	assert.Equal(t, secondA.TaskID, tasks["type_a"].TaskID)
	assert.Equal(t, firstB.TaskID, tasks["type_b"].TaskID)
	assert.Nil(t, tasks["missing"])
}

func TestRenewSystemTaskLock(t *testing.T) {
	truncateTables(t)

	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)

	runnerID := "runner-a"
	_, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	newLockUntil := common.GetTimestamp() + 600
	require.NoError(t, RenewSystemTaskLock(task.TaskID, runnerID, newLockUntil))
	// Renewing with the same expiry is a no-op in MySQL, but the lease remains
	// valid and must not be reported as lost.
	require.NoError(t, RenewSystemTaskLock(task.TaskID, runnerID, newLockUntil))

	var lock SystemTaskLock
	require.NoError(t, DB.Where("task_id = ?", task.TaskID).First(&lock).Error)
	assert.Equal(t, newLockUntil, lock.LockedUntil)

	// A different runner cannot renew a lease it does not hold.
	assert.ErrorIs(t, RenewSystemTaskLock(task.TaskID, "runner-b", common.GetTimestamp()+600), ErrSystemTaskLockLost)

	// After the task finishes it is no longer running, so renew fails.
	require.NoError(t, FinishSystemTask(task.TaskID, runnerID, SystemTaskStatusSucceeded, nil, ""))
	assert.ErrorIs(t, RenewSystemTaskLock(task.TaskID, runnerID, common.GetTimestamp()+600), ErrSystemTaskLockLost)
}

func TestFinishSystemTaskRetainsExecutor(t *testing.T) {
	truncateTables(t)

	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)

	runnerID := "node-1-abc123"
	_, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	require.NoError(t, FinishSystemTask(task.TaskID, runnerID, SystemTaskStatusSucceeded, nil, ""))

	reloaded, err := GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	assert.Equal(t, SystemTaskStatusSucceeded, reloaded.Status)
	assert.Equal(t, runnerID, reloaded.LockedBy, "executor-of-record must be retained for history")

	var lockCount int64
	require.NoError(t, DB.Model(&SystemTaskLock{}).Where("task_id = ?", task.TaskID).Count(&lockCount).Error)
	assert.Equal(t, int64(0), lockCount)
}

func TestSystemTaskUpdatesRequireCurrentLock(t *testing.T) {
	truncateTables(t)

	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)

	runnerID := "runner-a"
	_, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	require.NoError(t, DB.Model(&SystemTaskLock{}).
		Where("task_id = ?", task.TaskID).
		Updates(map[string]any{"locked_by": "runner-b"}).Error)

	assert.ErrorIs(t, UpdateSystemTaskState(task.TaskID, runnerID, testSystemTaskState{Progress: 10}), ErrSystemTaskLockLost)
	assert.ErrorIs(t, FinishSystemTask(task.TaskID, runnerID, SystemTaskStatusSucceeded, nil, ""), ErrSystemTaskLockLost)
}

func TestSystemTaskUpdatesRequireUnexpiredLock(t *testing.T) {
	truncateTables(t)

	task, err := CreateSystemTask(SystemTaskTypeLogCleanup, nil, nil)
	require.NoError(t, err)

	runnerID := "runner-a"
	_, claimed, err := ClaimSystemTask(task.ID, SystemTaskTypeLogCleanup, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	require.NoError(t, DB.Model(&SystemTaskLock{}).
		Where("task_id = ?", task.TaskID).
		Update("locked_until", common.GetTimestamp()-1).Error)

	assert.ErrorIs(t, UpdateSystemTaskState(task.TaskID, runnerID, testSystemTaskState{Progress: 10}), ErrSystemTaskLockLost)
	assert.ErrorIs(t, FinishSystemTask(task.TaskID, runnerID, SystemTaskStatusSucceeded, nil, ""), ErrSystemTaskLockLost)

	reloaded, err := GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, reloaded)
	assert.Equal(t, SystemTaskStatusRunning, reloaded.Status)
	assert.Empty(t, reloaded.State)
}

func TestUpdateSystemTaskStateIdenticalPayloadDoesNotLoseLock(t *testing.T) {
	// SQLite reports matched rows for unchanged UPDATEs, so this case passed
	// even before the fix. The MySQL regression is covered by
	// TestUpdateSystemTaskStateIdenticalPayloadDoesNotLoseLockConfiguredDatabases.
	truncateTables(t)
	runUpdateSystemTaskStateIdenticalPayloadKeepsLock(t, SystemTaskTypeLogCleanup)
}

func runUpdateSystemTaskStateIdenticalPayloadKeepsLock(t *testing.T, taskType string) {
	t.Helper()
	// Two persists in the same second so MySQL's unchanged-row UPDATE returns 0.

	task, err := CreateSystemTask(taskType, nil, nil)
	require.NoError(t, err)

	runnerID := "runner-a"
	_, claimed, err := ClaimSystemTask(task.ID, taskType, runnerID, common.GetTimestamp()+60)
	require.NoError(t, err)
	require.True(t, claimed)

	state := testSystemTaskState{Total: 10, Processed: 10, Progress: 100, Remaining: 0}
	require.NoError(t, UpdateSystemTaskState(task.TaskID, runnerID, state))
	require.NoError(t, UpdateSystemTaskState(task.TaskID, runnerID, state), "identical state persist must not be treated as lock loss")

	require.NoError(t, FinishSystemTask(task.TaskID, runnerID, SystemTaskStatusSucceeded, map[string]int64{"deleted_count": 10}, ""))
	finished, err := GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, finished)
	assert.Equal(t, SystemTaskStatusSucceeded, finished.Status)
}
