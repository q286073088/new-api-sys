package controller

import (
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/operation_setting"
	"github.com/gin-gonic/gin"
)

func officialPaymentMethods() []gin.H {
	methods := make([]gin.H, 0, 3)
	if !operation_setting.IsPaymentComplianceConfirmed() {
		return methods
	}
	for _, provider := range []string{model.PaymentProviderAlipayOfficial, model.PaymentProviderAlipayAIWeb, model.PaymentProviderWechatOfficial} {
		cfg, err := model.GetOfficialPaymentConfig(provider, 0)
		if err != nil || !cfg.Enabled {
			continue
		}
		methods = append(methods, gin.H{"type": provider, "desktop": cfg.Desktop, "mobile": cfg.Mobile})
	}
	return methods
}

func GetOfficialPaymentSettings(c *gin.Context) {
	configs := make([]setting.OfficialPaymentConfig, 0, 3)
	for _, provider := range []string{model.PaymentProviderAlipayOfficial, model.PaymentProviderAlipayAIWeb, model.PaymentProviderWechatOfficial} {
		cfg, err := model.GetOfficialPaymentConfig(provider, 0)
		if err != nil {
			common.ApiErrorMsg(c, "读取支付配置失败")
			return
		}
		configs = append(configs, cfg.Masked())
	}
	common.ApiSuccess(c, configs)
}

func SaveOfficialPaymentSettings(c *gin.Context) {
	var cfg setting.OfficialPaymentConfig
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128*1024)
	if err := common.DecodeJson(c.Request.Body, &cfg); err != nil {
		common.ApiErrorMsg(c, "支付配置格式错误")
		return
	}
	if err := service.SaveOfficialPaymentSettings(cfg); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "official_payment.config.update", map[string]any{"provider": cfg.Provider, "enabled": cfg.Enabled})
	GetOfficialPaymentSettings(c)
}

func OfficialPaymentQuote(c *gin.Context) {
	var req service.OfficialPaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "支付参数错误")
		return
	}
	quote, err := service.QuoteOfficialPayment(c.GetInt("id"), req)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, quote)
}

func OfficialPaymentCheckout(c *gin.Context) {
	var req service.OfficialPaymentRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "支付参数错误")
		return
	}
	if strings.Contains(strings.ToLower(c.Request.UserAgent()), "micromessenger") {
		common.ApiErrorMsg(c, "请在外部浏览器打开后支付")
		return
	}
	order, err := service.CheckoutOfficialPayment(c.Request.Context(), c.GetInt("id"), req, c.ClientIP())
	if err != nil {
		// Preserve the order number after an ambiguous gateway timeout.
		code := ""
		if errors.Is(err, service.ErrOfficialPaymentQuoteChanged) {
			code = "PAYMENT_QUOTE_CHANGED"
		}
		c.JSON(http.StatusOK, gin.H{"success": false, "message": err.Error(), "data": order, "code": code})
		return
	}
	common.ApiSuccess(c, order)
}

func GetOfficialPaymentOrder(c *gin.Context) {
	order, err := model.GetOfficialPaymentOrder(c.Param("trade_no"), c.GetInt("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "订单不存在"})
		return
	}
	common.ApiSuccess(c, order)
}

func SyncOfficialPaymentOrder(c *gin.Context) {
	order, err := model.GetOfficialPaymentOrder(c.Param("trade_no"), c.GetInt("id"))
	if err != nil {
		c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "订单不存在"})
		return
	}
	order, err = service.SyncOfficialPayment(c.Request.Context(), order, c.GetInt("id"), c.ClientIP())
	if err != nil {
		common.ApiErrorMsg(c, "支付结果暂时无法确认，请稍后刷新")
		return
	}
	common.ApiSuccess(c, order)
}

func OfficialPaymentNotify(c *gin.Context) {
	version, err := strconv.Atoi(c.Param("version"))
	provider := c.Param("provider")
	if err != nil || version <= 0 || !model.IsOfficialPaymentProvider(provider) {
		c.Status(http.StatusBadRequest)
		return
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, 128*1024)
	err = service.HandleOfficialPaymentNotify(c.Request.Context(), provider, version, c.Request, c.ClientIP())
	if err != nil {
		c.String(http.StatusBadRequest, "fail")
		return
	}
	if model.IsOfficialAlipayProvider(provider) {
		c.String(http.StatusOK, "success")
		return
	}
	c.Status(http.StatusNoContent)
}
