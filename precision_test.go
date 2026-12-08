package tradewind

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestRoundAndTruncatePrice(t *testing.T) {
	tests := []struct {
		name             string
		price            float64
		tickSize         float64
		expectedRound    float64
		expectedTruncate float64
		expectedErr      error
	}{
		{
			name:             "Standard 2 decimal places",
			price:            100.126,
			tickSize:         0.01,
			expectedRound:    100.13,
			expectedTruncate: 100.12,
			expectedErr:      nil,
		},
		{
			name:             "Tick size 0.05",
			price:            100.13,
			tickSize:         0.05,
			expectedRound:    100.15,
			expectedTruncate: 100.10,
			expectedErr:      nil,
		},
		{
			name:             "Tick size 0.25",
			price:            10.60,
			tickSize:         0.25,
			expectedRound:    10.50,
			expectedTruncate: 10.50,
			expectedErr:      nil,
		},
		{
			name:             "Tick size 5.0",
			price:            103.0,
			tickSize:         5.0,
			expectedRound:    105.0,
			expectedTruncate: 100.0,
			expectedErr:      nil,
		},
		{
			name:             "Very small decimal (1e-8)",
			price:            0.000012345678,
			tickSize:         0.00000001,
			expectedRound:    0.00001235,
			expectedTruncate: 0.00001234,
			expectedErr:      nil,
		},
		{
			name:             "Tick finer than 1e-8 (1e-9)",
			price:            0.0000000015,
			tickSize:         0.000000001,
			expectedRound:    0.000000002,
			expectedTruncate: 0.000000001,
			expectedErr:      nil,
		},
		{
			name:             "Large number",
			price:            123456789.128,
			tickSize:         0.01,
			expectedRound:    123456789.13,
			expectedTruncate: 123456789.12,
			expectedErr:      nil,
		},
		{
			name:             "Invalid tick size zero",
			price:            100.0,
			tickSize:         0,
			expectedRound:    0,
			expectedTruncate: 0,
			expectedErr:      ErrInvalidTickSize,
		},
		{
			name:             "Invalid tick size negative",
			price:            100.0,
			tickSize:         -0.01,
			expectedRound:    0,
			expectedTruncate: 0,
			expectedErr:      ErrInvalidTickSize,
		},
		{
			name:             "Non-positive price",
			price:            0,
			tickSize:         0.01,
			expectedRound:    0,
			expectedTruncate: 0,
			expectedErr:      ErrPricePositive,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rPrice, rErr := RoundPrice(tt.price, tt.tickSize)
			tPrice, tErr := TruncatePrice(tt.price, tt.tickSize)

			if tt.expectedErr != nil {
				if tt.expectedErr == ErrInvalidTickSize {
					assert.Equal(t, ErrInvalidTickSize, rErr)
					assert.Equal(t, ErrInvalidTickSize, tErr)
				} else {
					assert.Error(t, rErr)
					assert.Error(t, tErr)
				}
			} else {
				require.NoError(t, rErr)
				require.NoError(t, tErr)
				assert.InEpsilon(t, tt.expectedRound, rPrice, 1e-9)
				assert.InEpsilon(t, tt.expectedTruncate, tPrice, 1e-9)
			}
		})
	}
}

