package tradewind_test

import (
	"math"
	"testing"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCalculateMarkPrice(t *testing.T) {
	tests := []struct {
		name          string
		indexPrice    float64
		fundingRate   float64
		tSettle       time.Duration
		expectedMark  float64
		expectErr     bool
		expectedErrIs error
	}{
		{
			name:         "Standard positive funding rate at 4h remaining",
			indexPrice:   50000.0,
			fundingRate:  0.0001,
			tSettle:      4 * time.Hour,
			expectedMark: 50002.5, // 50000 * (1 + 0.0001 * 0.5)
			expectErr:    false,
		},
		{
			name:         "Negative funding rate at 8h remaining",
			indexPrice:   50000.0,
			fundingRate:  -0.0002,
			tSettle:      8 * time.Hour,
			expectedMark: 49990.0, // 50000 * (1 - 0.0002 * 1.0)
			expectErr:    false,
		},
		{
			name:         "Zero time to settlement",
			indexPrice:   50000.0,
			fundingRate:  0.001,
			tSettle:      0,
			expectedMark: 50000.0,
			expectErr:    false,
		},
		{
			name:          "Invalid non-positive index price",
			indexPrice:    0,
			fundingRate:   0.0001,
			tSettle:       4 * time.Hour,
			expectErr:     true,
			expectedErrIs: tradewind.ErrInvalidPrice,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			mark, err := tradewind.CalculateMarkPrice(tt.indexPrice, tt.fundingRate, tt.tSettle)
			if tt.expectErr {
				require.Error(t, err)
				assert.ErrorIs(t, err, tt.expectedErrIs)
			} else {
				require.NoError(t, err)
				assert.InDelta(t, tt.expectedMark, mark, 1e-6)
			}
		})
	}
}

func TestCalculateMarkPriceWithRatio(t *testing.T) {
	mark, err := tradewind.CalculateMarkPriceWithRatio(100.0, 0.01, 0.5)
	require.NoError(t, err)
	assert.InDelta(t, 100.5, mark, 1e-6)

	// Extremely negative funding rate leading to <= 0 price -> clamped to 1e-8
	markClamped, err := tradewind.CalculateMarkPriceWithRatio(100.0, -2.0, 1.0)
	require.NoError(t, err)
	assert.Equal(t, 1e-8, markClamped)

	_, err = tradewind.CalculateMarkPriceWithRatio(-10.0, 0.01, 0.5)
	assert.ErrorIs(t, err, tradewind.ErrInvalidPrice)
}

func TestMarginTierLookupAndRequirement(t *testing.T) {
	engine := tradewind.NewMarginEngine()

	// Test Tier 1: 0 - 50,000 (0.5% MMR)
	tier1 := engine.Tier(25000)
	assert.Equal(t, 1, tier1.Tier)
	assert.Equal(t, 0.005, tier1.MaintenanceMarginRate)
	assert.InDelta(t, 125.0, engine.CalculateMaintenanceMargin(25000), 1e-6) // 25000 * 0.005

	// Test Tier 2: 50,000 - 250,000 (1.0% MMR, MaintenanceAmount 250)
	tier2 := engine.Tier(100000)
	assert.Equal(t, 2, tier2.Tier)
	assert.Equal(t, 0.010, tier2.MaintenanceMarginRate)
	// 100,000 * 0.01 - 250 = 1000 - 250 = 750
	assert.InDelta(t, 750.0, engine.CalculateMaintenanceMargin(100000), 1e-6)

	// Test Tier 3: 250,000 - 1,000,000 (2.5% MMR, MaintenanceAmount 4000)
	tier3 := engine.Tier(500000)
	assert.Equal(t, 3, tier3.Tier)
	assert.Equal(t, 0.025, tier3.MaintenanceMarginRate)
	// 500,000 * 0.025 - 4000 = 12500 - 4000 = 8500
	assert.InDelta(t, 8500.0, engine.CalculateMaintenanceMargin(500000), 1e-6)

	// Test Tier 5: > 10,000,000 (10% MMR)
	tier5 := engine.Tier(20000000)
	assert.Equal(t, 5, tier5.Tier)
	assert.Equal(t, 0.100, tier5.MaintenanceMarginRate)

	customTiers := []tradewind.MarginTier{
		{
			Tier:                  1,
			MinNotional:           0,
			MaxNotional:           10000,
			MaintenanceMarginRate: 0.01,
			MaxLeverage:           100.0,
		},
		{
			Tier:                  2,
			MinNotional:           10000,
			MaxNotional:           100000,
			MaintenanceMarginRate: 0.05,
			MaxLeverage:           20.0,
		},
	}

	customEngine := tradewind.NewMarginEngine(tradewind.WithMarginTiers(customTiers), tradewind.WithClearancePenaltyRate(0.02))
	assert.Equal(t, 2, customEngine.Tier(50000).Tier)

	err := engine.SetTiers(customTiers)
	require.NoError(t, err)
	assert.Equal(t, 2, engine.Tier(50000).Tier)

	err = engine.SetTiers(nil)
	assert.ErrorIs(t, err, tradewind.ErrInvalidTiers)

	// Empty tiers in engine fallback check
	emptyEngine := &tradewind.MarginEngine{}
	defaultTier := emptyEngine.Tier(5000)
	assert.Equal(t, 1, defaultTier.Tier)
}

