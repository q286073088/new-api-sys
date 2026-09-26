package controller

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPerfMetricsVisibleGroupsHidePrivateGroups(t *testing.T) {
	previousRatios := ratio_setting.GroupRatio2JSONString()
	previousUsable := setting.UserUsableGroups2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(previousRatios))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(previousUsable))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"private-vip":0.5}`))
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default"}`))

	visibleGroups := func(role int, group string) []string {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		if role > 0 {
			c.Set("role", role)
			c.Set("group", group)
		}
		return perfMetricsVisibleGroups(c)
	}

	assert.ElementsMatch(t, []string{"default", "auto"}, visibleGroups(0, ""), "visitors only see public groups")
	assert.ElementsMatch(t, []string{"default", "auto"}, visibleGroups(common.RoleCommonUser, "default"))
	assert.ElementsMatch(t, []string{"default", "private-vip", "auto"}, visibleGroups(common.RoleCommonUser, "private-vip"), "members may see their own group")
	assert.ElementsMatch(t, []string{"default", "private-vip", "auto"}, visibleGroups(common.RoleAdminUser, "default"))
}
