package controller

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tidwall/gjson"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func qualityFixture(t *testing.T, external bool) (*gorm.DB, model.QualityTarget) {
	t.Helper()
	oldDB, oldLog := model.DB, model.LOG_DB
	oldMain, oldLogType := common.MainDatabaseType(), common.LogDatabaseType()
	oldRedis, oldMemory := common.RedisEnabled, common.MemoryCacheEnabled
	common.RedisEnabled, common.MemoryCacheEnabled = false, false
	dialect := common.DatabaseTypeSQLite
	var driver gorm.Dialector = sqlite.Open(filepath.Join(t.TempDir(), "quality.db") + "?_pragma=busy_timeout(30000)&_txlock=immediate")
	if external {
		switch os.Getenv("QUALITY_DB_DIALECT") {
		case "mysql":
			driver = mysql.Open(os.Getenv("QUALITY_DB_DSN"))
			dialect = common.DatabaseTypeMySQL
		case "postgres":
			driver = postgres.Open(os.Getenv("QUALITY_DB_DSN"))
			dialect = common.DatabaseTypePostgreSQL
		}
	}
	db, err := gorm.Open(driver, &gorm.Config{})
	require.NoError(t, err)
	common.SetDatabaseTypes(dialect, dialect)
	model.DB, model.LOG_DB = db, db
	t.Setenv("LOG_SQL_DSN", "")
	require.NoError(t, model.InitLogDB())
	schema := []any{&model.User{}, &model.Token{}, &model.Channel{}, &model.Ability{}, &model.Option{}, &model.SystemTask{}, &model.SystemTaskLock{}, &model.QualityTest{}, &model.QualityResult{}, &model.Log{}, &model.UserSubscription{}}
	require.NoError(t, db.AutoMigrate(schema...))
	sqlDB, err := db.DB()
	require.NoError(t, err)
	if dialect == common.DatabaseTypeSQLite {
		sqlDB.SetMaxOpenConns(1)
	}
	oldUsable, oldRatios, oldAuto := setting.UserUsableGroups2JSONString(), ratio_setting.GroupRatio2JSONString(), setting.AutoGroups2JsonString()
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","vip":"VIP","auto":"Auto"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":1}`))
	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`[]`))
	t.Cleanup(func() {
		model.DB, model.LOG_DB = oldDB, oldLog
		common.SetDatabaseTypes(oldMain, oldLogType)
		common.RedisEnabled, common.MemoryCacheEnabled = oldRedis, oldMemory
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldUsable))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(oldAuto))
		require.NoError(t, sqlDB.Close())
	})
	user := model.User{Username: "quality-admin-" + common.GetRandomString(8), Role: common.RoleRootUser, Status: common.UserStatusEnabled, Group: "default", Quota: 10000000, AffCode: common.GetRandomString(8)}
	require.NoError(t, db.Create(&user).Error)
	token := model.Token{UserId: user.Id, Key: common.GetRandomString(48), Name: "quality-key", Status: common.TokenStatusEnabled, ExpiredTime: -1, Group: "auto", UnlimitedQuota: true}
	require.NoError(t, token.SetAutoGroups([]string{"default", "vip"}))
	require.NoError(t, db.Create(&token).Error)
	priority := int64(0)
	channel := model.Channel{Name: "quality-model", Type: constant.ChannelTypeOpenAI, Key: "upstream-secret", Models: "gpt-4o-mini", Group: "default,vip", Status: common.ChannelStatusEnabled, Priority: &priority}
	require.NoError(t, db.Create(&channel).Error)
	for _, group := range []string{"default", "vip"} {
		require.NoError(t, db.Create(&model.Ability{Group: group, Model: "gpt-4o-mini", ChannelId: channel.Id, Enabled: true, Priority: &priority}).Error)
	}
	return db, model.QualityTarget{OwnerID: user.Id, TokenID: token.Id, Model: "gpt-4o-mini", Group: "vip", Endpoint: "chat"}
}

func qualityLease(t *testing.T) (*model.SystemTask, string) {
	t.Helper()
	task, err := model.CreateSystemTask(model.QualityTaskType, nil, nil)
	require.NoError(t, err)
	runner := "quality-test-runner"
	claimed, ok, err := model.ClaimSystemTask(task.ID, model.QualityTaskType, runner, time.Now().Unix()+600)
	require.NoError(t, err)
	require.True(t, ok)
	return claimed, runner
}

func qualityAPI(t *testing.T, handler gin.HandlerFunc, path string, admin bool, body any, id string) *httptest.ResponseRecorder {
	t.Helper()
	payload, err := common.Marshal(body)
	require.NoError(t, err)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, path, bytes.NewReader(payload))
	c.Request.Header.Set("Content-Type", "application/json")
	c.Set("quality_admin", admin)
	if id != "" {
		c.Params = gin.Params{{Key: "id", Value: id}}
	}
	handler(c)
	return recorder
}

func TestQualityExecutionAndJudgement(t *testing.T) {
	for _, tc := range []struct {
		name, answer, judge, status, stage, endpoint string
		code, calls                                  int
	}{
		{"exact normalized", "  42\r\n", "", "passed", "", "chat", 200, 1},
		{"semantic", "The answer is 42", `{"verdict":"correct","reason":"Equivalent answer"}`, "passed", "", "chat", 200, 2},
		{"fenced chat judge", "The answer is 42", "```json\n{\"verdict\":\"correct\",\"reason\":\"Equivalent answer\"}\n```", "passed", "", "chat", 200, 2},
		{"fenced responses judge", "The answer is 42", "```\n{\"verdict\":\"correct\",\"reason\":\"Equivalent answer\"}\n```", "passed", "", "responses", 200, 2},
		{"fenced incorrect judge", "41", "```json\n{\"verdict\":\"incorrect\",\"reason\":\"Incorrect calculation\"}\n```", "pending", "", "chat", 200, 2},
		{"incorrect", "41", `{"verdict":"incorrect","reason":"Incorrect calculation"}`, "pending", "", "chat", 200, 2},
		{"uncertain", "Maybe", `{"verdict":"uncertain","reason":"Insufficient evidence"}`, "pending", "", "chat", 200, 2},
		{"invalid judge", "41", "correct", "pending", "judge", "chat", 200, 2},
		{"empty answer", "", "", "failed", "test", "chat", 200, 1},
		{"upstream failure", "", "", "failed", "test", "chat", 503, 1},
		{"responses", "42", "", "passed", "", "responses", 200, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, target := qualityFixture(t, false)
			target.Endpoint = tc.endpoint
			task, runner := qualityLease(t)
			test := model.QualityTest{Name: "Arithmetic", QualityTarget: target, Prompt: "6*7?", ExpectedAnswer: "42", IntervalMinutes: 30, RequestedAt: time.Now().Unix()}
			require.NoError(t, db.Create(&test).Error)
			result, err := model.ClaimQualityTest(test.ID, model.QualityJudge{QualityTarget: target, Instructions: "Evaluate arithmetic"}, time.Now().Unix(), task.TaskID, runner)
			require.NoError(t, err)
			require.NotNil(t, result)
			calls := 0
			h := qualityTestHandler{relay: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls++
				metadata, ok := common.GetQualityRequest(r.Context())
				assert.True(t, ok)
				assert.Equal(t, "vip", metadata.Group)
				assert.NotEmpty(t, r.Header.Get("Authorization"))
				requestBody, err := io.ReadAll(r.Body)
				require.NoError(t, err)
				tokenField := "max_completion_tokens"
				if tc.endpoint == "responses" {
					tokenField = "max_output_tokens"
				}
				formatField := "response_format.type"
				if tc.endpoint == "responses" {
					formatField = "text.format.type"
				}
				if metadata.Stage == "judge" {
					assert.Equal(t, "json_object", gjson.GetBytes(requestBody, formatField).String())
					// Judge models have different output limits. An omitted limit
					// lets the provider choose a supported default.
					assert.False(t, gjson.GetBytes(requestBody, tokenField).Exists())
				} else {
					assert.False(t, gjson.GetBytes(requestBody, formatField).Exists())
					assert.Equal(t, int64(4096), gjson.GetBytes(requestBody, tokenField).Int())
				}
				answer := tc.answer
				if calls == 2 {
					answer = tc.judge
					assert.Equal(t, "judge", metadata.Stage)
				}
				w.Header().Set(common.RequestIdKey, fmt.Sprintf("request-%d", calls))
				w.WriteHeader(tc.code)
				response := map[string]any{"choices": []any{map[string]any{"message": map[string]string{"content": answer}}}}
				if tc.endpoint == "responses" {
					assert.Equal(t, "/v1/responses", r.URL.Path)
					response = map[string]any{"output": []any{map[string]any{"type": "message", "content": []any{map[string]string{"type": "output_text", "text": answer}}}}}
				}
				data, err := common.Marshal(response)
				require.NoError(t, err)
				_, _ = w.Write(data)
			})}
			h.execute(context.Background(), result)
			var stored model.QualityResult
			require.NoError(t, db.First(&stored, result.ID).Error)
			assert.Equal(t, tc.status, stored.Status)
			assert.Equal(t, tc.stage, stored.FailureStage)
			assert.Equal(t, tc.calls, calls)
			assert.NotZero(t, stored.FinishedAt)
			if tc.name == "invalid judge" {
				assert.Contains(t, stored.Error, `Judge response preview: "correct"`)
				assert.Empty(t, stored.Verdict)
				assert.Equal(t, "request-2", stored.JudgeRequestID)
			}
		})
	}
}

