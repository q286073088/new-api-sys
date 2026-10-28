package model

import (
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/dto"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/schema"
)

func TestTaskPluginChannelSelectionFiltersBothCachePaths(t *testing.T) {
	truncateTables(t)
	priority := int64(0)
	weight := uint(1)
	baseURL := "https://example.com"
	alphaSetting := `{"task_plugin_key":"alpha"}`
	betaSetting := `{"task_plugin_key":"beta"}`
	channels := []Channel{
		{Id: 900001, Type: constant.ChannelTypeTaskPlugin, Status: common.ChannelStatusEnabled, Name: "alpha", Models: "shared", Group: "default", Priority: &priority, Weight: &weight, BaseURL: &baseURL, Setting: &alphaSetting},
		{Id: 900002, Type: constant.ChannelTypeTaskPlugin, Status: common.ChannelStatusEnabled, Name: "beta", Models: "shared", Group: "default", Priority: &priority, Weight: &weight, BaseURL: &baseURL, Setting: &betaSetting},
		{Id: 900003, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled, Name: "ordinary", Models: "ordinary", Group: "default", Priority: &priority, Weight: &weight},
		{Id: 900004, Type: constant.ChannelTypeKling, Status: common.ChannelStatusEnabled, Name: "legacy-alpha", Models: "legacy", Group: "default", Priority: &priority, Weight: &weight},
		{Id: 900005, Type: constant.ChannelTypeJimeng, Status: common.ChannelStatusEnabled, Name: "legacy-beta", Models: "legacy", Group: "default", Priority: &priority, Weight: &weight},
	}
	for i := range channels {
		require.NoError(t, channels[i].Insert())
	}

	selected, err := GetChannel("default", "shared", 0, identityFilters("alpha", nil))
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, "alpha", selected.Name)
	selected, err = GetChannel("default", "shared", 0, identityFilters("", nil))
	require.NoError(t, err)
	assert.Nil(t, selected)
	selected, err = GetChannel("default", "ordinary", 0, identityFilters("", nil))
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, "ordinary", selected.Name)
	selected, err = GetChannel("default", "legacy", 0, identityFilters("legacy-alpha", []int{constant.ChannelTypeKling}))
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, "legacy-alpha", selected.Name)
	selected, err = GetChannel("default", "legacy", 0, identityFilters("legacy-alpha", []int{constant.ChannelTypeKling, constant.ChannelTypeJimeng}))
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Contains(t, []string{"legacy-alpha", "legacy-beta"}, selected.Name)
}

func TestChannelRetryExhaustsSamePriorityBeforeDowngrading(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{NamingStrategy: schema.NamingStrategy{
				TablePrefix: fmt.Sprintf("channel_retry_%d_", time.Now().UnixNano()),
			}})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			sqlDB.SetMaxOpenConns(1)
			previousDB, previousType, previousCache := DB, common.MainDatabaseType(), common.MemoryCacheEnabled
			DB = db
			common.SetMainDatabaseType(common.DatabaseType(dialect))
			initCol()
			t.Cleanup(func() {
				assert.NoError(t, db.Migrator().DropTable(&Ability{}, &Channel{}))
				DB = previousDB
				common.SetMainDatabaseType(previousType)
				common.MemoryCacheEnabled = previousCache
				initCol()
				if previousCache {
					InitChannelCache()
				}
				assert.NoError(t, sqlDB.Close())
			})
			require.NoError(t, db.AutoMigrate(&Channel{}, &Ability{}))
			var version string
			versionQuery := "SELECT version()"
			if dialect == "sqlite" {
				versionQuery = "SELECT sqlite_version()"
			}
			require.NoError(t, db.Raw(versionQuery).Scan(&version).Error)
			t.Logf("database version: %s", version)

			const modelName = "priority-retry-model"
			for _, channel := range []Channel{
				{Id: 930001, Type: constant.ChannelTypeOpenAI, Key: "key-930001", Models: modelName, Group: "default", Status: common.ChannelStatusEnabled, Priority: common.GetPointer[int64](10), Weight: common.GetPointer[uint](100)},
				{Id: 930002, Type: constant.ChannelTypeOpenAI, Key: "key-930002", Models: modelName, Group: "default", Status: common.ChannelStatusEnabled, Priority: common.GetPointer[int64](10), Weight: common.GetPointer[uint](100)},
				{Id: 930003, Type: constant.ChannelTypeOpenAI, Key: "key-930003", Models: modelName, Group: "default", Status: common.ChannelStatusEnabled, Priority: common.GetPointer[int64](5), Weight: common.GetPointer[uint](100)},
			} {
				require.NoError(t, channel.Insert())
			}

			for _, useCache := range []bool{false, true} {
				for _, disableFailed := range []bool{false, true} {
					t.Run(fmt.Sprintf("cache_%t/disable_failed_%t", useCache, disableFailed), func(t *testing.T) {
						common.MemoryCacheEnabled = useCache
						if useCache {
							InitChannelCache()
						}
						tried := make(map[int]struct{})
						first, err := GetRandomSatisfiedChannelExcluding("default", modelName, 0, nil, tried)
						require.NoError(t, err)
						require.NotNil(t, first)
						assert.Contains(t, []int{930001, 930002}, first.Id)
						tried[first.Id] = struct{}{}
						if disableFailed {
							require.NoError(t, db.Model(&Channel{}).Where("id = ?", first.Id).Update("status", common.ChannelStatusAutoDisabled).Error)
							require.NoError(t, db.Model(&Ability{}).Where("channel_id = ?", first.Id).Update("enabled", false).Error)
							CacheUpdateChannelStatus(first.Id, common.ChannelStatusAutoDisabled)
							t.Cleanup(func() {
								assert.NoError(t, db.Model(&Channel{}).Where("id = ?", first.Id).Update("status", common.ChannelStatusEnabled).Error)
								assert.NoError(t, db.Model(&Ability{}).Where("channel_id = ?", first.Id).Update("enabled", true).Error)
							})
						}

						second, err := GetRandomSatisfiedChannelExcluding("default", modelName, 1, nil, tried)
						require.NoError(t, err)
						require.NotNil(t, second)
						require.Contains(t, []int{930001, 930002}, second.Id, "a disabled failed channel must not skip its same-priority sibling")
						assert.NotEqual(t, first.Id, second.Id)
						tried[second.Id] = struct{}{}

						third, err := GetRandomSatisfiedChannelExcluding("default", modelName, 2, nil, tried)
						require.NoError(t, err)
						require.NotNil(t, third)
						assert.Equal(t, 930003, third.Id)
						tried[third.Id] = struct{}{}

						fallback, err := GetRandomSatisfiedChannelExcluding("default", modelName, 3, nil, tried)
						require.NoError(t, err)
						require.NotNil(t, fallback)
						assert.Equal(t, 930003, fallback.Id, "exhausted candidates retain the existing lowest-priority fallback")
					})
				}
			}
		})
	}
}

