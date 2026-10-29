package service

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupChannelSelectAutoGroupsTest(t *testing.T) *gorm.DB {
	t.Helper()

	originalDB := model.DB
	originalMainDatabaseType := common.MainDatabaseType()
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	originalRetryTimes := common.RetryTimes
	originalAutoGroups := setting.AutoGroups2JsonString()
	originalUsableGroups := setting.UserUsableGroups2JSONString()
	originalGroupRatios := ratio_setting.GroupRatio2JSONString()
	originalMaxTokenAutoGroups := setting.GetMaxTokenAutoGroups()

	dsn := fmt.Sprintf("file:%s?mode=memory&cache=shared", strings.ReplaceAll(t.Name(), "/", "_"))
	db, err := gorm.Open(sqlite.Open(dsn), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Channel{}, &model.Ability{}))
	model.DB = db
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	common.MemoryCacheEnabled = true
	common.RetryTimes = 0

	require.NoError(t, setting.UpdateAutoGroupsByJsonString(`[]`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default","vip":"VIP"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"vip":2}`))
	require.NoError(t, setting.UpdateMaxTokenAutoGroups("2"))

	t.Cleanup(func() {
		model.DB = originalDB
		common.SetMainDatabaseType(originalMainDatabaseType)
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		common.RetryTimes = originalRetryTimes
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(originalAutoGroups))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(originalUsableGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(originalGroupRatios))
		require.NoError(t, setting.UpdateMaxTokenAutoGroups(fmt.Sprintf("%d", originalMaxTokenAutoGroups)))

		if originalMemoryCacheEnabled && originalDB != nil &&
			originalDB.Migrator().HasTable(&model.Channel{}) && originalDB.Migrator().HasTable(&model.Ability{}) {
			model.InitChannelCache()
		}
		sqlDB, err := db.DB()
		if err == nil {
			require.NoError(t, sqlDB.Close())
		}
	})

	return db
}

func createChannelSelectAutoGroupsChannel(t *testing.T, db *gorm.DB, id int, group, modelName string) {
	t.Helper()
	createChannelSelectChannel(t, db, id, group, modelName, 0)
}

func createChannelSelectChannel(t *testing.T, db *gorm.DB, id int, group, modelName string, priority int64) {
	t.Helper()
	weight := uint(100)
	require.NoError(t, db.Create(&model.Channel{
		Id:       id,
		Type:     constant.ChannelTypeOpenAI,
		Key:      fmt.Sprintf("key-%d", id),
		Status:   common.ChannelStatusEnabled,
		Name:     fmt.Sprintf("channel-%d", id),
		Weight:   &weight,
		Models:   modelName,
		Group:    group,
		Priority: &priority,
	}).Error)
	require.NoError(t, db.Create(&model.Ability{
		Group:     group,
		Model:     modelName,
		ChannelId: id,
		Enabled:   true,
		Priority:  &priority,
		Weight:    weight,
	}).Error)
}

func TestChannelRetryExhaustsSamePriorityBeforeDowngrading(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	oldRetryConfig := operation_setting.ModelRetryTimesJSON()
	t.Cleanup(func() { require.NoError(t, operation_setting.UpdateModelRetryTimes(oldRetryConfig)) })
	require.NoError(t, operation_setting.UpdateModelRetryTimes(`{}`))
	const modelName = "priority-retry-model"
	createChannelSelectChannel(t, db, 2201, "default", modelName, 10)
	createChannelSelectChannel(t, db, 2202, "default", modelName, 10)
	createChannelSelectChannel(t, db, 2203, "default", modelName, 5)
	createChannelSelectChannel(t, db, 2204, "default", modelName, 20)
	require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", 2204).Update("status", common.ChannelStatusManuallyDisabled).Error)
	require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ?", 2204).Update("enabled", false).Error)

	gin.SetMode(gin.TestMode)
	for _, retryBudget := range []int{0, 2} {
		t.Run(fmt.Sprintf("retries_%d", retryBudget), func(t *testing.T) {
			common.MemoryCacheEnabled = true
			common.RetryTimes = retryBudget
			model.InitChannelCache()

			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
			retry := &RetryParam{
				Ctx:        ctx,
				TokenGroup: "default",
				ModelName:  modelName,
				Retry:      common.GetPointer(0),
			}
			var sequence []int
			for ; retry.GetRemainingRetries() >= 0; retry.IncreaseRetry() {
				channel, _, err := CacheGetRandomSatisfiedChannel(retry)
				require.NoError(t, err)
				require.NotNil(t, channel)
				sequence = append(sequence, channel.Id)
				retry.MarkAttemptedChannel(channel.Id)

				upstreamErr := types.NewErrorWithStatusCode(errors.New("injected retryable upstream error"), types.ErrorCodeBadResponseStatusCode, http.StatusBadGateway)
				if DecideRelayRetry(ctx, upstreamErr, retry.GetRemainingRetries()).Action != "retry" {
					break
				}
			}

			if retryBudget == 0 {
				require.Len(t, sequence, 1, "RetryTimes is additional retries after the initial attempt")
				assert.Contains(t, []int{2201, 2202}, sequence[0])
				return
			}
			require.Len(t, sequence, 3)
			assert.Contains(t, []int{2201, 2202}, sequence[0])
			assert.Contains(t, []int{2201, 2202}, sequence[1])
			assert.NotEqual(t, sequence[0], sequence[1], "same-priority channels are tried before downgrade")
			assert.Equal(t, 2203, sequence[2], "lower priority is used only after the current priority is exhausted")
		})
	}
}

