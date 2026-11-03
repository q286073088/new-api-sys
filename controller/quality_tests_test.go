package controller

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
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
	schema := []any{&model.User{}, &model.Token{}, &model.Channel{}, &model.Ability{}, &model.Option{}, &model.SystemTask{}, &model.SystemTaskLock{}, &model.QualityTest{}, &model.QualityResult{}, &model.Log{}, &model.UserSubscription{}, &model.SubscriptionPlan{}, &model.SubscriptionPreConsumeRecord{}}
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

type qualityFeedTransport func(*http.Request) (*http.Response, error)

func (transport qualityFeedTransport) RoundTrip(request *http.Request) (*http.Response, error) {
	return transport(request)
}

func TestQualitySourceConfigurationAndSharing(t *testing.T) {
	db, target := qualityFixture(t, true)
	var version string
	versionSQL := "SELECT VERSION()"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		versionSQL = "SELECT sqlite_version()"
	}
	require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
	t.Logf("%s database version: %s", common.MainDatabaseType(), version)
	source, err := model.GetQualitySource()
	require.NoError(t, err)
	assert.Equal(t, model.QualitySource{}, source)
	for _, remote := range []string{"ftp://source.example", "https://user:secret@source.example", "https://source.example?token=secret", "https://source.example#fragment", "source.example"} {
		invalid := model.QualitySource{RemoteURL: remote}
		assert.Error(t, model.SaveQualitySource(&invalid), remote)
	}
	source, err = model.GetQualitySource()
	require.NoError(t, err)
	assert.Equal(t, model.QualitySource{}, source, "invalid configuration does not enable reading or sharing")

	public := model.QualityTest{Name: "public test", QualityTarget: target, Prompt: "Q", ExpectedAnswer: "A", IntervalMinutes: 30, Public: true}
	private := public
	private.Name, private.Public = "private test", false
	require.NoError(t, model.SaveQualityTest(&public))
	require.NoError(t, model.SaveQualityTest(&private))
	now := time.Now().Unix()
	first := model.QualityResult{TestID: public.ID, Name: public.Name, Status: "passed", StartedAt: now - 60, Answer: "A", Snapshot: "private execution", RequestID: "private request", JudgeRequestID: "private judge", ReviewedBy: 17, ReviewNote: "private review", Error: "private error"}
	second := model.QualityResult{TestID: public.ID, Name: public.Name, Status: "pending", StartedAt: now - 10, Answer: "Maybe"}
	hidden := model.QualityResult{TestID: private.ID, Name: private.Name, Status: "failed", StartedAt: now - 5}
	for _, result := range []*model.QualityResult{&first, &second, &hidden} {
		require.NoError(t, db.Create(result).Error)
	}
	engine := gin.New()
	feed := engine.Group("/api/quality-test-share", QualityShareContext)
	feed.GET("", ListQualityTests)
	feed.GET("/summary", QualitySummary)
	feed.GET("/results", ListQualityResults)
	feed.GET("/results/:id", GetQualityResult)
	readFeed := func(path string) *httptest.ResponseRecorder {
		t.Helper()
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/quality-test-share"+path, nil))
		return recorder
	}
	assert.Equal(t, http.StatusForbidden, readFeed("").Code, "sharing is opt-in")
	rec := qualityAPI(t, SaveQualitySource, "/source", true, model.QualitySource{ShareEnabled: true}, "")
	require.True(t, gjson.GetBytes(rec.Body.Bytes(), "success").Bool(), rec.Body.String())
	source, err = model.GetQualitySource()
	require.NoError(t, err)
	assert.True(t, source.ShareEnabled)
	rec = readFeed("")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "1", rec.Header().Get("X-Quality-Share-Version"))
	assert.Len(t, gjson.GetBytes(rec.Body.Bytes(), "data").Array(), 1)
	assert.Equal(t, public.ID, gjson.GetBytes(rec.Body.Bytes(), "data.0.id").Int())
	assert.NotContains(t, rec.Body.String(), "token_id")
	assert.NotContains(t, rec.Body.String(), "owner_id")
	rec = readFeed("/results?page=1&page_size=1")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, int64(2), gjson.GetBytes(rec.Body.Bytes(), "data.total").Int())
	assert.Equal(t, second.ID, gjson.GetBytes(rec.Body.Bytes(), "data.items.0.id").Int())
	rec = readFeed("/results?page=2&page_size=1")
	assert.Equal(t, first.ID, gjson.GetBytes(rec.Body.Bytes(), "data.items.0.id").Int())
	for _, field := range []string{"snapshot", "request_id", "judge_request_id", "reviewed_by", "review_note", "private"} {
		assert.NotContains(t, rec.Body.String(), field)
	}
	rec = readFeed(fmt.Sprintf("/results?status=pending&from=%d&to=%d", now-20, now+1))
	assert.Equal(t, int64(1), gjson.GetBytes(rec.Body.Bytes(), "data.total").Int())
	rec = readFeed("/summary")
	assert.Equal(t, int64(1), gjson.GetBytes(rec.Body.Bytes(), "data.counts.passed").Int())
	assert.Equal(t, int64(1), gjson.GetBytes(rec.Body.Bytes(), "data.counts.pending").Int())
	assert.Zero(t, gjson.GetBytes(rec.Body.Bytes(), "data.counts.failed").Int())
	assert.Equal(t, http.StatusNotFound, readFeed(fmt.Sprintf("/results/%d", hidden.ID)).Code)
	rec = readFeed(fmt.Sprintf("/results/%d", first.ID))
	assert.Equal(t, "A", gjson.GetBytes(rec.Body.Bytes(), "data.answer").String())
	assert.NotContains(t, rec.Body.String(), "private")

	remote := model.QualitySource{RemoteURL: "  https://source.example/deployment/  ", ShareEnabled: true}
	require.NoError(t, model.SaveQualitySource(&remote))
	assert.Equal(t, "https://source.example/deployment", remote.RemoteURL)
	source, err = model.GetQualitySource()
	require.NoError(t, err)
	assert.True(t, source.ShareEnabled, "remote mode retains the local sharing preference")
	assert.Equal(t, http.StatusForbidden, readFeed("").Code, "remote mode cannot forward its feed")
	assert.ErrorIs(t, model.RequireLocalQualitySource(), model.ErrQualityRemoteReadOnly)
	source.RemoteURL = ""
	require.NoError(t, model.SaveQualitySource(&source))
	assert.NoError(t, model.RequireLocalQualitySource())
	assert.Equal(t, http.StatusOK, readFeed("").Code, "returning to local mode restores previously enabled sharing")
	source.ShareEnabled = false
	require.NoError(t, model.SaveQualitySource(&source))
	assert.Equal(t, http.StatusForbidden, readFeed("").Code, "explicitly disabling local sharing remains effective")
}

