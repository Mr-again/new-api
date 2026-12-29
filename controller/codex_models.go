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
	"github.com/QuantumNous/new-api/relaykit/relayconvert/reasoning"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/sjson"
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
		var model struct {
			Slug   string
			Levels []codexReasoningLevel `json:"supported_reasoning_levels"`
		}
		if err := common.Unmarshal(raw, &model); err != nil {
			return nil, err
		}
		// Apply API defaults once, retaining the CLI's delegation and persistent modes.
		switch model.Slug {
		case "gpt-6.3-astra", "gpt-6.2-sol", "gpt-6.1-terra", "gpt-6-luna":
			raw, err = sjson.SetBytes(raw, "default_reasoning_level", "medium")
			if err != nil {
				return nil, err
			}
			if (model.Slug == "gpt-6.1-terra" || model.Slug == "gpt-6-luna") &&
				!slices.ContainsFunc(model.Levels, func(l codexReasoningLevel) bool { return l.Effort == "none" }) {
				levels := slices.Insert(model.Levels, 0, codexReasoningLevel{"none", "Respond without extra reasoning"})
				data, marshalErr := common.Marshal(levels)
				if marshalErr != nil {
					return nil, marshalErr
				}
				raw, err = sjson.SetRawBytes(raw, "supported_reasoning_levels", data)
				if err != nil {
					return nil, err
				}
			}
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
	ContextWindow                 int `json:"context_window,omitempty"`
	MaxContextWindow              int `json:"max_context_window,omitempty"`
	EffectiveContextWindowPercent int `json:"effective_context_window_percent,omitempty"`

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

// Keep the public slug for routing, including provider-qualified names.
func (entry *codexFallbackModel) configureCodingModel() {
	id := strings.ToLower(entry.Slug)
	id = id[strings.LastIndexByte(id, '/')+1:]
	if _, name, ok := strings.Cut(id, "anthropic.claude-"); ok {
		id = "claude-" + name
	}
	// Match dotted Claude versions against the capability table without changing the routing slug.
	if strings.HasPrefix(id, "claude-") {
		id = strings.ReplaceAll(id, ".", "-")
	}
	var defaultEffort reasoning.Effort
	claude := reasoning.IsKnownClaudeModel(id) || strings.HasPrefix(id, "claude-3-") || id == "claude-opus-4" || id == "claude-sonnet-4"
	switch {
	case claude:
		// Opt in only slugs routed exclusively through compatible Kiro channels.
		for slug := range strings.SplitSeq(common.GetEnvOrDefaultString("KIRO_TOOL_SEARCH_MODELS", ""), ",") {
			if strings.TrimSpace(slug) == entry.Slug {
				entry.Search = true
				break
			}
		}
		defaultEffort = reasoning.ClaudeDefaultEffort(id)
		entry.ContextWindow = 200_000
		for _, prefix := range []string{"claude-opus-5-5", "claude-sonnet-5-5", "claude-haiku-5-5", "claude-fable-5-2", "claude-mythos-5-2"} {
			if strings.HasPrefix(id, prefix) {
				entry.ContextWindow = 1_000_000
				break
			}
		}
	case strings.HasPrefix(id, "gemini-2."), strings.HasPrefix(id, "gemini-3-"),
		strings.HasPrefix(id, "gemini-3."), strings.HasPrefix(id, "gemini-4-"),
		id == "gemini-pro-latest", id == "gemini-flash-latest", id == "gemini-flash-lite-latest":
		for _, marker := range []string{"-image", "-tts", "-audio", "-live", "-embedding", "-robotics", "-computer-use"} {
			if strings.Contains(id, marker) {
				return
			}
		}
		entry.ContextWindow = 1_000_000
		defaultEffort = reasoning.ResolveGeminiDefault(id, reasoning.Intent{}).Effort
		if defaultEffort == "" {
			defaultEffort = reasoning.EffortMedium
		}
	default:
		return
	}
	// Accessible models carry no upstream window metadata. Use the same
	// local budget for both limits unless a bundled profile specifies them.
	entry.MaxContextWindow = entry.ContextWindow
	entry.EffectiveContextWindowPercent = 95
	entry.InputModalities = []string{"text", "image"}
	entry.ShellType = "unified_exec"
	entry.ParallelCalls = true

	if _, _, fixed, _ := reasoning.ParseKnownProviderModelSuffix(id, true); fixed {
		return
	}

	// Only offer levels the relay can send without downgrading or dropping them.
	for _, level := range []codexReasoningLevel{
		{"low", "Faster responses for simple tasks"},
		{"medium", "Balanced reasoning and speed"},
		{"high", "Deeper reasoning for complex tasks"},
		{"xhigh", "Extra reasoning for difficult tasks"},
		{"max", "Maximum reasoning depth"},
	} {
		effort := reasoning.Effort(level.Effort)
		if claude {
			if reasoning.ClaudeEffort(id, effort) != effort {
				continue
			}
		} else {
			rendered, err := reasoning.RenderGemini(id, reasoning.Intent{Mode: reasoning.ModeEnabled, Effort: effort}, nil, 0)
			if err != nil || rendered.Config == nil || rendered.Config.ThinkingLevel != level.Effort {
				continue
			}
		}
		entry.Reasoning = append(entry.Reasoning, level)
		if entry.DefaultReasoning == "" || effort == defaultEffort {
			entry.DefaultReasoning = level.Effort
		}
	}
}

func codexCatalog(models []dto.OpenAIModels) ([]byte, error) {
	return codexCatalogWithVisibility(models, nil)
}

func codexCatalogWithVisibility(models []dto.OpenAIModels, hidden map[string]bool) ([]byte, error) {
	profiles, err := codexProfiles()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(models, func(a, b dto.OpenAIModels) int { return strings.Compare(a.Id, b.Id) })
	entries := make([]any, 0, len(models))
	for i, m := range models {
		if raw, ok := profiles[m.Id]; ok {
			if hidden[m.Id] {
				// Keep the bundled profile immutable across users and groups.
				var profile map[string]common.RawMessage
				if err := common.Unmarshal(raw, &profile); err != nil {
					return nil, err
				}
				profile["visibility"] = common.RawMessage(`"hide"`)
				entries = append(entries, profile)
			} else {
				entries = append(entries, raw)
			}
			continue
		}
		// Unknown aliases keep conservative defaults.
		entry := codexFallbackModel{
			Slug: m.Id, DisplayName: m.Id, Visibility: codexVisibility(m),
			SupportedInAPI: true, Priority: 1000 + i,
			BaseInstructions: "You are a coding assistant working in a shared workspace. Inspect relevant files before editing, preserve unrelated changes, and verify your work. Use available tools to complete the task and report any limitations.",
			ShellType:        "shell_command",
			Reasoning:        []codexReasoningLevel{}, ExperimentalTools: []string{},
			InputModalities: []string{"text"},
			Truncation:      codexTruncation{Mode: "tokens", Limit: 10000},
		}
		if entry.Visibility == "list" {
			entry.configureCodingModel()
		}
		if hidden[m.Id] {
			entry.Visibility = "hide"
		}
		entries = append(entries, entry)
	}
	return common.Marshal(gin.H{"models": entries})
}

func ListCodexModels(c *gin.Context) {
	c.Header("Cache-Control", "private, no-cache")
	c.Header("Vary", "Accept-Encoding, Authorization")
	models, hidden, err := accessibleModels(c)
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": gin.H{"message": "get user group failed"}})
		return
	}
	body, err := codexCatalogWithVisibility(models, hidden)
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