func TestAutoGroupSelectionReturnsDatabaseErrors(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	selectionErr := errors.New("injected channel selection database error")
	callbackName := "test:channel_selection_error"
	selectionQueries := 0
	require.NoError(t, db.Callback().Query().Before("gorm:query").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement.Table == "abilities" {
			selectionQueries++
			tx.AddError(selectionErr)
		}
	}))
	t.Cleanup(func() { require.NoError(t, db.Callback().Query().Remove(callbackName)) })
	common.MemoryCacheEnabled = false

	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
	common.SetContextKey(ctx, constant.ContextKeyTokenAutoGroups, []string{"vip", "default"})

	_, _, selectErr := SelectChannelForRequest(ctx, "database-error-model", &RetryParam{
		Ctx:        ctx,
		TokenGroup: "auto",
		ModelName:  "database-error-model",
		Retry:      common.GetPointer(0),
	})
	require.NotNil(t, selectErr)
	assert.Equal(t, 503, selectErr.StatusCode)
	assert.Equal(t, types.ErrorCodeGetChannelFailed, selectErr.Code)
	assert.Contains(t, selectErr.Params["Error"], selectionErr.Error())
	assert.Equal(t, 1, selectionQueries, "selection errors must stop immediately instead of querying the next group")
}

func TestCacheGetRandomSatisfiedChannelUsesTokenAutoGroupsWhenGlobalAutoIsEmpty(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	const modelName = "auto-groups-runtime-model"
	createChannelSelectAutoGroupsChannel(t, db, 2101, "vip", modelName)
	createChannelSelectAutoGroupsChannel(t, db, 2102, "vip", modelName)
	createChannelSelectAutoGroupsChannel(t, db, 2103, "default", "another-model")
	model.InitChannelCache()

	gin.SetMode(gin.TestMode)
	ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
	common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
	common.SetContextKey(ctx, constant.ContextKeyTokenAutoGroups, []string{"vip", "default"})

	retry := 0
	param := &RetryParam{
		Ctx:         ctx,
		TokenGroup:  "auto",
		ModelName:   modelName,
		RequestPath: "/v1/chat/completions",
		Retry:       &retry,
	}

	first, selectedGroup, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, first)
	assert.Contains(t, []int{2101, 2102}, first.Id)
	assert.Equal(t, "vip", selectedGroup)
	assert.Equal(t, "vip", common.GetContextKeyString(ctx, constant.ContextKeyAutoGroup))
	assert.Empty(t, setting.GetAutoGroups(), "the selection must not depend on the global Auto list")
	param.MarkAttemptedChannel(first.Id)

	param.IncreaseRetry()
	second, selectedGroup, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, second)
	assert.NotEqual(t, first.Id, second.Id, "retry should rotate within the selected group")
	assert.Contains(t, []int{2101, 2102}, second.Id)
	assert.Equal(t, "vip", selectedGroup)
	assert.Equal(t, "vip", common.GetContextKeyString(ctx, constant.ContextKeyAutoGroup))

	param.MarkAttemptedChannel(second.Id)
	param.IncreaseRetry()
	third, selectedGroup, err := CacheGetRandomSatisfiedChannel(param)
	require.NoError(t, err)
	require.NotNil(t, third, "retry should not move to a group without the model")
	assert.Contains(t, []int{2101, 2102}, third.Id)
	assert.Equal(t, "vip", selectedGroup)
	assert.Equal(t, "vip", common.GetContextKeyString(ctx, constant.ContextKeyAutoGroup))

	model.CacheUpdateChannelStatus(2101, common.ChannelStatusManuallyDisabled)
	model.CacheUpdateChannelStatus(2102, common.ChannelStatusManuallyDisabled)
	_, _, selectErr := SelectChannelForRequest(ctx, modelName, param)
	require.NotNil(t, selectErr)
	assert.True(t, selectErr.NoAvailableChannel)
	assert.Equal(t, "vip", selectErr.Params["Group"], "retry exhaustion should report the selected group")
}

