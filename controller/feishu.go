package controller

import (
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

func GetFeishu(c *gin.Context) {
	config, state := service.FeishuSettings()
	common.ApiSuccess(c, gin.H{
		"enabled": config.Enabled, "configured": config.Webhook != "", "signed": config.Secret != "",
		"version": common.Version, "baseline": service.ReleaseBaseline(common.Version), "state": state,
	})
}

func UpdateFeishu(c *gin.Context) {
	var config service.FeishuConfig
	if common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 4096), &config) != nil {
		common.ApiErrorStatus(c, 400, common.NewMessage("Invalid parameters"))
		return
	}
	if err := service.SaveFeishu(config); err != nil {
		common.ApiError(c, err)
		return
	}
	GetFeishu(c)
}

func TestFeishu(c *gin.Context) {
	if !service.TestFeishuWebhook(c.Request.Context()) {
		common.ApiErrorT(c, "Feishu delivery failed")
		return
	}
	common.ApiSuccess(c, nil)
}