func TestMarginEngine_SetTiers_Validation(t *testing.T) {
	valid := func() []tradewind.MarginTier {
		return []tradewind.MarginTier{
			{Tier: 1, MinNotional: 0, MaxNotional: 10000, MaintenanceMarginRate: 0.01, MaxLeverage: 100.0},
			{Tier: 2, MinNotional: 10000, MaxNotional: 100000, MaintenanceMarginRate: 0.05, MaxLeverage: 20.0},
		}
	}

	cases := map[string]func([]tradewind.MarginTier) []tradewind.MarginTier{
		"unsorted MinNotional": func(tiers []tradewind.MarginTier) []tradewind.MarginTier {
			tiers[0], tiers[1] = tiers[1], tiers[0]

			return tiers
		},
		"gap between bands": func(tiers []tradewind.MarginTier) []tradewind.MarginTier {
			tiers[1].MinNotional = 20000

			return tiers
		},
		"overlapping bands": func(tiers []tradewind.MarginTier) []tradewind.MarginTier {
			tiers[1].MinNotional = 5000

			return tiers
		},
		"unbounded non-last tier": func(tiers []tradewind.MarginTier) []tradewind.MarginTier {
			tiers[0].MaxNotional = 0

			return tiers
		},
		"non-positive maintenance rate": func(tiers []tradewind.MarginTier) []tradewind.MarginTier {
			tiers[1].MaintenanceMarginRate = 0

			return tiers
		},
		"non-positive max leverage": func(tiers []tradewind.MarginTier) []tradewind.MarginTier {
			tiers[0].MaxLeverage = -5

			return tiers
		},
		"negative MinNotional": func(tiers []tradewind.MarginTier) []tradewind.MarginTier {
			tiers[0].MinNotional = -100

			return tiers
		},
		"MaxNotional not above MinNotional": func(tiers []tradewind.MarginTier) []tradewind.MarginTier {
			tiers[1].MaxNotional = 10000

			return tiers
		},
	}

	for name, mutate := range cases {
		t.Run(name, func(t *testing.T) {
			engine := tradewind.NewMarginEngine()
			require.NoError(t, engine.SetTiers(valid()))

			err := engine.SetTiers(mutate(valid()))
			assert.ErrorIs(t, err, tradewind.ErrInvalidTiers)

			// A rejected table changes nothing.
			assert.Equal(t, 2, engine.Tier(50000).Tier)
		})
	}

	t.Run("bounded last tier is valid and Tier falls back to it", func(t *testing.T) {
		engine := tradewind.NewMarginEngine()
		require.NoError(t, engine.SetTiers(valid()))
		assert.Equal(t, 2, engine.Tier(500000).Tier)
	})

	t.Run("unbounded last tier via MaxFloat64 is valid", func(t *testing.T) {
		tiers := valid()
		tiers[1].MaxNotional = math.MaxFloat64
		engine := tradewind.NewMarginEngine()
		require.NoError(t, engine.SetTiers(tiers))
		assert.Equal(t, 2, engine.Tier(500000).Tier)
	})
}