func TestParseQualityVerdict(t *testing.T) {
	for _, tc := range []struct {
		name, answer, verdict, errorText string
	}{
		{"plain JSON", `{"verdict":"correct","reason":"Equivalent"}`, "correct", ""},
		{"JSON fence", " \n```json\r\n{\"verdict\":\"correct\",\"reason\":\"Equivalent\"}\r\n```\n", "correct", ""},
		{"plain fence", "```\n{\"verdict\":\"uncertain\",\"reason\":\"Insufficient evidence\"}\n```", "uncertain", ""},
		{"truncated JSON", `{"verdict":"correct","reason":"Equivalent`, "", "expected a JSON object"},
		{"surrounding prose", `Here is the result: {"verdict":"correct","reason":"Equivalent"}`, "", "expected a JSON object"},
		{"multiple objects", `{"verdict":"correct","reason":"Equivalent"} {"verdict":"incorrect","reason":"Different"}`, "", "expected a JSON object"},
		{"missing verdict", `{"reason":"Equivalent"}`, "", "verdict must be"},
		{"unknown verdict", `{"verdict":"yes","reason":"Equivalent"}`, "", "verdict must be"},
		{"missing reason", `{"verdict":"correct"}`, "", "reason must be non-empty"},
		{"blank reason", `{"verdict":"correct","reason":"  "}`, "", "reason must be non-empty"},
		{"long reason", `{"verdict":"correct","reason":"` + strings.Repeat("a", 16385) + `"}`, "", "reason exceeds"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			verdict, err := parseQualityVerdict(tc.answer)
			if tc.errorText != "" {
				require.ErrorContains(t, err, "Invalid judge response: "+tc.errorText)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.verdict, verdict.Verdict)
			assert.NotEmpty(t, verdict.Reason)
		})
	}
}

