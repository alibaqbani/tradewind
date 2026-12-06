package engine

import (
	"errors"
	"math"
	"sync"
	"time"

	"github.com/alibaqbani/papertrade/types"
)

// Errors returned by margin calculations.
var (
	ErrNilPosition        = errors.New("position cannot be nil")
	ErrInvalidPrice       = errors.New("price must be positive")
	ErrInvalidMargin      = errors.New("collateral margin cannot be negative")
	ErrInvalidFundingRate = errors.New("invalid funding rate")
	ErrInvalidTiers       = errors.New("invalid margin tiers configuration")
)

const (
	// DefaultClearancePenaltyRate is the 1.5% penalty applied during liquidation.
	DefaultClearancePenaltyRate = 0.015
	// DefaultFundingInterval is the standard 8-hour funding settlement window.
	DefaultFundingInterval = 8 * time.Hour
)

// MarginTier represents a maintenance margin tier based on position notional value.
type MarginTier struct {
	Tier                  int     `json:"tier"`
	MinNotional           float64 `json:"min_notional"`
	MaxNotional           float64 `json:"max_notional"` // 0 or math.MaxFloat64 means no upper bound
	MaintenanceMarginRate float64 `json:"maintenance_margin_rate"`
	MaxLeverage           float64 `json:"max_leverage"`
	MaintenanceAmount     float64 `json:"maintenance_amount"` // Quick deduct amount for tiered calculation
}

// DefaultMarginTiers returns standard perpetual futures maintenance margin tiers.
func DefaultMarginTiers() []MarginTier {
	return []MarginTier{
		{
			Tier:                  1,
			MinNotional:           0,
			MaxNotional:           50000,
			MaintenanceMarginRate: 0.005, // 0.5%
			MaxLeverage:           125.0,
			MaintenanceAmount:     0,
		},
		{
			Tier:                  2,
			MinNotional:           50000,
			MaxNotional:           250000,
			MaintenanceMarginRate: 0.010, // 1.0%
			MaxLeverage:           100.0,
			MaintenanceAmount:     250, // 50,000 * (0.010 - 0.005)
		},
		{
			Tier:                  3,
			MinNotional:           250000,
			MaxNotional:           1000000,
			MaintenanceMarginRate: 0.025, // 2.5%
			MaxLeverage:           50.0,
			MaintenanceAmount:     4000,
		},
		{
			Tier:                  4,
			MinNotional:           1000000,
			MaxNotional:           10000000,
			MaintenanceMarginRate: 0.050, // 5.0%
			MaxLeverage:           20.0,
			MaintenanceAmount:     29000,
		},
		{
			Tier:                  5,
			MinNotional:           10000000,
			MaxNotional:           math.MaxFloat64,
			MaintenanceMarginRate: 0.100, // 10.0%
			MaxLeverage:           10.0,
			MaintenanceAmount:     529000,
		},
	}
}

// MarginPosition represents a perpetual futures position evaluated by the margin engine.
type MarginPosition struct {
	ID              string             `json:"id"`
	UserID          string             `json:"user_id"`
	Symbol          string             `json:"symbol"`
	Side            types.PositionSide `json:"side"` // PositionSideLong or PositionSideShort
	Quantity        float64            `json:"quantity"`
	EntryPrice      float64            `json:"entry_price"`
	Collateral      float64            `json:"collateral"`
	Leverage        float64            `json:"leverage"`
	LastFundingTime time.Time          `json:"last_funding_time"`
}

// LiquidationStatus contains position margin and liquidation evaluation metrics.
type LiquidationStatus struct {
	IsLiquidated                 bool    `json:"is_liquidated"`
	MarkPrice                    float64 `json:"mark_price"`
	Notional                     float64 `json:"notional"`
	UnrealizedPnL                float64 `json:"unrealized_pnl"`
	Equity                       float64 `json:"equity"`
	MaintenanceMarginRequirement float64 `json:"maintenance_margin_requirement"`
	MaintenanceMarginRate        float64 `json:"maintenance_margin_rate"`
	MarginRatio                  float64 `json:"margin_ratio"`
	ClearancePenalty             float64 `json:"clearance_penalty"`
	RemainingCollateral          float64 `json:"remaining_collateral"`
	LiquidationPrice             float64 `json:"liquidation_price"`
}

// EngineOption configures a MarginEngine instance.
type EngineOption func(*MarginEngine)

// WithMarginTiers overrides the default margin tiers.
func WithMarginTiers(tiers []MarginTier) EngineOption {
	return func(e *MarginEngine) {
		if len(tiers) > 0 {
			e.tiers = tiers
		}
	}
}

// WithClearancePenaltyRate overrides the default liquidation clearance penalty rate.
func WithClearancePenaltyRate(rate float64) EngineOption {
	return func(e *MarginEngine) {
		if rate >= 0 {
			e.penaltyRate = rate
		}
	}
}

