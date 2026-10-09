package common

// UserTokenUsageEnabled is opt-in. Existing or malformed sidebar settings must
// not expose the new analytics feature to ordinary users.
func UserTokenUsageEnabled(sidebarConfig string) bool {
	var config struct {
		Console struct {
			Enabled    *bool `json:"enabled"`
			Detail     *bool `json:"detail"`
			TokenUsage bool  `json:"token_usage"`
		} `json:"console"`
	}
	if UnmarshalJsonStr(sidebarConfig, &config) != nil {
		return false
	}
	return config.Console.TokenUsage &&
		(config.Console.Enabled == nil || *config.Console.Enabled) &&
		(config.Console.Detail == nil || *config.Console.Detail)
}
