package papertrade_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alibaqbani/papertrade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func createTestDepth(symbol string, bestBid, bestAsk float64) *papertrade.Depth {
	return &papertrade.Depth{
		Symbol: symbol,
		Bids: []papertrade.Level{
			{Price: bestBid, Quantity: 10.0},
			{Price: bestBid - 1.0, Quantity: 20.0},
		},
		Asks: []papertrade.Level{
			{Price: bestAsk, Quantity: 10.0},
			{Price: bestAsk + 1.0, Quantity: 20.0},
		},
		Timestamp: time.Now(),
	}
}

func TestPaperMatchingEngine_MarketOrderExecution(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &papertrade.PaperEngineConfig{
		MakerFeeRate: 0.0002, // 0.02%
		TakerFeeRate: 0.0005, // 0.05%
		LatencyConfig: papertrade.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	}

	engine := papertrade.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	err := engine.ApplyDepth(depth)
	require.NoError(t, err)

	var receivedFills []papertrade.EngineFillEvent
	var fillMu sync.Mutex

	engine.OnFill(func(event *papertrade.EngineFillEvent) {
		if event == nil {
			return
		}
		fillMu.Lock()
		receivedFills = append(receivedFills, *event)
		fillMu.Unlock()
	})

	order := &papertrade.Order{
		ID:        "mkt-1",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      papertrade.SideBuy,
		Type:      papertrade.OrderTypeMarket,
		Quantity:  2.0,
		Status:    papertrade.OrderStatusNew,
		CreatedAt: time.Now(),
	}

	executed, err := engine.ExecuteOrderDirect(ctx, order)
	require.NoError(t, err)
	assert.Equal(t, papertrade.OrderStatusFilled, executed.Status)
	assert.Equal(t, 2.0, executed.FilledQty)
	assert.True(t, executed.AvgFillPrice >= 50100.0) // 50100 + Almgren-Chriss impact

	fillMu.Lock()
	require.Len(t, receivedFills, 1)
	fillEvent := receivedFills[0]
	fillMu.Unlock()

	assert.Equal(t, "mkt-1", fillEvent.OrderID)
	assert.Equal(t, "user-1", fillEvent.UserID)
	assert.Equal(t, papertrade.FeeTypeTaker, fillEvent.FeeType)
	assert.Equal(t, 0.0005, fillEvent.FeeRate)
	expectedFee := 2.0 * fillEvent.Price * 0.0005
	assert.InDelta(t, expectedFee, fillEvent.Fee, 1e-6)
}

func TestPaperMatchingEngine_LimitOrderQueuePlacementAndTradeMatching(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &papertrade.PaperEngineConfig{
		MakerFeeRate: 0.0002,
		TakerFeeRate: 0.0005,
		LatencyConfig: papertrade.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	}

	engine := papertrade.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 49900.0, 50100.0)
	err := engine.ApplyDepth(depth)
	require.NoError(t, err)

	fillChan := make(chan papertrade.EngineFillEvent, 10)
	engine.OnFill(func(event *papertrade.EngineFillEvent) {
		if event != nil {
			fillChan <- *event
		}
	})

	// Passive Buy Limit order at 49800 (below best ask, does not cross)
	order := &papertrade.Order{
		ID:        "limit-1",
		UserID:    "user-2",
		Symbol:    "BTCUSDT",
		Side:      papertrade.SideBuy,
		Type:      papertrade.OrderTypeLimit,
		Price:     49800.0,
		Quantity:  1.5,
		Status:    papertrade.OrderStatusNew,
		CreatedAt: time.Now(),
	}

	executed, err := engine.ExecuteOrderDirect(ctx, order)
	require.NoError(t, err)
	assert.Equal(t, papertrade.OrderStatusNew, executed.Status)
	assert.Equal(t, 0.0, executed.FilledQty)

	// Simulate incoming market trade at 49800 for 2.0 quantity
	trade := &papertrade.Trade{
		Symbol:    "BTCUSDT",
		Price:     49800.0,
		Quantity:  2.0,
		Side:      papertrade.SideSell,
		Timestamp: time.Now(),
	}

	err = engine.ApplyTrade(trade)
	require.NoError(t, err)

	select {
	case fillEvent := <-fillChan:
		assert.Equal(t, "limit-1", fillEvent.OrderID)
		assert.Equal(t, "user-2", fillEvent.UserID)
		assert.Equal(t, papertrade.FeeTypeMaker, fillEvent.FeeType)
		assert.Equal(t, 0.0002, fillEvent.FeeRate)
		assert.Equal(t, 1.5, fillEvent.FillQty)
		assert.True(t, fillEvent.IsFull)
		expectedFee := 1.5 * 49800.0 * 0.0002
		assert.InDelta(t, expectedFee, fillEvent.Fee, 1e-6)
	case <-time.After(1 * time.Second):
		t.Fatal("expected fill event for trade match timed out")
	}
}

