package billing_setting

import (
	"fmt"
	"strings"
	"sync/atomic"

	"github.com/QuantumNous/new-api/common"
)

const PriceBooksKey = "UserPriceBooks"

// A book contains final USD expressions. An omitted entry inherits Standard;
// models outside the books keep the native price and group multiplier.
type PriceBooks struct {
	Enabled  bool                         `json:"enabled"`
	Books    map[string]map[string]string `json:"books"`
	Bindings map[string]string            `json:"bindings"`
	Aliases  map[string]string            `json:"aliases"`
}

type bookCache struct {
	raw    string
	config *PriceBooks
}

var loadedBooks atomic.Pointer[bookCache]

// Reuse the existing options snapshot. Published maps are never edited in place.
func CurrentPriceBooks() (*PriceBooks, string, error) {
	common.OptionMapRWMutex.RLock()
	raw := common.OptionMap[PriceBooksKey]
	common.OptionMapRWMutex.RUnlock()
	if cached := loadedBooks.Load(); cached != nil && cached.raw == raw {
		return cached.config, raw, nil
	}
	cfg := &PriceBooks{}
	if raw == "" {
		cfg.Books = map[string]map[string]string{"Standard": {}}
		cfg.Bindings = map[string]string{}
		cfg.Aliases = map[string]string{}
	} else if err := common.UnmarshalJsonStr(raw, cfg); err != nil {
		return nil, raw, err
	}
	loadedBooks.Store(&bookCache{raw, cfg})
	return cfg, raw, nil
}

func (b *PriceBooks) Resolve(group, name string) (book, expr string) {
	if !b.Enabled {
		return "", ""
	}
	if group == "" {
		group = "default"
	}
	if bound := b.Bindings[group]; bound != "" {
		if v := b.Books[bound][name]; v != "" {
			return bound, v
		}
	}
	if v := b.Books["Standard"][name]; v != "" {
		return "Standard", v
	}
	return "", ""
}

func (b *PriceBooks) Validate() error {
	if b.Books["Standard"] == nil || b.Bindings == nil || b.Aliases == nil {
		return common.NewMessage("Invalid parameters")
	}
	for group, book := range b.Bindings {
		if strings.TrimSpace(group) == "" || b.Books[book] == nil {
			return common.NewMessage("Invalid parameters")
		}
	}
	for name, prices := range b.Books {
		if name == "" || name != strings.TrimSpace(name) || len(name) > 80 || prices == nil {
			return common.NewMessage("Invalid parameters")
		}
		for m, expr := range prices {
			if strings.TrimSpace(m) == "" || m != strings.TrimSpace(m) || b.Aliases[m] != "" || strings.TrimSpace(expr) == "" {
				return common.NewMessage("Invalid parameters")
			}
			if err := SmokeTestExpr(expr); err != nil {
				return fmt.Errorf("%s / %s: %w", name, m, err)
			}
		}
	}
	for from, to := range b.Aliases {
		if from == "" || to == "" || b.Aliases[to] != "" || b.Books["Standard"][to] == "" {
			return common.NewMessage("Invalid parameters")
		}
	}
	return nil
}