func TestQualityJudgeResponseCompletion(t *testing.T) {
	_, target := qualityFixture(t, false)
	for _, tc := range []struct {
		name, body, errorText string
	}{
		{"chat completed", `{"choices":[{"message":{"content":"judge text"},"finish_reason":"stop"}]}`, ""},
		{"chat length", `{"choices":[{"message":{"content":"judge text"},"finish_reason":"length"}]}`, "Judge response was truncated"},
		{"chat filtered", `{"choices":[{"message":{"content":"judge text"},"finish_reason":"content_filter"}]}`, "Judge response was blocked by a content filter"},
		{"responses completed", `{"status":"completed","output":[{"type":"message","content":[{"type":"output_text","text":"judge text"}]}]}`, ""},
		{"responses length", `{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"},"output":[]}`, "Judge response was truncated"},
		{"responses incomplete", `{"status":"incomplete","incomplete_details":{"reason":"content_filter"},"output":[]}`, "Judge response was blocked by a content filter"},
		{"responses unfinished", `{"status":"in_progress","output":[]}`, "Judge response did not complete"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := qualityTestHandler{relay: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set(common.RequestIdKey, "judge-request")
				_, err := io.WriteString(w, tc.body)
				assert.NoError(t, err)
			})}
			answer, requestID, err := h.call(context.Background(), target, 1, "judge", "Evaluate", "question")
			assert.Equal(t, "judge-request", requestID)
			if tc.errorText != "" {
				require.ErrorContains(t, err, tc.errorText)
				assert.Empty(t, answer)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, "judge text", answer)
		})
	}
}