func TestCalculateLiquidationPrice(t *testing.T) {
	engine := tradewind.NewMarginEngine()

	// Long position: Entry $50,000, Quantity 1.0, Collateral $5,000 (10x leverage)
	// MMR = 0.5% (0.005) for $50k notional tier
	// P_liq = (1 * 50000 - 5000) / (1 * (1 - 0.005)) = 45000 / 0.995 = 45226.13065
	longPos := &tradewind.MarginPosition{
		Side:       tradewind.PositionSideLong,
		Quantity:   1.0,
		EntryPrice: 50000.0,
		Collateral: 5000.0,
	}

	liqPriceLong, err := engine.CalculateLiquidationPrice(longPos)
	require.NoError(t, err)
	expectedLiqLong := 45000.0 / 0.995
	assert.InDelta(t, expectedLiqLong, liqPriceLong, 1e-4)

	// Short position: Entry $50,000, Quantity 1.0, Collateral $5,000
	// MMR = 0.5% (0.005)
	// P_liq = (1 * 50000 + 5000) / (1 * (1 + 0.005)) = 55000 / 1.005 = 54726.36815
	shortPos := &tradewind.MarginPosition{
		Side:       tradewind.PositionSideShort,
		Quantity:   1.0,
		EntryPrice: 50000.0,
		Collateral: 5000.0,
	}

	liqPriceShort, err := engine.CalculateLiquidationPrice(shortPos)
	require.NoError(t, err)
	expectedLiqShort := 55000.0 / 1.005
	assert.InDelta(t, expectedLiqShort, liqPriceShort, 1e-4)

	// Over-collateralized Long position where liqPrice is negative -> clamped to 0
	overCollateralizedLong := &tradewind.MarginPosition{
		Side:       tradewind.PositionSideLong,
		Quantity:   1.0,
		EntryPrice: 50000.0,
		Collateral: 60000.0,
	}
	liqPriceOver, err := engine.CalculateLiquidationPrice(overCollateralizedLong)
	require.NoError(t, err)
	assert.Equal(t, 0.0, liqPriceOver)

	_, err = engine.CalculateLiquidationPrice(nil)
	assert.ErrorIs(t, err, tradewind.ErrNilPosition)

	invalidQtyPos := &tradewind.MarginPosition{Side: tradewind.PositionSideLong, Quantity: 0, EntryPrice: 50000.0}
	_, err = engine.CalculateLiquidationPrice(invalidQtyPos)
	assert.ErrorIs(t, err, tradewind.ErrInvalidQuantity)

	invalidPricePos := &tradewind.MarginPosition{Side: tradewind.PositionSideLong, Quantity: 1.0, EntryPrice: 0}
	_, err = engine.CalculateLiquidationPrice(invalidPricePos)
	assert.ErrorIs(t, err, tradewind.ErrInvalidPrice)
}

func TestEvaluatePositionLiquidationStatus(t *testing.T) {
	engine := tradewind.NewMarginEngine(tradewind.WithClearancePenaltyRate(0.015))

	// 1. Healthy Long Position
	// Entry $50,000, Mark $50,500, Qty 1.0, Collateral $5,000
	longPos := &tradewind.MarginPosition{
		ID:         "pos-1",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		Quantity:   1.0,
		EntryPrice: 50000.0,
		Collateral: 5000.0,
	}

	status, err := engine.EvaluatePosition(longPos, 50500.0)
	require.NoError(t, err)
	assert.False(t, status.IsLiquidated)
	assert.Equal(t, 50500.0, status.Notional)
	assert.Equal(t, 500.0, status.UnrealizedPnL)
	assert.Equal(t, 5500.0, status.Equity)
	// Notional 50,500 is in Tier 2 (50,000 - 250,000, MMR 1.0%, MaintenanceAmount 250)
	// MM Requirement = 50,500 * 0.010 - 250 = 505 - 250 = 255.0
	assert.InDelta(t, 255.0, status.MaintenanceMarginRequirement, 1e-6)
	assert.True(t, status.MarginRatio > 1.0)
	assert.Equal(t, 0.0, status.ClearancePenalty)
	assert.Equal(t, 5500.0, status.RemainingCollateral)

	// 2. Liquidated Long Position
	// Mark drops to $45,000. Unrealized PnL = -5,000. Equity = 5,000 - 5,000 = 0.
	// Maintenance Margin = 45,000 * 0.005 = 225. Equity (0) < MM (225) -> Liquidated!
	statusLiq, err := engine.EvaluatePosition(longPos, 45000.0)
	require.NoError(t, err)
	assert.True(t, statusLiq.IsLiquidated)
	assert.Equal(t, 0.0, statusLiq.Equity)
	// Clearance penalty = 1.5% of Notional (45,000) = 675.0
	assert.InDelta(t, 675.0, statusLiq.ClearancePenalty, 1e-6)
	assert.Equal(t, 0.0, statusLiq.RemainingCollateral) // max(0, 0 - 675)

	// 3. Liquidated Short Position
	// Entry $50,000, Mark $55,000, Qty 1.0, Collateral $5,000
	// Unrealized PnL = -5,000. Equity = 0. MM = 55,000 * 0.01 - 250 = 300.
	shortPos := &tradewind.MarginPosition{
		ID:         "pos-2",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideShort,
		Quantity:   1.0,
		EntryPrice: 50000.0,
		Collateral: 5000.0,
	}

	statusShortLiq, err := engine.EvaluatePosition(shortPos, 55000.0)
	require.NoError(t, err)
	assert.True(t, statusShortLiq.IsLiquidated)
	assert.InDelta(t, -5000.0, statusShortLiq.UnrealizedPnL, 1e-6)
	assert.InDelta(t, 825.0, statusShortLiq.ClearancePenalty, 1e-6) // 55,000 * 0.015
}

