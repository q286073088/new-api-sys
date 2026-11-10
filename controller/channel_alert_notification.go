package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func GetChannelAlertNotificationSettings(c *gin.Context) {
	cfg, err := model.GetChannelAlertNotificationConfig()
	if err != nil {
		common.ApiErrorMsg(c, "Could not load channel alert notification settings")
		return
	}
	common.ApiSuccess(c, cfg.Masked())
}

func SaveChannelAlertNotificationSettings(c *gin.Context) {
	var patch model.ChannelAlertNotificationPatch
	if err := common.DecodeJson(c.Request.Body, &patch); err != nil {
		common.ApiErrorMsg(c, "Invalid channel alert notification settings")
		return
	}
	cfg, err := model.SaveChannelAlertNotificationConfig(patch)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, cfg.Masked())
}
