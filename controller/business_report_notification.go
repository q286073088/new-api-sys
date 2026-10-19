package controller

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func GetBusinessReportNotificationSettings(c *gin.Context) {
	cfg, err := model.GetBusinessReportNotificationConfig()
	if err != nil {
		common.ApiErrorMsg(c, "Could not load report notification settings")
		return
	}
	common.ApiSuccess(c, cfg.Masked())
}

func SaveBusinessReportNotificationSettings(c *gin.Context) {
	var patch model.BusinessReportNotificationPatch
	if err := common.DecodeJson(c.Request.Body, &patch); err != nil {
		common.ApiErrorMsg(c, "Invalid report notification settings")
		return
	}
	cfg, err := model.SaveBusinessReportNotificationConfig(patch)
	if err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, cfg.Masked())
}
