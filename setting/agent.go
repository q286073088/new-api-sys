package setting

import (
	"errors"
	"github.com/QuantumNous/new-api/common"
	"sync"
)

const AgentSettingKey = "AgentSetting"

// All cash values are CNY cents; rates are basis points.
type AgentSetting struct {
	Enabled                bool  `json:"enabled"`
	DelayDays              int   `json:"delay_days"`
	MinimumWithdrawalCents int64 `json:"minimum_withdrawal_cents"`
	WithdrawalFeeBPS       int   `json:"withdrawal_fee_bps"`
}

var agentSettings = struct {
	sync.RWMutex
	value AgentSetting
}{value: AgentSetting{DelayDays: 3, MinimumWithdrawalCents: 10000}}

func GetAgentSetting() AgentSetting {
	agentSettings.RLock()
	defer agentSettings.RUnlock()
	return agentSettings.value
}
func ParseAgentSetting(value string) (AgentSetting, error) {
	var parsed *AgentSetting
	if err := common.UnmarshalJsonStr(value, &parsed); err != nil || parsed == nil {
		return AgentSetting{}, errors.New("无效的代理设置")
	}
	if parsed.DelayDays < 0 || parsed.DelayDays > 365 || parsed.MinimumWithdrawalCents < 1 || parsed.MinimumWithdrawalCents > 9000000000000000 || parsed.WithdrawalFeeBPS < 0 || parsed.WithdrawalFeeBPS > 9999 {
		return AgentSetting{}, errors.New("代理设置超出有效范围")
	}
	return *parsed, nil
}
func UpdateAgentSetting(value string) error {
	v, err := ParseAgentSetting(value)
	if err != nil {
		return err
	}
	agentSettings.Lock()
	defer agentSettings.Unlock()
	agentSettings.value = v
	return nil
}
