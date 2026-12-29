package helper

import (
	"net/http/httptest"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestChatMappedSolReasoning(t *testing.T) {
	for _, tc := range []struct{ origin, target, effort, want string }{
		{"gpt-5.6-sol", "gpt-6.2-sol", "none", "low"},
		{"gpt-6-sol", "gpt-6.2-sol", "none", "low"},
		{"gpt-6-sol", "gpt-6.2-sol", "", ""},
		{"gpt-6-sol", "gpt-6.2-sol", "high", "high"},
		{"gpt-6-sol", "gpt-6-luna", "none", "none"},
		{"gpt-6.1-sol", "gpt-6.2-sol", "none", "none"},
		{"gpt-6.2-sol", "gpt-6.2-sol", "none", "none"},
	} {
		t.Run(tc.origin+"/"+tc.target+"/"+tc.effort, func(t *testing.T) {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			if tc.origin != tc.target {
				c.Set("model_mapping", `{"`+tc.origin+`":"`+tc.target+`"}`)
			}
			info := &relaycommon.RelayInfo{OriginModelName: tc.origin, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: tc.origin}}
			req := &dto.GeneralOpenAIRequest{Model: tc.origin, ReasoningEffort: tc.effort}
			require.NoError(t, ModelMappedHelper(c, info, req))
			assert.Equal(t, tc.target, req.Model)
			assert.Equal(t, tc.want, req.ReasoningEffort)
		})
	}
}
