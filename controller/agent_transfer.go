package controller

import (
	"errors"
	"net/http"
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func GetAgentBalanceTransferQuote(c *gin.Context) {
	cents, err := strconv.ParseInt(c.Query("amount_cents"), 10, 64)
	if err != nil {
		agentError(c, model.AgentError("划转金额无效"))
		return
	}
	quote, err := model.QuoteAgentBalanceTransfer(cents)
	if err != nil {
		agentError(c, err)
		return
	}
	common.ApiSuccess(c, quote)
}

func TransferAgentBalance(c *gin.Context) {
	var request model.AgentBalanceTransferRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		agentError(c, model.AgentError("划转参数无效"))
		return
	}
	transfer, err := model.TransferAgentBalance(c.GetInt("id"), request)
	if err != nil {
		var rejected model.AgentError
		if errors.As(err, &rejected) {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "AGENT_TRANSFER_REJECTED", "message": rejected.Error()})
		} else {
			agentError(c, err)
		}
		return
	}
	auditAgentAction(c, "balance_transfer", transfer.ID)
	common.ApiSuccess(c, transfer)
}

func GetAgentBalanceTransfers(c *gin.Context) {
	respondAgentPage[model.AgentBalanceTransfer](c, model.DB.Model(&model.AgentBalanceTransfer{}).Where("user_id = ?", c.GetInt("id")), "id DESC")
}
