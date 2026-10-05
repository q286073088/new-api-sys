package model

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	filterdto "github.com/QuantumNous/new-api/dto"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

func TestGroupSettingsDatabaseCompatibility(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(filepath.Join(t.TempDir(), "group-settings.db"))
			case "mysql":
				if os.Getenv("TEST_MYSQL_DSN") == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(os.Getenv("TEST_MYSQL_DSN"))
			case "postgres":
				if os.Getenv("TEST_POSTGRES_DSN") == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				driver = postgres.Open(os.Getenv("TEST_POSTGRES_DSN"))
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			var version string
			if dialect == "sqlite" {
				require.NoError(t, db.Raw("select sqlite_version()").Scan(&version).Error)
			} else {
				require.NoError(t, db.Raw("select version()").Scan(&version).Error)
			}
			t.Logf("%s version: %s", dialect, version)

			for _, upgrade := range []bool{false, true} {
				t.Run(fmt.Sprintf("upgrade=%t", upgrade), func(t *testing.T) {
					tableName := fmt.Sprintf("group_identity_channels_%t", upgrade)
					table := db.Table(tableName).Session(&gorm.Session{})
					var previousIndexes []gorm.Index
					require.False(t, db.Migrator().HasTable(tableName), "use a disposable test database")
					t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(tableName)) })
					if upgrade {
						// Recreate the v1.0.0-rc.41 channel schema, including its group default
						// while exercising the full current channel migration.
						type legacyChannel struct {
							Channel
							Group string `gorm:"type:varchar(64);default:'default'"`
						}
						require.NoError(t, table.AutoMigrate(&legacyChannel{}))
						previousIndexes, err = table.Migrator().GetIndexes(tableName)
						require.NoError(t, err)
						require.NotEmpty(t, previousIndexes)
						require.NoError(t, table.Create(&legacyChannel{Channel: Channel{Id: 901, Name: "existing", Key: "test", Models: "model"}, Group: "vip,default"}).Error)
					}
					for range 2 {
						require.NoError(t, table.AutoMigrate(&Channel{}))
					}
					if upgrade {
						var preserved Channel
						require.NoError(t, table.First(&preserved, 901).Error)
						assert.Equal(t, "vip,default", preserved.Group)
						assert.Equal(t, "existing", preserved.Name)
						for _, index := range previousIndexes {
							assert.True(t, table.Migrator().HasIndex(tableName, index.Name()), "missing index %s", index.Name())
						}
						require.Error(t, table.Create(&Channel{Id: 901, Name: "duplicate", Key: "test"}).Error)
					}
					groups := "default," + strings.Join([]string{"g_abcdefghijkl", "g_mnopqrstuvwx", "g_yzABCDEFGHIJ", "g_KLMNOPQRSTUV", "g_WXYZ01234567"}, ",")
					channel := Channel{Name: "multiple groups", Key: "test", Group: groups}
					require.NoError(t, table.Create(&channel).Error)
					var reloaded Channel
					require.NoError(t, table.First(&reloaded, channel.Id).Error)
					assert.Equal(t, groups, reloaded.Group)
					defaultChannel := Channel{Name: "default group", Key: "test"}
					require.NoError(t, table.Create(&defaultChannel).Error)
					reloaded = Channel{}
					require.NoError(t, table.First(&reloaded, defaultChannel.Id).Error)
					assert.Equal(t, "default", reloaded.Group)
				})
			}

			const optionsTable = "group_identity_options"
			require.False(t, db.Migrator().HasTable(optionsTable), "use a disposable test database")
			require.NoError(t, db.Table(optionsTable).AutoMigrate(&Option{}))
			t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable(optionsTable)) })
			originalDB := DB
			common.OptionMapRWMutex.Lock()
			originalOptions := common.OptionMap
			common.OptionMap = make(map[string]string)
			common.OptionMapRWMutex.Unlock()
			originalMax := setting.GetMaxTokenAutoGroups()
			originalNames, err := common.Marshal(setting.GetGroupNames())
			require.NoError(t, err)
			DB = db.Table(optionsTable).Session(&gorm.Session{})
			t.Cleanup(func() {
				DB = originalDB
				common.OptionMapRWMutex.Lock()
				common.OptionMap = originalOptions
				common.OptionMapRWMutex.Unlock()
				require.NoError(t, setting.UpdateMaxTokenAutoGroups(fmt.Sprint(originalMax)))
				require.NoError(t, setting.UpdateGroupNames(string(originalNames)))
			})
			require.NoError(t, UpdateGroupSettings(map[string]string{"GroupNames": `{"vip":"高级组"}`, "MaxTokenAutoGroups": "7"}))
			var stored Option
			require.NoError(t, db.Table(optionsTable).Where(map[string]any{"key": "GroupNames"}).First(&stored).Error)
			assert.JSONEq(t, `{"vip":"高级组"}`, stored.Value)
			for _, invalid := range []string{`null`, `{"vip":""}`, `{"auto":"New auto"}`, `{"vip":"default"}`} {
				require.Error(t, UpdateGroupSettings(map[string]string{"GroupNames": invalid}))
				assert.Equal(t, "高级组", setting.GetGroupName("vip"))
			}
			writes := 0
			require.NoError(t, db.Callback().Update().Before("gorm:update").Register("group_identity_failure", func(tx *gorm.DB) {
				if tx.Statement.Table == optionsTable {
					writes++
					if writes == 2 {
						tx.AddError(errors.New("injected database failure"))
					}
				}
			}))
			err = UpdateGroupSettings(map[string]string{"GroupNames": `{"vip":"Failed rename"}`, "MaxTokenAutoGroups": "8"})
			require.Error(t, err)
			require.NoError(t, db.Callback().Update().Remove("group_identity_failure"))
			require.NoError(t, db.Table(optionsTable).Where(map[string]any{"key": "GroupNames"}).First(&stored).Error)
			assert.JSONEq(t, `{"vip":"高级组"}`, stored.Value)
			assert.Equal(t, "高级组", setting.GetGroupName("vip"))
			assert.Equal(t, 7, setting.GetMaxTokenAutoGroups())
			var storedMax Option
			require.NoError(t, db.Table(optionsTable).Where(map[string]any{"key": "MaxTokenAutoGroups"}).First(&storedMax).Error)
			assert.Equal(t, "7", storedMax.Value)
		})
	}
}