func TestQualityRemoteReadsAndCache(t *testing.T) {
	db, target := qualityFixture(t, true)
	local := model.QualityTest{Name: "local only", QualityTarget: target, Prompt: "Q", ExpectedAnswer: "A", IntervalMinutes: 30}
	require.NoError(t, model.SaveQualityTest(&local))
	previousMirror := qualityMirror
	var calls atomic.Int64
	var failure atomic.Bool
	var recovered atomic.Bool
	var malformed atomic.Bool
	qualityMirror = &qualityRemoteCache{client: &http.Client{Transport: qualityFeedTransport(func(request *http.Request) (*http.Response, error) {
		calls.Add(1)
		assert.Equal(t, http.MethodGet, request.Method)
		assert.Empty(t, request.Header.Get("Authorization"))
		assert.Empty(t, request.Header.Get("Cookie"))
		assert.NotContains(t, request.URL.RawQuery, "refresh")
		assert.NotContains(t, request.URL.RawQuery, "ignored")
		code := http.StatusOK
		if failure.Load() {
			code = http.StatusServiceUnavailable
		}
		name := "remote test"
		if recovered.Load() {
			name = "updated remote test"
		}
		var data any
		switch request.URL.Path {
		case "/deployment/api/quality-test-share":
			data = []gin.H{{"id": 90, "name": name, "model": "remote model", "token_id": 1, "owner_id": 7}}
		case "/deployment/api/quality-test-share/summary":
			data = gin.H{"counts": gin.H{"passed": 4}, "timeline": gin.H{}, "next_run_at": 0}
			if malformed.Load() {
				data = gin.H{}
			}
		case "/deployment/api/quality-test-share/results":
			data = gin.H{"items": []gin.H{{"id": 123, "test_id": 90, "answer": "remote answer", "snapshot": "secret snapshot", "review_note": "secret review", "reviewed_by": 7, "request_id": "secret request"}}, "total": 1, "page": 1, "page_size": 20}
		case "/deployment/api/quality-test-share/results/123":
			data = gin.H{"id": 123, "test_id": 90, "answer": "remote answer", "snapshot": "secret snapshot"}
		default:
			return nil, fmt.Errorf("unexpected feed path %s", request.URL.Path)
		}
		body, err := common.Marshal(gin.H{"success": true, "data": data})
		if err != nil {
			return nil, err
		}
		return &http.Response{StatusCode: code, Header: http.Header{"X-Quality-Share-Version": {"1"}}, Body: io.NopCloser(bytes.NewReader(body))}, nil
	})}}
	t.Cleanup(func() { qualityMirror = previousMirror })
	source := model.QualitySource{RemoteURL: "https://source.example/deployment"}
	require.NoError(t, model.SaveQualitySource(&source))
	publicSource := qualityAPI(t, GetQualitySource, "/source", false, nil, "")
	publicSourceID := gjson.GetBytes(publicSource.Body.Bytes(), "data.source_id").String()
	require.NotEmpty(t, publicSourceID)
	assert.NotContains(t, publicSource.Body.String(), "source.example")
	assert.False(t, gjson.GetBytes(publicSource.Body.Bytes(), "data.remote_url").Exists())
	assert.False(t, gjson.GetBytes(publicSource.Body.Bytes(), "data.share_enabled").Exists())
	adminSource := qualityAPI(t, GetQualitySource, "/source", true, nil, "")
	assert.Equal(t, source.RemoteURL, gjson.GetBytes(adminSource.Body.Bytes(), "data.remote_url").String())
	rec := qualityAPI(t, ListQualityTests, "/tests?ignored=1", true, nil, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Equal(t, "remote test", gjson.GetBytes(rec.Body.Bytes(), "data.0.name").String())
	assert.Equal(t, source.RemoteURL, gjson.GetBytes(rec.Body.Bytes(), "source.remote_url").String())
	assert.Positive(t, gjson.GetBytes(rec.Body.Bytes(), "source.last_success_at").Int())
	assert.False(t, gjson.GetBytes(rec.Body.Bytes(), "source.stale").Bool())
	assert.NotContains(t, rec.Body.String(), "local only")
	assert.NotContains(t, rec.Body.String(), "token_id")
	assert.NotContains(t, rec.Body.String(), "owner_id")
	before := calls.Load()
	publicResults := qualityAPI(t, ListQualityTests, "/tests", false, nil, "")
	assert.Equal(t, publicSourceID, gjson.GetBytes(publicResults.Body.Bytes(), "source.source_id").String())
	assert.NotContains(t, publicResults.Body.String(), "source.example")
	assert.False(t, gjson.GetBytes(publicResults.Body.Bytes(), "source.remote_url").Exists())
	assert.Equal(t, before, calls.Load(), "admin and public readers reuse the same public cache")
	qualityAPI(t, ListQualityTests, "/tests?refresh=1", true, nil, "")
	assert.Equal(t, before+1, calls.Load(), "manual refresh bypasses freshness")
	rec = qualityAPI(t, QualitySummary, "/summary", true, nil, "")
	assert.Equal(t, int64(4), gjson.GetBytes(rec.Body.Bytes(), "data.counts.passed").Int())
	malformed.Store(true)
	rec = qualityAPI(t, QualitySummary, "/summary?refresh=1", true, nil, "")
	assert.Equal(t, int64(4), gjson.GetBytes(rec.Body.Bytes(), "data.counts.passed").Int(), "malformed successes preserve the previous valid response")
	assert.True(t, gjson.GetBytes(rec.Body.Bytes(), "source.stale").Bool())
	malformed.Store(false)
	rec = qualityAPI(t, ListQualityResults, "/results?test_id=90&status=passed&page=1", true, nil, "")
	assert.Equal(t, "remote answer", gjson.GetBytes(rec.Body.Bytes(), "data.items.0.answer").String())
	assert.NotContains(t, rec.Body.String(), "secret")
	assert.NotContains(t, rec.Body.String(), "reviewed_by")
	rec = qualityAPI(t, GetQualityResult, "/results/123", true, nil, "123")
	assert.Equal(t, int64(123), gjson.GetBytes(rec.Body.Bytes(), "data.id").Int())
	assert.NotContains(t, rec.Body.String(), "snapshot")

	failure.Store(true)
	rec = qualityAPI(t, ListQualityTests, "/tests?refresh=1", true, nil, "")
	require.Equal(t, http.StatusOK, rec.Code)
	assert.True(t, gjson.GetBytes(rec.Body.Bytes(), "success").Bool())
	assert.True(t, gjson.GetBytes(rec.Body.Bytes(), "source.stale").Bool())
	assert.Equal(t, "remote test", gjson.GetBytes(rec.Body.Bytes(), "data.0.name").String())
	assert.Contains(t, gjson.GetBytes(rec.Body.Bytes(), "source.error").String(), "503")
	publicResults = qualityAPI(t, ListQualityTests, "/tests", false, nil, "")
	assert.Equal(t, "remote test", gjson.GetBytes(publicResults.Body.Bytes(), "data.0.name").String())
	assert.Equal(t, "Oops! Something went wrong", gjson.GetBytes(publicResults.Body.Bytes(), "source.error").String())
	assert.NotContains(t, publicResults.Body.String(), "source.example")
	publicResults = qualityAPI(t, ListQualityResults, "/results?status=failed&page=2", false, nil, "")
	assert.Equal(t, http.StatusBadGateway, publicResults.Code)
	assert.Equal(t, "Oops! Something went wrong", gjson.GetBytes(publicResults.Body.Bytes(), "message").String())
	assert.NotContains(t, publicResults.Body.String(), "source.example")
	before = calls.Load()
	rec = qualityAPI(t, ListQualityTests, "/tests", true, nil, "")
	assert.True(t, gjson.GetBytes(rec.Body.Bytes(), "source.stale").Bool())
	assert.Equal(t, before, calls.Load(), "failed refresh does not remove the previous successful response")
	rec = qualityAPI(t, ListQualityResults, "/results?test_id=90&status=failed&page=2", true, nil, "")
	assert.Equal(t, http.StatusBadGateway, rec.Code, "an unread filter/page never reuses another cached query")
	assert.False(t, gjson.GetBytes(rec.Body.Bytes(), "data").Exists())
	failure.Store(false)
	recovered.Store(true)
	rec = qualityAPI(t, ListQualityTests, "/tests?refresh=1", true, nil, "")
	assert.Equal(t, "updated remote test", gjson.GetBytes(rec.Body.Bytes(), "data.0.name").String())
	assert.False(t, gjson.GetBytes(rec.Body.Bytes(), "source.stale").Bool())

	failure.Store(true)
	other := model.QualitySource{RemoteURL: "https://another.example/deployment"}
	rec = qualityAPI(t, SaveQualitySource, "/source", true, other, "")
	require.True(t, gjson.GetBytes(rec.Body.Bytes(), "success").Bool())
	publicSource = qualityAPI(t, GetQualitySource, "/source", false, nil, "")
	assert.NotEqual(t, publicSourceID, gjson.GetBytes(publicSource.Body.Bytes(), "data.source_id").String(), "public source changes still isolate cached results without exposing an address")
	assert.NotContains(t, publicSource.Body.String(), "another.example")
	rec = qualityAPI(t, ListQualityTests, "/tests", true, nil, "")
	assert.Equal(t, http.StatusBadGateway, rec.Code, "source changes cannot reuse another source's results")
	assert.NotContains(t, rec.Body.String(), "updated remote test")
	rec = qualityAPI(t, SaveQualitySource, "/source", true, model.QualitySource{}, "")
	require.True(t, gjson.GetBytes(rec.Body.Bytes(), "success").Bool())
	rec = qualityAPI(t, ListQualityTests, "/tests", true, nil, "")
	assert.Equal(t, "local only", gjson.GetBytes(rec.Body.Bytes(), "data.0.name").String())
	var count int64
	require.NoError(t, db.Model(&model.QualityResult{}).Count(&count).Error)
	assert.Zero(t, count, "reading never imports results into local history")
}

func TestQualityRemoteFetchValidationAndConcurrentReaders(t *testing.T) {
	for _, tc := range []struct {
		name, version, body, path string
	}{
		{name: "invalid JSON", version: "1", body: "not JSON"},
		{name: "missing protocol", body: `{"success":true,"data":[]}`},
		{name: "unsuccessful result", version: "1", body: `{"success":false,"data":[]}`},
		{name: "null result", version: "1", body: `{"success":true,"data":null}`},
		{name: "oversized result", version: "1", body: strings.Repeat(" ", (8<<20)+1)},
		{name: "incomplete summary", version: "1", body: `{"success":true,"data":{}}`, path: "summary"},
		{name: "incomplete history", version: "1", body: `{"success":true,"data":{}}`, path: "results"},
		{name: "missing result", version: "1", body: `{"success":true,"data":{}}`, path: "results/123"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cache := &qualityRemoteCache{client: &http.Client{Transport: qualityFeedTransport(func(request *http.Request) (*http.Response, error) {
				return &http.Response{StatusCode: 200, Header: http.Header{"X-Quality-Share-Version": {tc.version}}, Body: io.NopCloser(strings.NewReader(tc.body))}, nil
			})}}
			result, err := cache.read(context.Background(), "https://source.example", tc.path, nil, false)
			require.Error(t, err)
			assert.Empty(t, result.Data)
		})
	}
	started, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int64
	cache := &qualityRemoteCache{client: &http.Client{Transport: qualityFeedTransport(func(request *http.Request) (*http.Response, error) {
		if calls.Add(1) == 1 {
			close(started)
		}
		<-release
		return &http.Response{StatusCode: 200, Header: http.Header{"X-Quality-Share-Version": {"1"}}, Body: io.NopCloser(strings.NewReader(`{"success":true,"data":[]}`))}, nil
	})}}
	var wait sync.WaitGroup
	first, second := make(chan error, 1), make(chan error, 1)
	wait.Go(func() {
		_, err := cache.read(context.Background(), "https://source.example", "", url.Values{"page": {"1"}}, false)
		first <- err
	})
	<-started
	wait.Go(func() {
		_, err := cache.read(context.Background(), "https://source.example", "", url.Values{"page": {"1"}}, false)
		second <- err
	})
	close(release)
	wait.Wait()
	assert.NoError(t, <-first)
	assert.NoError(t, <-second)
	assert.Equal(t, int64(1), calls.Load(), "concurrent readers and fresh cache hits issue only one request")
}

