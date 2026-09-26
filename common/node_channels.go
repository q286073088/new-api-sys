package common

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"
)

const NodeChannelPoliciesOptionKey = "NodeChannelPolicies"

// Both snapshots are immutable after publication. Admin policies override the
// environment only for explicitly configured nodes, including empty exclusions.
var nodeChannelPolicies atomic.Pointer[map[string][]int]

type NodeChannelPolicy struct {
	Source             string `json:"source"`
	ExcludedChannelIDs []int  `json:"excluded_channel_ids"`
}

func ValidateNodeName(name string) error {
	if strings.TrimSpace(name) != name || name == "" || utf8.RuneCountInString(name) > 128 || strings.ContainsFunc(name, unicode.IsControl) {
		return fmt.Errorf("node name must be non-empty, at most 128 characters, without surrounding whitespace or control characters")
	}
	return nil
}

func ParseNodeChannelPolicies(value string) (map[string][]int, error) {
	var policies map[string][]int
	if err := UnmarshalJsonStr(value, &policies); err != nil {
		return nil, fmt.Errorf("invalid node channel policies: %w", err)
	}
	if policies == nil {
		return nil, fmt.Errorf("node channel policies must be a JSON object")
	}
	for name, ids := range policies {
		if err := ValidateNodeName(name); err != nil {
			return nil, err
		}
		if ids == nil {
			return nil, fmt.Errorf("node %q exclusions must be an array; use [] to exclude nothing", name)
		}
		for _, id := range ids {
			if id <= 0 {
				return nil, fmt.Errorf("node %q exclusions must contain positive channel IDs", name)
			}
		}
		slices.Sort(ids)
		policies[name] = slices.Compact(ids)
	}
	return policies, nil
}

func ConfigureNodeChannelPolicies(value string) error {
	policies, err := ParseNodeChannelPolicies(value)
	if err != nil {
		return err
	}
	nodeChannelPolicies.Store(&policies)
	return nil
}

// CurrentNodeChannelPolicy is a copy of the effective policy for heartbeat
// reporting. It never exposes a mutable slice belonging to a routing snapshot.
func CurrentNodeChannelPolicy() NodeChannelPolicy {
	if policies := nodeChannelPolicies.Load(); policies != nil {
		if ids, configured := (*policies)[NodeName]; configured {
			return NodeChannelPolicy{Source: "admin", ExcludedChannelIDs: append([]int{}, ids...)}
		}
	}
	policy := NodeChannelPolicy{Source: "environment", ExcludedChannelIDs: []int{}}
	if ids := nodeExcludedChannels.Load(); ids != nil {
		for id := range *ids {
			policy.ExcludedChannelIDs = append(policy.ExcludedChannelIDs, id)
		}
	}
	slices.Sort(policy.ExcludedChannelIDs)
	return policy
}

// This is process-local configuration, never a shared channel status change.
var nodeExcludedChannels atomic.Pointer[map[int]struct{}]

func ConfigureNodeExcludedChannels(value string) error {
	ids := make(map[int]struct{})
	if strings.TrimSpace(value) != "" {
		for part := range strings.SplitSeq(value, ",") {
			id, err := strconv.Atoi(strings.TrimSpace(part))
			if err != nil || id <= 0 {
				return fmt.Errorf("NODE_EXCLUDED_CHANNEL_IDS must contain comma-separated positive channel IDs; invalid entry %q", part)
			}
			ids[id] = struct{}{}
		}
	}
	nodeExcludedChannels.Store(&ids)
	return nil
}

func IsChannelExcludedOnNode(channelID int) bool {
	if policies := nodeChannelPolicies.Load(); policies != nil {
		if ids, configured := (*policies)[NodeName]; configured {
			_, excluded := slices.BinarySearch(ids, channelID)
			return excluded
		}
	}
	ids := nodeExcludedChannels.Load()
	if ids == nil {
		return false
	}
	_, excluded := (*ids)[channelID]
	return excluded
}