func TestPaperMatchingEngine_PostOnlyFlagEnforcement(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := papertrade.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	require.NoError(t, engine.ApplyDepth(depth))

	// Post-only buy order at 50100 crosses best ask (50100) -> should be rejected
	postOnlyOrder := &papertrade.Order{
		ID:          "po-1",
		UserID:      "user-1",
		Symbol:      "BTCUSDT",
		Side:        papertrade.SideBuy,
		Type:        papertrade.OrderTypeLimit,
		Price:       50100.0,
		Quantity:    1.0,
		TimeInForce: papertrade.TimeInForcePostOnly,
	}

	_, err := engine.ExecuteOrderDirect(ctx, postOnlyOrder)
	assert.ErrorIs(t, err, papertrade.ErrPostOnlyWouldCross)

	// Post-only buy order at 49900 does NOT cross -> should be placed
	validPostOnly := &papertrade.Order{
		ID:          "po-2",
		UserID:      "user-1",
		Symbol:      "BTCUSDT",
		Side:        papertrade.SideBuy,
		Type:        papertrade.OrderTypeLimit,
		Price:       49900.0,
		Quantity:    1.0,
		TimeInForce: papertrade.TimeInForcePostOnly,
	}

	placed, err := engine.ExecuteOrderDirect(ctx, validPostOnly)
	require.NoError(t, err)
	assert.Equal(t, papertrade.OrderStatusNew, placed.Status)
}

func TestPaperMatchingEngine_ReduceOnlyFlagEnforcement(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := papertrade.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	require.NoError(t, engine.ApplyDepth(depth))

	// Attempt reduce-only without open position -> should fail
	reduceOnlyOrder := &papertrade.Order{
		ID:         "ro-1",
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Side:       papertrade.SideSell,
		Type:       papertrade.OrderTypeMarket,
		Quantity:   2.0,
		ReduceOnly: true,
	}

	_, err := engine.PlaceOrder(ctx, reduceOnlyOrder)
	assert.ErrorIs(t, err, papertrade.ErrPositionNotFound)

	// Set open long position of 1.5 BTC
	pos := &papertrade.MarginPosition{
		ID:         "pos-1",
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Side:       papertrade.PositionSideLong,
		Quantity:   1.5,
		EntryPrice: 50000.0,
	}
	engine.SetPosition(pos)

	retrievedPos, ok := engine.GetPosition("user-1", "BTCUSDT")
	require.True(t, ok)
	assert.Equal(t, 1.5, retrievedPos.Quantity)

	// Submit reduce-only sell order for 3.0 BTC -> should be clamped to position size (1.5 BTC)
	clampedOrder := &papertrade.Order{
		ID:         "ro-2",
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Side:       papertrade.SideSell,
		Type:       papertrade.OrderTypeMarket,
		Quantity:   3.0,
		ReduceOnly: true,
	}

	executed, err := engine.ExecuteOrderDirect(ctx, clampedOrder)
	require.NoError(t, err)
	assert.Equal(t, 1.5, executed.FilledQty)
}

