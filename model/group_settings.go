package model

import (
	"fmt"
	"math"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
)

// UpdateGroupSettings saves the editor's related options together. Names never
// replace IDs in existing routing, token or billing records.
func UpdateGroupSettings(values map[string]string) error {
	names := setting.GetGroupNames()
	ratios := ratio_setting.GetGroupRatioCopy()
	for key, value := range values {
		switch key {
		case setting.GroupNamesOptionKey:
			var err error
			names, err = setting.ParseGroupNames(value)
			if err != nil {
				return err
			}
		case "GroupRatio", "TopupGroupRatio":
			var entries map[string]float64
			if err := common.UnmarshalJsonStr(value, &entries); err != nil {
				return err
			}
			if entries == nil {
				return fmt.Errorf("%s must be a JSON object", key)
			}
			for id, ratio := range entries {
				if id == "" || ratio < 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
					return fmt.Errorf("invalid ratio for group %q", id)
				}
			}
			if key == "GroupRatio" {
				ratios = entries
			}
		case "GroupGroupRatio":
			var entries map[string]map[string]float64
			if err := common.UnmarshalJsonStr(value, &entries); err != nil {
				return err
			}
			if entries == nil {
				return fmt.Errorf("%s must be a JSON object", key)
			}
			for _, targets := range entries {
				for id, ratio := range targets {
					if ratio < 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
						return fmt.Errorf("invalid ratio for group %q", id)
					}
				}
			}
		case "UserUsableGroups":
			var entries map[string]string
			if err := common.UnmarshalJsonStr(value, &entries); err != nil {
				return err
			}
			if entries == nil {
				return fmt.Errorf("%s must be a JSON object", key)
			}
		case "group_ratio_setting.group_special_usable_group":
			var entries map[string]map[string]string
			if err := common.UnmarshalJsonStr(value, &entries); err != nil {
				return err
			}
			if entries == nil {
				return fmt.Errorf("%s must be a JSON object", key)
			}
		case "AutoGroups":
			var entries []string
			if err := common.UnmarshalJsonStr(value, &entries); err != nil {
				return err
			}
			if entries == nil {
				return fmt.Errorf("%s must be a JSON array", key)
			}
		case "MaxTokenAutoGroups":
			if err := setting.ValidateMaxTokenAutoGroups(value); err != nil {
				return err
			}
		case "DefaultUseAutoGroup":
			if _, err := strconv.ParseBool(value); err != nil {
				return err
			}
		default:
			return fmt.Errorf("unsupported group setting: %s", key)
		}
	}
	seen := make(map[string]string)
	for id := range ratios {
		name := id
		if displayName, ok := names[id]; ok {
			name = displayName
		}
		if previous, ok := seen[name]; ok {
			return fmt.Errorf("groups %q and %q have the same name", previous, id)
		}
		seen[name] = id
	}
	return UpdateOptionsBulk(values)
}
