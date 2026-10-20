package controller

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
)

func GetTokenUsageTrend(c *gin.Context) {
	userID := 0
	username := c.Query("username")
	if !middleware.Can(c, authz.StatisticsRead) {
		common.OptionMapRWMutex.RLock()
		enabled := common.UserTokenUsageEnabled(common.OptionMap["SidebarModulesAdmin"])
		common.OptionMapRWMutex.RUnlock()
		if !enabled {
			c.JSON(http.StatusForbidden, gin.H{"success": false, "code": "TOKEN_USAGE_DISABLED", "message": "Token usage trends are not enabled for users."})
			return
		}
		userID = c.GetInt("id")
		if userID <= 0 {
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
		username = ""
	}
	start, end, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return
	}
	points, err := model.GetTokenUsageTrend(c.Request.Context(), start, end, userID, username, c.Query("model_name"))
	if err != nil {
		switch {
		case errors.Is(err, model.ErrTokenUsageRange):
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "TOKEN_USAGE_RANGE", "message": "Choose a time range of up to 31 days."})
		case errors.Is(err, model.ErrTokenUsageLimit), errors.Is(err, context.DeadlineExceeded):
			c.JSON(http.StatusUnprocessableEntity, gin.H{"success": false, "code": "TOKEN_USAGE_LIMIT", "message": "Too many logs. Shorten the time range or select a model."})
		default:
			common.SysError("token usage trend query failed: " + err.Error())
			c.JSON(http.StatusInternalServerError, gin.H{"success": false, "code": "TOKEN_USAGE_FAILED", "message": "Unable to load token usage trends. Please try again."})
		}
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{"success": true, "data": points})
}

func parseFlowQuotaTimeRange(c *gin.Context) (int64, int64, bool) {
	startTimestamp, err := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	if err != nil || startTimestamp <= 0 {
		common.ApiErrorMsg(c, "invalid start_timestamp")
		return 0, 0, false
	}
	endTimestamp, err := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	if err != nil || endTimestamp <= 0 {
		common.ApiErrorMsg(c, "invalid end_timestamp")
		return 0, 0, false
	}
	if endTimestamp < startTimestamp {
		common.ApiErrorMsg(c, "invalid time range")
		return 0, 0, false
	}
	return startTimestamp, endTimestamp, true
}

func GetAllQuotaDates(c *gin.Context) {
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	username := c.Query("username")
	dates, err := model.GetAllQuotaDates(startTimestamp, endTimestamp, username)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
	return
}

func GetQuotaDatesByUser(c *gin.Context) {
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	dates, err := model.GetQuotaDataGroupByUser(startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
}

func GetUserQuotaDates(c *gin.Context) {
	userId := c.GetInt("id")
	startTimestamp, _ := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	endTimestamp, _ := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	// 判断时间跨度是否超过 1 个月
	if endTimestamp-startTimestamp > 2592000 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "时间跨度不能超过 1 个月",
		})
		return
	}
	dates, err := model.GetQuotaDataByUserId(userId, startTimestamp, endTimestamp)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
	return
}

func GetAllFlowQuotaDates(c *gin.Context) {
	startTimestamp, endTimestamp, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return
	}
	username := c.Query("username")
	dates, err := model.GetFlowQuotaData(startTimestamp, endTimestamp, username, 0, c.GetInt("role"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
	return
}

func GetUserFlowQuotaDates(c *gin.Context) {
	userId := c.GetInt("id")
	startTimestamp, endTimestamp, ok := parseFlowQuotaTimeRange(c)
	if !ok {
		return
	}
	if endTimestamp-startTimestamp > 2592000 {
		c.JSON(http.StatusOK, gin.H{
			"success": false,
			"message": "时间跨度不能超过 1 个月",
		})
		return
	}
	dates, err := model.GetFlowQuotaData(startTimestamp, endTimestamp, "", userId, common.RoleCommonUser)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    dates,
	})
	return
}

// GetTokenDailyUsage is self-service even for administrators. Never accept an
// owner or privilege override from query parameters.
func GetTokenDailyUsage(c *gin.Context) {
	userID := c.GetInt("id")
	if userID <= 0 {
		c.AbortWithStatus(http.StatusUnauthorized)
		return
	}
	start, startErr := strconv.ParseInt(c.Query("start_timestamp"), 10, 64)
	end, endErr := strconv.ParseInt(c.Query("end_timestamp"), 10, 64)
	if startErr != nil || endErr != nil || start <= 0 || end < start || end-start >= model.TokenUsageMaxRange {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "TOKEN_DAILY_USAGE_RANGE", "message": "Choose a time range of up to 31 days."})
		return
	}
	tokenIDs := make([]int, 0)
	seen := make(map[int]bool)
	if rawIDs, provided := c.GetQuery("token_ids"); provided {
		for rawID := range strings.SplitSeq(rawIDs, ",") {
			id, err := strconv.Atoi(strings.TrimSpace(rawID))
			if err != nil || id <= 0 || len(tokenIDs) >= 500 {
				c.JSON(http.StatusBadRequest, gin.H{"success": false, "code": "TOKEN_DAILY_USAGE_KEYS", "message": "Select up to 500 valid API keys."})
				return
			}
			if !seen[id] {
				tokenIDs = append(tokenIDs, id)
				seen[id] = true
			}
		}
	}
	rows, err := model.GetTokenDailyUsage(c.Request.Context(), userID, start, end, tokenIDs)
	if err != nil {
		common.SysError("daily API key usage query failed: " + err.Error())
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "code": "TOKEN_DAILY_USAGE_FAILED", "message": "Unable to load API key usage. Please try again."})
		return
	}
	c.Header("Cache-Control", "no-store")
	c.JSON(http.StatusOK, gin.H{
		"success": true, "data": rows,
		"collection_enabled":      common.DataExportEnabled && common.LogConsumeEnabled,
		"update_interval_minutes": max(1, common.DataExportInterval),
	})
}