func TestQualityPermissionsAndVisibility(t *testing.T) {
	db, target := qualityFixture(t, false)
	valid, err := service.ValidateQualityTarget(target)
	require.NoError(t, err)
	bad := target
	bad.Group = "forbidden"
	_, err = service.ValidateQualityTarget(bad)
	require.Error(t, err)
	engine := gin.New()
	engine.POST("/v1/chat/completions", middleware.TokenAuth(), func(c *gin.Context) {
		assert.Equal(t, "vip", common.GetContextKeyString(c, constant.ContextKeyUsingGroup))
		c.JSON(200, gin.H{"choices": []any{gin.H{"message": gin.H{"content": "42"}}}})
	})
	h := qualityTestHandler{relay: engine}
	answer, _, err := h.call(context.Background(), target, 1, "test", "", "question")
	require.NoError(t, err)
	assert.Equal(t, "42", answer)
	for _, tc := range []struct {
		name    string
		updates map[string]any
	}{
		{"expired", map[string]any{"expired_time": time.Now().Unix() - 1}},
		{"revoked", map[string]any{"status": common.TokenStatusDisabled}},
		{"empty quota", map[string]any{"unlimited_quota": false, "remain_quota": 0}},
		{"IP restriction", map[string]any{"allow_ips": "192.0.2.1"}},
		{"model restriction", map[string]any{"model_limits_enabled": true, "model_limits": "other-model"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.NoError(t, db.Model(&model.Token{}).Where("id = ?", valid.Id).Updates(tc.updates).Error)
			_, _, err := h.call(context.Background(), target, 1, "test", "", "question")
			assert.Error(t, err)
			require.NoError(t, db.Model(&model.Token{}).Where("id = ?", valid.Id).Updates(map[string]any{"expired_time": -1, "status": common.TokenStatusEnabled, "unlimited_quota": true, "allow_ips": "", "model_limits_enabled": false}).Error)
		})
	}
	tests := []model.QualityTest{{Name: "public", Public: true, QualityTarget: target}, {Name: "private", QualityTarget: target}}
	require.NoError(t, db.Create(&tests).Error)
	for _, test := range tests {
		require.NoError(t, db.Create(&model.QualityResult{TestID: test.ID, Status: "passed", Answer: "42", Snapshot: "private config", Error: "internal", RequestID: "private-request", StartedAt: time.Now().Unix()}).Error)
	}
	rec := qualityAPI(t, ListQualityResults, "/results", false, nil, "")
	assert.Equal(t, int64(1), gjson.GetBytes(rec.Body.Bytes(), "data.total").Int())
	assert.NotContains(t, rec.Body.String(), "private config")
	assert.NotContains(t, rec.Body.String(), "private-request")
	var hidden model.QualityResult
	require.NoError(t, db.Where("test_id = ?", tests[1].ID).First(&hidden).Error)
	rec = qualityAPI(t, GetQualityResult, "/results", false, nil, fmt.Sprint(hidden.ID))
	assert.Equal(t, 404, rec.Code)
	// Hiding/stopping remains possible after the referenced key disappears.
	require.NoError(t, db.Delete(&model.Token{}, valid.Id).Error)
	rec = qualityAPI(t, UpdateQualityTestFlags, "/test", true, gin.H{"public": false, "enabled": false}, fmt.Sprint(tests[0].ID))
	assert.Equal(t, 200, rec.Code)
	rec = qualityAPI(t, ListQualityResults, "/results", false, nil, "")
	assert.Zero(t, gjson.GetBytes(rec.Body.Bytes(), "data.total").Int())
}