func TestEvaluatePositionValidationErrors(t *testing.T) {
	engine := tradewind.NewMarginEngine()

	_, err := engine.EvaluatePosition(nil, 50000.0)
	assert.ErrorIs(t, err, tradewind.ErrNilPosition)

	pos := &tradewind.MarginPosition{Quantity: 0, EntryPrice: 50000.0, Collateral: 100.0}
	_, err = engine.EvaluatePosition(pos, 50000.0)
	assert.ErrorIs(t, err, tradewind.ErrInvalidQuantity)

	pos = &tradewind.MarginPosition{Quantity: 1.0, EntryPrice: 0, Collateral: 100.0}
	_, err = engine.EvaluatePosition(pos, 50000.0)
	assert.ErrorIs(t, err, tradewind.ErrInvalidPrice)

	pos = &tradewind.MarginPosition{Quantity: 1.0, EntryPrice: 50000.0, Collateral: 100.0}
	_, err = engine.EvaluatePosition(pos, -100.0)
	assert.ErrorIs(t, err, tradewind.ErrInvalidPrice)

	pos = &tradewind.MarginPosition{Quantity: 1.0, EntryPrice: 50000.0, Collateral: -10.0}
	_, err = engine.EvaluatePosition(pos, 50000.0)
	assert.ErrorIs(t, err, tradewind.ErrInvalidMargin)
}

func TestFundingPayments(t *testing.T) {
	// Formula: Payment = PositionSize * MarkPrice * FundingRate
	// 1. Long position, positive funding rate (+0.01%)
	// Qty 2.0, Mark $50,000 -> Notional $100,000
	// Payment magnitude = 100,000 * 0.0001 = 10.0
	// Long pays 10.0 -> Collateral change = -10.0
	payLongPos := tradewind.CalculateFundingPayment(tradewind.PositionSideLong, 2.0, 50000.0, 0.0001)
	assert.InDelta(t, -10.0, payLongPos, 1e-6)

	// 2. Long position, negative funding rate (-0.01%)
	// Long receives 10.0 -> Collateral change = +10.0
	payLongNeg := tradewind.CalculateFundingPayment(tradewind.PositionSideLong, 2.0, 50000.0, -0.0001)
	assert.InDelta(t, 10.0, payLongNeg, 1e-6)

	// 3. Short position, positive funding rate (+0.01%)
	// Short receives 10.0 -> Collateral change = +10.0
	payShortPos := tradewind.CalculateFundingPayment(tradewind.PositionSideShort, 2.0, 50000.0, 0.0001)
	assert.InDelta(t, 10.0, payShortPos, 1e-6)

	// 4. Short position, negative funding rate (-0.01%)
	// Short pays 10.0 -> Collateral change = -10.0
	payShortNeg := tradewind.CalculateFundingPayment(tradewind.PositionSideShort, 2.0, 50000.0, -0.0001)
	assert.InDelta(t, -10.0, payShortNeg, 1e-6)

	// 5. Zero quantity, zero price, or zero rate
	assert.Equal(t, 0.0, tradewind.CalculateFundingPayment(tradewind.PositionSideLong, 0, 50000.0, 0.0001))
	assert.Equal(t, 0.0, tradewind.CalculateFundingPayment(tradewind.PositionSideLong, 2.0, 0, 0.0001))
	assert.Equal(t, 0.0, tradewind.CalculateFundingPayment(tradewind.PositionSideLong, 2.0, 50000.0, 0))
}

