package service

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

type feishuTransport func(*http.Request) string

func (f feishuTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(f(r)))}, nil
}

func TestFeishuReleases(t *testing.T) {
	require.Equal(t, "v1.0.0-rc.53", ReleaseBaseline("v1.0.0-rc.53-527c7223d"))
	require.Equal(t, "v1.0.0", ReleaseBaseline("v1.0.0-abcdef123"))
	for _, v := range []string{"dev", "v0.0.0", "v1.0.0-custom", "v1.0.0-beta.1-i18nfix.2"} {
		require.Empty(t, ReleaseBaseline(v))
	}
	versions := []string{"v1.0.0-alpha", "v1.0.0-beta.2", "v1.0.0-rc.9", "v1.0.0-rc.10", "v1.0.0-rc.10-i18nfix.2", "v1.0.0", "v1.0.0-patch.2", "v1.0.1"}
	for i := 1; i < len(versions); i++ {
		require.Positive(t, parseRelease(versions[i]).compare(parseRelease(versions[i-1])))
	}
	require.Zero(t, parseRelease("v1.0.0+abc").compare(parseRelease("1.0.0.0")))
}

func TestFeishuDaily(t *testing.T) {
	oldDB, oldOptions := model.DB, common.OptionMap
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&model.Option{}, &model.SystemTask{}))
	model.DB, common.OptionMap = db, map[string]string{}
	t.Cleanup(func() { model.DB, common.OptionMap = oldDB, oldOptions; sqlDB, _ := db.DB(); sqlDB.Close() })
	now := time.Date(2026, 12, 29, 1, 0, 0, 0, time.UTC)
	const hook = "https://open.feishu.cn/open-apis/bot/v2/hook/test-only"
	const version = "v1.0.0-rc.53-527c7223d"
	latest := "v1.0.0-rc.53"
	ack := `{"code":1}`
	checks, sends := 0, 0
	client := &http.Client{Transport: feishuTransport(func(r *http.Request) string {
		if r.URL.String() == upstreamReleases {
			checks++
			return `[{"tag_name":"v3.0.0","draft":true},{"tag_name":"` + latest + `","draft":false},{"tag_name":"nightly","draft":false},{"tag_name":"v1.0.0-rc.52","draft":false}]`
		}
		require.Equal(t, hook, r.URL.String())
		require.Equal(t, "POST", r.Method)
		b, err := io.ReadAll(r.Body)
		require.NoError(t, err)
		require.Contains(t, string(b), `"sign":`)
		require.Contains(t, string(b), version)
		require.Contains(t, string(b), latest)
		sends++
		return ack
	})}
	tick := func(at time.Time) { checkFeishuRelease(t.Context(), client, at, version) }
	tick(now)
	require.Error(t, SaveFeishu(FeishuConfig{Webhook: hook + "?invalid=1"}))
	require.NoError(t, SaveFeishu(FeishuConfig{Webhook: hook, Secret: "secret"}))
	tick(now)
	require.NoError(t, SaveFeishu(FeishuConfig{Enabled: true}))
	tick(now.Add(-time.Hour))
	require.Zero(t, checks)
	tick(now)
	tick(now.Add(5 * time.Minute))
	require.Equal(t, 1, checks)
	require.Zero(t, sends)
	now = now.Add(24 * time.Hour)
	latest = "v1.0.0-rc.54"
	tick(now)
	tick(now.Add(time.Minute))
	require.Equal(t, 1, sends)
	_, state := FeishuSettings()
	require.Equal(t, "rejected", state.Status)
	ack = `{"code":0}`
	tick(now.Add(5 * time.Minute))
	tick(now.Add(10 * time.Minute))
	require.Equal(t, 2, sends)
	_, state = FeishuSettings()
	require.Equal(t, "sent", state.Status)
	require.NoError(t, SaveFeishu(FeishuConfig{ClearSecret: true}))
	config, _ := FeishuSettings()
	require.Empty(t, config.Secret)
}