func TestQualitySchedulingSnapshotsAndLeases(t *testing.T) {
	db, target := qualityFixture(t, false)
	task, runner := qualityLease(t)
	now := time.Now().Unix()
	test := model.QualityTest{Name: "schedule", QualityTarget: target, Prompt: "Q", ExpectedAnswer: "A", IntervalMinutes: 30, Enabled: true}
	require.NoError(t, model.SaveQualityTest(&test))
	var persisted model.QualityTest
	require.NoError(t, db.First(&persisted, test.ID).Error)
	// A newly created enabled test is requested for an immediate first run.
	assert.InDelta(t, now, persisted.RequestedAt, 2)
	assert.InDelta(t, now+1800, persisted.NextRunAt, 2)
	result, err := model.ClaimQualityTest(test.ID, model.QualityJudge{Instructions: "old judge"}, now, task.TaskID, runner)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Error(t, model.RequestQualityTest(test.ID))
	var after model.QualityTest
	require.NoError(t, db.First(&after, test.ID).Error)
	assert.Equal(t, persisted.NextRunAt, after.NextRunAt)
	test.Prompt = "new Q"
	require.NoError(t, model.SaveQualityTest(&test))
	assert.Contains(t, result.Snapshot, "old judge")
	assert.Equal(t, "Q", result.Prompt)
	// Expired owners cannot claim another call or overwrite its result.
	require.NoError(t, db.Model(&model.SystemTaskLock{}).Where("task_id = ?", task.TaskID).Update("locked_until", now-1).Error)
	result.Status = "passed"
	require.NoError(t, model.FinishQualityResult(result))
	var stored model.QualityResult
	require.NoError(t, db.First(&stored, result.ID).Error)
	assert.Equal(t, "running", stored.Status)
	_, err = model.ClaimQualityTest(test.ID, model.QualityJudge{}, now, task.TaskID, runner)
	require.ErrorIs(t, err, model.ErrSystemTaskLockLost)
	require.NoError(t, model.ExpireStaleSystemTaskLocks(now))
	disabled := false
	require.NoError(t, model.UpdateQualityTestFlags(test.ID, &disabled, nil))
	h := qualityTestHandler{}
	assert.True(t, h.Enabled(), "interrupted manual runs must trigger recovery even with all schedules disabled")
	next, newRunner := qualityLease(t)
	h.Run(context.Background(), next, newRunner)
	require.NoError(t, db.First(&stored, result.ID).Error)
	assert.Equal(t, "failed", stored.Status)
	assert.Equal(t, "interrupted", stored.FailureStage)
	assert.NoError(t, model.RequestQualityTest(test.ID), "recovery permits a new manual run")
	// A resumed stale worker must not fail this new batch.
	newTask, newestRunner := qualityLease(t)
	newestResult, err := model.ClaimQualityTest(test.ID, model.QualityJudge{}, now, newTask.TaskID, newestRunner)
	require.NoError(t, err)
	require.NotNil(t, newestResult)
	h.Run(context.Background(), task, runner)
	var newest model.QualityResult
	require.NoError(t, db.First(&newest, newestResult.ID).Error)
	assert.Equal(t, "running", newest.Status)

	// Pausing right after enabling cancels the queued first run, through both
	// the flag toggle and the full edit form.
	paused := model.QualityTest{Name: "paused", QualityTarget: target, Prompt: "Q", ExpectedAnswer: "A", IntervalMinutes: 30, Enabled: true}
	require.NoError(t, model.SaveQualityTest(&paused))
	require.NoError(t, model.UpdateQualityTestFlags(paused.ID, &disabled, nil))
	pausedResult, err := model.ClaimQualityTest(paused.ID, model.QualityJudge{}, now, newTask.TaskID, newestRunner)
	require.NoError(t, err)
	assert.Nil(t, pausedResult, "a paused test must not run its cancelled first run")
	enabled := true
	require.NoError(t, model.UpdateQualityTestFlags(paused.ID, &enabled, nil))
	paused.Enabled = false
	require.NoError(t, model.SaveQualityTest(&paused))
	pausedResult, err = model.ClaimQualityTest(paused.ID, model.QualityJudge{}, now, newTask.TaskID, newestRunner)
	require.NoError(t, err)
	assert.Nil(t, pausedResult)
}