func TestPaperMatchingEngine_IOC_And_FOK_OrderFlags(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := papertrade.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	// Depth has 10.0 BTC ask at 50100.0
	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	require.NoError(t, engine.ApplyDepth(depth))

	// 1. FOK order requiring 15.0 BTC (only 10.0 available at best ask) -> rejected
	fokOrder := &papertrade.Order{
		ID:          "fok-1",
		UserID:      "user-1",
		Symbol:      "BTCUSDT",
		Side:        papertrade.SideBuy,
		Type:        papertrade.OrderTypeLimit,
		Price:       50100.0,
		Quantity:    15.0,
		TimeInForce: papertrade.TimeInForceFOK,
	}

	_, err := engine.ExecuteOrderDirect(ctx, fokOrder)
	assert.ErrorIs(t, err, papertrade.ErrOrderFOKFailed)

	// 2. FOK order requiring 5.0 BTC -> full fill
	fokOrder2 := &papertrade.Order{
		ID:          "fok-2",
		UserID:      "user-1",
		Symbol:      "BTCUSDT",
		Side:        papertrade.SideBuy,
		Type:        papertrade.OrderTypeLimit,
		Price:       50100.0,
		Quantity:    5.0,
		TimeInForce: papertrade.TimeInForceFOK,
	}

	executedFOK, err := engine.ExecuteOrderDirect(ctx, fokOrder2)
	require.NoError(t, err)
	assert.Equal(t, papertrade.OrderStatusFilled, executedFOK.Status)
	assert.Equal(t, 5.0, executedFOK.FilledQty)

	// 3. IOC order for non-crossing price -> canceled without fill
	iocOrder := &papertrade.Order{
		ID:          "ioc-1",
		UserID:      "user-1",
		Symbol:      "BTCUSDT",
		Side:        papertrade.SideBuy,
		Type:        papertrade.OrderTypeLimit,
		Price:       49000.0,
		Quantity:    2.0,
		TimeInForce: papertrade.TimeInForceIOC,
	}

	executedIOC, err := engine.ExecuteOrderDirect(ctx, iocOrder)
	require.NoError(t, err)
	assert.Equal(t, papertrade.OrderStatusCancelled, executedIOC.Status)
	assert.Equal(t, 0.0, executedIOC.FilledQty)
}

func TestPaperMatchingEngine_CancelOrder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &papertrade.PaperEngineConfig{
		LatencyConfig: papertrade.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	}
	engine := papertrade.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	order := &papertrade.Order{
		ID:        "cancel-1",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      papertrade.SideBuy,
		Type:      papertrade.OrderTypeLimit,
		Price:     49000.0,
		Quantity:  1.0,
		Status:    papertrade.OrderStatusNew,
		CreatedAt: time.Now(),
	}

	placed, err := engine.PlaceOrder(ctx, order)
	require.NoError(t, err)
	assert.Equal(t, "cancel-1", placed.ID)

	err = engine.CancelOrder(ctx, "cancel-1")
	require.NoError(t, err)
}

func TestPaperMatchingEngine_ApplyFunding(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := papertrade.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	lastFunding := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	pos := &papertrade.MarginPosition{
		ID:              "pos-fund",
		UserID:          "user-1",
		Symbol:          "BTCUSDT",
		Side:            papertrade.PositionSideLong,
		Quantity:        2.0,
		EntryPrice:      50000.0,
		Collateral:      10000.0,
		LastFundingTime: lastFunding,
	}

	engine.SetPosition(pos)

	nowAtBoundary := time.Date(2025, 1, 1, 8, 0, 5, 0, time.UTC)
	err := engine.ApplyFunding("BTCUSDT", 50000.0, 0.0001, nowAtBoundary)
	require.NoError(t, err)

	updatedPos, ok := engine.GetPosition("user-1", "BTCUSDT")
	require.True(t, ok)
	// Long pays funding magnitude 2.0 * 50000 * 0.0001 = 10.0 -> Collateral = 9990.0
	assert.InDelta(t, 9990.0, updatedPos.Collateral, 1e-6)
}

func TestPaperMatchingEngine_PrecisionRulesAndOrderValidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := papertrade.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	rule := papertrade.MarketRules{
		Symbol:      "BTCUSDT",
		TickSize:    0.1,
		StepSize:    0.01,
		MinNotional: 10.0,
	}
	engine.SetPrecisionRules(rule)

	// Order with invalid min notional requirement (price 5.0 * quantity 1.0 = 5.0 < minNotional 10.0)
	order := &papertrade.Order{
		ID:       "prec-1",
		Symbol:   "BTCUSDT",
		Side:     papertrade.SideBuy,
		Type:     papertrade.OrderTypeLimit,
		Price:    5.0,
		Quantity: 1.0,
	}

	_, err := engine.PlaceOrder(ctx, order)
	assert.ErrorIs(t, err, papertrade.ErrMinNotionalUnmet)
}

