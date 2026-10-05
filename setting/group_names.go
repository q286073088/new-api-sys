package setting

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/types"
)

const GroupNamesOptionKey = "GroupNames"

// Group names are presentation metadata. Routing, permissions and billing
// always use the original, immutable group identifier.
var groupNames = types.NewRWMap[string, string]()

func ParseGroupNames(value string) (map[string]string, error) {
	var names map[string]string
	if err := common.UnmarshalJsonStr(value, &names); err != nil {
		return nil, err
	}
	if names == nil {
		return nil, fmt.Errorf("group names must be a JSON object")
	}
	for id, name := range names {
		if id == "" || id == "auto" || id == "all" || strings.TrimSpace(id) != id || strings.Contains(id, ",") {
			return nil, fmt.Errorf("invalid group identifier: %q", id)
		}
		if strings.TrimSpace(name) == "" || strings.TrimSpace(name) != name || utf8.RuneCountInString(name) > 128 {
			return nil, fmt.Errorf("group name must contain 1 to 128 characters without surrounding whitespace: %q", id)
		}
	}
	return names, nil
}

func UpdateGroupNames(value string) error {
	_, err := ParseGroupNames(value)
	if err != nil {
		return err
	}
	return types.LoadFromJsonString(groupNames, value)
}

func GetGroupNames() map[string]string {
	return groupNames.ReadAll()
}

func GetGroupName(id string) string {
	if name, ok := groupNames.Get(id); ok {
		return name
	}
	return id
}
