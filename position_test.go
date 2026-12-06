package papertrade_test

import (
	"testing"

	"github.com/alibaqbani/papertrade"
	"github.com/stretchr/testify/assert"
)

func TestPosition_UpdatePnL(t *testing.T) {
	t.Run("Long position with fee deductions", func(t *testing.T) {
		// Entry: 10 qty @ $100 = $1000 notional
		// FeeRate: 0.001 (0.1%)
		// EntryFee: $1.00
		// Current price: $110 -> Gross PnL = ($110 - $100) * 10 = $100
		// Estimated Exit Fee = ($110 * 10) * 0.001 = $1.10
		// Net Unrealized PnL = $100 - ($1.00 + $1.10) = $97.90
		// PnL Pct = ($97.90 / $1000) * 100 = 9.79%
		p := &papertrade.Position{
			Side:       papertrade.PositionSideLong,
			EntryPrice: 100,
			Quantity:   10,
			Notional:   1000,
			FeeRate:    0.001,
			EntryFee:   1.0,
		}
		p.UpdatePnL(110)
		assert.Equal(t, 110.0, p.CurrentPrice)
		assert.Equal(t, 100.0, p.GrossPnL)
		assert.InDelta(t, 97.90, p.UnrealizedPnL, 0.0001)
		assert.InDelta(t, 9.79, p.UnrealizedPnLPct, 0.0001)
	})

	t.Run("Short position with fee deductions", func(t *testing.T) {
		// Entry: 10 qty @ $100 = $1000 notional
		// FeeRate: 0.001 (0.1%)
		// EntryFee: $1.00
		// Current price: $90 -> Gross PnL = ($100 - $90) * 10 = $100
		// Estimated Exit Fee = ($90 * 10) * 0.001 = $0.90
		// Net Unrealized PnL = $100 - ($1.00 + $0.90) = $98.10
		// PnL Pct = ($98.10 / $1000) * 100 = 9.81%
		p := &papertrade.Position{
			Side:       papertrade.PositionSideShort,
			EntryPrice: 100,
			Quantity:   10,
			Notional:   1000,
			FeeRate:    0.001,
			EntryFee:   1.0,
		}
		p.UpdatePnL(90)
		assert.Equal(t, 90.0, p.CurrentPrice)
		assert.Equal(t, 100.0, p.GrossPnL)
		assert.InDelta(t, 98.10, p.UnrealizedPnL, 0.0001)
		assert.InDelta(t, 9.81, p.UnrealizedPnLPct, 0.0001)
	})

	t.Run("Short position - Acceptance Criteria example", func(t *testing.T) {
		// 100 quote-unit SHORT position (e.g. BTCUSDT) with entry price 77,426.163 and current price 77,475.000
		notional := 100.0
		entryPrice := 77426.163
		currentPrice := 77475.000
		quantity := notional / entryPrice

		p := &papertrade.Position{
			Side:       papertrade.PositionSideShort,
			EntryPrice: entryPrice,
			Quantity:   quantity,
			Notional:   notional,
			Size:       quantity,
		}
		p.UpdatePnL(currentPrice)
		assert.InDelta(t, -0.06307, p.UnrealizedPnL, 0.0001)
		assert.InDelta(t, -0.06307, p.UnrealizedPnLPct, 0.0001)
	})

	t.Run("Fallback to Size if Quantity is 0", func(t *testing.T) {
		p := &papertrade.Position{
			Side:       papertrade.PositionSideLong,
			EntryPrice: 100,
			Size:       5,
		}
		p.UpdatePnL(120)
		assert.Equal(t, 5.0, p.Quantity)
		assert.Equal(t, 5.0, p.Size)
		assert.Equal(t, 100.0, p.UnrealizedPnL)
		assert.Equal(t, 20.0, p.UnrealizedPnLPct)
	})

	t.Run("Zero entry price", func(t *testing.T) {
		p := &papertrade.Position{EntryPrice: 0}
		assert.Equal(t, 0.0, p.CalculatePnLPct())
	})
}

