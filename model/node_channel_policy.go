package model

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// NodeChannelPolicyGap is a group/model pair whose every enabled channel is
// excluded on a node, so requests for it handled by that node always fail.
type NodeChannelPolicyGap struct {
	Node  string `json:"node"`
	Group string `json:"group"`
	Model string `json:"model"`
}

type NodeChannelPolicyUpdate struct {
	Policies map[string][]int       `json:"policies"`
	Gaps     []NodeChannelPolicyGap `json:"gaps"`
}

// PatchNodeChannelPolicies applies per-node changes to the latest stored
// policies under a row lock, so administrators editing different nodes cannot
// overwrite each other. A nil exclusion list removes the node override and
// restores the node's environment fallback.
func PatchNodeChannelPolicies(changes map[string]*[]int) (*NodeChannelPolicyUpdate, error) {
	if len(changes) == 0 {
		return nil, fmt.Errorf("no node channel policy changes")
	}
	nodeChannelOptionMutex.Lock()
	defer nodeChannelOptionMutex.Unlock()

	key := common.NodeChannelPoliciesOptionKey
	var policies map[string][]int
	var value string
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Clauses(clause.OnConflict{DoNothing: true}).Create(&Option{Key: key, Value: "{}"}).Error; err != nil {
			return err
		}
		var option Option
		if err := lockForUpdate(tx).Where(commonKeyCol+" = ?", key).First(&option).Error; err != nil {
			return err
		}
		stored := option.Value
		if stored == "" {
			stored = "{}"
		}
		current, err := common.ParseNodeChannelPolicies(stored)
		if err != nil {
			return err
		}
		policies = maps.Clone(current)
		for node, ids := range changes {
			if ids == nil {
				delete(policies, node)
				continue
			}
			policies[node] = *ids
		}
		encoded, err := common.Marshal(policies)
		if err != nil {
			return err
		}
		// Parsing validates node names and IDs, then sorts and deduplicates.
		if policies, err = common.ParseNodeChannelPolicies(string(encoded)); err != nil {
			return err
		}
		normalized, err := common.Marshal(policies)
		if err != nil {
			return err
		}
		value = string(normalized)
		return tx.Model(&Option{}).Where(commonKeyCol+" = ?", key).Update("value", value).Error
	})
	if err != nil {
		return nil, err
	}
	if err := updateOptionMap(key, value); err != nil {
		return nil, err
	}

	changed := make(map[string][]int, len(changes))
	for node, ids := range changes {
		if ids != nil && len(policies[node]) > 0 {
			changed[node] = policies[node]
		}
	}
	// The policy is already committed; a failed advisory check must not make
	// the save look failed, so it only loses the warning list.
	gaps, err := nodeChannelPolicyGaps(changed)
	if err != nil {
		common.SysError("node channel policy gap check failed: " + err.Error())
		gaps = []NodeChannelPolicyGap{}
	}
	return &NodeChannelPolicyUpdate{Policies: policies, Gaps: gaps}, nil
}

// nodeChannelPolicyGapLimit bounds the warning list returned to the settings page.
const nodeChannelPolicyGapLimit = 50

func nodeChannelPolicyGaps(policies map[string][]int) ([]NodeChannelPolicyGap, error) {
	gaps := make([]NodeChannelPolicyGap, 0)
	if len(policies) == 0 {
		return gaps, nil
	}
	var abilities []Ability
	if err := DB.Where("enabled = ?", true).Find(&abilities).Error; err != nil {
		return nil, err
	}
	channelsByRoute := make(map[[2]string][]int)
	for _, ability := range abilities {
		route := [2]string{ability.Group, ability.Model}
		channelsByRoute[route] = append(channelsByRoute[route], ability.ChannelId)
	}
	routes := slices.SortedFunc(maps.Keys(channelsByRoute), func(a, b [2]string) int {
		if a[0] != b[0] {
			return strings.Compare(a[0], b[0])
		}
		return strings.Compare(a[1], b[1])
	})
	for _, node := range slices.Sorted(maps.Keys(policies)) {
		for _, route := range routes {
			excludedAll := !slices.ContainsFunc(channelsByRoute[route], func(channelID int) bool {
				_, excluded := slices.BinarySearch(policies[node], channelID)
				return !excluded
			})
			if !excludedAll {
				continue
			}
			gaps = append(gaps, NodeChannelPolicyGap{Node: node, Group: route[0], Model: route[1]})
			if len(gaps) >= nodeChannelPolicyGapLimit {
				return gaps, nil
			}
		}
	}
	return gaps, nil
}
