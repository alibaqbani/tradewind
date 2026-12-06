package engine

import (
	"errors"
	"math"

	"github.com/alibaqbani/papertrade/types"
)

// Errors returned by market impact calculations.
var (
	ErrInvalidBasePrice = errors.New("base price must be positive")
	ErrInvalidSize      = errors.New("size cannot be negative")
)

// ImpactConfig holds configurable coefficients for Almgren-Chriss market impact calculations.
type ImpactConfig struct {
	Eta   float64 // Temporary impact scale factor (default: 0.05)
	Alpha float64 // Temporary impact exponent (default: 0.6)
	Gamma float64 // Permanent impact scale factor (default: 0.1)
}

// NewDefaultImpactConfig creates an ImpactConfig populated with standard defaults.
func NewDefaultImpactConfig() *ImpactConfig {
	return &ImpactConfig{
		Eta:   0.05,
		Alpha: 0.6,
		Gamma: 0.1,
	}
}

// DefaultImpactConfig provides default market impact configuration.
var DefaultImpactConfig = NewDefaultImpactConfig()

// ApplyImpact calculates the temporary and permanent price impact using default configuration.
func ApplyImpact(
	basePrice float64,
	size float64,
	side types.Side,
	depth *types.Depth,
) (effectivePrice, residualShift float64, err error) {
	return DefaultImpactConfig.ApplyImpact(basePrice, size, side, depth)
}

// ApplyImpact calculates temporary and permanent price impact for a market order based on Almgren-Chriss framework.
//
// Temporary impact: \Delta P_temp = \eta * sgn(side) * (Q / TopDepth)^\alpha
// Permanent impact: \Delta P_perm = \gamma * sgn(side) * (Q / TotalDepth)
//
// Returns:
//   - effectivePrice: basePrice + \Delta P_temp + \Delta P_perm
//   - residualShift: \Delta P_perm (price shift to persist for subsequent executions)
func (c *ImpactConfig) ApplyImpact(
	basePrice float64,
	size float64,
	side types.Side,
	depth *types.Depth,
) (effectivePrice, residualShift float64, err error) {
	if c == nil {
		c = DefaultImpactConfig
	}

	if basePrice <= 0 {
		return 0, 0, ErrInvalidBasePrice
	}
	if size < 0 {
		return 0, 0, ErrInvalidSize
	}
	if size == 0 {
		return basePrice, 0, nil
	}

	eta := c.Eta
	if eta <= 0 {
		eta = 0.05
	}
	alpha := c.Alpha
	if alpha <= 0 {
		alpha = 0.6
	}
	gamma := c.Gamma
	if gamma <= 0 {
		gamma = 0.1
	}

	var sgn float64
	switch side {
	case types.SideBuy:
		sgn = 1.0
	case types.SideSell:
		sgn = -1.0
	default:
		// Default to buy if unknown
		sgn = 1.0
	}

	topDepth, totalDepth := extractDepth(side, depth)

	var tempImpact float64
	if topDepth > 0 {
		ratio := size / topDepth
		tempImpact = eta * sgn * math.Pow(ratio, alpha)
	}

	var permImpact float64
	if totalDepth > 0 {
		ratio := size / totalDepth
		permImpact = gamma * sgn * ratio
	}

	effectivePrice = basePrice + tempImpact + permImpact
	residualShift = permImpact

	if effectivePrice <= 0 {
		effectivePrice = 1e-8
	}

	return effectivePrice, residualShift, nil
}

// extractDepth returns the top level depth and total depth for the given side from normalized order book depth.
func extractDepth(side types.Side, depth *types.Depth) (topDepth, totalDepth float64) {
	if depth == nil {
		return 0, 0
	}

	var primaryLevels, secondaryLevels []types.Level
	if side == types.SideBuy {
		primaryLevels = depth.Asks
		secondaryLevels = depth.Bids
	} else {
		primaryLevels = depth.Bids
		secondaryLevels = depth.Asks
	}

	levels := primaryLevels
	if len(levels) == 0 {
		levels = secondaryLevels
	}

	if len(levels) == 0 {
		return 0, 0
	}

	topDepth = levels[0].Quantity

	for _, lvl := range levels {
		totalDepth += lvl.Quantity
	}

	return topDepth, totalDepth
}
