package model

import (
	"database/sql/driver"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// SubscriptionAllowedGroups is stored as TEXT for all supported databases.
// Legacy NULL means unrestricted; malformed JSON fails closed.
type SubscriptionAllowedGroups []string

func (g SubscriptionAllowedGroups) Value() (driver.Value, error) {
	if g == nil {
		g = SubscriptionAllowedGroups{}
	}
	b, err := common.Marshal([]string(g))
	return string(b), err
}

func (g *SubscriptionAllowedGroups) Scan(value any) error {
	if value == nil {
		*g = SubscriptionAllowedGroups{}
		return nil
	}
	var data []byte
	switch v := value.(type) {
	case string:
		data = []byte(v)
	case []byte:
		data = v
	default:
		return fmt.Errorf("invalid subscription allowed_groups storage: %T", value)
	}
	return g.UnmarshalJSON(data)
}

func (g *SubscriptionAllowedGroups) UnmarshalJSON(data []byte) error {
	var groups []string
	if err := common.Unmarshal(data, &groups); err != nil {
		return fmt.Errorf("invalid subscription allowed_groups: %w", err)
	}
	if groups == nil {
		return errors.New("subscription allowed_groups must be an array")
	}
	result := make(SubscriptionAllowedGroups, 0, len(groups))
	for _, group := range groups {
		if group == "" || group != strings.TrimSpace(group) || group == "auto" {
			return errors.New("subscription allowed_groups must contain concrete groups")
		}
		if !slices.Contains(result, group) {
			result = append(result, group)
		}
	}
	*g = result
	return nil
}

func (g SubscriptionAllowedGroups) Allows(group string) bool {
	return group != "" && group != "auto" && (len(g) == 0 || slices.Contains(g, group))
}

// Validate checks current group configuration only when an administrator saves
// a plan. Removing a group later must not broaden the stored restriction.
func (g SubscriptionAllowedGroups) Validate() error {
	groups := ratio_setting.GetGroupRatioCopy()
	for _, group := range g {
		if _, exists := groups[group]; !exists || group == "auto" || group == "" {
			return fmt.Errorf("套餐额度适用分组不存在或不是具体分组: %s", group)
		}
	}
	return nil
}

// SubscriptionQuotaError captures the fallback decision from the same database
// snapshot used for selection. Out-of-scope subscriptions cannot block wallets.
type SubscriptionQuotaError struct {
	NoMatchingGroup bool
	AllowWallet     bool
}

func (e *SubscriptionQuotaError) Error() string {
	if e.NoMatchingGroup {
		return "没有适用于当前分组的有效订阅套餐"
	}
	return "当前分组的订阅额度不足"
}
