package service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/bytedance/gopkg/util/gopool"
)

// Both options are private to the root-only API and excluded by GetOptions.
const (
	FeishuConfigKey = "FeishuReleaseSecret"
	FeishuStateKey  = "FeishuReleaseStateSecret"
)

var feishuHook = regexp.MustCompile(`^https://open\.feishu\.cn/open-apis/bot/v2/hook/[A-Za-z0-9_-]{8,128}$`)
var feishuMu sync.Mutex

type FeishuConfig struct {
	Enabled     bool   `json:"enabled"`
	Webhook     string `json:"webhook"`
	Secret      string `json:"secret"`
	ClearSecret bool   `json:"clear_secret,omitempty"`
}
type FeishuState struct {
	Checked string `json:"checked"`
	Latest  string `json:"latest"`
	Status  string `json:"status"`
}

func FeishuSettings() (FeishuConfig, FeishuState) {
	common.OptionMapRWMutex.RLock()
	defer common.OptionMapRWMutex.RUnlock()
	var config FeishuConfig
	var state FeishuState
	if common.UnmarshalJsonStr(common.OptionMap[FeishuConfigKey], &config) != nil {
		config = FeishuConfig{}
	}
	if common.UnmarshalJsonStr(common.OptionMap[FeishuStateKey], &state) != nil {
		state = FeishuState{}
	}
	return config, state
}

func SaveFeishu(config FeishuConfig) error {
	feishuMu.Lock()
	defer feishuMu.Unlock()
	old, _ := FeishuSettings()
	config.Webhook = strings.TrimSpace(config.Webhook)
	config.Secret = strings.TrimSpace(config.Secret)
	if config.Webhook == "" {
		config.Webhook = old.Webhook
	}
	if config.ClearSecret {
		config.Secret = ""
	} else if config.Secret == "" {
		config.Secret = old.Secret
	}
	config.ClearSecret = false
	if !feishuHook.MatchString(config.Webhook) || len(config.Secret) > 256 {
		return common.NewMessage("Invalid parameters")
	}
	data, err := common.Marshal(config)
	if err != nil || model.UpdateOptionsBulk(map[string]string{FeishuConfigKey: string(data)}) != nil {
		return common.NewMessage("Failed to save settings")
	}
	return nil
}

func sendFeishu(ctx context.Context, client *http.Client, c FeishuConfig, title, body string) bool {
	if !feishuHook.MatchString(c.Webhook) {
		return false
	}
	payload := map[string]any{"msg_type": "interactive", "card": map[string]any{
		"header":   map[string]any{"template": "orange", "title": map[string]string{"tag": "plain_text", "content": title}},
		"elements": []any{map[string]any{"tag": "div", "text": map[string]string{"tag": "plain_text", "content": body}}},
	}}
	if c.Secret != "" {
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		mac := hmac.New(sha256.New, []byte(ts+"\n"+c.Secret))
		payload["timestamp"] = ts
		payload["sign"] = base64.StdEncoding.EncodeToString(mac.Sum(nil))
	}
	data, err := common.Marshal(payload)
	if err != nil {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.Webhook, bytes.NewReader(data))
	if err != nil {
		return false
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	var ack struct {
		Code *int `json:"code"`
	}
	return resp.StatusCode == 200 && common.DecodeJson(io.LimitReader(resp.Body, 65536), &ack) == nil && ack.Code != nil && *ack.Code == 0
}

func TestFeishuWebhook(ctx context.Context) bool {
	config, _ := FeishuSettings()
	return sendFeishu(ctx, releaseHTTP, config, "New API 飞书通知测试", "当前构建 "+common.Version)
}

func (s FeishuState) due(now time.Time) bool {
	if now.Hour() != 9 || now.Minute()%5 != 0 {
		return false
	}
	return !strings.HasPrefix(s.Checked, now.Format(time.DateOnly)) || (s.Status != "sent" && s.Status != "current")
}

func checkFeishuRelease(ctx context.Context, client *http.Client, now time.Time, version string) {
	now = now.In(time.FixedZone("UTC+8", 8*3600))
	config, state := FeishuSettings()
	if !config.Enabled || !state.due(now) {
		return
	}
	base := ReleaseBaseline(version)
	latest := ""
	if base != "" {
		latest = latestRelease(ctx, client)
	}
	feishuMu.Lock()
	defer feishuMu.Unlock()
	config, state = FeishuSettings()
	if !config.Enabled || !state.due(now) {
		return
	}
	state = FeishuState{Checked: now.Format(time.RFC3339), Latest: latest}
	switch {
	case base == "":
		state.Status = "unknown"
	case latest == "":
		state.Status = "failed"
	case parseRelease(base).compare(parseRelease(latest)) >= 0:
		state.Status = "current"
	default:
		body := fmt.Sprintf("当前构建 %s\n上游版本 %s → %s\n请先合并上游变更，再构建定制镜像。\nhttps://github.com/QuantumNous/new-api/releases/tag/%s", version, base, latest, latest)
		state.Status = "rejected"
		if sendFeishu(ctx, client, config, "New API 有可用更新", body) {
			state.Status = "sent"
		}
	}
	data, err := common.Marshal(state)
	if err != nil || model.UpdateOptionsBulk(map[string]string{FeishuStateKey: string(data)}) != nil {
		common.SysError(common.LogText("Failed to save settings"))
	}
}

func StartFeishuReleaseTask() {
	if !common.IsMasterNode {
		return
	}
	gopool.Go(func() {
		ticker := time.NewTicker(time.Minute)
		defer ticker.Stop()
		for now := time.Now(); ; now = <-ticker.C {
			if now.UTC().Hour() == 1 {
				checkFeishuRelease(context.Background(), releaseHTTP, now, common.Version)
			}
		}
	})
}
