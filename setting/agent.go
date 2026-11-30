package setting

import (
	"errors"
	"github.com/QuantumNous/new-api/common"
	"sync"
)

const (
	AgentSettingKey                    = "AgentSetting"
	AgentBalanceTransferDefaultRateBPS = 10000
	AgentBalanceTransferMinimumRateBPS = 10000
	AgentBalanceTransferMaximumRateBPS = 99999
)

// All cash values are CNY cents; rates are basis points.
type AgentSetting struct {
	Enabled                bool  `json:"enabled"`
	DelayDays              int   `json:"delay_days"`
	MinimumWithdrawalCents int64 `json:"minimum_withdrawal_cents"`
	WithdrawalFeeBPS       int   `json:"withdrawal_fee_bps"`
	BalanceTransferRateBPS int   `json:"balance_transfer_rate_bps"`
}

var agentSettings = struct {
	sync.RWMutex
	value AgentSetting
}{value: AgentSetting{DelayDays: 3, MinimumWithdrawalCents: 10000, BalanceTransferRateBPS: AgentBalanceTransferDefaultRateBPS}}

func GetAgentSetting() AgentSetting {
	agentSettings.RLock()
	defer agentSettings.RUnlock()
	return agentSettings.value
}
func ParseAgentSetting(value string) (AgentSetting, error) {
	var parsed *struct {
		AgentSetting
		BalanceTransferRateBPS *int `json:"balance_transfer_rate_bps"`
	}
	if err := common.UnmarshalJsonStr(value, &parsed); err != nil || parsed == nil {
		return AgentSetting{}, errors.New("无效的代理设置")
	}
	if parsed.BalanceTransferRateBPS == nil {
		parsed.AgentSetting.BalanceTransferRateBPS = AgentBalanceTransferDefaultRateBPS
	} else {
		parsed.AgentSetting.BalanceTransferRateBPS = *parsed.BalanceTransferRateBPS
	}
	settings := parsed.AgentSetting
	if settings.DelayDays < 0 || settings.DelayDays > 365 || settings.MinimumWithdrawalCents < 1 || settings.MinimumWithdrawalCents > 9000000000000000 || settings.WithdrawalFeeBPS < 0 || settings.WithdrawalFeeBPS > 9999 || settings.BalanceTransferRateBPS < AgentBalanceTransferMinimumRateBPS || settings.BalanceTransferRateBPS > AgentBalanceTransferMaximumRateBPS {
		return AgentSetting{}, errors.New("代理设置超出有效范围")
	}
	return settings, nil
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
