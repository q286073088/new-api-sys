package controller

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/middleware"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/authz"
	"github.com/QuantumNous/new-api/setting"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// Cash and bank management require a live browser session. A PAT cannot use
// these APIs. JSON-only mutation requests and origin checks prevent CSRF.
func AgentSessionOnly(c *gin.Context) {
	if agentFinanceRequest(c) {
		c.Next()
	}
}

func agentFinanceRequest(c *gin.Context) bool {
	if _, ok := middleware.GetSessionAuthIdentity(c); !ok {
		c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{"success": false, "message": "请使用登录会话操作"})
		return false
	}
	if c.Request.Method != http.MethodGet && c.Request.Method != http.MethodHead {
		origin := c.GetHeader("Origin")
		if origin != "" {
			u, err := url.Parse(origin)
			if err != nil || (u.Scheme != "http" && u.Scheme != "https") || !strings.EqualFold(u.Host, c.Request.Host) {
				c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "请求来源无效"})
				return false
			}
		}
		contentType, _, typeErr := mime.ParseMediaType(c.GetHeader("Content-Type"))
		if c.GetHeader("Sec-Fetch-Site") == "cross-site" || typeErr != nil || contentType != "application/json" {
			c.AbortWithStatusJSON(http.StatusForbidden, gin.H{"success": false, "message": "请使用同源 JSON 请求"})
			return false
		}
		if !strings.HasSuffix(c.Request.URL.Path, "/cancel") {
			body, err := io.ReadAll(io.LimitReader(c.Request.Body, 65537))
			if err != nil || len(body) > 65536 {
				c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"success": false, "message": "请求内容过大或无效"})
				return false
			}
			c.Request.Body = io.NopCloser(bytes.NewReader(body))
			hash := sha256.Sum256(body)
			context, err := common.Marshal(service.AgentFinanceContext{Method: c.Request.Method, Path: c.Request.URL.Path, BodyHash: hex.EncodeToString(hash[:])})
			if err != nil {
				c.AbortWithStatus(http.StatusInternalServerError)
				return false
			}
			if middleware.RequireSecurityProof(c, service.VerificationOperation{Scope: service.VerificationScopeAgentFinance, Context: context}) == nil {
				return false
			}
		}
	}
	return true
}
func agentError(c *gin.Context, err error) {
	code, message := http.StatusInternalServerError, "代理业务暂不可用，请稍后重试"
	var validation model.AgentError
	switch {
	case errors.Is(err, gorm.ErrRecordNotFound):
		code, message = http.StatusNotFound, "记录不存在"
	case errors.As(err, &validation):
		code, message = http.StatusBadRequest, validation.Error()
	default:
		common.SysError("agent operation failed: " + err.Error())
	}
	c.JSON(code, gin.H{"success": false, "message": message})
}
func agentID(c *gin.Context) (int, bool) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		agentError(c, model.AgentError("无效的记录 ID"))
		return 0, false
	}
	return id, true
}
func auditAgentAction(c *gin.Context, action string, id int) {
	model.RecordAuditLog(c, model.AuditLog{Category: model.AuditCategoryOperation, Action: "agent." + action, Success: true, Content: strconv.Itoa(id)})
}

type agentMemberResponse struct {
	model.AgentMember
	RateBPS          int    `json:"rate_bps"`
	LevelName        string `json:"level_name"`
	EffectiveEnabled bool   `json:"effective_enabled"`
}
type agentOverviewResponse struct {
	Member       *agentMemberResponse `json:"member"`
	Account      model.AgentAccount   `json:"account"`
	PendingCents int64                `json:"pending_cents"`
	InviteCode   string               `json:"invite_code"`
	Settings     setting.AgentSetting `json:"settings"`
}