func TestRoundAndTruncateQuantity(t *testing.T) {
	tests := []struct {
		name             string
		qty              float64
		stepSize         float64
		expectedRound    float64
		expectedTruncate float64
		expectedErr      error
	}{
		{
			name:             "Standard 3 decimal places",
			qty:              1.23456,
			stepSize:         0.001,
			expectedRound:    1.235,
			expectedTruncate: 1.234,
			expectedErr:      nil,
		},
		{
			name:             "Lot size 0.05",
			qty:              10.13,
			stepSize:         0.05,
			expectedRound:    10.15,
			expectedTruncate: 10.10,
			expectedErr:      nil,
		},
		{
			name:             "Lot size 1.0",
			qty:              10.9,
			stepSize:         1.0,
			expectedRound:    11.0,
			expectedTruncate: 10.0,
			expectedErr:      nil,
		},
		{
			name:             "Very small decimal (1e-8)",
			qty:              0.000012345678,
			stepSize:         0.00000001,
			expectedRound:    0.00001235,
			expectedTruncate: 0.00001234,
			expectedErr:      nil,
		},
		{
			name:             "Step finer than 1e-8 (1e-9)",
			qty:              0.0000000015,
			stepSize:         0.000000001,
			expectedRound:    0.000000002,
			expectedTruncate: 0.000000001,
			expectedErr:      nil,
		},
		{
			name:             "Large number",
			qty:              987654321.9876,
			stepSize:         0.01,
			expectedRound:    987654321.99,
			expectedTruncate: 987654321.98,
			expectedErr:      nil,
		},
		{
			name:             "Invalid step size zero",
			qty:              1.0,
			stepSize:         0,
			expectedRound:    0,
			expectedTruncate: 0,
			expectedErr:      ErrInvalidLotSize,
		},
		{
			name:             "Invalid step size negative",
			qty:              1.0,
			stepSize:         -0.01,
			expectedRound:    0,
			expectedTruncate: 0,
			expectedErr:      ErrInvalidLotSize,
		},
		{
			name:             "Non-positive quantity",
			qty:              -1.0,
			stepSize:         0.01,
			expectedRound:    0,
			expectedTruncate: 0,
			expectedErr:      ErrQuantityPositive,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rQty, rErr := RoundQuantity(tt.qty, tt.stepSize)
			tQty, tErr := TruncateQuantity(tt.qty, tt.stepSize)

			if tt.expectedErr != nil {
				if tt.expectedErr == ErrInvalidLotSize {
					assert.Equal(t, ErrInvalidLotSize, rErr)
					assert.Equal(t, ErrInvalidLotSize, tErr)
				} else {
					assert.Error(t, rErr)
					assert.Error(t, tErr)
				}
			} else {
				require.NoError(t, rErr)
				require.NoError(t, tErr)
				assert.InEpsilon(t, tt.expectedRound, rQty, 1e-9)
				assert.InEpsilon(t, tt.expectedTruncate, tQty, 1e-9)
			}
		})
	}
}

func TestValidationHelpers(t *testing.T) {
	t.Run("ValidatePrice", func(t *testing.T) {
		assert.NoError(t, ValidatePrice(100.01, 0.01))
		assert.ErrorIs(t, ValidatePrice(100.015, 0.01), ErrPriceMisaligned)
		assert.ErrorIs(t, ValidatePrice(100.0, 0), ErrInvalidTickSize)
		assert.Error(t, ValidatePrice(-10.0, 0.01))
		// A 1e-9 tick rounds and validates at its own scale.
		assert.NoError(t, ValidatePrice(0.000000002, 0.000000001))
		assert.ErrorIs(t, ValidatePrice(0.0000000015, 0.000000001), ErrPriceMisaligned)
	})

	t.Run("ValidateQuantity", func(t *testing.T) {
		assert.NoError(t, ValidateQuantity(1.23, 0.01))
		assert.ErrorIs(t, ValidateQuantity(1.234, 0.01), ErrQuantityMisaligned)
		assert.ErrorIs(t, ValidateQuantity(1.0, 0), ErrInvalidLotSize)
		assert.ErrorIs(t, ValidateQuantity(-1.0, 0.01), ErrQuantityPositive)
		assert.NoError(t, ValidateQuantity(0.000000002, 0.000000001))
		assert.ErrorIs(t, ValidateQuantity(0.0000000015, 0.000000001), ErrQuantityMisaligned)
	})

	t.Run("ValidateNotional", func(t *testing.T) {
		assert.NoError(t, ValidateNotional(100.0, 0.1, 10.0))                      // 10.0 >= 10.0
		assert.NoError(t, ValidateNotional(100.0, 0.1, 5.0))                       // 10.0 >= 5.0
		assert.NoError(t, ValidateNotional(100.0, 0.1, 0))                         // no min notional
		assert.ErrorIs(t, ValidateNotional(100.0, 0.01, 5.0), ErrMinNotionalUnmet) // 1.0 < 5.0
	})
}

