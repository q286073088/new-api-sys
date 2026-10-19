package controller

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

func GetAnnouncementViews(c *gin.Context) {
	keys, err := model.GetAnnouncementViews(c.Request.Context(), c.GetInt("id"))
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "data": keys})
}

func MarkAnnouncementViewed(c *gin.Context) {
	var req struct {
		Key  string   `json:"key"`
		Keys []string `json:"keys"`
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 64*1024)
	if err := common.DecodeJson(c.Request.Body, &req); err != nil {
		common.ApiErrorMsg(c, "Invalid announcement key")
		return
	}
	// Validate the complete batch before writing; keep the legacy singular key.
	keys := req.Keys
	if req.Key != "" {
		keys = append(keys, req.Key)
	}
	if len(keys) == 0 || len(keys) > 256 {
		common.ApiErrorMsg(c, "Invalid announcement key")
		return
	}
	unique := make([]string, 0, len(keys))
	seen := make(map[string]struct{}, len(keys))
	for _, key := range keys {
		if strings.TrimSpace(key) == "" || len(key) > 128 {
			common.ApiErrorMsg(c, "Invalid announcement key")
			return
		}
		if _, exists := seen[key]; exists {
			continue
		}
		seen[key] = struct{}{}
		unique = append(unique, key)
	}
	if err := model.MarkAnnouncementViewed(c.Request.Context(), c.GetInt("id"), unique...); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true})
}