func TestPaperMatchingEngine_ClosedEngine(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	engine := papertrade.NewPaperMatchingEngine(ctx, nil)
	_ = engine.Close()
	cancel()

	order := &papertrade.Order{
		ID:       "closed-1",
		Symbol:   "BTCUSDT",
		Side:     papertrade.SideBuy,
		Type:     papertrade.OrderTypeMarket,
		Quantity: 1.0,
	}

	_, err := engine.PlaceOrder(ctx, order)
	assert.ErrorIs(t, err, papertrade.ErrEngineClosed)

	_, err = engine.ExecuteOrderDirect(ctx, order)
	assert.ErrorIs(t, err, papertrade.ErrEngineClosed)

	err = engine.CancelOrder(ctx, "closed-1")
	assert.ErrorIs(t, err, papertrade.ErrEngineClosed)
}

func BenchmarkPaperMatchingEngine_ApplyDepth(b *testing.B) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := papertrade.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = engine.ApplyDepth(depth)
	}
}

func TestPaperMatchingEngine_FIFOQueuePriorityProgressionAndFillConditions(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &papertrade.PaperEngineConfig{
		MakerFeeRate: 0.0002,
		TakerFeeRate: 0.0005,
		LatencyConfig: papertrade.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	}

	engine := papertrade.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	// Initial market depth: 10.0 BTC bid at 50000.0, best ask 50100.0
	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	err := engine.ApplyDepth(depth)
	require.NoError(t, err)

	fillEvents := make(chan papertrade.EngineFillEvent, 10)
	engine.OnFill(func(event *papertrade.EngineFillEvent) {
		if event != nil {
			fillEvents <- *event
		}
	})

	// Submit passive limit buy order at 50000.0 for 2.0 BTC.
	// Since order book already has 10.0 BTC bid ahead at 50000.0, queue tracker sets VolumeAhead = 10.0.
	limitOrder := &papertrade.Order{
		ID:        "fifo-order-1",
		UserID:    "user-fifo",
		Symbol:    "BTCUSDT",
		Side:      papertrade.SideBuy,
		Type:      papertrade.OrderTypeLimit,
		Price:     50000.0,
		Quantity:  2.0,
		Status:    papertrade.OrderStatusNew,
		CreatedAt: time.Now(),
	}

	placedOrder, err := engine.ExecuteOrderDirect(ctx, limitOrder)
	require.NoError(t, err)
	assert.Equal(t, papertrade.OrderStatusNew, placedOrder.Status)
	assert.Equal(t, 0.0, placedOrder.FilledQty)

	// Step 1: Trade 1 at 50000.0 for 4.0 BTC. VolumeAhead drops from 10.0 to 6.0. No fill.
	trade1 := &papertrade.Trade{
		Symbol:    "BTCUSDT",
		Price:     50000.0,
		Quantity:  4.0,
		Side:      papertrade.SideSell,
		Timestamp: time.Now(),
	}
	require.NoError(t, engine.ApplyTrade(trade1))
	assert.Len(t, fillEvents, 0)

	// Step 2: Trade 2 at 50000.0 for 5.0 BTC. VolumeAhead drops from 6.0 to 1.0. No fill.
	trade2 := &papertrade.Trade{
		Symbol:    "BTCUSDT",
		Price:     50000.0,
		Quantity:  5.0,
		Side:      papertrade.SideSell,
		Timestamp: time.Now(),
	}
	require.NoError(t, engine.ApplyTrade(trade2))
	assert.Len(t, fillEvents, 0)

	// Step 3: Trade 3 at 50000.0 for 2.0 BTC. VolumeAhead is 1.0, excess volume is 1.0 BTC.
	// Fills 1.0 BTC partially (remaining order qty = 1.0 BTC).
	trade3 := &papertrade.Trade{
		Symbol:    "BTCUSDT",
		Price:     50000.0,
		Quantity:  2.0,
		Side:      papertrade.SideSell,
		Timestamp: time.Now(),
	}
	require.NoError(t, engine.ApplyTrade(trade3))

	select {
	case event := <-fillEvents:
		assert.Equal(t, "fifo-order-1", event.OrderID)
		assert.Equal(t, 1.0, event.FillQty)
		assert.Equal(t, 1.0, event.FilledQty)
		assert.False(t, event.IsFull)
		assert.Equal(t, papertrade.FeeTypeMaker, event.FeeType)
	case <-time.After(1 * time.Second):
		t.Fatal("expected partial fill event for trade 3 timed out")
	}

	// Step 4: Trade 4 at 50000.0 for 2.0 BTC. VolumeAhead is 0. Available fill is 2.0 BTC.
	// Fills remaining 1.0 BTC fully.
	trade4 := &papertrade.Trade{
		Symbol:    "BTCUSDT",
		Price:     50000.0,
		Quantity:  2.0,
		Side:      papertrade.SideSell,
		Timestamp: time.Now(),
	}
	require.NoError(t, engine.ApplyTrade(trade4))

	select {
	case event := <-fillEvents:
		assert.Equal(t, "fifo-order-1", event.OrderID)
		assert.Equal(t, 1.0, event.FillQty)
		assert.Equal(t, 2.0, event.FilledQty)
		assert.True(t, event.IsFull)
		assert.Equal(t, papertrade.FeeTypeMaker, event.FeeType)
	case <-time.After(1 * time.Second):
		t.Fatal("expected full fill event for trade 4 timed out")
	}
}