func TestPrecisionValidator_FormatOrder(t *testing.T) {
	pv := NewPrecisionValidator()
	rules := MarketRules{
		Symbol:      "BTCUSDT",
		TickSize:    0.01,
		StepSize:    0.001,
		MinNotional: 10.0,
		MinQty:      0.001,
		MaxQty:      1000.0,
	}

	t.Run("Nil order", func(t *testing.T) {
		_, err := pv.FormatOrder(nil, rules)
		assert.ErrorIs(t, err, ErrNilOrder)
	})

	t.Run("Invalid tick size in rules", func(t *testing.T) {
		badRules := rules
		badRules.TickSize = 0
		order := &Order{Price: 100.0, Quantity: 1.0}
		_, err := pv.FormatOrder(order, badRules)
		assert.ErrorIs(t, err, ErrInvalidTickSize)
	})

	t.Run("Invalid step size in rules", func(t *testing.T) {
		badRules := rules
		badRules.StepSize = -0.01
		order := &Order{Price: 100.0, Quantity: 1.0}
		_, err := pv.FormatOrder(order, badRules)
		assert.ErrorIs(t, err, ErrInvalidLotSize)
	})

	t.Run("Successful format and truncation", func(t *testing.T) {
		order := &Order{
			Symbol:   "BTCUSDT",
			Price:    50000.128,
			Quantity: 0.12345,
		}

		formatted, err := pv.FormatOrder(order, rules)
		require.NoError(t, err)
		assert.InEpsilon(t, 50000.13, formatted.Price, 1e-9)
		assert.InEpsilon(t, 0.123, formatted.Quantity, 1e-9) // Truncated to step 0.001
	})

	t.Run("Min notional unmet error", func(t *testing.T) {
		order := &Order{
			Symbol:   "BTCUSDT",
			Price:    100.0,
			Quantity: 0.05, // Notional = 5.0 < MinNotional 10.0
		}

		_, err := pv.FormatOrder(order, rules)
		assert.ErrorIs(t, err, ErrMinNotionalUnmet)
	})

	t.Run("Min quantity unmet error", func(t *testing.T) {
		strictRules := rules
		strictRules.MinQty = 1.0

		order := &Order{
			Symbol:   "BTCUSDT",
			Price:    50000.0,
			Quantity: 0.5,
		}

		_, err := pv.FormatOrder(order, strictRules)
		assert.ErrorIs(t, err, ErrInvalidLotSize)
	})

	t.Run("Max quantity exceeded error", func(t *testing.T) {
		strictRules := rules
		strictRules.MaxQty = 10.0

		order := &Order{
			Symbol:   "BTCUSDT",
			Price:    50000.0,
			Quantity: 15.0,
		}

		_, err := pv.FormatOrder(order, strictRules)
		assert.ErrorIs(t, err, ErrInvalidLotSize)
	})

	t.Run("Quantity truncated to zero error", func(t *testing.T) {
		order := &Order{
			Symbol:   "BTCUSDT",
			Price:    50000.0,
			Quantity: 0.0001, // Step size 0.001 -> truncated 0
		}

		_, err := pv.FormatOrder(order, rules)
		assert.ErrorIs(t, err, ErrQuantityPositive)
	})
}

