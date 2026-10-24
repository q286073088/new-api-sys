package operation_setting

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/setting/config"
)

type MonitorSetting struct {
	AutoTestChannelEnabled bool    `json:"auto_test_channel_enabled"`
	AutoTestChannelMinutes float64 `json:"auto_test_channel_minutes"`
	ChannelTestMode        string  `json:"channel_test_mode"`
	ChannelTestConcurrency int     `json:"channel_test_concurrency"`
	ChannelTestPrompt      string  `json:"channel_test_prompt"`
	ChannelTestMaxTokens   int     `json:"channel_test_max_tokens"`
	ChannelTestModels      string  `json:"channel_test_models"`

	ChannelLatencyAlertEnabled         bool `json:"channel_latency_alert_enabled"`
	ChannelLatencyThresholdSeconds     int  `json:"channel_latency_threshold_seconds"`
	ChannelLatencyAlertConsecutive     int  `json:"channel_latency_alert_consecutive"`
	ChannelLatencyAlertCooldownMinutes int  `json:"channel_latency_alert_cooldown_minutes"`
}

const (
	ChannelTestModeScheduledAll    = "scheduled_all"
	ChannelTestModeAutoBanOnly     = "auto_ban_only"
	ChannelTestModePassiveRecovery = "passive_recovery"
	ChannelTestModeAvailableModels = "available_models"

	ChannelTestConcurrencyOptionKey = "monitor_setting.channel_test_concurrency"
	DefaultChannelTestConcurrency   = 1
	MaxChannelTestConcurrency       = 32
	ChannelTestPromptOptionKey      = "monitor_setting.channel_test_prompt"
	ChannelTestMaxTokensOptionKey   = "monitor_setting.channel_test_max_tokens"
	ChannelTestModelsOptionKey      = "monitor_setting.channel_test_models"
	DefaultChannelTestPrompt        = "9.11 和 9.9 哪个数更大？请简要说明理由。"
	MaxChannelTestPromptLength      = 20000
	DefaultChannelTestMaxTokens     = 4096
	MaxChannelTestMaxTokens         = 32768
	MaxChannelTestModelsLength      = 20000

	ChannelLatencyAlertEnabledOptionKey         = "monitor_setting.channel_latency_alert_enabled"
	ChannelLatencyThresholdSecondsOptionKey     = "monitor_setting.channel_latency_threshold_seconds"
	ChannelLatencyAlertConsecutiveOptionKey     = "monitor_setting.channel_latency_alert_consecutive"
	ChannelLatencyAlertCooldownMinutesOptionKey = "monitor_setting.channel_latency_alert_cooldown_minutes"

	DefaultChannelLatencyThresholdSeconds     = 10
	MinChannelLatencyThresholdSeconds         = 1
	MaxChannelLatencyThresholdSeconds         = 600
	DefaultChannelLatencyAlertConsecutive     = 3
	MinChannelLatencyAlertConsecutive         = 1
	MaxChannelLatencyAlertConsecutive         = 100
	DefaultChannelLatencyAlertCooldownMinutes = 30
	MinChannelLatencyAlertCooldownMinutes     = 1
	MaxChannelLatencyAlertCooldownMinutes     = 1440
)

// 默认配置
var monitorSetting = MonitorSetting{
	AutoTestChannelEnabled:             false,
	AutoTestChannelMinutes:             10,
	ChannelTestMode:                    ChannelTestModeScheduledAll,
	ChannelTestConcurrency:             DefaultChannelTestConcurrency,
	ChannelTestMaxTokens:               DefaultChannelTestMaxTokens,
	ChannelLatencyAlertEnabled:         false,
	ChannelLatencyThresholdSeconds:     DefaultChannelLatencyThresholdSeconds,
	ChannelLatencyAlertConsecutive:     DefaultChannelLatencyAlertConsecutive,
	ChannelLatencyAlertCooldownMinutes: DefaultChannelLatencyAlertCooldownMinutes,
}

func init() {
	// 注册到全局配置管理器
	config.GlobalConfig.Register("monitor_setting", &monitorSetting)
}

// normalizeField only writes when normalization changes the value. Callers read
// this package-level struct from several goroutines, so a read must not mutate it
// on every call.
func normalizeField[T comparable](field *T, normalized T) {
	if *field != normalized {
		*field = normalized
	}
}

func GetMonitorSetting() *MonitorSetting {
	if os.Getenv("CHANNEL_TEST_FREQUENCY") != "" {
		frequency, err := strconv.Atoi(os.Getenv("CHANNEL_TEST_FREQUENCY"))
		if err == nil && frequency > 0 {
			monitorSetting.AutoTestChannelEnabled = true
			monitorSetting.AutoTestChannelMinutes = float64(frequency)
			monitorSetting.ChannelTestMode = ChannelTestModeScheduledAll
		}
	}
	if enabled, ok := os.LookupEnv("CHANNEL_TEST_ENABLED"); ok {
		parsed, err := strconv.ParseBool(enabled)
		if err == nil {
			monitorSetting.AutoTestChannelEnabled = parsed
		}
	}
	switch monitorSetting.ChannelTestMode {
	case ChannelTestModeAutoBanOnly, ChannelTestModePassiveRecovery:
	case ChannelTestModeAvailableModels:
	default:
		normalizeField(&monitorSetting.ChannelTestMode, ChannelTestModeScheduledAll)
	}
	normalizeField(&monitorSetting.ChannelTestConcurrency, NormalizeChannelTestConcurrency(monitorSetting.ChannelTestConcurrency))
	normalizeField(&monitorSetting.ChannelLatencyThresholdSeconds, NormalizeChannelLatencyThresholdSeconds(monitorSetting.ChannelLatencyThresholdSeconds))
	normalizeField(&monitorSetting.ChannelLatencyAlertConsecutive, NormalizeChannelLatencyAlertConsecutive(monitorSetting.ChannelLatencyAlertConsecutive))
	normalizeField(&monitorSetting.ChannelLatencyAlertCooldownMinutes, NormalizeChannelLatencyAlertCooldownMinutes(monitorSetting.ChannelLatencyAlertCooldownMinutes))
	return &monitorSetting
}