func TestQualityRemoteModeSuppressesLocalExecution(t *testing.T) {
	db, target := qualityFixture(t, true)
	task, runner := qualityLease(t)
	test := model.QualityTest{Name: "local schedule", QualityTarget: target, JudgeModel: target.Model, JudgeInstructions: "Evaluate", Prompt: "Q", ExpectedAnswer: "A", Enabled: true, IntervalMinutes: 30}
	require.NoError(t, model.SaveQualityTest(&test))
	result, err := model.ClaimQualityTest(test.ID, time.Now().Unix(), task.TaskID, runner)
	require.NoError(t, err)
	require.NotNil(t, result)
	queued := test
	queued.ID, queued.Name = 0, "already queued"
	require.NoError(t, model.SaveQualityTest(&queued))
	var calls atomic.Int64
	handler := qualityTestHandler{relay: http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"A"}}]}`))
	})}
	require.NoError(t, model.SaveQualitySource(&model.QualitySource{RemoteURL: "https://source.example"}))
	assert.False(t, handler.Enabled())
	assert.ErrorIs(t, model.RequestQualityTest(queued.ID), model.ErrQualityRemoteReadOnly)
	skipped, err := model.ClaimQualityTest(queued.ID, time.Now().Unix(), task.TaskID, runner)
	require.NoError(t, err)
	assert.Nil(t, skipped)
	assert.NoError(t, handler.runDue(context.Background(), task.TaskID, runner))
	handler.execute(context.Background(), result)
	assert.Zero(t, calls.Load(), "even a previously claimed result cannot start a model call")
	for name, operation := range map[string]gin.HandlerFunc{
		"save": SaveQualityTest, "delete": DeleteQualityTest, "run": RunQualityTest,
		"flags": UpdateQualityTestFlags, "review": ReviewQualityResult, "revert": RevertQualityResultReview,
		"judge read": GetQualityJudge, "judge save": SaveQualityJudge, "options": QualityTestOptions,
	} {
		rec := qualityAPI(t, operation, "/operation", true, gin.H{}, fmt.Sprint(test.ID))
		assert.Equal(t, http.StatusConflict, rec.Code, name)
	}
	var preserved model.QualityTest
	require.NoError(t, db.First(&preserved, test.ID).Error)
	assert.True(t, preserved.Enabled)
	assert.Equal(t, target, preserved.QualityTarget)
	require.NoError(t, model.SaveQualitySource(&model.QualitySource{}))
	assert.True(t, handler.Enabled())
	require.NoError(t, model.RequestQualityTest(test.ID))
	resumed, err := model.ClaimQualityTest(test.ID, time.Now().Unix(), task.TaskID, runner)
	require.NoError(t, err)
	require.NotNil(t, resumed)
	handler.execute(context.Background(), resumed)
	assert.Equal(t, int64(1), calls.Load())
	assert.Equal(t, "passed", resumed.Status)

	require.NoError(t, model.RequestQualityTest(test.ID))
	interrupted, err := model.ClaimQualityTest(test.ID, time.Now().Unix(), task.TaskID, runner)
	require.NoError(t, err)
	require.NotNil(t, interrupted)
	handler.relay = http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		calls.Add(1)
		require.NoError(t, model.SaveQualitySource(&model.QualitySource{RemoteURL: "https://source.example"}))
		_, _ = writer.Write([]byte(`{"choices":[{"message":{"content":"not the reference answer"}}]}`))
	})
	handler.execute(context.Background(), interrupted)
	assert.Equal(t, int64(2), calls.Load(), "switching after a test response stops the subsequent judge call")
	assert.Equal(t, "judge", interrupted.FailureStage)
	assert.Equal(t, "pending", interrupted.Status)
	assert.True(t, errors.Is(model.RequireLocalQualitySource(), model.ErrQualityRemoteReadOnly))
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
		{"chat judge upstream failure", "41", "<html>Service unavailable</html>", "pending", "judge", "chat", 503, 2},
		{"responses judge upstream failure", "41", "Service unavailable", "pending", "judge", "responses", 503, 2},
		{"empty answer", "", "", "failed", "test", "chat", 200, 1},
		{"upstream failure", "", "", "failed", "test", "chat", 503, 1},
		{"responses", "42", "", "passed", "", "responses", 200, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db, target := qualityFixture(t, false)
			target.Endpoint = tc.endpoint
			task, runner := qualityLease(t)
			test := model.QualityTest{Name: "Arithmetic", QualityTarget: target, JudgeModel: target.Model, JudgeInstructions: "Evaluate arithmetic", Prompt: "6*7?", ExpectedAnswer: "42", IntervalMinutes: 30, RequestedAt: time.Now().Unix()}
			require.NoError(t, db.Create(&test).Error)
			result, err := model.ClaimQualityTest(test.ID, time.Now().Unix(), task.TaskID, runner)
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
				code := http.StatusOK
				if calls == tc.calls {
					code = tc.code
				}
				w.WriteHeader(code)
				if code != http.StatusOK {
					_, err := io.WriteString(w, tc.judge)
					require.NoError(t, err)
					return
				}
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
			if tc.stage == "judge" {
				assert.NotEmpty(t, stored.Error)
				assert.Empty(t, stored.Verdict)
				assert.Equal(t, tc.answer, stored.Answer)
				assert.Equal(t, "request-2", stored.JudgeRequestID)
			}
			if tc.name == "invalid judge" {
				assert.Contains(t, stored.Error, `Judge response preview: "correct"`)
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

func TestQualityHistoryRetention(t *testing.T) {
	db, _ := qualityFixture(t, true)
	if common.UsingMainDatabase(common.DatabaseTypeMySQL) {
		// Historical deployments created the task and result tables with
		// different defaults; retention must protect running batches in both.
		require.NoError(t, db.Exec("ALTER TABLE quality_results MODIFY batch_task_id VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_general_ci").Error)
		require.NoError(t, db.Exec("ALTER TABLE system_tasks MODIFY task_id VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci").Error)
		require.NoError(t, db.Exec("ALTER TABLE system_task_locks MODIFY task_id VARCHAR(64) CHARACTER SET utf8mb4 COLLATE utf8mb4_unicode_ci").Error)
	}
	versionSQL := "SELECT version()"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		versionSQL = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
	t.Logf("database: %s %s", db.Dialector.Name(), version)
	if !common.UsingMainDatabase(common.DatabaseTypePostgreSQL) {
		db = db.Session(&gorm.Session{PrepareStmt: true})
		model.DB = db
	}
	assert.Equal(t, time.Minute, (&qualityTestHandler{}).Interval())

	now := time.Now().Unix()
	cutoff := now - int64((48 * time.Hour).Seconds())
	tasks := []model.SystemTask{
		{TaskID: "quality-old-success", Type: model.QualityTaskType, Status: model.SystemTaskStatusSucceeded, UpdatedAt: cutoff - 100},
		{TaskID: "quality-old-failure", Type: model.QualityTaskType, Status: model.SystemTaskStatusFailed, UpdatedAt: cutoff - 100},
		{TaskID: "quality-protected", Type: model.QualityTaskType, Status: model.SystemTaskStatusFailed, UpdatedAt: cutoff - 100},
		{TaskID: "quality-pending", Type: model.QualityTaskType, Status: model.SystemTaskStatusPending, UpdatedAt: cutoff - 100},
		{TaskID: "quality-running", Type: model.QualityTaskType, Status: model.SystemTaskStatusRunning, UpdatedAt: cutoff - 100},
		{TaskID: "quality-boundary", Type: model.QualityTaskType, Status: model.SystemTaskStatusSucceeded, UpdatedAt: cutoff},
		{TaskID: "quality-recent", Type: model.QualityTaskType, Status: model.SystemTaskStatusSucceeded, UpdatedAt: now},
		{TaskID: "unrelated-history", Type: model.SystemTaskTypeChannelLatency, Status: model.SystemTaskStatusSucceeded, UpdatedAt: cutoff - 100},
		{TaskID: "quality-latest", Type: model.QualityTaskType, Status: model.SystemTaskStatusSucceeded, UpdatedAt: cutoff - 100},
	}
	require.NoError(t, db.Create(&tasks).Error)
	results := []model.QualityResult{
		{BatchTaskID: tasks[0].TaskID, Status: "passed", StartedAt: cutoff - 100, FinishedAt: cutoff - 99},
		{BatchTaskID: tasks[1].TaskID, Status: "failed", StartedAt: cutoff - 100, FinishedAt: cutoff - 99},
		{BatchTaskID: tasks[2].TaskID, Status: "running", StartedAt: cutoff - 100},
		{Status: "rejected", StartedAt: cutoff - 100, FinishedAt: now},
		{Status: "pending", StartedAt: cutoff - 100, FinishedAt: cutoff},
		{Status: "passed", StartedAt: now - 60, FinishedAt: now},
		{Status: "pending", StartedAt: cutoff - 100}, // Legacy finished result with no finish timestamp.
	}
	require.NoError(t, db.Create(&results).Error)

	deleted, err := model.DeleteQualityTestHistoryBefore(cutoff, 1)
	require.NoError(t, err)
	assert.EqualValues(t, 2, deleted, "a pass deletes at most the requested number of rows per table")
	deleted, err = model.DeleteQualityTestHistoryBefore(cutoff, 100)
	require.NoError(t, err)
	assert.EqualValues(t, 3, deleted, "the rest of the expired results and finished batches are pruned")

	var resultIDs []int64
	require.NoError(t, db.Model(&model.QualityResult{}).Order("id").Pluck("id", &resultIDs).Error)
	assert.Equal(t, []int64{results[2].ID, results[3].ID, results[4].ID, results[5].ID}, resultIDs,
		"running, recently finished, boundary and recent results remain")
	var taskIDs []string
	require.NoError(t, db.Model(&model.SystemTask{}).Order("id").Pluck("task_id", &taskIDs).Error)
	assert.Equal(t, []string{tasks[2].TaskID, tasks[3].TaskID, tasks[4].TaskID, tasks[5].TaskID, tasks[6].TaskID, tasks[7].TaskID, tasks[8].TaskID}, taskIDs,
		"active, referenced, boundary, recent, unrelated and latest tasks remain")
	deleted, err = model.DeleteQualityTestHistoryBefore(cutoff, 100)
	require.NoError(t, err)
	assert.Zero(t, deleted, "repeated cleanup is idempotent")

	// The preserved terminated batch still lets the next worker recover the
	// interrupted result, even though it started more than two days ago.
	task, runner := qualityLease(t)
	(&qualityTestHandler{}).Run(context.Background(), task, runner)
	finished, err := model.GetSystemTaskByTaskID(task.TaskID)
	require.NoError(t, err)
	require.NotNil(t, finished)
	assert.Equal(t, model.SystemTaskStatusSucceeded, finished.Status)
	var recovered model.QualityResult
	require.NoError(t, db.First(&recovered, results[2].ID).Error)
	assert.Equal(t, "failed", recovered.Status)
	assert.Equal(t, "interrupted", recovered.FailureStage)
	deleted, err = model.DeleteQualityTestHistoryBefore(cutoff, 100)
	require.NoError(t, err)
	assert.EqualValues(t, 2, deleted, "the recovered batch and previous latest row can now be pruned")
	require.NoError(t, db.First(&recovered, results[2].ID).Error)
}

func TestQualityHistoryMaintenanceWithoutEnabledTests(t *testing.T) {
	db, _ := qualityFixture(t, false)
	old := time.Now().Add(-49 * time.Hour).Unix()
	tasks := []model.SystemTask{
		{TaskID: "expired", Type: model.QualityTaskType, Status: model.SystemTaskStatusSucceeded, UpdatedAt: old},
		{TaskID: "latest", Type: model.QualityTaskType, Status: model.SystemTaskStatusSucceeded},
	}
	require.NoError(t, db.Create(&tasks).Error)
	expired := model.QualityResult{Status: "passed", StartedAt: old, FinishedAt: old}
	require.NoError(t, db.Create(&expired).Error)
	handler := &qualityTestHandler{}
	assert.False(t, handler.Enabled())
	var count int64
	require.NoError(t, db.Model(&model.QualityResult{}).Count(&count).Error)
	assert.Zero(t, count, "maintenance runs with all tests disabled")
	require.NoError(t, db.Model(&model.SystemTask{}).Where("task_id = ?", "expired").Count(&count).Error)
	assert.Zero(t, count)

	expired.ID = 0
	require.NoError(t, db.Create(&expired).Error)
	assert.False(t, handler.Enabled())
	require.NoError(t, db.Model(&model.QualityResult{}).Count(&count).Error)
	assert.EqualValues(t, 1, count, "the scheduler's two-second polls must not repeat maintenance within a minute")
	handler.lastCheckAt = time.Now().Add(-time.Minute)
	assert.False(t, handler.Enabled())
	require.NoError(t, db.Model(&model.QualityResult{}).Count(&count).Error)
	assert.Zero(t, count, "the next minute resumes maintenance")
}

func TestQualitySchedulingSnapshotsAndLeases(t *testing.T) {
	db, target := qualityFixture(t, false)
	task, runner := qualityLease(t)
	now := time.Now().Unix()
	test := model.QualityTest{Name: "schedule", QualityTarget: target, JudgeModel: target.Model, JudgeInstructions: "old judge", Prompt: "Q", ExpectedAnswer: "A", IntervalMinutes: 30, Enabled: true}
	require.NoError(t, model.SaveQualityTest(&test))
	var persisted model.QualityTest
	require.NoError(t, db.First(&persisted, test.ID).Error)
	// A newly created enabled test is requested for an immediate first run.
	assert.InDelta(t, now, persisted.RequestedAt, 2)
	assert.InDelta(t, now+1800, persisted.NextRunAt, 2)
	result, err := model.ClaimQualityTest(test.ID, now, task.TaskID, runner)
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
	_, err = model.ClaimQualityTest(test.ID, now, task.TaskID, runner)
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
	newestResult, err := model.ClaimQualityTest(test.ID, now, newTask.TaskID, newestRunner)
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
	pausedResult, err := model.ClaimQualityTest(paused.ID, now, newTask.TaskID, newestRunner)
	require.NoError(t, err)
	assert.Nil(t, pausedResult, "a paused test must not run its cancelled first run")
	enabled := true
	require.NoError(t, model.UpdateQualityTestFlags(paused.ID, &enabled, nil))
	paused.Enabled = false
	require.NoError(t, model.SaveQualityTest(&paused))
	pausedResult, err = model.ClaimQualityTest(paused.ID, now, newTask.TaskID, newestRunner)
	require.NoError(t, err)
	assert.Nil(t, pausedResult)
}

func TestQualityPerTaskJudge(t *testing.T) {
	db, target := qualityFixture(t, true)
	var channel model.Channel
	require.NoError(t, db.Where("name = ?", "quality-model").First(&channel).Error)
	for _, name := range []string{"judge-one", "judge-two"} {
		for _, group := range []string{"default", "vip"} {
			require.NoError(t, db.Create(&model.Ability{Group: group, Model: name, ChannelId: channel.Id, Enabled: true}).Error)
		}
	}
	// Independent tasks must not require a valid global judge configuration.
	require.NoError(t, db.Create(&model.Option{Key: model.QualityJudgeOption, Value: "invalid JSON"}).Error)
	save := func(c *gin.Context) {
		c.Set("id", target.OwnerID)
		SaveQualityTest(c)
	}
	base := model.QualityTest{Name: "per-task", QualityTarget: target, Prompt: "6*7?", ExpectedAnswer: "42", IntervalMinutes: 30, Public: true, JudgeModel: "judge-one", JudgeInstructions: "Check arithmetic carefully"}
	for _, tc := range []struct{ name, model, instructions string }{
		{"missing model", "", "Check arithmetic"},
		{"missing instructions", "judge-one", " "},
		{"long instructions", "judge-one", strings.Repeat("x", 20001)},
		{"unavailable model", "unavailable", "Check arithmetic"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			test := base
			test.JudgeModel, test.JudgeInstructions = tc.model, tc.instructions
			rec := qualityAPI(t, save, "/tests", true, test, "")
			assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
		})
	}
	var token model.Token
	require.NoError(t, db.First(&token, target.TokenID).Error)
	var saved []model.QualityTest
	for _, tc := range []struct{ trigger, endpoint, group, model, instructions string }{
		{"created", "chat", "vip", "judge-one", "Only accept correct arithmetic. 用中文解释。"},
		{"manual", "responses", "default", "judge-two", "Accept equivalent mathematical expressions"},
		{"scheduled", "chat", "default", "judge-two", "Check each calculation step"},
		{"enabled", "responses", "vip", "judge-one", "Check the final numeric result"},
	} {
		t.Run(tc.trigger, func(t *testing.T) {
			test := base
			test.Name, test.Endpoint, test.Group = tc.trigger, tc.endpoint, tc.group
			test.JudgeModel, test.JudgeInstructions = tc.model, tc.instructions
			test.Enabled = tc.trigger == "created" || tc.trigger == "scheduled"
			rec := qualityAPI(t, save, "/tests", true, test, "")
			require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			require.True(t, gjson.GetBytes(rec.Body.Bytes(), "success").Bool(), rec.Body.String())
			test.ID = gjson.GetBytes(rec.Body.Bytes(), "data.id").Int()
			require.Positive(t, test.ID)
			switch tc.trigger {
			case "manual":
				rec = qualityAPI(t, RunQualityTest, "/run", true, nil, fmt.Sprint(test.ID))
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
				require.True(t, gjson.GetBytes(rec.Body.Bytes(), "success").Bool(), rec.Body.String())
			case "scheduled":
				require.NoError(t, db.Model(&test).Updates(map[string]any{"requested_at": 0, "next_run_at": time.Now().Unix() - 1}).Error)
			case "enabled":
				rec = qualityAPI(t, UpdateQualityTestFlags, "/flags", true, gin.H{"enabled": true}, fmt.Sprint(test.ID))
				require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
			}
			var calls atomic.Int32
			h := qualityTestHandler{relay: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				metadata, ok := common.GetQualityRequest(r.Context())
				assert.True(t, ok)
				assert.Equal(t, test.Group, metadata.Group)
				assert.Equal(t, "Bearer sk-"+token.Key, r.Header.Get("Authorization"))
				body, err := io.ReadAll(r.Body)
				assert.NoError(t, err)
				requestedModel := test.Model
				answer := "The answer is 42"
				if metadata.Stage == "judge" {
					requestedModel = test.JudgeModel
					instructions := gjson.GetBytes(body, "messages.0.content").String()
					if test.Endpoint == "responses" {
						instructions = gjson.GetBytes(body, "instructions").String()
					}
					assert.Contains(t, instructions, test.JudgeInstructions)
					answer = "{\"verdict\":\"correct\",\"reason\":\"Equivalent answer\"}"
				}
				assert.Equal(t, requestedModel, gjson.GetBytes(body, "model").String())
				w.Header().Set("Content-Type", "application/json")
				if test.Endpoint == "responses" {
					assert.Equal(t, "/v1/responses", r.URL.Path)
					_, _ = fmt.Fprintf(w, "{\"output\":[{\"type\":\"message\",\"content\":[{\"type\":\"output_text\",\"text\":%s}]}]}", common.GetJsonString(answer))
					return
				}
				assert.Equal(t, "/v1/chat/completions", r.URL.Path)
				_, _ = fmt.Fprintf(w, "{\"choices\":[{\"message\":{\"content\":%s}}]}", common.GetJsonString(answer))
			})}
			task, _, err := service.EnqueueSystemTask(model.QualityTaskType, nil)
			require.NoError(t, err)
			runner := "quality-per-task-runner"
			claimed, ok, err := model.ClaimSystemTask(task.ID, model.QualityTaskType, runner, time.Now().Unix()+600)
			require.NoError(t, err)
			require.True(t, ok)
			h.Run(context.Background(), claimed, runner)
			var result model.QualityResult
			require.NoError(t, db.Where("test_id = ?", test.ID).First(&result).Error)
			assert.Equal(t, "passed", result.Status, result.Error)
			assert.EqualValues(t, 2, calls.Load(), "test and judge each run once")
			var snapshot model.QualitySnapshot
			require.NoError(t, common.UnmarshalJsonStr(result.Snapshot, &snapshot))
			expectedTarget := test.QualityTarget
			expectedTarget.Model = test.JudgeModel
			assert.Equal(t, expectedTarget, snapshot.Judge.QualityTarget)
			assert.Equal(t, test.JudgeInstructions, snapshot.Judge.Instructions)
			saved = append(saved, test)
		})
	}
	require.Len(t, saved, 4)
	// Editing one task changes its next snapshot without changing other tasks
	// or a snapshot that an execution has already claimed.
	edited := saved[0]
	edited.JudgeModel, edited.JudgeInstructions = "judge-two", "Updated task-specific criteria"
	rec := qualityAPI(t, save, "/tests", true, edited, fmt.Sprint(edited.ID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	require.NoError(t, model.RequestQualityTest(edited.ID))
	task, runner := qualityLease(t)
	result, err := model.ClaimQualityTest(edited.ID, time.Now().Unix(), task.TaskID, runner)
	require.NoError(t, err)
	require.NotNil(t, result)
	edited.JudgeInstructions = "Criteria for the next execution"
	require.NoError(t, model.SaveQualityTest(&edited))
	var snapshot model.QualitySnapshot
	require.NoError(t, common.UnmarshalJsonStr(result.Snapshot, &snapshot))
	assert.Equal(t, "judge-two", snapshot.Judge.Model)
	assert.Equal(t, "Updated task-specific criteria", snapshot.Judge.Instructions)
	var unchanged model.QualityTest
	require.NoError(t, db.First(&unchanged, saved[1].ID).Error)
	assert.Equal(t, saved[1].JudgeInstructions, unchanged.JudgeInstructions)
	rec = qualityAPI(t, ListQualityTests, "/tests", true, nil, "")
	assert.Contains(t, rec.Body.String(), "Criteria for the next execution")
	rec = qualityAPI(t, ListQualityTests, "/tests", false, nil, "")
	assert.NotContains(t, rec.Body.String(), "judge_model")
	assert.NotContains(t, rec.Body.String(), "judge_instructions")
	assert.NotContains(t, rec.Body.String(), "token_id")
	// The shared task key must allow the selected judge model as well.
	require.NoError(t, db.Model(&token).Updates(map[string]any{"model_limits_enabled": true, "model_limits": target.Model}).Error)
	for name, operation := range map[string]gin.HandlerFunc{"run": RunQualityTest, "enable": UpdateQualityTestFlags} {
		rec = qualityAPI(t, operation, "/"+name, true, gin.H{"enabled": true}, fmt.Sprint(saved[1].ID))
		assert.Equal(t, http.StatusBadRequest, rec.Code, name)
	}
	base.Enabled = false
	rec = qualityAPI(t, save, "/tests", true, base, "")
	assert.Equal(t, http.StatusBadRequest, rec.Code, rec.Body.String())
	require.NoError(t, db.Model(&token).Update("model_limits_enabled", false).Error)
	// Existing tasks keep the complete legacy target, even when its endpoint
	// and group differ from the test's own settings.
	legacyTarget := target
	legacyTarget.Model, legacyTarget.Endpoint, legacyTarget.Group = "judge-two", "responses", "default"
	legacyJudge := model.QualityJudge{QualityTarget: legacyTarget, Instructions: "Legacy criteria"}
	data, err := common.Marshal(legacyJudge)
	require.NoError(t, err)
	require.NoError(t, db.Model(&model.Option{}).Where(&model.Option{Key: model.QualityJudgeOption}).Update("value", string(data)).Error)
	legacy := base
	legacy.Name, legacy.JudgeModel, legacy.JudgeInstructions = "legacy", "", ""
	require.NoError(t, model.SaveQualityTest(&legacy))
	rec = qualityAPI(t, RunQualityTest, "/run", true, nil, fmt.Sprint(legacy.ID))
	require.Equal(t, http.StatusOK, rec.Code, rec.Body.String())
	result, err = model.ClaimQualityTest(legacy.ID, time.Now().Unix(), task.TaskID, runner)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.NoError(t, common.UnmarshalJsonStr(result.Snapshot, &snapshot))
	assert.Equal(t, legacyJudge, snapshot.Judge)
}

func TestQualityDatabase(t *testing.T) {
	db, target := qualityFixture(t, true)
	versionSQL := "SELECT version()"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		versionSQL = "SELECT sqlite_version()"
	}
	var version string
	require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
	t.Logf("database: %s %s", db.Dialector.Name(), version)
	// Fresh schemas and repeated upgrades preserve rows, indexes and snapshots.
	require.NoError(t, db.AutoMigrate(&model.QualityTest{}, &model.QualityResult{}))
	test := model.QualityTest{Name: "migration", QualityTarget: target, JudgeModel: target.Model, JudgeInstructions: strings.Repeat("\r", 19999) + "X", Prompt: strings.Repeat("\n", 20000), ExpectedAnswer: strings.Repeat("\t", 20000), IntervalMinutes: 30, Public: true}
	require.NoError(t, model.SaveQualityTest(&test))
	task, runner := qualityLease(t)
	require.NoError(t, model.RequestQualityTest(test.ID))
	result, err := model.ClaimQualityTest(test.ID, time.Now().Unix(), task.TaskID, runner)
	require.NoError(t, err)
	require.NotNil(t, result)
	require.Greater(t, len(result.Snapshot), 65535)
	var configured model.QualityTest
	require.NoError(t, db.First(&configured, test.ID).Error)
	assert.Equal(t, test.JudgeModel, configured.JudgeModel)
	assert.Equal(t, test.JudgeInstructions, configured.JudgeInstructions)
	// Simulate the prior schema without per-task judge settings.
	for _, column := range []string{"judge_model", "judge_instructions"} {
		require.NoError(t, db.Migrator().DropColumn(&model.QualityTest{}, column))
	}
	// Also preserve the existing manual review migration regression.
	reviewColumns := []string{"auto_status", "review_note", "reviewed_by", "reviewed_at"}
	for _, column := range reviewColumns {
		require.NoError(t, db.Migrator().DropColumn(&model.QualityResult{}, column))
	}
	for range 2 {
		require.NoError(t, db.AutoMigrate(&model.QualityTest{}, &model.QualityResult{}))
	}
	// Production upgrades start in a new process. Reconnect so PostgreSQL does
	// not reuse a prepared SELECT * from before the simulated schema change.
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxIdleConns(0)
	sqlDB.SetMaxIdleConns(2)
	for _, column := range reviewColumns {
		assert.True(t, db.Migrator().HasColumn(&model.QualityResult{}, column), column)
	}
	var stored model.QualityResult
	require.NoError(t, db.First(&stored, result.ID).Error)
	assert.Equal(t, result.Snapshot, stored.Snapshot)
	assert.Empty(t, stored.AutoStatus, "existing results start without a manual review")
	var upgraded model.QualityTest
	require.NoError(t, db.First(&upgraded, test.ID).Error)
	assert.Equal(t, test.Prompt, upgraded.Prompt)
	assert.Equal(t, test.ExpectedAnswer, upgraded.ExpectedAnswer)
	assert.Empty(t, upgraded.JudgeModel)
	assert.Empty(t, upgraded.JudgeInstructions)
	upgraded.JudgeModel = target.Model
	upgraded.JudgeInstructions = strings.Repeat("按参考答案判题。", 500)
	require.NoError(t, model.SaveQualityTest(&upgraded))
	configured = model.QualityTest{}
	require.NoError(t, db.First(&configured, test.ID).Error)
	assert.Equal(t, upgraded.JudgeModel, configured.JudgeModel)
	assert.Equal(t, upgraded.JudgeInstructions, configured.JudgeInstructions)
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
	test := model.QualityTest{Name: "billing", QualityTarget: target, JudgeModel: target.Model, JudgeInstructions: "Judge arithmetic", Prompt: "6*7?", ExpectedAnswer: "42", IntervalMinutes: 30, RequestedAt: time.Now().Unix()}
	require.NoError(t, db.Create(&test).Error)
	result, err := model.ClaimQualityTest(test.ID, time.Now().Unix(), task.TaskID, runner)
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
	db, target := qualityFixture(t, true)
	var version string
	versionSQL := "SELECT VERSION()"
	if common.UsingMainDatabase(common.DatabaseTypeSQLite) {
		versionSQL = "SELECT sqlite_version()"
	}
	require.NoError(t, db.Raw(versionSQL).Scan(&version).Error)
	t.Logf("%s database version: %s", common.MainDatabaseType(), version)
	test := model.QualityTest{Name: "review", QualityTarget: target, Public: true}
	require.NoError(t, db.Create(&test).Error)
	now := time.Now().Unix()
	judgeFailed := model.QualityResult{TestID: test.ID, Status: "pending", FailureStage: "judge", Error: "Model returned an error", StartedAt: now - 10}
	running := model.QualityResult{TestID: test.ID, Status: "running", StartedAt: now - 7200}
	require.NoError(t, db.Create(&running).Error)
	require.NoError(t, db.Create(&judgeFailed).Error)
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

	// Confirmed bad answers are distinct from request failures.
	rec = qualityAPI(t, ReviewQualityResult, "/review", true, gin.H{"status": "rejected", "note": "internal note"}, id)
	require.Equal(t, 200, rec.Code)
	require.NoError(t, db.First(&stored, judgeFailed.ID).Error)
	assert.Equal(t, "rejected", stored.Status)
	assert.Equal(t, "pending", stored.AutoStatus)

	// Counts, the timeline and filtered history use the reviewed status.
	rec = qualityAPI(t, QualitySummary, "/summary", false, nil, "")
	require.Equal(t, 200, rec.Code)
	assert.Equal(t, int64(1), gjson.GetBytes(rec.Body.Bytes(), "data.counts.rejected").Int())
	assert.Zero(t, gjson.GetBytes(rec.Body.Bytes(), "data.counts.failed").Int())
	assert.Zero(t, gjson.GetBytes(rec.Body.Bytes(), "data.counts.pending").Int())
	assert.Equal(t, "rejected", gjson.GetBytes(rec.Body.Bytes(), fmt.Sprintf("data.timeline.%d.#(status==rejected).status", test.ID)).String())
	rec = qualityAPI(t, ListQualityTests, "/tests", false, nil, "")
	assert.Equal(t, "rejected", gjson.GetBytes(rec.Body.Bytes(), "data.0.latest_status").String())
	rec = qualityAPI(t, ListQualityResults, "/results?status=rejected", false, nil, "")
	require.Equal(t, 200, rec.Code)
	assert.Equal(t, int64(1), gjson.GetBytes(rec.Body.Bytes(), "data.total").Int())
	assert.NotContains(t, rec.Body.String(), "internal note", "public viewers do not see review notes")
	reviewed := gjson.GetBytes(rec.Body.Bytes(), fmt.Sprintf("data.items.#(id==%d)", judgeFailed.ID))
	assert.Equal(t, "rejected", reviewed.Get("status").String())
	assert.Equal(t, "pending", reviewed.Get("auto_status").String())
	assert.NotZero(t, reviewed.Get("reviewed_at").Int())
	shared := qualityAPI(t, func(c *gin.Context) {
		c.Set("quality_share", true)
		ListQualityResults(c)
	}, "/results?status=rejected", false, nil, "")
	require.Equal(t, 200, shared.Code)
	assert.Equal(t, "rejected", gjson.GetBytes(shared.Body.Bytes(), "data.items.0.status").String())
	assert.NotContains(t, shared.Body.String(), "internal note")

	rec = qualityAPI(t, RevertQualityResultReview, "/review", true, nil, id)
	require.Equal(t, 200, rec.Code)
	require.NoError(t, db.First(&stored, judgeFailed.ID).Error)
	assert.Equal(t, "pending", stored.Status, "reverting restores the automatic outcome")
	assert.Empty(t, stored.AutoStatus)
	assert.Empty(t, stored.ReviewNote)
	assert.Zero(t, stored.ReviewedAt)
}