func TestQualityDatabase(t *testing.T) {
	db, target := qualityFixture(t, true)
	// These tables are new in this change; rerunning migrations preserves rows,
	// indexes, false flags and large escaped execution snapshots on each dialect.
	test := model.QualityTest{Name: "migration", QualityTarget: target, Prompt: strings.Repeat("\n", 20000), ExpectedAnswer: strings.Repeat("\t", 20000), IntervalMinutes: 30, Public: true}
	require.NoError(t, model.SaveQualityTest(&test))
	task, runner := qualityLease(t)
	require.NoError(t, model.RequestQualityTest(test.ID))
	result, err := model.ClaimQualityTest(test.ID, model.QualityJudge{Instructions: strings.Repeat("\r", 20000)}, time.Now().Unix(), task.TaskID, runner)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Greater(t, len(result.Snapshot), 65535)
	// Simulate a database created before manual reviews existed.
	reviewColumns := []string{"auto_status", "review_note", "reviewed_by", "reviewed_at"}
	for _, column := range reviewColumns {
		require.NoError(t, db.Migrator().DropColumn(&model.QualityResult{}, column))
	}
	for range 2 {
		require.NoError(t, db.AutoMigrate(&model.QualityTest{}, &model.QualityResult{}))
	}
	for _, column := range reviewColumns {
		assert.True(t, db.Migrator().HasColumn(&model.QualityResult{}, column), column)
	}
	var stored model.QualityResult
	require.NoError(t, db.First(&stored, result.ID).Error)
	assert.Equal(t, result.Snapshot, stored.Snapshot)
	assert.Empty(t, stored.AutoStatus, "existing results start without a manual review")
	require.True(t, db.Migrator().HasIndex(&model.QualityResult{}, "idx_quality_history"))
	assert.False(t, test.Enabled)
	result.Status = "passed"
	require.NoError(t, model.FinishQualityResult(result))
	rec := qualityAPI(t, QualitySummary, "/summary", false, nil, "")
	require.Equal(t, 200, rec.Code)
	assert.Equal(t, int64(1), gjson.GetBytes(rec.Body.Bytes(), "data.counts.passed").Int())
	rec = qualityAPI(t, ListQualityTests, "/tests", false, nil, "")
	require.Equal(t, "passed", gjson.GetBytes(rec.Body.Bytes(), "data.0.latest_status").String())
	rec = qualityAPI(t, ReviewQualityResult, "/review", true, gin.H{"status": "pending", "note": strings.Repeat("备注", 300)}, fmt.Sprint(result.ID))
	require.Equal(t, 200, rec.Code)
	require.NoError(t, db.First(&stored, result.ID).Error)
	assert.Equal(t, "pending", stored.Status)
	assert.Equal(t, "passed", stored.AutoStatus)
	assert.Equal(t, strings.Repeat("备注", 300), stored.ReviewNote)
	require.NoError(t, model.RevertQualityReview(result.ID))
	require.NoError(t, db.Delete(&test).Error)
	rec = qualityAPI(t, ListQualityResults, "/results", false, nil, "")
	assert.Zero(t, gjson.GetBytes(rec.Body.Bytes(), "data.total").Int())
	require.NoError(t, db.First(&stored, result.ID).Error)
	require.NoError(t, model.FinishSystemTask(task.TaskID, runner, model.SystemTaskStatusSucceeded, nil, ""))
}

