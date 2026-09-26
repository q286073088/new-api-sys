package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func GetRequestPolicy(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"success": true, "data": gin.H{"options": model.CurrentRequestPolicy().Options}})
}

func UpdateRequestPolicy(c *gin.Context) {
	var request struct {
		Options map[string]string `json:"options"`
	}
	if err := c.ShouldBindJSON(&request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if err := model.UpdateRequestPolicyOptions(request.Options); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	GetRequestPolicy(c)
}

// UpdateNodeChannelPolicies applies only the nodes an administrator changed,
// on top of the latest saved policies. A null exclusion list removes the node
// override and restores its environment fallback.
func UpdateNodeChannelPolicies(c *gin.Context) {
	var request struct {
		Changes map[string]*[]int `json:"changes"`
	}
	if err := common.DecodeJson(c.Request.Body, &request); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	update, err := model.PatchNodeChannelPolicies(request.Changes)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	// Same audit record as a full option save; values stay out of the log.
	recordManageAudit(c, "option.update", map[string]any{"key": common.NodeChannelPoliciesOptionKey})
	common.ApiSuccess(c, update)
}