func respondAgentOverview(c *gin.Context, userID int) {
	response := agentOverviewResponse{Account: model.AgentAccount{UserID: userID}, Settings: setting.GetAgentSetting()}
	err := model.DB.Transaction(func(tx *gorm.DB) error {
		var user model.User
		if err := tx.Select("id", "aff_code").First(&user, userID).Error; err != nil {
			return err
		}
		response.InviteCode = user.AffCode
		var member model.AgentMember
		if err := tx.First(&member, userID).Error; err == nil {
			var level model.AgentLevel
			if err := tx.First(&level, member.LevelID).Error; err != nil {
				return err
			}
			rate := level.RateBPS
			if member.OverrideRateBPS != nil {
				rate = *member.OverrideRateBPS
			}
			response.Member = &agentMemberResponse{AgentMember: member, RateBPS: rate, LevelName: level.Name, EffectiveEnabled: member.Enabled && level.Enabled}
		} else if !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if err := tx.First(&response.Account, userID).Error; err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		return tx.Model(&model.AgentCommission{}).Where("user_id = ? AND status = ?", userID, "pending").Select("COALESCE(SUM(amount_cents),0)").Scan(&response.PendingCents).Error
	})
	if err != nil {
		agentError(c, err)
		return
	}
	common.ApiSuccess(c, response)
}
func GetAgentOverview(c *gin.Context) { respondAgentOverview(c, c.GetInt("id")) }
func AdminGetAgentOverview(c *gin.Context) {
	id, ok := agentID(c)
	if ok {
		respondAgentOverview(c, id)
	}
}

type agentPageResponse[T any] struct {
	Items []T   `json:"items"`
	Total int64 `json:"total"`
}

func agentPage(c *gin.Context) (int, int, bool) {
	page, err := strconv.Atoi(c.DefaultQuery("page", c.DefaultQuery("p", "1")))
	size, sizeErr := strconv.Atoi(c.DefaultQuery("page_size", "20"))
	if err != nil || sizeErr != nil || page < 1 || page > 1000000 || size < 1 || size > 100 {
		agentError(c, model.AgentError("无效的分页参数"))
		return 0, 0, false
	}
	return (page - 1) * size, size, true
}
func agentQueryUser(c *gin.Context, self bool) (int, bool) {
	if self {
		return c.GetInt("id"), true
	}
	id, err := strconv.Atoi(c.DefaultQuery("user_id", "0"))
	if err != nil || id < 0 {
		agentError(c, model.AgentError("无效的用户 ID"))
		return 0, false
	}
	return id, true
}
func respondAgentPage[T any](c *gin.Context, q *gorm.DB, order string) {
	offset, size, ok := agentPage(c)
	if !ok {
		return
	}
	response := agentPageResponse[T]{Items: []T{}}
	if err := q.Count(&response.Total).Error; err != nil {
		agentError(c, err)
		return
	}
	if err := q.Order(order).Offset(offset).Limit(size).Find(&response.Items).Error; err != nil {
		agentError(c, err)
		return
	}
	common.ApiSuccess(c, response)
}
func agentCommissions(c *gin.Context, self bool) {
	userID, ok := agentQueryUser(c, self)
	if !ok {
		return
	}
	var startTimestamp, endTimestamp int64
	if raw := strings.TrimSpace(c.Query("start_timestamp")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			agentError(c, model.AgentError("无效的时间筛选参数"))
			return
		}
		startTimestamp = parsed
	}
	if raw := strings.TrimSpace(c.Query("end_timestamp")); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed < 0 {
			agentError(c, model.AgentError("无效的时间筛选参数"))
			return
		}
		endTimestamp = parsed
	}
	if startTimestamp > 0 && endTimestamp > 0 && startTimestamp > endTimestamp {
		agentError(c, model.AgentError("开始时间不能晚于结束时间"))
		return
	}
	q := model.DB.Model(&model.AgentCommission{})
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	if status := c.Query("status"); status != "" {
		q = q.Where("status = ?", status)
	}
	if startTimestamp > 0 {
		q = q.Where("created_at >= ?", startTimestamp)
	}
	if endTimestamp > 0 {
		q = q.Where("created_at <= ?", endTimestamp)
	}
	offset, size, ok := agentPage(c)
	if !ok {
		return
	}
	response := agentPageResponse[model.AgentCommission]{Items: []model.AgentCommission{}}
	if err := q.Count(&response.Total).Error; err != nil {
		agentError(c, err)
		return
	}
	if err := q.Order("id DESC").Offset(offset).Limit(size).Find(&response.Items).Error; err != nil {
		agentError(c, err)
		return
	}
	if err := model.PopulateAgentCommissionNames(model.DB, response.Items); err != nil {
		agentError(c, err)
		return
	}
	common.ApiSuccess(c, response)
}
func GetAgentCommissions(c *gin.Context)      { agentCommissions(c, true) }
func AdminGetAgentCommissions(c *gin.Context) { agentCommissions(c, false) }
func agentLedger(c *gin.Context, self bool) {
	userID, ok := agentQueryUser(c, self)
	if !ok {
		return
	}
	q := model.DB.Model(&model.AgentLedger{})
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	respondAgentPage[model.AgentLedger](c, q, "id DESC")
}
func GetAgentLedger(c *gin.Context)      { agentLedger(c, true) }
func AdminGetAgentLedger(c *gin.Context) { agentLedger(c, false) }

