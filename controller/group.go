package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

func GetGroups(c *gin.Context) {
	groupNames := make([]string, 0)
	names := setting.GetGroupNames()
	for groupName := range ratio_setting.GetGroupRatioCopy() {
		groupNames = append(groupNames, groupName)
		names[groupName] = setting.GetGroupName(groupName)
	}
	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"message":     "",
		"data":        groupNames,
		"group_names": names,
	})
}

func GetUserGroups(c *gin.Context) {
	usableGroups := make(map[string]map[string]any)
	userGroup := ""
	userId := c.GetInt("id")
	userGroup, _ = model.GetUserGroup(userId, false)
	userUsableGroups := service.GetUserUsableGroups(userGroup)
	names := map[string]string{userGroup: setting.GetGroupName(userGroup)}
	for id := range userUsableGroups {
		names[id] = setting.GetGroupName(id)
	}
	if middleware.Can(c, authz.GroupRead) {
		for id, name := range setting.GetGroupNames() {
			names[id] = name
		}
	} else {
		// A token can still reference a group that is no longer selectable.
		// Expose its name to its owner without making the group selectable again.
		var tokens []model.Token
		if err := model.DB.Select("group", "auto_groups").Where("user_id = ?", userId).Find(&tokens).Error; err != nil {
			common.ApiError(c, err)
			return
		}
		for _, token := range tokens {
			names[token.Group] = setting.GetGroupName(token.Group)
			groups, err := token.GetAutoGroups()
			if err != nil {
				continue
			}
			for _, id := range groups {
				names[id] = setting.GetGroupName(id)
			}
		}
	}
	for groupName := range ratio_setting.GetGroupRatioCopy() {
		// UserUsableGroups contains the groups that the user can use
		if desc, ok := userUsableGroups[groupName]; ok {
			usableGroups[groupName] = map[string]any{
				"ratio": service.GetUserGroupRatio(userGroup, groupName),
				"desc":  desc,
			}
		}
	}
	if _, ok := userUsableGroups["auto"]; ok {
		usableGroups["auto"] = map[string]any{
			"ratio": "自动",
			"desc":  setting.GetUsableGroupDescription("auto"),
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success":     true,
		"message":     "",
		"data":        usableGroups,
		"group_names": names,
	})
}

func UpdateGroupSettings(c *gin.Context) {
	var request struct {
		Options map[string]string `json:"options"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil || request.Options == nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid group settings"})
		return
	}
	if err := model.UpdateGroupSettings(request.Options); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}