func TestRandomChannelSelectionReturnsCacheConsistencyError(t *testing.T) {
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	channelSyncLock.Lock()
	originalGroups := group2model2channels
	originalChannels := channelsIDM
	group2model2channels = map[string]map[string][]int{
		"default": {"cache-consistency-model": {940001, 940002}},
	}
	channelsIDM = map[int]*Channel{
		940001: {Id: 940001, Priority: common.GetPointer[int64](10)},
	}
	channelSyncLock.Unlock()
	common.MemoryCacheEnabled = true
	t.Cleanup(func() {
		channelSyncLock.Lock()
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
		group2model2channels = originalGroups
		channelsIDM = originalChannels
		channelSyncLock.Unlock()
	})

	selected, err := GetRandomSatisfiedChannelExcluding("default", "cache-consistency-model", 0, nil, nil)
	assert.Nil(t, selected)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "940002")
}

func TestGetChannelReturnsDatabaseErrorsFromFilterLookup(t *testing.T) {
	truncateTables(t)
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = false
	t.Cleanup(func() { common.MemoryCacheEnabled = originalMemoryCacheEnabled })

	priority := int64(0)
	weight := uint(1)
	channel := Channel{
		Id: 950001, Type: constant.ChannelTypeOpenAI, Status: common.ChannelStatusEnabled,
		Models: "filter-error-model", Group: "default", Priority: &priority, Weight: &weight,
	}
	require.NoError(t, channel.Insert())

	selectionErr := errors.New("injected channel lookup error")
	callbackName := "test:channel_filter_lookup_error"
	require.NoError(t, DB.Callback().Query().Before("gorm:query").Register(callbackName, func(tx *gorm.DB) {
		if tx.Statement.Table == "channels" {
			tx.AddError(selectionErr)
		}
	}))
	t.Cleanup(func() { require.NoError(t, DB.Callback().Query().Remove(callbackName)) })

	selected, err := GetChannel("default", "filter-error-model", 0, []dto.ChannelFilter{{Kind: dto.FilterResponsesWebSocket}})
	assert.Nil(t, selected)
	require.ErrorIs(t, err, selectionErr)
}