func AdminGetAgentLevels(c *gin.Context) {
	respondAgentPage[model.AgentLevel](c, model.DB.Model(&model.AgentLevel{}), "id ASC")
}

type agentLevelRequest struct {
	Name    string `json:"name"`
	RateBPS int    `json:"rate_bps"`
	Enabled bool   `json:"enabled"`
}

func AdminSaveAgentLevel(c *gin.Context) {
	var request agentLevelRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		agentError(c, model.AgentError("请求参数格式无效"))
		return
	}
	level := model.AgentLevel{Name: request.Name, RateBPS: request.RateBPS, Enabled: request.Enabled}
	if c.Param("id") != "" {
		id, ok := agentID(c)
		if !ok {
			return
		}
		level.ID = id
	}
	if err := model.SaveAgentLevel(&level, c.GetInt("id")); err != nil {
		agentError(c, err)
		return
	}
	auditAgentAction(c, "level_updated", level.ID)
	common.ApiSuccess(c, level)
}
func AdminGetAgentMembers(c *gin.Context) {
	userID, ok := agentQueryUser(c, false)
	if !ok {
		return
	}
	offset, size, ok := agentPage(c)
	if !ok {
		return
	}
	q := model.DB.Model(&model.AgentMember{})
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	var members []model.AgentMember
	response := agentPageResponse[agentMemberResponse]{Items: []agentMemberResponse{}}
	if err := q.Count(&response.Total).Error; err != nil {
		agentError(c, err)
		return
	}
	if err := q.Order("user_id DESC").Offset(offset).Limit(size).Find(&members).Error; err != nil {
		agentError(c, err)
		return
	}
	for _, member := range members {
		var level model.AgentLevel
		if err := model.DB.First(&level, member.LevelID).Error; err != nil {
			agentError(c, err)
			return
		}
		rate := level.RateBPS
		if member.OverrideRateBPS != nil {
			rate = *member.OverrideRateBPS
		}
		response.Items = append(response.Items, agentMemberResponse{AgentMember: member, RateBPS: rate, LevelName: level.Name, EffectiveEnabled: member.Enabled && level.Enabled})
	}
	common.ApiSuccess(c, response)
}

type agentMemberRequest struct {
	LevelID         int  `json:"level_id"`
	OverrideRateBPS *int `json:"override_rate_bps"`
	Enabled         bool `json:"enabled"`
}

func AdminSaveAgentMember(c *gin.Context) {
	id, ok := agentID(c)
	if !ok {
		return
	}
	var request agentMemberRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		agentError(c, model.AgentError("请求参数格式无效"))
		return
	}
	member := model.AgentMember{UserID: id, LevelID: request.LevelID, OverrideRateBPS: request.OverrideRateBPS, Enabled: request.Enabled}
	if err := model.SaveAgentMember(&member, c.GetInt("id")); err != nil {
		agentError(c, err)
		return
	}
	auditAgentAction(c, "member_updated", id)
	common.ApiSuccess(c, member)
}
func GetAgentBankCard(c *gin.Context) {
	var card model.AgentBankCard
	if err := model.DB.First(&card, c.GetInt("id")).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		common.ApiSuccess(c, nil)
		return
	} else if err != nil {
		agentError(c, err)
		return
	}
	details, err := model.DecryptAgentBank(card.UserID, card.EncryptedDetails)
	if err != nil {
		agentError(c, err)
		return
	}
	auditAgentAction(c, "bank_viewed", card.UserID)
	common.ApiSuccess(c, details)
}
func SaveAgentBankCard(c *gin.Context) {
	var request model.AgentBankDetails
	if err := c.ShouldBindJSON(&request); err != nil {
		agentError(c, model.AgentError("请求参数格式无效"))
		return
	}
	if err := model.SaveAgentBank(c.GetInt("id"), request); err != nil {
		agentError(c, err)
		return
	}
	auditAgentAction(c, "bank_updated", c.GetInt("id"))
	common.ApiSuccess(c, nil)
}

