package tradewind_test

import (
	"math"
	"testing"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyImpact_TableDriven(t *testing.T) {
	sampleDepth := &tradewind.Depth{
		Bids: []tradewind.Level{
			{Price: 100.0, Quantity: 10.0},
			{Price: 99.0, Quantity: 20.0},
			{Price: 98.0, Quantity: 30.0},
		},
		Asks: []tradewind.Level{
			{Price: 101.0, Quantity: 5.0},
			{Price: 102.0, Quantity: 15.0},
			{Price: 103.0, Quantity: 25.0},
		},
	}

	tests := []struct {
		name               string
		basePrice          float64
		size               float64
		side               tradewind.Side
		depth              *tradewind.Depth
		config             *tradewind.ImpactConfig
		expectedErr        error
		expectHigherPrice  bool
		expectLowerPrice   bool
		expectedTempImpact float64
		expectedPermImpact float64
	}{
		{
			name:              "Standard Buy Order",
			basePrice:         100.0,
			size:              5.0,
			side:              tradewind.SideBuy,
			depth:             sampleDepth,
			expectHigherPrice: true,
			// TopDepth (Asks[0]) = 5.0, TotalDepth = 45.0
			// Eta=0.05, Alpha=0.6, Gamma=0.1
			// temp = 0.05 * 1.0 * (5/5)^0.6 = 0.05
			// perm = 0.1 * 1.0 * (5/45) = 0.0111111111
			expectedTempImpact: 0.05,
			expectedPermImpact: 0.1 * (5.0 / 45.0),
		},
		{
			name:             "Standard Sell Order",
			basePrice:        100.0,
			size:             5.0,
			side:             tradewind.SideSell,
			depth:            sampleDepth,
			expectLowerPrice: true,
			// TopDepth (Bids[0]) = 10.0, TotalDepth = 60.0
			// temp = 0.05 * -1.0 * (5/10)^0.6 = -0.05 * 0.659753955 = -0.03298769776
			// perm = 0.1 * -1.0 * (5/60) = -0.00833333333
			expectedTempImpact: -0.05 * math.Pow(5.0/10.0, 0.6),
			expectedPermImpact: -0.1 * (5.0 / 60.0),
		},
		{
			name:        "Zero Base Price Returns Error",
			basePrice:   0.0,
			size:        5.0,
			side:        tradewind.SideBuy,
			depth:       sampleDepth,
			expectedErr: tradewind.ErrInvalidBasePrice,
		},
		{
			name:        "Negative Base Price Returns Error",
			basePrice:   -10.0,
			size:        5.0,
			side:        tradewind.SideBuy,
			depth:       sampleDepth,
			expectedErr: tradewind.ErrInvalidBasePrice,
		},
		{
			name:        "Negative Size Returns Error",
			basePrice:   100.0,
			size:        -1.0,
			side:        tradewind.SideBuy,
			depth:       sampleDepth,
			expectedErr: tradewind.ErrInvalidSize,
		},
		{
			name:               "Zero Size Returns Base Price and Zero Residual",
			basePrice:          100.0,
			size:               0.0,
			side:               tradewind.SideBuy,
			depth:              sampleDepth,
			expectedTempImpact: 0,
			expectedPermImpact: 0,
		},
		{
			name:               "Nil Depth Gracefully Handled",
			basePrice:          100.0,
			size:               5.0,
			side:               tradewind.SideBuy,
			depth:              nil,
			expectedTempImpact: 0,
			expectedPermImpact: 0,
		},
		{
			name:               "Empty Orderbook Depth Gracefully Handled",
			basePrice:          100.0,
			size:               5.0,
			side:               tradewind.SideBuy,
			depth:              &tradewind.Depth{},
			expectedTempImpact: 0,
			expectedPermImpact: 0,
		},
		{
			name:      "Custom Config Coefficients",
			basePrice: 100.0,
			size:      10.0,
			side:      tradewind.SideBuy,
			depth:     sampleDepth,
			config: &tradewind.ImpactConfig{
				Eta:   0.1,
				Alpha: 0.5,
				Gamma: 0.2,
			},
			// TopDepth = 5.0, TotalDepth = 45.0
			// temp = 0.1 * (10/5)^0.5 = 0.1 * sqrt(2) = 0.141421356
			// perm = 0.2 * (10/45) = 0.044444444
			expectedTempImpact: 0.1 * math.Sqrt(2),
			expectedPermImpact: 0.2 * (10.0 / 45.0),
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var effectivePrice, residualShift float64
			var err error

			if tt.config != nil {
				effectivePrice, residualShift, err = tt.config.ApplyImpact(tt.basePrice, tt.size, tt.side, tt.depth)
			} else {
				effectivePrice, residualShift, err = tradewind.ApplyImpact(tt.basePrice, tt.size, tt.side, tt.depth)
			}

			if tt.expectedErr != nil {
				require.ErrorIs(t, err, tt.expectedErr)

				return
			}

			require.NoError(t, err)
			assert.False(t, math.IsNaN(effectivePrice), "effectivePrice should not be NaN")
			assert.False(t, math.IsInf(effectivePrice, 0), "effectivePrice should not be Inf")
			assert.False(t, math.IsNaN(residualShift), "residualShift should not be NaN")
			assert.False(t, math.IsInf(residualShift, 0), "residualShift should not be Inf")

			if tt.expectHigherPrice {
				assert.Greater(t, effectivePrice, tt.basePrice)
				assert.Greater(t, residualShift, 0.0)
			}
			if tt.expectLowerPrice {
				assert.Less(t, effectivePrice, tt.basePrice)
				assert.Less(t, residualShift, 0.0)
			}

			expectedEffective := tt.basePrice + tt.expectedTempImpact + tt.expectedPermImpact
			assert.InDelta(t, expectedEffective, effectivePrice, 1e-6)
			assert.InDelta(t, tt.expectedPermImpact, residualShift, 1e-6)
		})
	}
}

