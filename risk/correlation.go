package risk

import (
	"context"
	"fmt"
	"math"
	"strings"

	"github.com/alibaqbani/papertrade/types"
)

// CorrelationGroup represents a group of correlated assets.
type CorrelationGroup struct {
	Name    string
	Symbols []string
}

// DefaultCorrelationGroups defines common asset correlations.
var DefaultCorrelationGroups = []CorrelationGroup{
	{
		Name:    "BTC-related",
		Symbols: []string{"BTCUSDT", "STXUSDT", "ORDIUSDT", "RIFUSDT"},
	},
	{
		Name:    "ETH-related",
		Symbols: []string{"ETHUSDT", "OPUSDT", "ARBUSDT", "LDOUSDT", "METISUSDT", "ENSUSDT"},
	},
	{
		Name:    "USD-correlated",
		Symbols: []string{"USDTUSDC", "USDCUSDT", "DAIUSDT"},
	},
}

// CorrelationTracker calculates exposure across correlated asset groups.
type CorrelationTracker struct {
	positionStore types.PositionStore
	groups        []CorrelationGroup
	threshold     float64 // percentage of total risk budget/portfolio (e.g. 0.40)
}

func (t *CorrelationTracker) ensureStore() types.PositionStore {
	if t == nil {
		return types.NewMemPositionStore()
	}
	if t.positionStore == nil || isNilStore(t.positionStore) {
		t.positionStore = types.NewMemPositionStore()
	}

	return t.positionStore
}

// NewCorrelationTracker creates a new CorrelationTracker.
func NewCorrelationTracker(store types.PositionStore, threshold float64) *CorrelationTracker {
	if store == nil || isNilStore(store) {
		store = types.NewMemPositionStore()
	}

	return &CorrelationTracker{
		positionStore: store,
		groups:        DefaultCorrelationGroups,
		threshold:     threshold,
	}
}

// GetGroupExposures calculates current absolute exposure for all correlation groups.
func (t *CorrelationTracker) GetGroupExposures(ctx context.Context) (map[string]float64, error) {
	store := t.ensureStore()
	// An empty userID lists positions for all users, which is what the
	// global risk check needs.
	positions, err := store.List(ctx, "")
	if err != nil {
		return nil, fmt.Errorf("list positions: %w", err)
	}

	exposures := make(map[string]float64)
	for _, group := range t.groups {
		exposures[group.Name] = 0.0
	}

	for _, p := range positions {
		if p.Status != types.PositionStatusOpen {
			continue
		}

		for _, group := range t.groups {
			if t.isSymbolInGroup(p.Symbol, group) {
				exposures[group.Name] += math.Abs(p.Size * p.CurrentPrice)
				// Assuming a symbol belongs to at most one group.
				// If a symbol can be in multiple groups, remove this break.
				break
			}
		}
	}

	return exposures, nil
}

// CheckThreshold checks if adding a new position would cause a group to exceed the threshold.
// It returns a list of warnings if any group exceeds the threshold.
func (t *CorrelationTracker) CheckThreshold(
	ctx context.Context,
	symbol string,
	size float64,
	price float64,
	portfolioValue float64,
) ([]string, error) {
	exposures, err := t.GetGroupExposures(ctx)
	if err != nil {
		return nil, err
	}

	var warnings []string
	newExposure := math.Abs(size * price)
	riskBudget := portfolioValue * t.threshold

	for _, group := range t.groups {
		if t.isSymbolInGroup(symbol, group) {
			currentGroupExposure := exposures[group.Name]
			if currentGroupExposure+newExposure > riskBudget {
				warnings = append(
					warnings,
					fmt.Sprintf("High %s exposure detected: group exposure would be $%.2f (Limit: $%.2f)",
						group.Name, currentGroupExposure+newExposure, riskBudget),
				)
			}
		}
	}

	return warnings, nil
}

func (t *CorrelationTracker) isSymbolInGroup(symbol string, group CorrelationGroup) bool {
	cleanSymbol := strings.ReplaceAll(symbol, "/", "")

	// Extract base asset. This logic could be made more robust by including more quote currencies.
	var base string
	if idx := strings.Index(symbol, "/"); idx != -1 {
		base = symbol[:idx]
	} else {
		// A simple approach for denormalized symbols.
		quotes := []string{"USDT", "USDC", "BUSD", "DAI"}
		for _, q := range quotes {
			if strings.HasSuffix(symbol, q) && len(symbol) > len(q) {
				base = strings.TrimSuffix(symbol, q)

				break
			}
		}
	}

	for _, s := range group.Symbols {
		// Check for exact match (e.g. "STXUSDT")
		if s == cleanSymbol {
			return true
		}
		// Check if base asset matches, e.g. "BTC" for "BTC/BUSD" would match "BTCUSDT"
		if base != "" && strings.HasPrefix(s, base) {
			return true
		}
	}

	return false
}