func TestPrecisionValidator_ValidateOrder(t *testing.T) {
	pv := NewPrecisionValidator()
	rules := MarketRules{
		Symbol:      "ETHUSDT",
		TickSize:    0.01,
		StepSize:    0.01,
		MinNotional: 5.0,
	}

	t.Run("Nil order", func(t *testing.T) {
		assert.ErrorIs(t, pv.ValidateOrder(nil, rules), ErrNilOrder)
	})

	t.Run("Valid order", func(t *testing.T) {
		order := &Order{
			Symbol:   "ETHUSDT",
			Price:    3000.50,
			Quantity: 0.10,
		}
		assert.NoError(t, pv.ValidateOrder(order, rules))
	})

	t.Run("Invalid price alignment", func(t *testing.T) {
		order := &Order{
			Symbol:   "ETHUSDT",
			Price:    3000.505,
			Quantity: 0.10,
		}
		assert.ErrorIs(t, pv.ValidateOrder(order, rules), ErrPriceMisaligned)
	})

	t.Run("Invalid quantity alignment", func(t *testing.T) {
		order := &Order{
			Symbol:   "ETHUSDT",
			Price:    3000.50,
			Quantity: 0.105,
		}
		assert.ErrorIs(t, pv.ValidateOrder(order, rules), ErrQuantityMisaligned)
	})

	t.Run("Min notional fail", func(t *testing.T) {
		order := &Order{
			Symbol:   "ETHUSDT",
			Price:    10.0,
			Quantity: 0.10, // Notional = 1.0 < 5.0
		}
		assert.ErrorIs(t, pv.ValidateOrder(order, rules), ErrMinNotionalUnmet)
	})
}

func TestPrecisionValidator_ProcessOrderAndRulesStore(t *testing.T) {
	rule1 := MarketRules{
		Symbol:      "BTC/USDT",
		TickSize:    0.1,
		StepSize:    0.01,
		MinNotional: 10.0,
	}

	pv := NewPrecisionValidator(rule1)

	r, ok := pv.Rule("BTC/USDT")
	assert.True(t, ok)
	assert.Equal(t, rule1, r)

	// Test Rule with canonical match
	rCan, okCan := pv.Rule("BTCUSDT")
	assert.True(t, okCan)
	assert.Equal(t, rule1, rCan)

	// Every spelling normalises to the same rule.
	rDash, okDash := pv.Rule("btc-usdt")
	assert.True(t, okDash)
	assert.Equal(t, rule1, rDash)

	_, ok = pv.Rule("ETHUSDT")
	assert.False(t, ok)

	rule2 := MarketRules{
		Symbol:      "ETH_USDT",
		TickSize:    0.01,
		StepSize:    0.1,
		MinNotional: 5.0,
	}
	require.NoError(t, pv.SetRule(rule2))

	r2, ok := pv.Rule("ETH_USDT")
	assert.True(t, ok)
	assert.Equal(t, rule2, r2)

	r2Can, ok := pv.Rule("ETHUSDT")
	assert.True(t, ok)
	assert.Equal(t, rule2, r2Can)

	// A different spelling of a held symbol collides instead of overwriting.
	colliding := MarketRules{
		Symbol:      "ETHUSDT",
		TickSize:    0.02,
		StepSize:    0.2,
		MinNotional: 5.0,
	}
	assert.ErrorIs(t, pv.SetRule(colliding), ErrRuleCollision)
	unchanged, ok := pv.Rule("ETHUSDT")
	assert.True(t, ok)
	assert.Equal(t, rule2, unchanged)

	// Re-registering the same spelling replaces the rule.
	updated := rule2
	updated.TickSize = 0.02
	require.NoError(t, pv.SetRule(updated))
	rUpdated, ok := pv.Rule("ETHUSDT")
	assert.True(t, ok)
	assert.Equal(t, 0.02, rUpdated.TickSize)

	order := &Order{
		Symbol:   "BTCUSDT",
		Price:    50000.12,
		Quantity: 0.123,
	}
	processed, err := pv.ProcessOrder(order)
	require.NoError(t, err)
	assert.InEpsilon(t, 50000.1, processed.Price, 1e-9)
	assert.InEpsilon(t, 0.12, processed.Quantity, 1e-9)

	_, err = pv.ProcessOrder(nil)
	assert.ErrorIs(t, err, ErrNilOrder)

	orderMissing := &Order{
		Symbol:   "XRPUSDT",
		Price:    1.0,
		Quantity: 100.0,
	}
	_, err = pv.ProcessOrder(orderMissing)
	assert.ErrorIs(t, err, ErrMissingRules)
}

