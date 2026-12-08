package tradewind

import (
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

// Errors returned by margin calculations.
var (
	ErrNilPosition   = errors.New("position cannot be nil")
	ErrInvalidPrice  = errors.New("price must be positive")
	ErrInvalidMargin = errors.New("collateral margin cannot be negative")
	ErrInvalidTiers  = errors.New("invalid margin tiers: tiers must not be empty")
)

const (
	// DefaultLiquidationFeeRate is the 1.5% of notional deducted as a liquidation fee when EvaluatePosition finds a position liquidated (Binance's Insurance Clearance Fee).
	DefaultLiquidationFeeRate = 0.015
	// DefaultFundingInterval is the 8-hour window between funding settlements, used as the denominator when CalculateMarkPrice scales the funding rate by the time remaining.
	// The schedule is Binance's: funding settles every 8 hours at 00:00, 08:00 and 16:00 UTC. The interval is not configurable; venues with a different funding schedule cannot use it as-is.
	DefaultFundingInterval = 8 * time.Hour
)

// MarginTier sets the maintenance margin rate, maximum leverage, and quick-deduct amount for positions whose notional falls in its [MinNotional, MaxNotional] band, with a zero or MaxFloat64 MaxNotional meaning no upper bound.
type MarginTier struct {
	Tier                  int     `json:"tier"`
	MinNotional           float64 `json:"min_notional"`
	MaxNotional           float64 `json:"max_notional"` // 0 or math.MaxFloat64 means no upper bound
	MaintenanceMarginRate float64 `json:"maintenance_margin_rate"`
	MaxLeverage           float64 `json:"max_leverage"`
	MaintenanceAmount     float64 `json:"maintenance_amount"` // Quick deduct amount for tiered calculation
}

// DefaultMarginTiers returns five tiers from 0.5% maintenance margin at up to 125x leverage for notionals under 50,000 to 10% at 10x above 10,000,000.
// The table is Binance's USD-M BTCUSDT tier table verbatim (boundaries 50,000/250,000/1,000,000/10,000,000; rates 0.5%/1%/2.5%/5%/10%; leverages 125x/100x/50x/20x/10x).
// A host trading another venue, another asset, or spot gets Binance-BTC liquidation prices by default; override with WithMarginTiers for any other venue or asset.
func DefaultMarginTiers() []MarginTier {
	return []MarginTier{
		{
			Tier:                  1,
			MinNotional:           0,
			MaxNotional:           50000,
			MaintenanceMarginRate: 0.005,
			MaxLeverage:           125.0,
			MaintenanceAmount:     0,
		},
		{
			Tier:                  2,
			MinNotional:           50000,
			MaxNotional:           250000,
			MaintenanceMarginRate: 0.010,
			MaxLeverage:           100.0,
			MaintenanceAmount:     250, // 50,000 * (0.010 - 0.005)
		},
		{
			Tier:                  3,
			MinNotional:           250000,
			MaxNotional:           1000000,
			MaintenanceMarginRate: 0.025,
			MaxLeverage:           50.0,
			MaintenanceAmount:     4000,
		},
		{
			Tier:                  4,
			MinNotional:           1000000,
			MaxNotional:           10000000,
			MaintenanceMarginRate: 0.050,
			MaxLeverage:           20.0,
			MaintenanceAmount:     29000,
		},
		{
			Tier:                  5,
			MinNotional:           10000000,
			MaxNotional:           math.MaxFloat64,
			MaintenanceMarginRate: 0.100,
			MaxLeverage:           10.0,
			MaintenanceAmount:     529000,
		},
	}
}

// MarginPosition is the perpetual-futures position the margin engine evaluates: side, quantity, entry price, collateral, and leverage, plus LastFundingTime for 8-hour funding settlement.
type MarginPosition struct {
	ID              string       `json:"id"`
	UserID          string       `json:"user_id"`
	Symbol          string       `json:"symbol"`
	Side            PositionSide `json:"side"` // PositionSideLong or PositionSideShort
	Quantity        float64      `json:"quantity"`
	EntryPrice      float64      `json:"entry_price"`
	Collateral      float64      `json:"collateral"`
	Leverage        float64      `json:"leverage"`
	LastFundingTime time.Time    `json:"last_funding_time"`
}

// LiquidationStatus reports the margin engine's verdict on a position at a mark price: whether equity fell below the maintenance margin requirement, with the equity, margin ratio, liquidation price, and the liquidation fee and remaining collateral when liquidated.
type LiquidationStatus struct {
	IsLiquidated                 bool    `json:"is_liquidated"`
	MarkPrice                    float64 `json:"mark_price"`
	Notional                     float64 `json:"notional"`
	UnrealizedPnL                float64 `json:"unrealized_pnl"`
	Equity                       float64 `json:"equity"`
	MaintenanceMarginRequirement float64 `json:"maintenance_margin_requirement"`
	MaintenanceMarginRate        float64 `json:"maintenance_margin_rate"`
	MarginRatio                  float64 `json:"margin_ratio"`
	LiquidationFee               float64 `json:"liquidation_fee"`
	RemainingCollateral          float64 `json:"remaining_collateral"`
	LiquidationPrice             float64 `json:"liquidation_price"`
}

// EngineOption is a functional option passed to NewMarginEngine, for example WithMarginTiers to replace the default tiers or WithLiquidationFeeRate to change the liquidation fee.
type EngineOption func(*MarginEngine)

// WithMarginTiers replaces the engine's tiers when NewMarginEngine applies the option, and silently keeps the current tiers when the slice is empty or fails validation.
func WithMarginTiers(tiers []MarginTier) EngineOption {
	return func(e *MarginEngine) {
		if len(tiers) > 0 && validateTiers(tiers) == nil {
			e.tiers = tiers
		}
	}
}

// validateTiers checks a tier table: MinNotional non-negative and strictly increasing, bands contiguous (each Min equals the previous Max), MaxNotional unbounded (0 or MaxFloat64) only on the last tier and otherwise greater than MinNotional, and positive MaintenanceMarginRate and MaxLeverage on every tier.
// The first Min need not be 0 and the last tier need not be unbounded; Tier falls back to the last tier for notionals above every band.
func validateTiers(tiers []MarginTier) error {
	if len(tiers) == 0 {
		return ErrInvalidTiers
	}
	for i, tier := range tiers {
		if tier.MinNotional < 0 {
			return fmt.Errorf("%w: tier %d has a negative MinNotional", ErrInvalidTiers, tier.Tier)
		}
		if tier.MaintenanceMarginRate <= 0 {
			return fmt.Errorf("%w: tier %d has a non-positive MaintenanceMarginRate", ErrInvalidTiers, tier.Tier)
		}
		if tier.MaxLeverage <= 0 {
			return fmt.Errorf("%w: tier %d has a non-positive MaxLeverage", ErrInvalidTiers, tier.Tier)
		}
		unbounded := tier.MaxNotional <= 0 || tier.MaxNotional == math.MaxFloat64
		if unbounded && i != len(tiers)-1 {
			return fmt.Errorf("%w: only the last tier may be unbounded", ErrInvalidTiers)
		}
		if !unbounded && tier.MaxNotional <= tier.MinNotional {
			return fmt.Errorf("%w: tier %d has MaxNotional not above MinNotional", ErrInvalidTiers, tier.Tier)
		}
		if i > 0 {
			prev := tiers[i-1]
			if tier.MinNotional <= prev.MinNotional {
				return fmt.Errorf("%w: MinNotional must strictly increase", ErrInvalidTiers)
			}
			prevMax := prev.MaxNotional
			if prevMax <= 0 || prevMax == math.MaxFloat64 {
				return fmt.Errorf("%w: only the last tier may be unbounded", ErrInvalidTiers)
			}
			if tier.MinNotional != prevMax {
				return fmt.Errorf("%w: tier %d MinNotional does not continue the previous MaxNotional", ErrInvalidTiers, tier.Tier)
			}
		}
	}

	return nil
}

// WithLiquidationFeeRate replaces the engine's liquidation fee rate when NewMarginEngine applies the option, and silently keeps the current rate for a negative value.
func WithLiquidationFeeRate(rate float64) EngineOption {
	return func(e *MarginEngine) {
		if rate >= 0 {
			e.liquidationFeeRate = rate
		}
	}
}

// MarginEngine evaluates perpetual-futures margin: it derives mark prices from index prices and funding rates, picks the maintenance tier by notional, reports liquidation status, and settles 8-hour funding. It is safe for concurrent use and starts with the default tiers and a 1.5% liquidation fee.
type MarginEngine struct {
	mu                 sync.RWMutex
	tiers              []MarginTier
	liquidationFeeRate float64
}

// NewMarginEngine returns an engine using the default tiers and the 1.5% liquidation fee, with each option applied in order; with no options the defaults stand.
func NewMarginEngine(opts ...EngineOption) *MarginEngine {
	e := &MarginEngine{
		tiers:              DefaultMarginTiers(),
		liquidationFeeRate: DefaultLiquidationFeeRate,
	}
	for _, opt := range opts {
		opt(e)
	}

	return e
}

// SetTiers replaces the engine's tiers for later calculations, returning ErrInvalidTiers and changing nothing when the slice is empty or fails validation.
func (e *MarginEngine) SetTiers(tiers []MarginTier) error {
	if err := validateTiers(tiers); err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.tiers = tiers

	return nil
}

// Tier returns the tier whose notional band contains the absolute value of notional, falling back to a 0.5% / 125x tier when no tiers are set and to the last tier when notional exceeds every band (even when the last tier is bounded);
// a MaxNotional of 0 or less means unbounded.
func (e *MarginEngine) Tier(notional float64) MarginTier {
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

// CalculateMarkPrice returns the fair mark price: MarkPrice = IndexPrice * (1 + FundingRate * (T_settle / 8h)).
func CalculateMarkPrice(indexPrice, fundingRate float64, tSettle time.Duration) (float64, error) {
	if indexPrice <= 0 {
		return 0, ErrInvalidPrice
	}

	ratio := tSettle.Seconds() / DefaultFundingInterval.Seconds()

	return CalculateMarkPriceWithRatio(indexPrice, fundingRate, ratio)
}

// CalculateMarkPriceWithRatio calculates fair mark price using a direct T_settle / 8h ratio.
// A non-positive result is floored at 1e-8 rather than returned as zero or negative.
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

// CalculateMaintenanceMargin returns the tier's rate applied to the absolute notional, minus the tier's MaintenanceAmount, or the undiscounted amount when that deduction would go negative.
func (e *MarginEngine) CalculateMaintenanceMargin(notional float64) float64 {
	absNotional := math.Abs(notional)
	tier := e.Tier(absNotional)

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
		return 0, ErrInvalidQuantity
	}
	if pos.EntryPrice <= 0 {
		return 0, ErrInvalidPrice
	}

	notionalAtEntry := pos.Quantity * pos.EntryPrice
	tier := e.Tier(notionalAtEntry)
	mmr := tier.MaintenanceMarginRate

	var liqPrice float64
	if pos.Side == PositionSideLong {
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

// EvaluatePosition values a position at markPrice, reporting unrealised P&L, equity, margin ratio, and whether equity has fallen below the maintenance requirement;
// it returns an error for a nil position, non-positive quantity or prices, or negative collateral.
func (e *MarginEngine) EvaluatePosition(pos *MarginPosition, markPrice float64) (*LiquidationStatus, error) {
	if pos == nil {
		return nil, ErrNilPosition
	}
	if pos.Quantity <= 0 {
		return nil, ErrInvalidQuantity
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
	if pos.Side == PositionSideLong {
		unrealizedPnL = pos.Quantity * (markPrice - pos.EntryPrice)
	} else {
		unrealizedPnL = pos.Quantity * (pos.EntryPrice - markPrice)
	}

	equity := pos.Collateral + unrealizedPnL
	tier := e.Tier(notional)
	mmReq := e.CalculateMaintenanceMargin(notional)

	var marginRatio float64
	if mmReq > 0 {
		marginRatio = equity / mmReq
	} else {
		marginRatio = math.Inf(1)
	}

	isLiquidated := equity < mmReq

	var liquidationFee float64
	var remainingCollateral float64

	e.mu.RLock()
	liquidationFeeRate := e.liquidationFeeRate
	e.mu.RUnlock()

	if isLiquidated {
		liquidationFee = notional * liquidationFeeRate
		remainingCollateral = math.Max(0, equity-liquidationFee)
	} else {
		liquidationFee = 0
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
		LiquidationFee:               liquidationFee,
		RemainingCollateral:          remainingCollateral,
		LiquidationPrice:             liqPrice,
	}, nil
}

// CalculateFundingPayment returns the funding payment collateral change: PositionSize * MarkPrice * FundingRate, positive when the position receives funding, negative when it pays.
func CalculateFundingPayment(side PositionSide, quantity, markPrice, fundingRate float64) float64 {
	if quantity <= 0 || markPrice <= 0 || fundingRate == 0 {
		return 0
	}

	paymentMagnitude := quantity * markPrice * fundingRate

	if side == PositionSideLong {
		return -paymentMagnitude
	}

	return paymentMagnitude
}

// NextFundingBoundary returns the next 8-hour UTC boundary (00:00, 08:00, 16:00 UTC) strictly after t. This is Binance's funding schedule.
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
		return time.Date(year, month, day+1, 0, 0, 0, 0, time.UTC)
	}

	return time.Date(year, month, day, nextHour, 0, 0, 0, time.UTC)
}

// ProcessFunding evaluates whether an 8-hour funding boundary has elapsed since last funding time,
// updates the position collateral with funding payment/receipt, and returns the net payment.
// The schedule is Binance's: 8-hour boundaries at 00:00, 08:00 and 16:00 UTC. At most one boundary settles per call:
// a position more than one boundary behind settles the next boundary only, and the caller must call again for the rest.
func ProcessFunding(pos *MarginPosition, markPrice, fundingRate float64, now time.Time) (netPayment float64, settled bool, err error) {
	if pos == nil {
		return 0, false, ErrNilPosition
	}
	if pos.Quantity <= 0 {
		return 0, false, ErrInvalidQuantity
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
