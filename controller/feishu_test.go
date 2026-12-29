package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/require"
)

func TestFeishuPrivateSettings(t *testing.T) {
	previous := common.OptionMap
	t.Cleanup(func() { common.OptionMap = previous })
	common.OptionMap = map[string]string{service.FeishuConfigKey: `{"enabled":true,"webhook":"https://open.feishu.cn/open-apis/bot/v2/hook/test-only","secret":"private-signing-key"}`}
	for _, handler := range []gin.HandlerFunc{GetOptions, GetFeishu} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodGet, "/", nil)
		handler(c)
		require.Equal(t, 200, w.Code)
		require.NotContains(t, w.Body.String(), "test-only")
		require.NotContains(t, w.Body.String(), "private-signing-key")
	}
	for _, key := range []string{service.FeishuConfigKey, service.FeishuStateKey} {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		c.Request = httptest.NewRequest(http.MethodPut, "/", strings.NewReader(`{"key":"`+key+`","value":"override"}`))
		UpdateOption(c)
		require.Equal(t, 400, w.Code)
	}
}