func TestImpactScalingWithOrderSize(t *testing.T) {
	depth := &tradewind.Depth{
		Asks: []tradewind.Level{
			{Price: 100.0, Quantity: 10.0},
			{Price: 101.0, Quantity: 20.0},
		},
	}

	basePrice := 100.0

	effPriceSmall, shiftSmall, errSmall := tradewind.ApplyImpact(basePrice, 1.0, tradewind.SideBuy, depth)
	require.NoError(t, errSmall)

	effPriceLarge, shiftLarge, errLarge := tradewind.ApplyImpact(basePrice, 10.0, tradewind.SideBuy, depth)
	require.NoError(t, errLarge)

	assert.Greater(t, effPriceLarge, effPriceSmall, "Larger order size should have greater market impact price")
	assert.Greater(t, shiftLarge, shiftSmall, "Larger order size should produce greater permanent residual shift")
}

func TestConsecutiveExecutionsPermanentShift(t *testing.T) {
	depth := &tradewind.Depth{
		Asks: []tradewind.Level{
			{Price: 100.0, Quantity: 10.0},
			{Price: 101.0, Quantity: 30.0},
		},
	}

	basePrice := 100.0

	effPrice1, shift1, err1 := tradewind.ApplyImpact(basePrice, 5.0, tradewind.SideBuy, depth)
	require.NoError(t, err1)
	assert.Greater(t, shift1, 0.0)

	// Second execution starts from shifted base price
	shiftedBasePrice := basePrice + shift1
	effPrice2, shift2, err2 := tradewind.ApplyImpact(shiftedBasePrice, 5.0, tradewind.SideBuy, depth)
	require.NoError(t, err2)

	assert.Greater(t, effPrice2, effPrice1, "Second execution with permanent shift should result in higher effective price")
	assert.InDelta(t, shift1, shift2, 1e-6, "Shift for identical order size and depth should be consistent")
}

func TestEdgeCases_ZeroDepthAndUnknownSide(t *testing.T) {
	depthWithZeroTop := &tradewind.Depth{
		Asks: []tradewind.Level{
			{Price: 100.0, Quantity: 0.0},
			{Price: 101.0, Quantity: 10.0},
		},
	}

	effPrice, shift, err := tradewind.ApplyImpact(100.0, 5.0, tradewind.SideBuy, depthWithZeroTop)
	require.NoError(t, err)
	assert.False(t, math.IsNaN(effPrice))
	assert.False(t, math.IsNaN(shift))

	// An unknown side is an error, never a silent default to buy.
	_, _, errUnknown := tradewind.ApplyImpact(100.0, 5.0, tradewind.Side("UNKNOWN"), depthWithZeroTop)
	require.ErrorIs(t, errUnknown, tradewind.ErrInvalidSide)

	// No asks for a buy: only the ask side counts, so the impact is
	// zero instead of pricing off the bids.
	depthOnlyBids := &tradewind.Depth{
		Bids: []tradewind.Level{
			{Price: 99.0, Quantity: 10.0},
		},
	}
	effPriceEmpty, shiftEmpty, errEmpty := tradewind.ApplyImpact(100.0, 5.0, tradewind.SideBuy, depthOnlyBids)
	require.NoError(t, errEmpty)
	assert.Equal(t, 100.0, effPriceEmpty)
	assert.Equal(t, 0.0, shiftEmpty)
}