func TestGetChannelReturnsConsistencyErrorForOrphanAbility(t *testing.T) {
	truncateTables(t)
	originalMainDatabaseType := common.MainDatabaseType()
	originalMemoryCacheEnabled := common.MemoryCacheEnabled
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		common.SetMainDatabaseType(originalMainDatabaseType)
		common.MemoryCacheEnabled = originalMemoryCacheEnabled
	})

	const orphanChannelID = 960001
	priority := int64(0)
	require.NoError(t, DB.Create(&Ability{
		Group: "default", Model: "orphan-ability-model", ChannelId: orphanChannelID,
		Enabled: true, Priority: &priority,
	}).Error)

	for _, test := range []struct {
		name    string
		filters []dto.ChannelFilter
	}{
		{name: "without_filters"},
		{name: "with_filters", filters: []dto.ChannelFilter{{Kind: dto.FilterResponsesWebSocket}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			selected, err := GetChannel("default", "orphan-ability-model", 0, test.filters)
			assert.Nil(t, selected)
			require.Error(t, err, "missing channel rows must not be mistaken for an empty group")
			if len(test.filters) > 0 {
				assert.Contains(t, err.Error(), "960001")
			}
		})
	}
}

func identityFilters(key string, channelTypes []int) []dto.ChannelFilter {
	return []dto.ChannelFilter{{
		Kind:                   dto.FilterTaskPluginIdentity,
		TaskPluginKey:          key,
		TaskPluginChannelTypes: channelTypes,
	}}
}

func TestSharedPluginKeysFilterBothChannelSources(t *testing.T) {
	truncateTables(t)
	originalMemoryCache := common.MemoryCacheEnabled
	common.MemoryCacheEnabled = true
	t.Cleanup(func() { common.MemoryCacheEnabled = originalMemoryCache; InitChannelCache() })
	filters := []dto.ChannelFilter{{Kind: dto.FilterTaskPluginIdentity, TaskPluginKey: "alpha", TaskPluginKeys: []string{"alpha", "beta"}}}
	var abilities []Ability
	for index, key := range []string{"alpha", "beta", "unrelated"} {
		setting := `{"task_plugin_key":"` + key + `"}`
		channel := Channel{Id: 910001 + index, Type: constant.ChannelTypeTaskPlugin, Status: common.ChannelStatusEnabled, Name: key, Models: "shared", Group: "default", Setting: &setting}
		require.NoError(t, channel.Insert())
		abilities = append(abilities, Ability{ChannelId: channel.Id, Model: "shared", Group: "default", Enabled: true})
		matches, _ := ChannelSatisfiesFilters(&channel, "shared", filters)
		assert.Equal(t, index < 2, matches)
	}
	filteredAbilities, err := filterAbilitiesByConstraints(abilities, "shared", filters)
	require.NoError(t, err)
	assert.Equal(t, abilities[:2], filteredAbilities)
	InitChannelCache()
	channelSyncLock.RLock()
	kept, emptied := filterCandidateIDs([]int{910001, 910002, 910003}, "shared", filters)
	channelSyncLock.RUnlock()
	assert.Equal(t, []int{910001, 910002}, kept)
	assert.Empty(t, emptied)
}

func TestNewAPIChannelServesExtendedTaskPlugins(t *testing.T) {
	truncateTables(t)
	priority := int64(0)
	weight := uint(1)
	baseURL := "https://gateway.example"
	extended := `{"task_extend_plugin_keys":["alpha","gamma"]}`
	single := `{"task_plugin_key":"delta"}`
	channels := []Channel{
		{Id: 920001, Type: constant.ChannelTypeNewAPI, Status: common.ChannelStatusEnabled, Name: "gateway", Models: "shared,chat", Group: "default", Priority: &priority, Weight: &weight, BaseURL: &baseURL, Setting: &extended},
		{Id: 920002, Type: constant.ChannelTypeNewAPI, Status: common.ChannelStatusEnabled, Name: "gateway-single", Models: "shared", Group: "default", Priority: &priority, Weight: &weight, BaseURL: &baseURL, Setting: &single},
	}
	for i := range channels {
		require.NoError(t, channels[i].Insert())
	}

	selected, err := GetChannel("default", "shared", 0, identityFilters("alpha", nil))
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, "gateway", selected.Name)
	selected, err = GetChannel("default", "shared", 0, identityFilters("delta", nil))
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, "gateway-single", selected.Name, "a single task_plugin_key still binds a New API channel")
	selected, err = GetChannel("default", "shared", 0, identityFilters("beta", nil))
	require.NoError(t, err)
	assert.Nil(t, selected, "unbound plugins never reach the gateway channel")
	shared := []dto.ChannelFilter{{Kind: dto.FilterTaskPluginIdentity, TaskPluginKey: "beta", TaskPluginKeys: []string{"beta", "gamma"}}}
	selected, err = GetChannel("default", "shared", 0, shared)
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, "gateway", selected.Name, "a bound shared-model candidate admits the channel")
	selected, err = GetChannel("default", "chat", 0, identityFilters("", nil))
	require.NoError(t, err)
	require.NotNil(t, selected)
	assert.Equal(t, "gateway", selected.Name, "requests without a pinned plugin keep using the gateway")
}