func TestChannelValidateSettingsRejectsInvalidHTTPTransport(t *testing.T) {
	tests := []struct {
		name    string
		setting dto.ChannelSettings
		wantErr string
	}{
		{
			name:    "auto with shards is valid",
			setting: dto.ChannelSettings{HTTPProtocol: "auto", HTTP2ConnectionShards: 4},
		},
		{
			name:    "http1 with shards greater than one rejected",
			setting: dto.ChannelSettings{HTTPProtocol: "http1", HTTP2ConnectionShards: 2},
			wantErr: "http2_connection_shards",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			channel := &Channel{}
			channel.SetSetting(tt.setting)
			err := channel.ValidateSettings()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestAdvancedCustomChannelRequiresModelListRouteOnlyWhenUpdateChecksEnabled(t *testing.T) {
	inferenceRoute := dto.AdvancedCustomRoute{
		IncomingPath: "/v1/chat/completions",
		UpstreamPath: "/v1/chat/completions",
		Converter:    "none",
	}

	tests := []struct {
		name          string
		checksEnabled bool
		routes        []dto.AdvancedCustomRoute
		wantErr       string
	}{
		{
			name:   "legacy channel without discovery route remains valid",
			routes: []dto.AdvancedCustomRoute{inferenceRoute},
		},
		{
			name:          "enabled checks require discovery route",
			checksEnabled: true,
			routes:        []dto.AdvancedCustomRoute{inferenceRoute},
			wantErr:       dto.AdvancedCustomModelListPath,
		},
		{
			name:          "enabled checks accept discovery route",
			checksEnabled: true,
			routes: []dto.AdvancedCustomRoute{
				inferenceRoute,
				{
					IncomingPath: dto.AdvancedCustomModelListPath,
					UpstreamPath: dto.AdvancedCustomModelListPath,
					Converter:    "none",
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			channel := &Channel{Type: constant.ChannelTypeAdvancedCustom}
			channel.SetOtherSettings(dto.ChannelOtherSettings{
				UpstreamModelUpdateCheckEnabled: tt.checksEnabled,
				AdvancedCustom: &dto.AdvancedCustomConfig{
					Routes: tt.routes,
				},
			})

			err := channel.ValidateSettings()
			if tt.wantErr == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Contains(t, err.Error(), tt.wantErr)
		})
	}
}

func TestInferencePresetSettingsAndDatabaseRoundTrip(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(filepath.Join(t.TempDir(), "presets.db"))
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			table := db.Table("inference_preset_channels").Session(&gorm.Session{})
			require.NoError(t, table.AutoMigrate(&Channel{}))
			t.Cleanup(func() { require.NoError(t, db.Migrator().DropTable("inference_preset_channels")) })
			var version string
			if dialect == "sqlite" {
				require.NoError(t, db.Raw("select sqlite_version()").Scan(&version).Error)
			} else {
				require.NoError(t, db.Raw("select version()").Scan(&version).Error)
			}
			t.Logf("%s version: %s", dialect, version)
			for _, channelType := range []int{constant.ChannelTypeVLLM, constant.ChannelTypeSGLang} {
				t.Run(fmt.Sprint(channelType), func(t *testing.T) {
					channel := &Channel{Type: channelType, Key: "EMPTY", Name: "inference", Status: common.ChannelStatusEnabled}
					require.NoError(t, channel.ValidateSettings())
					require.NotNil(t, channel.GetOtherSettings().AdvancedCustom)
					require.NoError(t, table.Create(channel).Error)
					for range 2 {
						var loaded Channel
						require.NoError(t, table.First(&loaded, channel.Id).Error)
						assert.Equal(t, channelType, loaded.Type)
						assert.Empty(t, loaded.OtherSettings)
						defaults := loaded.GetOtherSettings().AdvancedCustom
						require.NotNil(t, defaults)
						assert.True(t, defaults.SupportsPath("/v1/messages"))
						assert.Empty(t, loaded.OtherSettings, "reading defaults must not rewrite saved settings")
						defaults.Routes[0].UpstreamPath = "/changed-locally"
						assert.Equal(t, "/v1/chat/completions", loaded.GetOtherSettings().AdvancedCustom.Routes[0].UpstreamPath)
					}
					settings := dto.ChannelOtherSettings{AdvancedCustom: &dto.AdvancedCustomConfig{Routes: []dto.AdvancedCustomRoute{{IncomingPath: "/v1/chat/completions", UpstreamPath: "/custom/chat", Models: []string{"allowed"}, Auth: &dto.AdvancedCustomRouteAuth{Type: "none"}}}}}
					channel.SetOtherSettings(settings)
					require.NoError(t, channel.ValidateSettings())
					require.NoError(t, table.Save(channel).Error)
					for range 2 {
						var loaded Channel
						require.NoError(t, table.First(&loaded, channel.Id).Error)
						actual := loaded.GetOtherSettings().AdvancedCustom
						require.Equal(t, common.GetAdvancedCustomPreset(channelType), actual, "named channels must ignore editable advanced_custom overrides")
						assert.Equal(t, channel.OtherSettings, loaded.OtherSettings)
						for _, tc := range []struct {
							path, model string
							allowed     bool
						}{
							{"/v1/chat/completions", "allowed", true},
							{"/v1/chat/completions", "other", true},
							{"/v1/messages", "allowed", true},
							{"/v1/images/generations", "allowed", false},
						} {
							ok, _ := ChannelSatisfiesFilters(&loaded, tc.model, []filterdto.ChannelFilter{{Kind: filterdto.FilterRequestPath, RequestPath: tc.path}})
							assert.Equal(t, tc.allowed, ok)
						}
						endpoints := getPricingEndpointTypesForAbility(AbilityWithChannel{ChannelType: channelType, Ability: Ability{Model: "allowed", ChannelId: loaded.Id}}, map[int]*dto.AdvancedCustomConfig{loaded.Id: actual})
						expectedEndpoints := []constant.EndpointType{constant.EndpointTypeOpenAI, constant.EndpointTypeOpenAIResponse, constant.EndpointTypeAnthropic, constant.EndpointTypeEmbeddings}
						if channelType == constant.ChannelTypeSGLang {
							expectedEndpoints = append(expectedEndpoints, constant.EndpointTypeJinaRerank)
						}
						assert.ElementsMatch(t, expectedEndpoints, endpoints)
					}
				})
			}
		})
	}
}
