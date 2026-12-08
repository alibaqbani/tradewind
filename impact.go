package tradewind

import (
	"errors"
	"fmt"
	"math"
)

// Errors returned by market impact calculations.
var (
	ErrInvalidBasePrice = errors.New("base price must be positive")
	ErrInvalidSize      = errors.New("size cannot be negative")
	// ErrInvalidSide is returned when the side is neither BUY nor SELL:
	// an unknown side never defaults to buy.
	ErrInvalidSide = errors.New("invalid side: must be BUY or SELL")
)

// ImpactConfig holds configurable coefficients for Almgren-Chriss market impact calculations.
type ImpactConfig struct {
	Eta   float64 // Temporary impact scale factor (default: 0.05)
	Alpha float64 // Temporary impact exponent (default: 0.6)
	Gamma float64 // Permanent impact scale factor (default: 0.1)
}

// NewDefaultImpactConfig returns an ImpactConfig with Eta 0.05, Alpha 0.6, and Gamma 0.1 for Almgren-Chriss temporary and permanent impact.
func NewDefaultImpactConfig() *ImpactConfig {
	return &ImpactConfig{
		Eta:   0.05,
		Alpha: 0.6,
		Gamma: 0.1,
	}
}

var defaultImpactConfig = NewDefaultImpactConfig()

// ApplyImpact calculates the temporary and permanent price impact using default configuration.
func ApplyImpact(
	basePrice float64,
	size float64,
	side Side,
	depth *Depth,
) (effectivePrice, residualShift float64, err error) {
	return defaultImpactConfig.ApplyImpact(basePrice, size, side, depth)
}

// ApplyImpact calculates temporary and permanent price impact for a market order.
//
// Temporary impact: \u0394P_temp = \u03b7 * sgn(side) * (Q / TopDepth)^\u03b1
// Permanent impact: \u0394P_perm = \u03b3 * sgn(side) * (Q / TotalDepth)
//
// effectivePrice is basePrice + \u0394P_temp + \u0394P_perm; residualShift is \u0394P_perm, the price shift to persist for subsequent executions.
// An unknown side is an error, never a silent default to buy. Only the
// side's own depth counts: when it is empty the impact is zero, never
// priced off the opposite side's depth.
// An effective price at or below zero is floored at 1e-8 rather than returned as zero or negative.
func (c *ImpactConfig) ApplyImpact(
	basePrice float64,
	size float64,
	side Side,
	depth *Depth,
) (effectivePrice, residualShift float64, err error) {
	if c == nil {
		c = defaultImpactConfig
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
	case SideBuy:
		sgn = 1.0
	case SideSell:
		sgn = -1.0
	default:
		return 0, 0, fmt.Errorf("%w: %q", ErrInvalidSide, side)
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

// extractDepth returns the top and total quantity on the side's own
// levels: asks for a buy, bids for a sell. When that side is empty the
// impact is zero; the opposite side's depth is never used.
func extractDepth(side Side, depth *Depth) (topDepth, totalDepth float64) {
	if depth == nil {
		return 0, 0
	}

	levels := depth.Asks
	if side == SideSell {
		levels = depth.Bids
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
