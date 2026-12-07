package tradewind_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createTestDepth(symbol string, bestBid, bestAsk float64) *tradewind.Depth {
	return &tradewind.Depth{
		Symbol: symbol,
		Bids: []tradewind.Level{
			{Price: bestBid, Quantity: 10.0},
			{Price: bestBid - 1.0, Quantity: 20.0},
		},
		Asks: []tradewind.Level{
			{Price: bestAsk, Quantity: 10.0},
			{Price: bestAsk + 1.0, Quantity: 20.0},
		},
		Timestamp: time.Now(),
	}
}

func TestPaperMatchingEngine_MarketOrderExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &tradewind.PaperEngineConfig{
		MakerFeeRate: 0.0002, // 0.02%
		TakerFeeRate: 0.0005, // 0.05%
		LatencyConfig: tradewind.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	}

	engine := tradewind.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	err := engine.ApplyDepth(depth)
	require.NoError(t, err)

	var receivedFills []tradewind.EngineFillEvent
	var fillMu sync.Mutex

	engine.OnFill(func(event *tradewind.EngineFillEvent) {
		if event == nil {
			return
		}
		fillMu.Lock()
		receivedFills = append(receivedFills, *event)
		fillMu.Unlock()
	})

	order := &tradewind.Order{
		ID:        "mkt-1",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeMarket,
		Quantity:  2.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	}

	executed, err := engine.ExecuteOrderDirect(ctx, order)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusFilled, executed.Status)
	assert.Equal(t, 2.0, executed.FilledQty)
	assert.True(t, executed.AvgFillPrice >= 50100.0) // 50100 + Almgren-Chriss impact

	fillMu.Lock()
	require.Len(t, receivedFills, 1)
	fillEvent := receivedFills[0]
	fillMu.Unlock()

	assert.Equal(t, "mkt-1", fillEvent.OrderID)
	assert.Equal(t, "user-1", fillEvent.UserID)
	assert.Equal(t, tradewind.FeeTypeTaker, fillEvent.FeeType)
	assert.Equal(t, 0.0005, fillEvent.FeeRate)
	expectedFee := 2.0 * fillEvent.Price * 0.0005
	assert.InDelta(t, expectedFee, fillEvent.Fee, 1e-6)
}

func TestPaperMatchingEngine_MarketOrderPartialFillCancelsRemainder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &tradewind.PaperEngineConfig{
		MakerFeeRate: 0.0002,
		TakerFeeRate: 0.0005,
		LatencyConfig: tradewind.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	}

	engine := tradewind.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	// The test book holds 30 units on each side.
	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	err := engine.ApplyDepth(depth)
	require.NoError(t, err)

	var receivedFills []tradewind.EngineFillEvent
	var fillMu sync.Mutex
	engine.OnFill(func(event *tradewind.EngineFillEvent) {
		if event == nil {
			return
		}
		fillMu.Lock()
		receivedFills = append(receivedFills, *event)
		fillMu.Unlock()
	})

	// A buy for 40 units fills the 30 available and cancels the
	// remaining 10: a market order does not rest on the book, so the
	// order reaches a terminal state instead of staying partially filled.
	order := &tradewind.Order{
		ID:        "mkt-partial-1",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeMarket,
		Quantity:  40.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	}

	executed, err := engine.ExecuteOrderDirect(ctx, order)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusCancelled, executed.Status)
	assert.Equal(t, 30.0, executed.FilledQty)
	assert.True(t, executed.AvgFillPrice >= 50100.0)

	fillMu.Lock()
	require.Len(t, receivedFills, 1)
	fillEvent := receivedFills[0]
	fillMu.Unlock()

	assert.Equal(t, "mkt-partial-1", fillEvent.OrderID)
	assert.False(t, fillEvent.IsFull)
	assert.Equal(t, 30.0, fillEvent.FilledQty)
}
