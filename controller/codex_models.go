package controller

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
)

// Codex CLI 0.177.4, public bundled defaults only (never a user's cached catalog).
// Refresh from this directory with: codex debug models --bundled | gzip -n > codex_models.json.gz
//
//go:embed codex_models.json.gz
var codexDefaults []byte

// Preserve the complete model instructions and unknown fields across CLI releases.
var codexProfiles = sync.OnceValues(func() (map[string]common.RawMessage, error) {
	r, err := gzip.NewReader(bytes.NewReader(codexDefaults))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	data, err := io.ReadAll(r)
	if err != nil {
		return nil, err
	}
	var catalog struct{ Models []common.RawMessage }
	if err := common.Unmarshal(data, &catalog); err != nil {
		return nil, err
	}
	profiles := make(map[string]common.RawMessage, len(catalog.Models))
	for _, raw := range catalog.Models {
		var model struct{ Slug string }
		if err := common.Unmarshal(raw, &model); err != nil {
			return nil, err
		}
		profiles[model.Slug] = raw
	}
	return profiles, nil
})

func codexVisibility(m dto.OpenAIModels) string {
	if len(m.SupportedEndpointTypes) == 0 {
		return "list"
	}
	for _, endpoint := range m.SupportedEndpointTypes {
		switch endpoint {
		case constant.EndpointTypeEmbeddings, constant.EndpointTypeImageGeneration, constant.EndpointTypeOpenAIVideo, constant.EndpointTypeJinaRerank, constant.EndpointTypeDeepSeekToolsFetch, constant.EndpointTypeDeepSeekToolsSearch:
		default:
			return "list"
		}
	}
	return "hide"
}

type codexTruncation struct {
	Mode  string `json:"mode"`
	Limit int    `json:"limit"`
}

type codexReasoningLevel struct {
	Effort      string `json:"effort"`
	Description string `json:"description"`
}

type codexFallbackModel struct {
	DefaultReasoning  string                `json:"default_reasoning_level,omitempty"`
	Slug              string                `json:"slug"`
	DisplayName       string                `json:"display_name"`
	Visibility        string                `json:"visibility"`
	SupportedInAPI    bool                  `json:"supported_in_api"`
	Priority          int                   `json:"priority"`
	BaseInstructions  string                `json:"base_instructions"`
	ShellType         string                `json:"shell_type"`
	SupportVerbosity  bool                  `json:"support_verbosity"`
	Reasoning         []codexReasoningLevel `json:"supported_reasoning_levels"`
	ExperimentalTools []string              `json:"experimental_supported_tools"`
	InputModalities   []string              `json:"input_modalities"`
	PreferWebsockets  bool                  `json:"prefer_websockets"`
	ParallelCalls     bool                  `json:"supports_parallel_tool_calls"`
	Search            bool                  `json:"supports_search_tool"`
	Truncation        codexTruncation       `json:"truncation_policy"`
}

func codexCatalog(models []dto.OpenAIModels) ([]byte, error) {
	profiles, err := codexProfiles()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(models, func(a, b dto.OpenAIModels) int { return strings.Compare(a.Id, b.Id) })
	entries := make([]any, 0, len(models))
	for i, m := range models {
		if raw, ok := profiles[m.Id]; ok {
			entries = append(entries, raw)
			continue
		}
		// Do not guess context limits, reasoning levels or vendor-specific tools for aliases.
		entry := codexFallbackModel{
			Slug: m.Id, DisplayName: m.Id, Visibility: codexVisibility(m),
			SupportedInAPI: true, Priority: 1000 + i,
			BaseInstructions: "You are a coding assistant working in a shared workspace. Inspect relevant files before editing, preserve unrelated changes, and verify your work. Use available tools to complete the task and report any limitations.",
			ShellType:        "shell_command",
			Reasoning:        []codexReasoningLevel{}, ExperimentalTools: []string{},
			InputModalities: []string{"text"},
			Truncation:      codexTruncation{Mode: "tokens", Limit: 10000},
		}
		if m.Id == "gemini-4-carbon" {
			entry.InputModalities = []string{"text", "image"}
			entry.DefaultReasoning = "medium"
			entry.Reasoning = []codexReasoningLevel{
				{Effort: "low", Description: "Faster responses for simple tasks"},
				{Effort: "medium", Description: "Balanced reasoning and speed"},
				{Effort: "high", Description: "Deeper reasoning for complex tasks"},
			}
		}
		entries = append(entries, entry)
	}
	return common.Marshal(gin.H{"models": entries})
}

func ListCodexModels(c *gin.Context) {
	c.Header("Cache-Control", "private, no-cache")
	c.Header("Vary", "Accept-Encoding, Authorization")
	models, err := accessibleModels(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": "get user group failed"}})
		return
	}
	body, err := codexCatalog(models)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": "failed to build Codex catalog"}})
		return
	}
	tag := fmt.Sprintf(`"%x"`, sha256.Sum256(body))
	c.Header("ETag", "W/"+tag)
	for candidate := range strings.SplitSeq(c.GetHeader("If-None-Match"), ",") {
		candidate = strings.TrimSpace(candidate)
		if candidate == "*" || strings.TrimPrefix(candidate, "W/") == tag {
			c.AbortWithStatus(http.StatusNotModified)
			return
		}
	}
	c.Data(http.StatusOK, "application/json; charset=utf-8", body)
}
