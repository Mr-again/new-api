package controller

import (
	"crypto/sha256"
	"fmt"
	"net/http"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/billing_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

var bookWrite sync.Mutex

func priceBookConfig(c *gin.Context) {
	bookWrite.Lock()
	defer bookWrite.Unlock()
	cfg, raw, err := billing_setting.CurrentPriceBooks()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	version := fmt.Sprintf("%x", sha256.Sum256([]byte(raw)))
	if c.Request.Method == http.MethodPatch {
		var body struct {
			Version string                      `json:"version"`
			Config  *billing_setting.PriceBooks `json:"config"`
		}
		if err := common.DecodeJson(http.MaxBytesReader(c.Writer, c.Request.Body, 2<<20), &body); err != nil || body.Config == nil {
			common.ApiErrorStatus(c, 400, common.NewMessage("Invalid parameters"))
			return
		}
		if body.Version != version {
			common.ApiErrorStatus(c, 409, model.ErrModelPricingConflict)
			return
		}
		cfg = body.Config
		if err := cfg.Validate(); err != nil {
			common.ApiErrorStatus(c, 400, err)
			return
		}
		data, err := common.Marshal(cfg)
		if err != nil {
			common.ApiError(c, err)
			return
		}
		if err = model.UpdateOptionsBulk(map[string]string{billing_setting.PriceBooksKey: string(data)}); err != nil {
			common.ApiError(c, err)
			return
		}
		version = fmt.Sprintf("%x", sha256.Sum256(data))
		recordManageAudit(c, "model.pricing.update", map[string]any{"books": len(cfg.Books), "enabled": cfg.Enabled})
	}
	expressions := map[string]string{}
	for _, p := range model.GetPricing() {
		if p.BillingMode == billing_setting.BillingModeTieredExpr && len(p.BillingPluginVariants) == 0 && p.BillingUsageSchema == nil {
			expressions[p.ModelName] = p.BillingExpr
		}
	}
	common.ApiSuccess(c, gin.H{"config": cfg, "version": version, "expressions": expressions, "groups": ratio_setting.GetGroupRatioCopy()})
}

// Only the root pricing endpoint exposes multiple books. Keep the original
// entries intact for the native pricing editor and its version checks.
type managementPrices struct {
	*model.ModelPricingSnapshot
	Targets map[string]string            `json:"book_targets"`
	Rates   map[string]map[string]string `json:"book_rates"`
	Hidden  map[string]bool              `json:"codex_hidden"`
}

func managementPriceView(c *gin.Context, snapshot *model.ModelPricingSnapshot, names []string) (*managementPrices, error) {
	cfg, _, err := billing_setting.CurrentPriceBooks()
	if err != nil {
		return nil, err
	}
	groups := []string{"all"}
	for group := range ratio_setting.GetGroupRatioCopy() {
		groups = append(groups, group)
	}
	hidden, err := model.CodexHiddenModels(c.Request.Context(), groups)
	if err != nil {
		return nil, err
	}
	result := &managementPrices{snapshot, map[string]string{}, map[string]map[string]string{}, map[string]bool{}}
	for _, name := range names {
		if hidden[name] {
			result.Hidden[name] = true
		}
		if !cfg.Enabled {
			continue
		}
		target := name
		if alias := cfg.Aliases[name]; alias != "" {
			target = alias
		}
		if _, ok := result.Rates[target]; !ok {
			prices := map[string]string{}
			if expr := cfg.Books["Standard"][target]; expr != "" {
				prices["Standard"] = expr
			}
			for group := range cfg.Bindings {
				if book, expr := cfg.Resolve(group, target); book != "" {
					prices[cfg.Bindings[group]] = expr
				}
			}
			if len(prices) == 0 {
				continue
			}
			result.Rates[target] = prices
		}
		result.Targets[name] = target
	}
	return result, nil
}