func TestGetDecimalPlaces(t *testing.T) {
	assert.Equal(t, 0, getDecimalPlaces(0))
	assert.Equal(t, 0, getDecimalPlaces(-1))
	assert.Equal(t, 0, getDecimalPlaces(1.0))
	assert.Equal(t, 0, getDecimalPlaces(10))
	assert.Equal(t, 2, getDecimalPlaces(0.01))
	assert.Equal(t, 2, getDecimalPlaces(0.05))
	assert.Equal(t, 8, getDecimalPlaces(0.00000001))
}

// TestLotClamping_BTC_ETH_XRP uses Binance's lot table as fixtures:
// BTC tick 0.1/step 0.0001, ETH 0.01/0.001, XRP 0.0001/1.0, min notional 5.0.
func TestLotClamping_BTC_ETH_XRP(t *testing.T) {
	pv := NewPrecisionValidator(
		MarketRules{Symbol: "BTCUSDT", TickSize: 0.1, StepSize: 0.0001, MinNotional: 5.0},
		MarketRules{Symbol: "ETHUSDT", TickSize: 0.01, StepSize: 0.001, MinNotional: 5.0},
		MarketRules{Symbol: "XRPUSDT", TickSize: 0.0001, StepSize: 1.0, MinNotional: 5.0},
	)

	t.Run("BTC lot clamping and price rounding", func(t *testing.T) {
		order := &Order{
			Symbol:   "BTCUSDT",
			Price:    78088.932849,
			Quantity: 0.0012805928345734146,
		}

		formatted, err := pv.ProcessOrder(order)
		require.NoError(t, err)
		assert.Equal(t, 78088.9, formatted.Price)
		assert.Equal(t, 0.0012, formatted.Quantity)
		assert.GreaterOrEqual(t, formatted.Price*formatted.Quantity, 5.0)
	})

	t.Run("ETH lot clamping and price rounding", func(t *testing.T) {
		order := &Order{
			Symbol:   "ETHUSDT",
			Price:    2500.1264,
			Quantity: 1.234567,
		}

		formatted, err := pv.ProcessOrder(order)
		require.NoError(t, err)
		assert.Equal(t, 2500.13, formatted.Price)
		assert.Equal(t, 1.234, formatted.Quantity)
		assert.GreaterOrEqual(t, formatted.Price*formatted.Quantity, 5.0)
	})

	t.Run("XRP lot clamping and price rounding", func(t *testing.T) {
		order := &Order{
			Symbol:   "XRPUSDT",
			Price:    0.543210,
			Quantity: 71.64848622153038,
		}

		formatted, err := pv.ProcessOrder(order)
		require.NoError(t, err)
		assert.Equal(t, 0.5432, formatted.Price)
		assert.Equal(t, 71.0, formatted.Quantity)
		assert.GreaterOrEqual(t, formatted.Price*formatted.Quantity, 5.0)
	})

	t.Run("XRP MinNotional rejection", func(t *testing.T) {
		order := &Order{
			Symbol:   "XRPUSDT",
			Price:    0.543210,
			Quantity: 2.5, // 2.5 clamped to 2.0 * 0.5432 = 1.0864 < 5.0
		}

		_, err := pv.ProcessOrder(order)
		assert.ErrorIs(t, err, ErrMinNotionalUnmet)
	})

	t.Run("Zero orders emit with > 8 decimal places", func(t *testing.T) {
		testOrders := []*Order{
			{Symbol: "BTCUSDT", Price: 78088.932849123456, Quantity: 0.0012805928345734146},
			{Symbol: "ETHUSDT", Price: 2500.126412345, Quantity: 1.234567890123},
			{Symbol: "XRPUSDT", Price: 0.543210987, Quantity: 71.64848622153038},
		}

		for _, o := range testOrders {
			formatted, err := pv.ProcessOrder(o)
			require.NoError(t, err)
			assert.LessOrEqual(t, getDecimalPlaces(formatted.Price), 8)
			assert.LessOrEqual(t, getDecimalPlaces(formatted.Quantity), 8)
		}
	})
}
