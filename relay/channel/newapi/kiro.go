package newapi

import (
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"

	"github.com/QuantumNous/new-api/relay/channel"
	"github.com/QuantumNous/new-api/relay/channel/claude"
	"github.com/QuantumNous/new-api/relay/channel/openai"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

// KiroAdaptor keeps each supported wire format on its native kiro.rs endpoint.
type KiroAdaptor struct{ Adaptor }

func (a *KiroAdaptor) GetRequestURL(info *relaycommon.RelayInfo) (string, error) {
	u, err := url.ParseRequestURI(info.RequestURLPath)
	if err != nil {
		return "", err
	}
	var format types.RelayFormat
	switch u.Path {
	case "/v1/messages", "/cc/v1/messages", "/v1/messages/count_tokens", "/cc/v1/messages/count_tokens":
		format = types.RelayFormatClaude
	case "/v1/responses":
		format = types.RelayFormatOpenAIResponses
	case "/v1/chat/completions":
		format = types.RelayFormatOpenAI
	default:
		return "", errors.New("unsupported Kiro endpoint")
	}
	if info.RelayFormat != format {
		return "", errors.New("unexpected Kiro request format")
	}
	return strings.TrimRight(info.ChannelBaseUrl, "/") + u.RequestURI(), nil
}

func (a *KiroAdaptor) SetupRequestHeader(c *gin.Context, h *http.Header, info *relaycommon.RelayInfo) error {
	if info.RelayFormat == types.RelayFormatClaude {
		return a.claudeAdaptor.SetupRequestHeader(c, h, info)
	}
	return a.Adaptor.SetupRequestHeader(c, h, info)
}

func (a *KiroAdaptor) DoRequest(c *gin.Context, info *relaycommon.RelayInfo, body io.Reader) (any, error) {
	return channel.DoApiRequest(a, c, info, body)
}

func (*KiroAdaptor) GetChannelName() string { return "Kiro" }
func (*KiroAdaptor) GetModelList() []string { return claude.ModelList }

func (a *KiroAdaptor) ConvertOpenAIResponsesRequest(c *gin.Context, info *relaycommon.RelayInfo, request dto.OpenAIResponsesRequest) (any, error) {
	search, err := openai.PrepareKiroToolSearch(&request)
	if err != nil {
		return nil, err
	}
	a.openaiAdaptor.KiroSearch = search
	return request, nil
}