type agentWithdrawalRequest struct {
	AmountCents int64  `json:"amount_cents"`
	RequestKey  string `json:"request_key"`
}

func ApplyAgentWithdrawal(c *gin.Context) {
	var request agentWithdrawalRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		agentError(c, model.AgentError("请求参数格式无效"))
		return
	}
	withdrawal, err := model.ApplyAgentWithdrawal(c.GetInt("id"), request.AmountCents, request.RequestKey)
	if err != nil {
		agentError(c, err)
		return
	}
	auditAgentAction(c, "withdrawal_applied", withdrawal.ID)
	common.ApiSuccess(c, withdrawal)
}

type agentWithdrawalResponse struct {
	model.AgentWithdrawal
	model.AgentBankDetails
}

func agentWithdrawals(c *gin.Context, self bool) {
	userID, ok := agentQueryUser(c, self)
	if !ok {
		return
	}
	offset, size, ok := agentPage(c)
	if !ok {
		return
	}
	q := model.DB.Model(&model.AgentWithdrawal{})
	if userID > 0 {
		q = q.Where("user_id = ?", userID)
	}
	if status := c.Query("status"); status != "" {
		q = q.Where("status = ?", status)
	}
	response := agentPageResponse[agentWithdrawalResponse]{Items: []agentWithdrawalResponse{}}
	if err := q.Count(&response.Total).Error; err != nil {
		agentError(c, err)
		return
	}
	var records []model.AgentWithdrawal
	if err := q.Order("id DESC").Offset(offset).Limit(size).Find(&records).Error; err != nil {
		agentError(c, err)
		return
	}
	for _, w := range records {
		bank, err := model.DecryptAgentBank(w.UserID, w.EncryptedBank)
		if err != nil {
			agentError(c, err)
			return
		}
		response.Items = append(response.Items, agentWithdrawalResponse{AgentWithdrawal: w, AgentBankDetails: model.MaskAgentBank(bank)})
	}
	common.ApiSuccess(c, response)
}
func GetAgentWithdrawals(c *gin.Context)      { agentWithdrawals(c, true) }
func AdminGetAgentWithdrawals(c *gin.Context) { agentWithdrawals(c, false) }
func AdminGetAgentWithdrawal(c *gin.Context) {
	id, ok := agentID(c)
	if !ok {
		return
	}
	var w model.AgentWithdrawal
	if err := model.DB.First(&w, id).Error; err != nil {
		agentError(c, err)
		return
	}
	bank, err := model.DecryptAgentBank(w.UserID, w.EncryptedBank)
	if err != nil {
		agentError(c, err)
		return
	}
	operations := []model.AgentOperation{}
	if err := model.DB.Where("reference_id = ? AND kind LIKE ?", id, "withdrawal_%").Order("id").Find(&operations).Error; err != nil {
		agentError(c, err)
		return
	}
	if middleware.Can(c, authz.WithdrawalPay) {
		auditAgentAction(c, "withdrawal_bank_viewed", id)
	} else {
		bank = model.MaskAgentBank(bank)
	}
	common.ApiSuccess(c, gin.H{"withdrawal": agentWithdrawalResponse{AgentWithdrawal: w, AgentBankDetails: bank}, "operations": operations})
}
func CancelAgentWithdrawal(c *gin.Context) {
	id, ok := agentID(c)
	if !ok {
		return
	}
	if err := model.UpdateAgentWithdrawal(id, model.AgentWithdrawalAction{Action: "cancelled", OwnerID: c.GetInt("id"), ActorID: c.GetInt("id")}); err != nil {
		agentError(c, err)
		return
	}
	auditAgentAction(c, "withdrawal_cancelled", id)
	common.ApiSuccess(c, nil)
}

type agentReviewRequest struct {
	Approve bool   `json:"approve"`
	Reason  string `json:"reason"`
}