func TestProcessFundingSettlementBoundaries(t *testing.T) {
	baseTime := time.Date(2025, 1, 1, 2, 0, 0, 0, time.UTC)
	expectedNextBoundary := time.Date(2025, 1, 1, 8, 0, 0, 0, time.UTC)

	assert.Equal(t, expectedNextBoundary, tradewind.NextFundingBoundary(baseTime))

	pos := &tradewind.MarginPosition{
		Side:            tradewind.PositionSideLong,
		Quantity:        1.0,
		EntryPrice:      50000.0,
		Collateral:      5000.0,
		LastFundingTime: baseTime,
	}

	// Case 1: Time before 08:00 UTC boundary (06:00:00 UTC) -> No settlement
	timeBefore := time.Date(2025, 1, 1, 6, 0, 0, 0, time.UTC)
	payment, settled, err := tradewind.ProcessFunding(pos, 50000.0, 0.0001, timeBefore)
	require.NoError(t, err)
	assert.False(t, settled)
	assert.Equal(t, 0.0, payment)
	assert.Equal(t, 5000.0, pos.Collateral)

	// Case 2: Time at or past 08:00 UTC boundary (08:00:05 UTC) -> Settled!
	// Funding rate = +0.01% -> Long pays 5.0 (1.0 * 50000 * 0.0001)
	timeAtBoundary := time.Date(2025, 1, 1, 8, 0, 5, 0, time.UTC)
	payment, settled, err = tradewind.ProcessFunding(pos, 50000.0, 0.0001, timeAtBoundary)
	require.NoError(t, err)
	assert.True(t, settled)
	assert.InDelta(t, -5.0, payment, 1e-6)
	assert.InDelta(t, 4995.0, pos.Collateral, 1e-6)
	assert.Equal(t, expectedNextBoundary, pos.LastFundingTime)

	// Case 3: Initializing empty LastFundingTime
	newPos := &tradewind.MarginPosition{
		Side:       tradewind.PositionSideLong,
		Quantity:   1.0,
		EntryPrice: 50000.0,
		Collateral: 1000.0,
	}
	_, settled, err = tradewind.ProcessFunding(newPos, 50000.0, 0.0001, baseTime)
	require.NoError(t, err)
	assert.False(t, settled)
	assert.Equal(t, baseTime.UTC(), newPos.LastFundingTime)

	_, _, err = tradewind.ProcessFunding(nil, 50000.0, 0.0001, timeAtBoundary)
	assert.ErrorIs(t, err, tradewind.ErrNilPosition)

	invalidQtyPos := &tradewind.MarginPosition{Quantity: 0}
	_, _, err = tradewind.ProcessFunding(invalidQtyPos, 50000.0, 0.0001, timeAtBoundary)
	assert.ErrorIs(t, err, tradewind.ErrInvalidQuantity)

	invalidPricePos := &tradewind.MarginPosition{Quantity: 1.0}
	_, _, err = tradewind.ProcessFunding(invalidPricePos, 0, 0.0001, timeAtBoundary)
	assert.ErrorIs(t, err, tradewind.ErrInvalidPrice)

	// Case 5: Large funding deduction driving collateral below zero -> clamped to 0
	lowCollateralPos := &tradewind.MarginPosition{
		Side:            tradewind.PositionSideLong,
		Quantity:        1.0,
		Collateral:      2.0,
		LastFundingTime: baseTime,
	}
	_, settled, err = tradewind.ProcessFunding(lowCollateralPos, 50000.0, 0.001, timeAtBoundary) // pays 50
	require.NoError(t, err)
	assert.True(t, settled)
	assert.Equal(t, 0.0, lowCollateralPos.Collateral)
}

func TestNextFundingBoundary(t *testing.T) {
	// Test boundary wrapping to next day
	timeLate := time.Date(2025, 1, 1, 18, 0, 0, 0, time.UTC)
	nextDayBoundary := time.Date(2025, 1, 2, 0, 0, 0, 0, time.UTC)
	assert.Equal(t, nextDayBoundary, tradewind.NextFundingBoundary(timeLate))

	// Test boundary between 08:00 and 16:00
	timeMid := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	midBoundary := time.Date(2025, 1, 1, 16, 0, 0, 0, time.UTC)
	assert.Equal(t, midBoundary, tradewind.NextFundingBoundary(timeMid))
}
