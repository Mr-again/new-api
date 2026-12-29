package service

import (
	"context"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const upstreamReleases = "https://api.github.com/repos/QuantumNous/new-api/releases?per_page=100"

var (
	buildSuffix    = regexp.MustCompile(`-[a-fA-F0-9]{7,40}$`)
	releasePattern = regexp.MustCompile(`^v?([0-9]+(?:\.[0-9]+){2,})(?:-(alpha|beta|rc|patch)(?:\.([0-9]+))?(?:-i18nfix\.([0-9]+))?)?(?:\+[a-zA-Z0-9.-]+)?$`)
)

// Custom images append the deployment SHA to the upstream release tag.
func ReleaseBaseline(version string) string {
	version = buildSuffix.ReplaceAllString(strings.TrimSpace(version), "")
	if parseRelease(version) == nil {
		return ""
	}
	return version
}

type releaseVersion struct {
	core               []string
	stage              int
	sequence, revision string
}

func parseRelease(tag string) *releaseVersion {
	m := releasePattern.FindStringSubmatch(tag)
	if m == nil || (m[4] != "" && m[2] != "rc") || strings.Trim(m[1], "0.") == "" {
		return nil
	}
	return &releaseVersion{strings.Split(m[1], "."), slices.Index([]string{"alpha", "beta", "rc", "", "patch"}, m[2]), m[3], m[4]}
}

// Compare decimal components without machine integer limits, like the UI's BigInt.
func compareReleaseNumber(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}

func (v *releaseVersion) compare(other *releaseVersion) int {
	for i := range max(len(v.core), len(other.core)) {
		var a, b string
		if i < len(v.core) {
			a = v.core[i]
		}
		if i < len(other.core) {
			b = other.core[i]
		}
		if n := compareReleaseNumber(a, b); n != 0 {
			return n
		}
	}
	if v.stage != other.stage {
		return v.stage - other.stage
	}
	if n := compareReleaseNumber(v.sequence, other.sequence); n != 0 {
		return n
	}
	return compareReleaseNumber(v.revision, other.revision)
}

var releaseHTTP = &http.Client{Timeout: 10 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func latestRelease(ctx context.Context, client *http.Client) string {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, upstreamReleases, nil)
	if err != nil {
		return ""
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	resp, err := client.Do(req)
	if err != nil {
		return ""
	}
	defer resp.Body.Close()
	var entries []struct {
		Tag   string `json:"tag_name"`
		Draft *bool  `json:"draft"`
	}
	if resp.StatusCode != 200 || common.DecodeJson(io.LimitReader(resp.Body, 16<<20), &entries) != nil {
		return ""
	}
	var best *releaseVersion
	var tag string
	for _, entry := range entries {
		if entry.Draft == nil || *entry.Draft {
			continue
		}
		v := parseRelease(entry.Tag)
		if v != nil && (best == nil || v.compare(best) > 0) {
			best, tag = v, entry.Tag
		}
	}
	return tag
}