func AdminReviewAgentWithdrawal(c *gin.Context) {
	id, ok := agentID(c)
	if !ok {
		return
	}
	var request agentReviewRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		agentError(c, model.AgentError("请求参数格式无效"))
		return
	}
	status := "rejected"
	if request.Approve {
		status = "approved"
	}
	if err := model.UpdateAgentWithdrawal(id, model.AgentWithdrawalAction{Action: status, ActorID: c.GetInt("id"), Reason: request.Reason}); err != nil {
		agentError(c, err)
		return
	}
	auditAgentAction(c, "withdrawal_"+status, id)
	common.ApiSuccess(c, nil)
}

type agentPaymentRequest struct {
	BankReference string `json:"bank_reference"`
	PaidAt        int64  `json:"paid_at"`
}

func AdminPayAgentWithdrawal(c *gin.Context) {
	id, ok := agentID(c)
	if !ok {
		return
	}
	var request agentPaymentRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		agentError(c, model.AgentError("请求参数格式无效"))
		return
	}
	if err := model.UpdateAgentWithdrawal(id, model.AgentWithdrawalAction{Action: "paid", ActorID: c.GetInt("id"), BankReference: request.BankReference, PaidAt: request.PaidAt}); err != nil {
		agentError(c, err)
		return
	}
	auditAgentAction(c, "withdrawal_paid", id)
	common.ApiSuccess(c, nil)
}

type agentFailureRequest struct {
	Reason string `json:"reason"`
}

func AdminFailAgentWithdrawal(c *gin.Context) {
	id, ok := agentID(c)
	if !ok {
		return
	}
	var request agentFailureRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		agentError(c, model.AgentError("请求参数格式无效"))
		return
	}
	if err := model.UpdateAgentWithdrawal(id, model.AgentWithdrawalAction{Action: "failed", ActorID: c.GetInt("id"), Reason: request.Reason}); err != nil {
		agentError(c, err)
		return
	}
	auditAgentAction(c, "withdrawal_failed", id)
	common.ApiSuccess(c, nil)
}
func AdminPreviewAgentReversal(c *gin.Context) {
	p, err := model.PreviewAgentReversal(c.Query("trade_no"))
	if err != nil {
		agentError(c, err)
		return
	}
	common.ApiSuccess(c, p)
}

type agentReversalRequest struct {
	TradeNo           string `json:"trade_no"`
	Reason            string `json:"reason"`
	ExternalReference string `json:"external_reference"`
}

func AdminReverseAgentCommissions(c *gin.Context) {
	var request agentReversalRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		agentError(c, model.AgentError("请求参数格式无效"))
		return
	}
	if err := model.ReverseAgentCommissions(request.TradeNo, request.Reason, request.ExternalReference, c.GetInt("id")); err != nil {
		agentError(c, err)
		return
	}
	auditAgentAction(c, "commission_reversal", 0)
	common.ApiSuccess(c, nil)
}

func AdminGetCommissionBackfills(c *gin.Context) {
	offset, size, ok := agentPage(c)
	if !ok {
		return
	}
	query := model.DB.Model(&model.AgentCommissionBackfill{})
	var total int64
	if err := query.Count(&total).Error; err != nil {
		agentError(c, err)
		return
	}
	var items []model.AgentCommissionBackfill
	if err := query.Order("id DESC").Offset(offset).Limit(size).Find(&items).Error; err != nil {
		agentError(c, err)
		return
	}
	if err := model.PopulateCommissionBackfillActors(model.DB, items); err != nil {
		agentError(c, err)
		return
	}
	common.ApiSuccess(c, agentPageResponse[model.AgentCommissionBackfill]{Items: items, Total: total})
}

func AdminPreviewCommissionBackfill(c *gin.Context) {
	preview, err := model.PreviewCommissionBackfill(c.Query("trade_no"), c.GetInt("id"))
	if err != nil {
		agentError(c, err)
		return
	}
	common.ApiSuccess(c, preview)
}

func AdminBackfillCommissions(c *gin.Context) {
	var request model.CommissionBackfillRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		agentError(c, model.AgentError("请求参数格式无效"))
		return
	}
	if err := model.BackfillOrderCommissions(request, c.GetInt("id")); err != nil {
		agentError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		Category:  model.AuditCategoryOperation,
		UserId:    c.GetInt("id"),
		ActorRole: c.GetInt("role"),
		Action:    "agent.commission_backfill",
		Success:   true,
		Content:   strings.TrimSpace(request.TradeNo),
	})
	common.ApiSuccess(c, nil)
}