func TestAutoGroupRetryKeepsGroupAcrossRetryParamInstances(t *testing.T) {
	const modelName = "auto-group-retry-lifecycle-model"
	gin.SetMode(gin.TestMode)
	for _, tc := range []struct {
		name, nextGroupModel string
	}{
		{"next_group_without_model", "another-model"},
		{"next_group_with_model", modelName},
	} {
		t.Run(tc.name, func(t *testing.T) {
			db := setupChannelSelectAutoGroupsTest(t)
			createChannelSelectAutoGroupsChannel(t, db, 2111, "vip", modelName)
			createChannelSelectAutoGroupsChannel(t, db, 2113, "vip", modelName)
			createChannelSelectAutoGroupsChannel(t, db, 2112, "default", tc.nextGroupModel)
			model.InitChannelCache()

			ctx, _ := gin.CreateTestContext(httptest.NewRecorder())
			common.SetContextKey(ctx, constant.ContextKeyUserGroup, "default")
			common.SetContextKey(ctx, constant.ContextKeyTokenAutoGroups, []string{"vip", "default"})

			firstChannel, selectedGroup, selectErr := SelectChannelForRequest(ctx, modelName, &RetryParam{
				Ctx: ctx, TokenGroup: "auto", ModelName: modelName, Retry: common.GetPointer(0),
			})
			require.Nil(t, selectErr)
			require.NotNil(t, firstChannel)
			assert.Contains(t, []int{2111, 2113}, firstChannel.Id)
			assert.Equal(t, "vip", selectedGroup)

			// The relay controller creates a new RetryParam after middleware selection.
			model.CacheUpdateChannelStatus(firstChannel.Id, common.ChannelStatusManuallyDisabled)
			retryChannel, retrySelectedGroup, err := CacheGetRandomSatisfiedChannel(&RetryParam{
				Ctx: ctx, TokenGroup: "auto", ModelName: modelName, Retry: common.GetPointer(1),
			})
			require.NoError(t, err)
			require.NotNil(t, retryChannel)
			assert.NotEqual(t, firstChannel.Id, retryChannel.Id)
			assert.Equal(t, "vip", retrySelectedGroup)

			model.CacheUpdateChannelStatus(retryChannel.Id, common.ChannelStatusManuallyDisabled)
			exhaustedAttempt := &RetryParam{
				Ctx: ctx, TokenGroup: "auto", ModelName: modelName, Retry: common.GetPointer(2),
			}
			channel, group, err := CacheGetRandomSatisfiedChannel(exhaustedAttempt)
			require.NoError(t, err)
			assert.Nil(t, channel, "an available channel in a later group must not be used")
			assert.Equal(t, "vip", group)
			_, _, selectErr = SelectChannelForRequest(ctx, modelName, exhaustedAttempt)
			require.NotNil(t, selectErr)
			assert.True(t, selectErr.NoAvailableChannel)
			assert.Equal(t, "vip", selectErr.Params["Group"])
		})
	}
}

func TestAutoGroupsRouteDisjointModelsByOrderedAvailability(t *testing.T) {
	db := setupChannelSelectAutoGroupsTest(t)
	createChannelSelectAutoGroupsChannel(t, db, 101, "default", "gpt-5.6-sol")
	createChannelSelectAutoGroupsChannel(t, db, 102, "vip", "deepseek-v4-flash")
	model.InitChannelCache()
	for _, tc := range []struct {
		name, group string
		id          int
	}{{"gpt-5.6-sol", "default", 101}, {"deepseek-v4-flash", "vip", 102}} {
		t.Run(tc.name, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			common.SetContextKey(c, constant.ContextKeyUserGroup, "default")
			common.SetContextKey(c, constant.ContextKeyTokenAutoGroups, []string{"default", "vip"})
			channel, group, err := CacheGetRandomSatisfiedChannel(&RetryParam{Ctx: c, ModelName: tc.name, TokenGroup: "auto"})
			require.NoError(t, err)
			require.NotNil(t, channel)
			assert.Equal(t, tc.id, channel.Id)
			assert.Equal(t, tc.group, group)
		})
	}
}