func TestPaperMatchingEngine_MultiSymbolOrderBookIsolation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := papertrade.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	btcDepth := createTestDepth("BTCUSDT", 80000.0, 80100.0)
	xrpDepth := createTestDepth("XRPUSDT", 1.40, 1.50)

	require.NoError(t, engine.ApplyDepth(btcDepth))
	require.NoError(t, engine.ApplyDepth(xrpDepth))

	btcBid, btcAsk := engine.BestBidAsk("BTCUSDT")
	assert.Equal(t, 80000.0, btcBid)
	assert.Equal(t, 80100.0, btcAsk)

	xrpBid, xrpAsk := engine.BestBidAsk("XRPUSDT")
	assert.Equal(t, 1.40, xrpBid)
	assert.Equal(t, 1.50, xrpAsk)

	// Ensure executing market order for BTC uses BTC order book
	orderBTC := &papertrade.Order{
		ID:        "mkt-btc",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      papertrade.SideBuy,
		Type:      papertrade.OrderTypeMarket,
		Quantity:  1.0,
		Status:    papertrade.OrderStatusNew,
		CreatedAt: time.Now(),
	}

	execBTC, err := engine.ExecuteOrderDirect(ctx, orderBTC)
	require.NoError(t, err)
	assert.Equal(t, papertrade.OrderStatusFilled, execBTC.Status)
	assert.GreaterOrEqual(t, execBTC.AvgFillPrice, 80100.0)
}

func TestPaperMatchingEngine_PlaceOrder_LatencyBuffer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &papertrade.PaperEngineConfig{
		LatencyConfig: papertrade.LatencyConfig{
			LatencyFunc: func() time.Duration { return 25 * time.Millisecond },
		},
	}

	engine := papertrade.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	require.NoError(t, engine.ApplyDepth(depth))

	fillChan := make(chan papertrade.EngineFillEvent, 1)
	engine.OnFill(func(event *papertrade.EngineFillEvent) {
		if event != nil {
			fillChan <- *event
		}
	})

	startTime := time.Now()
	order := &papertrade.Order{
		ID:        "lat-1",
		UserID:    "user-lat",
		Symbol:    "BTCUSDT",
		Side:      papertrade.SideBuy,
		Type:      papertrade.OrderTypeMarket,
		Quantity:  1.0,
		CreatedAt: time.Now(),
	}

	_, err := engine.PlaceOrder(ctx, order)
	require.NoError(t, err)

	select {
	case fill := <-fillChan:
		elapsed := time.Since(startTime)
		assert.Equal(t, "lat-1", fill.OrderID)
		assert.GreaterOrEqual(t, elapsed, 20*time.Millisecond)
	case <-time.After(2 * time.Second):
		t.Fatal("fill event timed out waiting for latency buffer delay")
	}
}

func BenchmarkPaperMatchingEngine_MarketOrder(b *testing.B) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &papertrade.PaperEngineConfig{
		LatencyConfig: papertrade.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	}
	engine := papertrade.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	_ = engine.ApplyDepth(depth)

	order := &papertrade.Order{
		ID:       "bm-mkt",
		Symbol:   "BTCUSDT",
		Side:     papertrade.SideBuy,
		Type:     papertrade.OrderTypeMarket,
		Quantity: 0.1,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = engine.ExecuteOrderDirect(ctx, order)
	}
}