func TestPosition_CalculateBreakevenStop(t *testing.T) {
	tests := []struct {
		name       string
		side       papertrade.PositionSide
		entryPrice float64
		makerFee   float64
		takerFee   float64
		slippage   float64
		expected   float64
	}{
		{
			name:       "Long side standard fees and slippage",
			side:       papertrade.PositionSideLong,
			entryPrice: 100.0,
			makerFee:   0.0002, // 0.02%
			takerFee:   0.0005, // 0.05%
			slippage:   0.0010, // 0.10%
			expected:   100.17, // 100 * (1 + 0.0017)
		},
		{
			name:       "Short side standard fees and slippage",
			side:       papertrade.PositionSideShort,
			entryPrice: 100.0,
			makerFee:   0.0002,
			takerFee:   0.0005,
			slippage:   0.0010,
			expected:   99.83, // 100 * (1 - 0.0017)
		},
		{
			name:       "Long side zero slippage",
			side:       papertrade.PositionSideLong,
			entryPrice: 50000.0,
			makerFee:   0.0002,
			takerFee:   0.0005,
			slippage:   0.0,
			expected:   50035.0, // 50000 * 1.0007
		},
		{
			name:       "Short side zero slippage",
			side:       papertrade.PositionSideShort,
			entryPrice: 50000.0,
			makerFee:   0.0002,
			takerFee:   0.0005,
			slippage:   0.0,
			expected:   49965.0, // 50000 * 0.9993
		},
		{
			name:       "Long side asymmetric fee structure",
			side:       papertrade.PositionSideLong,
			entryPrice: 1000.0,
			makerFee:   0.001,
			takerFee:   0.003,
			slippage:   0.002,
			expected:   1006.0, // 1000 * 1.006
		},
		{
			name:       "Short side asymmetric fee structure",
			side:       papertrade.PositionSideShort,
			entryPrice: 1000.0,
			makerFee:   0.001,
			takerFee:   0.003,
			slippage:   0.002,
			expected:   994.0, // 1000 * 0.994
		},
		{
			name:       "Zero fees and zero slippage",
			side:       papertrade.PositionSideLong,
			entryPrice: 200.0,
			makerFee:   0.0,
			takerFee:   0.0,
			slippage:   0.0,
			expected:   200.0,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			p := &papertrade.Position{
				Side:       tt.side,
				EntryPrice: tt.entryPrice,
			}
			got := p.CalculateBreakevenStop(tt.makerFee, tt.takerFee, tt.slippage)
			assert.InDelta(t, tt.expected, got, 1e-6)
		})
	}
}

func TestPosition_UpdateExtremes(t *testing.T) {
	t.Run("Initializes extremes with entry price if set", func(t *testing.T) {
		p := &papertrade.Position{
			EntryPrice: 100.0,
		}
		p.UpdateExtremes(105.0)
		assert.Equal(t, 105.0, p.HighestPrice)
		assert.Equal(t, 100.0, p.LowestPrice)
	})

	t.Run("Initializes extremes with current price if entry price is zero", func(t *testing.T) {
		p := &papertrade.Position{
			EntryPrice: 0.0,
		}
		p.UpdateExtremes(50.0)
		assert.Equal(t, 50.0, p.HighestPrice)
		assert.Equal(t, 50.0, p.LowestPrice)
	})

	t.Run("Tracks lifetime high and low prices over sequential ticks", func(t *testing.T) {
		p := &papertrade.Position{
			EntryPrice: 100.0,
		}
		// Tick 1: 105
		p.UpdatePnL(105.0)
		assert.Equal(t, 105.0, p.HighestPrice)
		assert.Equal(t, 100.0, p.LowestPrice)

		// Tick 2: 110 (new high)
		p.UpdatePnL(110.0)
		assert.Equal(t, 110.0, p.HighestPrice)
		assert.Equal(t, 100.0, p.LowestPrice)

		// Tick 3: 95 (new low)
		p.UpdatePnL(95.0)
		assert.Equal(t, 110.0, p.HighestPrice)
		assert.Equal(t, 95.0, p.LowestPrice)

		// Tick 4: 102 (between low and high)
		p.UpdatePnL(102.0)
		assert.Equal(t, 110.0, p.HighestPrice)
		assert.Equal(t, 95.0, p.LowestPrice)
	})

	t.Run("Ignores non-positive price updates", func(t *testing.T) {
		p := &papertrade.Position{
			EntryPrice: 100.0,
		}
		p.UpdateExtremes(0.0)
		assert.Equal(t, 0.0, p.HighestPrice)
		assert.Equal(t, 0.0, p.LowestPrice)

		p.UpdateExtremes(-10.0)
		assert.Equal(t, 0.0, p.HighestPrice)
		assert.Equal(t, 0.0, p.LowestPrice)
	})
}