func TestQualityNormalRelayBilling(t *testing.T) {
	db, target := qualityFixture(t, false)
	withTieredBillingConfig(t, map[string]string{"gpt-4o-mini": "tiered_expr"}, map[string]string{"gpt-4o-mini": "p + c"})
	oldLog, oldExport, oldRetry := common.LogConsumeEnabled, common.DataExportEnabled, common.RetryTimes
	common.LogConsumeEnabled, common.DataExportEnabled, common.RetryTimes = true, false, 0
	t.Cleanup(func() {
		common.LogConsumeEnabled, common.DataExportEnabled, common.RetryTimes = oldLog, oldExport, oldRetry
	})
	var calls atomic.Int32
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		call := calls.Add(1)
		assert.NotEmpty(t, gjson.GetBytes(data, "model").String())
		answer := "The answer is 42"
		if call == 2 {
			answer = `{"verdict":"correct","reason":"Equivalent"}`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"id":"test","model":"gpt-4o-mini","choices":[{"index":0,"message":{"role":"assistant","content":%s},"finish_reason":"stop"}],"usage":{"prompt_tokens":10,"completion_tokens":20,"total_tokens":30}}`, common.GetJsonString(answer))
	}))
	defer upstream.Close()
	require.NoError(t, db.Model(&model.Channel{}).Where("name = ?", "quality-model").Update("base_url", upstream.URL).Error)
	engine := gin.New()
	engine.Use(middleware.RequestId(), middleware.BodyStorageCleanup())
	engine.POST("/v1/chat/completions", middleware.TokenAuth(), middleware.Distribute(), func(c *gin.Context) { Relay(c, types.RelayFormatOpenAI) })
	task, runner := qualityLease(t)
	test := model.QualityTest{Name: "billing", QualityTarget: target, Prompt: "6*7?", ExpectedAnswer: "42", IntervalMinutes: 30, RequestedAt: time.Now().Unix()}
	require.NoError(t, db.Create(&test).Error)
	result, err := model.ClaimQualityTest(test.ID, model.QualityJudge{QualityTarget: target, Instructions: "Judge arithmetic"}, time.Now().Unix(), task.TaskID, runner)
	require.NoError(t, err)
	h := qualityTestHandler{relay: engine}
	h.execute(context.Background(), result)
	require.Equal(t, "passed", result.Status, result.Error)
	assert.EqualValues(t, 2, calls.Load())
	var user model.User
	require.NoError(t, db.First(&user, target.OwnerID).Error)
	assert.Less(t, user.Quota, 10000000)
	var token model.Token
	require.NoError(t, db.First(&token, target.TokenID).Error)
	assert.Positive(t, token.UsedQuota)
	var logs []model.Log
	require.NoError(t, db.Where("user_id = ? AND type = ?", target.OwnerID, model.LogTypeConsume).Find(&logs).Error)
	require.Len(t, logs, 2)
	assert.Equal(t, int64(result.ID), gjson.Get(logs[0].Other, "admin_info.quality_test.result_id").Int())
	assert.NotEqual(t, result.RequestID, result.JudgeRequestID)
}

func TestQualityTriggersWithMixedBatchCollations(t *testing.T) {
	db, target := qualityFixture(t, true)
	versionSQL := "SELECT version()"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		versionSQL = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
	t.Logf("database: %s %s", db.Dialector.Name(), version)
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		// Reproduce tables created under different historical database defaults:
		// the system task tables were created together, quality results later.
		require.NoError(t, db.Exec("ALTER TABLE quality_results MODIFY batch_task_id VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci").Error)
		require.NoError(t, db.Exec("ALTER TABLE system_tasks MODIFY task_id VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci").Error)
		require.NoError(t, db.Exec("ALTER TABLE system_task_locks MODIFY task_id VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci").Error)
	}
	judge, err := common.Marshal(model.QualityJudge{QualityTarget: target, Instructions: "Evaluate arithmetic"})
	require.NoError(t, err)
	require.NoError(t, db.Create(&model.Option{Key: model.QualityJudgeOption, Value: string(judge)}).Error)

	oldTask, oldRunner := qualityLease(t)
	orphan := model.QualityResult{BatchTaskID: oldTask.TaskID, Status: "running"}
	require.NoError(t, db.Create(&orphan).Error)
	require.NoError(t, model.FinishSystemTask(oldTask.TaskID, oldRunner, model.SystemTaskStatusFailed, nil, "interrupted"))

	var calls atomic.Int32
	h := qualityTestHandler{relay: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		metadata, ok := common.GetQualityRequest(r.Context())
		assert.True(t, ok)
		assert.Equal(t, "/v1/chat/completions", r.URL.Path)
		body, err := io.ReadAll(r.Body)
		assert.NoError(t, err)
		assert.Equal(t, target.Model, gjson.GetBytes(body, "model").String())
		answer := "The answer is 42"
		if metadata.Stage == "judge" {
			answer = `{"verdict":"correct","reason":"Equivalent answer"}`
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(w, `{"choices":[{"message":{"content":%s}}]}`, common.GetJsonString(answer))
	})}

	for _, trigger := range []string{"created", "manual", "scheduled"} {
		t.Run(trigger, func(t *testing.T) {
			test := model.QualityTest{Name: trigger, QualityTarget: target, Prompt: "6*7?", ExpectedAnswer: "42", IntervalMinutes: 30, Enabled: trigger != "manual"}
			rec := qualityAPI(t, func(c *gin.Context) {
				c.Set("id", target.OwnerID)
				SaveQualityTest(c)
			}, "/api/quality-tests", true, test, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.True(t, gjson.GetBytes(rec.Body.Bytes(), "success").Bool(), rec.Body.String())
			test.ID = gjson.GetBytes(rec.Body.Bytes(), "data.id").Int()
			require.Positive(t, test.ID)
			switch trigger {
			case "manual":
				rec = qualityAPI(t, RunQualityTest, fmt.Sprintf("/api/quality-tests/%d/run", test.ID), true, nil, fmt.Sprint(test.ID))
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.True(t, gjson.GetBytes(rec.Body.Bytes(), "success").Bool(), rec.Body.String())
			case "scheduled":
				require.NoError(t, db.Model(&test).Updates(map[string]any{"requested_at": 0, "next_run_at": time.Now().Unix() - 1}).Error)
			}
			require.True(t, h.Enabled())
			task, _, err := service.EnqueueSystemTask(model.QualityTaskType, nil)
			require.NoError(t, err)
			runner := "quality-collation-runner"
			claimed, ok, err := model.ClaimSystemTask(task.ID, model.QualityTaskType, runner, time.Now().Unix()+60)
			require.NoError(t, err)
			require.True(t, ok)
			before := calls.Load()
			h.Run(context.Background(), claimed, runner)
			finished, err := model.GetSystemTaskByTaskID(task.TaskID)
			require.NoError(t, err)
			require.NotNil(t, finished)
			require.Equal(t, model.SystemTaskStatusSucceeded, finished.Status, finished.Error)
			assert.Equal(t, before+2, calls.Load(), "both test and judge models must be called")
			var result model.QualityResult
			require.NoError(t, db.Where("test_id = ?", test.ID).First(&result).Error)
			assert.Equal(t, "passed", result.Status, result.Error)
			assert.Equal(t, "correct", result.Verdict)
			require.NoError(t, db.First(&test, test.ID).Error)
			assert.Zero(t, test.RequestedAt)
			if test.Enabled {
				assert.Greater(t, test.NextRunAt, time.Now().Unix())
			}
		})
	}
	require.NoError(t, db.First(&orphan, orphan.ID).Error)
	assert.Equal(t, "failed", orphan.Status)
	assert.Equal(t, "interrupted", orphan.FailureStage)
}

func TestQualityManualReview(t *testing.T) {
	db, target := qualityFixture(t, false)
	test := model.QualityTest{Name: "review", QualityTarget: target, Public: true}
	require.NoError(t, db.Create(&test).Error)
	now := time.Now().Unix()
	judgeFailed := model.QualityResult{TestID: test.ID, Status: "pending", FailureStage: "judge", Error: "Model returned an error", StartedAt: now - 10}
	running := model.QualityResult{TestID: test.ID, Status: "running", StartedAt: now}
	require.NoError(t, db.Create(&judgeFailed).Error)
	require.NoError(t, db.Create(&running).Error)
	id := fmt.Sprint(judgeFailed.ID)

	rec := qualityAPI(t, ReviewQualityResult, "/review", true, gin.H{"status": "correct"}, id)
	assert.Equal(t, 400, rec.Code, "only finished result statuses can be assigned")
	rec = qualityAPI(t, ReviewQualityResult, "/review", true, gin.H{"status": "passed"}, fmt.Sprint(running.ID))
	assert.Equal(t, 409, rec.Code, "a running result is still owned by the worker")
	rec = qualityAPI(t, ReviewQualityResult, "/review", true, gin.H{"status": "passed"}, "999999")
	assert.Equal(t, 404, rec.Code)

	rec = qualityAPI(t, ReviewQualityResult, "/review", true, gin.H{"status": "passed", "note": "  Judge request failed; answer is correct  "}, id)
	require.Equal(t, 200, rec.Code)
	var stored model.QualityResult
	require.NoError(t, db.First(&stored, judgeFailed.ID).Error)
	assert.Equal(t, "passed", stored.Status)
	assert.Equal(t, "pending", stored.AutoStatus)
	assert.Equal(t, "Judge request failed; answer is correct", stored.ReviewNote)
	assert.NotZero(t, stored.ReviewedAt)

	// A second review keeps the original automatic outcome.
	rec = qualityAPI(t, ReviewQualityResult, "/review", true, gin.H{"status": "failed"}, id)
	require.Equal(t, 200, rec.Code)
	require.NoError(t, db.First(&stored, judgeFailed.ID).Error)
	assert.Equal(t, "failed", stored.Status)
	assert.Equal(t, "pending", stored.AutoStatus)

	// Counts, the timeline and history use the reviewed status.
	rec = qualityAPI(t, ReviewQualityResult, "/review", true, gin.H{"status": "passed", "note": "internal note"}, id)
	require.Equal(t, 200, rec.Code)
	rec = qualityAPI(t, QualitySummary, "/summary", false, nil, "")
	require.Equal(t, 200, rec.Code)
	assert.Equal(t, int64(1), gjson.GetBytes(rec.Body.Bytes(), "data.counts.passed").Int())
	assert.Zero(t, gjson.GetBytes(rec.Body.Bytes(), "data.counts.pending").Int())
	rec = qualityAPI(t, ListQualityResults, "/results", false, nil, "")
	require.Equal(t, 200, rec.Code)
	assert.NotContains(t, rec.Body.String(), "internal note", "public viewers do not see review notes")
	reviewed := gjson.GetBytes(rec.Body.Bytes(), fmt.Sprintf("data.items.#(id==%d)", judgeFailed.ID))
	assert.Equal(t, "passed", reviewed.Get("status").String())
	assert.Equal(t, "pending", reviewed.Get("auto_status").String())
	assert.NotZero(t, reviewed.Get("reviewed_at").Int())

	rec = qualityAPI(t, RevertQualityResultReview, "/review", true, nil, id)
	require.Equal(t, 200, rec.Code)
	require.NoError(t, db.First(&stored, judgeFailed.ID).Error)
	assert.Equal(t, "pending", stored.Status, "reverting restores the automatic outcome")
	assert.Empty(t, stored.AutoStatus)
	assert.Empty(t, stored.ReviewNote)
	assert.Zero(t, stored.ReviewedAt)
}