func (s *MonitorSetting) TestModels() []string {
	seen := make(map[string]struct{})
	models := make([]string, 0)
	for _, line := range strings.FieldsFunc(s.ChannelTestModels, func(r rune) bool { return r == '\n' || r == '\r' || r == ',' }) {
		model := strings.TrimSpace(line)
		if model == "" {
			continue
		}
		if _, ok := seen[model]; ok {
			continue
		}
		seen[model] = struct{}{}
		models = append(models, model)
	}
	return models
}

func ValidateChannelTestModels(value string) error {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > MaxChannelTestModelsLength {
		return fmt.Errorf("channel test models must be valid text with at most %d characters", MaxChannelTestModelsLength)
	}
	return nil
}

func (s *MonitorSetting) TestPrompt() string {
	if prompt := strings.TrimSpace(s.ChannelTestPrompt); prompt != "" {
		return prompt
	}
	return DefaultChannelTestPrompt
}

func (s *MonitorSetting) TestMaxTokens() uint {
	if s.ChannelTestMaxTokens < 1 || s.ChannelTestMaxTokens > MaxChannelTestMaxTokens {
		return DefaultChannelTestMaxTokens
	}
	return uint(s.ChannelTestMaxTokens)
}

func ValidateChannelTestPrompt(value string) error {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) > MaxChannelTestPromptLength {
		return fmt.Errorf("channel test prompt must be valid text with at most %d characters", MaxChannelTestPromptLength)
	}
	return nil
}

func ValidateChannelTestMaxTokens(value string) error {
	limit, err := strconv.Atoi(value)
	if err != nil || limit < 1 || limit > MaxChannelTestMaxTokens {
		return fmt.Errorf("channel test output limit must be between 1 and %d tokens", MaxChannelTestMaxTokens)
	}
	return nil
}

func NormalizeChannelTestConcurrency(concurrency int) int {
	if concurrency < 1 {
		return DefaultChannelTestConcurrency
	}
	if concurrency > MaxChannelTestConcurrency {
		return MaxChannelTestConcurrency
	}
	return concurrency
}

func ValidateChannelTestConcurrency(value string) error {
	concurrency, err := strconv.Atoi(value)
	if err != nil || concurrency < 1 || concurrency > MaxChannelTestConcurrency {
		return fmt.Errorf("channel test concurrency must be between 1 and %d", MaxChannelTestConcurrency)
	}
	return nil
}

func NormalizeChannelLatencyThresholdSeconds(seconds int) int {
	if seconds < MinChannelLatencyThresholdSeconds {
		return DefaultChannelLatencyThresholdSeconds
	}
	if seconds > MaxChannelLatencyThresholdSeconds {
		return MaxChannelLatencyThresholdSeconds
	}
	return seconds
}

func ValidateChannelLatencyThresholdSeconds(value string) error {
	seconds, err := strconv.Atoi(value)
	if err != nil || seconds < MinChannelLatencyThresholdSeconds || seconds > MaxChannelLatencyThresholdSeconds {
		return fmt.Errorf("channel first-byte threshold must be between %d and %d seconds", MinChannelLatencyThresholdSeconds, MaxChannelLatencyThresholdSeconds)
	}
	return nil
}

func NormalizeChannelLatencyAlertConsecutive(count int) int {
	if count < MinChannelLatencyAlertConsecutive {
		return DefaultChannelLatencyAlertConsecutive
	}
	if count > MaxChannelLatencyAlertConsecutive {
		return MaxChannelLatencyAlertConsecutive
	}
	return count
}

func ValidateChannelLatencyAlertConsecutive(value string) error {
	count, err := strconv.Atoi(value)
	if err != nil || count < MinChannelLatencyAlertConsecutive || count > MaxChannelLatencyAlertConsecutive {
		return fmt.Errorf("channel first-byte alert threshold must be between %d and %d requests", MinChannelLatencyAlertConsecutive, MaxChannelLatencyAlertConsecutive)
	}
	return nil
}

func NormalizeChannelLatencyAlertCooldownMinutes(minutes int) int {
	if minutes < MinChannelLatencyAlertCooldownMinutes {
		return DefaultChannelLatencyAlertCooldownMinutes
	}
	if minutes > MaxChannelLatencyAlertCooldownMinutes {
		return MaxChannelLatencyAlertCooldownMinutes
	}
	return minutes
}

func ValidateChannelLatencyAlertCooldownMinutes(value string) error {
	minutes, err := strconv.Atoi(value)
	if err != nil || minutes < MinChannelLatencyAlertCooldownMinutes || minutes > MaxChannelLatencyAlertCooldownMinutes {
		return fmt.Errorf("channel first-byte alert cooldown must be between %d and %d minutes", MinChannelLatencyAlertCooldownMinutes, MaxChannelLatencyAlertCooldownMinutes)
	}
	return nil
}

func ValidateChannelLatencyAlertEnabled(value string) error {
	if _, err := strconv.ParseBool(value); err != nil {
		return fmt.Errorf("invalid boolean: %s", ChannelLatencyAlertEnabledOptionKey)
	}
	return nil
}