// MarginEngine calculates mark prices, tiered maintenance margin, liquidation statuses, and funding payments.
type MarginEngine struct {
	mu          sync.RWMutex
	tiers       []MarginTier
	penaltyRate float64
}

// NewMarginEngine creates a new MarginEngine with default or customized settings.
func NewMarginEngine(opts ...EngineOption) *MarginEngine {
	e := &MarginEngine{
		tiers:       DefaultMarginTiers(),
		penaltyRate: DefaultClearancePenaltyRate,
	}
	for _, opt := range opts {
		opt(e)
	}

	return e
}

// SetTiers updates the maintenance margin tiers.
func (e *MarginEngine) SetTiers(tiers []MarginTier) error {
	if len(tiers) == 0 {
		return ErrInvalidTiers
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tiers = tiers

	return nil
}

// GetTier retrieves the matching MarginTier for a given notional position value.
func (e *MarginEngine) GetTier(notional float64) MarginTier {
	e.mu.RLock()
	defer e.mu.RUnlock()

	absNotional := math.Abs(notional)
	if len(e.tiers) == 0 {
		return MarginTier{
			Tier:                  1,
			MinNotional:           0,
			MaxNotional:           math.MaxFloat64,
			MaintenanceMarginRate: 0.005,
			MaxLeverage:           125.0,
		}
	}

	for _, tier := range e.tiers {
		maxNotional := tier.MaxNotional
		if maxNotional <= 0 {
			maxNotional = math.MaxFloat64
		}
		if absNotional >= tier.MinNotional && absNotional <= maxNotional {
			return tier
		}
	}

	// Default to last tier if exceeds all defined ranges
	return e.tiers[len(e.tiers)-1]
}

// CalculateMarkPrice calculates fair mark price based on index price, funding rate, and settlement time remaining.
// Formula: MarkPrice = IndexPrice * (1 + FundingRate * (T_settle / 8h))
func CalculateMarkPrice(indexPrice, fundingRate float64, tSettle time.Duration) (float64, error) {
	if indexPrice <= 0 {
		return 0, ErrInvalidPrice
	}

	ratio := tSettle.Seconds() / DefaultFundingInterval.Seconds()

	return CalculateMarkPriceWithRatio(indexPrice, fundingRate, ratio)
}

// CalculateMarkPriceWithRatio calculates fair mark price using a direct T_settle / 8h ratio.
func CalculateMarkPriceWithRatio(indexPrice, fundingRate, tSettleRatio float64) (float64, error) {
	if indexPrice <= 0 {
		return 0, ErrInvalidPrice
	}

	markPrice := indexPrice * (1.0 + fundingRate*tSettleRatio)
	if markPrice <= 0 {
		markPrice = 1e-8
	}

	return markPrice, nil
}

// CalculateMaintenanceMargin calculates total maintenance margin requirement for a given notional value.
func (e *MarginEngine) CalculateMaintenanceMargin(notional float64) float64 {
	absNotional := math.Abs(notional)
	tier := e.GetTier(absNotional)

	req := (absNotional * tier.MaintenanceMarginRate) - tier.MaintenanceAmount
	if req < 0 {
		req = absNotional * tier.MaintenanceMarginRate
	}

	return req
}

// CalculateLiquidationPrice calculates the analytical mark price at which position equity equals maintenance margin requirement.
func (e *MarginEngine) CalculateLiquidationPrice(pos *MarginPosition) (float64, error) {
	if pos == nil {
		return 0, ErrNilPosition
	}
	if pos.Quantity <= 0 {
		return 0, types.ErrInvalidQuantity
	}
	if pos.EntryPrice <= 0 {
		return 0, ErrInvalidPrice
	}

	notionalAtEntry := pos.Quantity * pos.EntryPrice
	tier := e.GetTier(notionalAtEntry)
	mmr := tier.MaintenanceMarginRate

	var liqPrice float64
	if pos.Side == types.PositionSideLong {
		// Equity = Collateral + Q*(P_liq - EntryPrice) = Q * P_liq * MMR
		// Collateral - Q*EntryPrice = Q*P_liq*(MMR - 1)
		// P_liq = (Q*EntryPrice - Collateral) / (Q * (1 - MMR))
		denom := pos.Quantity * (1.0 - mmr)
		if denom <= 0 {
			return 0, nil
		}
		num := (pos.Quantity * pos.EntryPrice) - pos.Collateral
		liqPrice = num / denom
	} else {
		// Equity = Collateral + Q*(EntryPrice - P_liq) = Q * P_liq * MMR
		// Collateral + Q*EntryPrice = Q*P_liq*(1 + MMR)
		// P_liq = (Q*EntryPrice + Collateral) / (Q * (1 + MMR))
		denom := pos.Quantity * (1.0 + mmr)
		num := (pos.Quantity * pos.EntryPrice) + pos.Collateral
		liqPrice = num / denom
	}

	if liqPrice < 0 {
		liqPrice = 0
	}

	return liqPrice, nil
}

// EvaluatePosition calculates continuous unrealized PnL, equity, margin ratio, and liquidation trigger status.
func (e *MarginEngine) EvaluatePosition(pos *MarginPosition, markPrice float64) (*LiquidationStatus, error) {
	if pos == nil {
		return nil, ErrNilPosition
	}
	if pos.Quantity <= 0 {
		return nil, types.ErrInvalidQuantity
	}
	if pos.EntryPrice <= 0 {
		return nil, ErrInvalidPrice
	}
	if markPrice <= 0 {
		return nil, ErrInvalidPrice
	}
	if pos.Collateral < 0 {
		return nil, ErrInvalidMargin
	}

	notional := pos.Quantity * markPrice

	var unrealizedPnL float64
	if pos.Side == types.PositionSideLong {
		unrealizedPnL = pos.Quantity * (markPrice - pos.EntryPrice)
	} else {
		unrealizedPnL = pos.Quantity * (pos.EntryPrice - markPrice)
	}

	equity := pos.Collateral + unrealizedPnL
	tier := e.GetTier(notional)
	mmReq := e.CalculateMaintenanceMargin(notional)

	var marginRatio float64
	if mmReq > 0 {
		marginRatio = equity / mmReq
	} else {
		marginRatio = math.Inf(1)
	}

	isLiquidated := equity < mmReq

	var clearancePenalty float64
	var remainingCollateral float64

	e.mu.RLock()
	penaltyRate := e.penaltyRate
	e.mu.RUnlock()

	if isLiquidated {
		clearancePenalty = notional * penaltyRate
		remainingCollateral = math.Max(0, equity-clearancePenalty)
	} else {
		clearancePenalty = 0
		remainingCollateral = math.Max(0, equity)
	}

	liqPrice, err := e.CalculateLiquidationPrice(pos)
	if err != nil {
		liqPrice = 0
	}

	return &LiquidationStatus{
		IsLiquidated:                 isLiquidated,
		MarkPrice:                    markPrice,
		Notional:                     notional,
		UnrealizedPnL:                unrealizedPnL,
		Equity:                       equity,
		MaintenanceMarginRequirement: mmReq,
		MaintenanceMarginRate:        tier.MaintenanceMarginRate,
		MarginRatio:                  marginRatio,
		ClearancePenalty:             clearancePenalty,
		RemainingCollateral:          remainingCollateral,
		LiquidationPrice:             liqPrice,
	}, nil
}

// CalculateFundingPayment calculates the funding payment collateral change for a position.
// Payment = PositionSize * MarkPrice * FundingRate
// Returns positive float if position receives funding, negative if position pays funding.
func CalculateFundingPayment(side types.PositionSide, quantity, markPrice, fundingRate float64) float64 {
	if quantity <= 0 || markPrice <= 0 || fundingRate == 0 {
		return 0
	}

	paymentMagnitude := quantity * markPrice * fundingRate

	if side == types.PositionSideLong {
		// Long pays when fundingRate > 0 (negative collateral change)
		return -paymentMagnitude
	}

	// Short receives when fundingRate > 0 (positive collateral change)
	return paymentMagnitude
}

// NextFundingBoundary returns the next 8-hour UTC boundary (00:00, 08:00, 16:00 UTC) strictly after t.
func NextFundingBoundary(t time.Time) time.Time {
	utc := t.UTC()
	year, month, day := utc.Date()
	hour := utc.Hour()

	var nextHour int
	switch {
	case hour < 8:
		nextHour = 8
	case hour < 16:
		nextHour = 16
	default:
		// Advance to 00:00 UTC of next day
		return time.Date(year, month, day+1, 0, 0, 0, 0, time.UTC)
	}

	return time.Date(year, month, day, nextHour, 0, 0, 0, time.UTC)
}

// ProcessFunding evaluates whether an 8-hour funding boundary has elapsed since last funding time,
// updates the position collateral with funding payment/receipt, and returns the net payment.
func ProcessFunding(pos *MarginPosition, markPrice, fundingRate float64, now time.Time) (netPayment float64, settled bool, err error) {
	if pos == nil {
		return 0, false, ErrNilPosition
	}
	if pos.Quantity <= 0 {
		return 0, false, types.ErrInvalidQuantity
	}
	if markPrice <= 0 {
		return 0, false, ErrInvalidPrice
	}

	if pos.LastFundingTime.IsZero() {
		pos.LastFundingTime = now.UTC()

		return 0, false, nil
	}

	nextBoundary := NextFundingBoundary(pos.LastFundingTime)
	if now.UTC().Before(nextBoundary) {
		return 0, false, nil
	}

	netPayment = CalculateFundingPayment(pos.Side, pos.Quantity, markPrice, fundingRate)
	pos.Collateral += netPayment
	if pos.Collateral < 0 {
		pos.Collateral = 0
	}
	pos.LastFundingTime = nextBoundary

	return netPayment, true, nil
}
