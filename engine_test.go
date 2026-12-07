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

func TestPaperMatchingEngine_FeeRatesFromSettings(t *testing.T) {
	placeMarketBuy := func(t *testing.T, engine *tradewind.PaperMatchingEngine, ctx context.Context) tradewind.EngineFillEvent {
		t.Helper()

		fillChan := make(chan tradewind.EngineFillEvent, 1)
		engine.OnFill(func(event *tradewind.EngineFillEvent) {
			if event != nil {
				fillChan <- *event
			}
		})

		order := &tradewind.Order{
			ID:        "mkt-fee",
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
		require.Equal(t, tradewind.OrderStatusFilled, executed.Status)

		select {
		case fillEvent := <-fillChan:
			return fillEvent
		case <-time.After(2 * time.Second):
			t.Fatal("expected fill event timed out")
			return tradewind.EngineFillEvent{}
		}
	}

	newEngine := func(t *testing.T, store tradewind.SettingsStore) *tradewind.PaperMatchingEngine {
		t.Helper()

		ctx, cancel := context.WithCancel(context.Background())
		t.Cleanup(cancel)
		engine := tradewind.NewPaperMatchingEngine(ctx, &tradewind.PaperEngineConfig{
			MakerFeeRate: 0.0002,
			TakerFeeRate: 0.0005,
			LatencyConfig: tradewind.LatencyConfig{
				LatencyFunc: func() time.Duration { return 0 },
			},
			SettingsStore: store,
		})
		t.Cleanup(func() { _ = engine.Close() })
		require.NoError(t, engine.ApplyDepth(createTestDepth("BTCUSDT", 50000.0, 50100.0)))
		return engine
	}

	t.Run("Custom settings rates apply to fills", func(t *testing.T) {
		ctx := context.Background()
		store := tradewind.NewMemSettingsStore()
		settings := tradewind.NewDefaultSettings("user-1")
		settings.MakerFeeRate = 0.001
		settings.TakerFeeRate = 0.002
		require.NoError(t, store.SaveSettings(ctx, settings))

		fillEvent := placeMarketBuy(t, newEngine(t, store), ctx)
		assert.Equal(t, tradewind.FeeTypeTaker, fillEvent.FeeType)
		assert.Equal(t, 0.002, fillEvent.FeeRate)
		assert.InDelta(t, 2.0*fillEvent.Price*0.002, fillEvent.Fee, 1e-6)
	})

	t.Run("Zero settings rates are authoritative", func(t *testing.T) {
		ctx := context.Background()
		store := tradewind.NewMemSettingsStore()
		settings := tradewind.NewDefaultSettings("user-1")
		settings.MakerFeeRate = 0
		settings.TakerFeeRate = 0
		require.NoError(t, store.SaveSettings(ctx, settings))

		fillEvent := placeMarketBuy(t, newEngine(t, store), ctx)
		assert.Equal(t, 0.0, fillEvent.FeeRate)
		assert.Equal(t, 0.0, fillEvent.Fee)
	})

	t.Run("No settings for the user falls back to configured rates", func(t *testing.T) {
		ctx := context.Background()
		store := tradewind.NewMemSettingsStore()
		settings := tradewind.NewDefaultSettings("someone-else")
		require.NoError(t, store.SaveSettings(ctx, settings))

		fillEvent := placeMarketBuy(t, newEngine(t, store), ctx)
		assert.Equal(t, tradewind.FeeTypeTaker, fillEvent.FeeType)
		assert.Equal(t, 0.0005, fillEvent.FeeRate)
		assert.InDelta(t, 2.0*fillEvent.Price*0.0005, fillEvent.Fee, 1e-6)
	})

	t.Run("Maker fills resolve the maker rate", func(t *testing.T) {
		ctx := context.Background()
		store := tradewind.NewMemSettingsStore()
		settings := tradewind.NewDefaultSettings("user-2")
		settings.MakerFeeRate = 0.001
		settings.TakerFeeRate = 0.002
		require.NoError(t, store.SaveSettings(ctx, settings))

		engine := newEngine(t, store)
		fillChan := make(chan tradewind.EngineFillEvent, 1)
		engine.OnFill(func(event *tradewind.EngineFillEvent) {
			if event != nil {
				fillChan <- *event
			}
		})

		order := &tradewind.Order{
			ID:        "limit-fee",
			UserID:    "user-2",
			Symbol:    "BTCUSDT",
			Side:      tradewind.SideBuy,
			Type:      tradewind.OrderTypeLimit,
			Price:     49800.0,
			Quantity:  1.5,
			Status:    tradewind.OrderStatusNew,
			CreatedAt: time.Now(),
		}
		executed, err := engine.ExecuteOrderDirect(ctx, order)
		require.NoError(t, err)
		require.Equal(t, tradewind.OrderStatusNew, executed.Status)

		require.NoError(t, engine.ApplyTrade(&tradewind.Trade{
			Symbol:    "BTCUSDT",
			Price:     49800.0,
			Quantity:  2.0,
			Side:      tradewind.SideSell,
			Timestamp: time.Now(),
		}))

		select {
		case fillEvent := <-fillChan:
			assert.Equal(t, tradewind.FeeTypeMaker, fillEvent.FeeType)
			assert.Equal(t, 0.001, fillEvent.FeeRate)
			assert.InDelta(t, 1.5*49800.0*0.001, fillEvent.Fee, 1e-6)
		case <-time.After(2 * time.Second):
			t.Fatal("expected fill event for trade match timed out")
		}
	})
}

func TestPaperMatchingEngine_MarketOrderUnknownSideRejected(t *testing.T) {
	ctx := context.Background()
	engine := tradewind.NewPaperMatchingEngine(ctx, &tradewind.PaperEngineConfig{
		LatencyConfig: tradewind.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	})
	defer func() { _ = engine.Close() }()
	require.NoError(t, engine.ApplyDepth(createTestDepth("BTCUSDT", 50000.0, 50100.0)))

	order := &tradewind.Order{
		ID:        "mkt-bad-side",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.Side("BOGUS"),
		Type:      tradewind.OrderTypeMarket,
		Quantity:  1.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	}
	rejected, err := engine.ExecuteOrderDirect(ctx, order)
	require.ErrorIs(t, err, tradewind.ErrInvalidSide)
	require.Equal(t, tradewind.OrderStatusRejected, rejected.Status)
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

func TestPaperMatchingEngine_UnknownOrderTypeRejected(t *testing.T) {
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

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	err := engine.ApplyDepth(depth)
	require.NoError(t, err)

	for _, orderType := range []tradewind.OrderType{"STOP", ""} {
		order := &tradewind.Order{
			ID:        "unknown-type-1",
			UserID:    "user-1",
			Symbol:    "BTCUSDT",
			Side:      tradewind.SideBuy,
			Type:      orderType,
			Quantity:  1.0,
			Price:     50000.0,
			Status:    tradewind.OrderStatusNew,
			CreatedAt: time.Now(),
		}

		executed, err := engine.ExecuteOrderDirect(ctx, order)
		assert.ErrorIs(t, err, tradewind.ErrUnsupportedOrderType)
		require.NotNil(t, executed)
		assert.Equal(t, tradewind.OrderStatusRejected, executed.Status)
	}
}

func TestPaperMatchingEngine_LimitOrderQueuePlacementAndTradeMatching(t *testing.T) {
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

	depth := createTestDepth("BTCUSDT", 49900.0, 50100.0)
	err := engine.ApplyDepth(depth)
	require.NoError(t, err)

	fillChan := make(chan tradewind.EngineFillEvent, 10)
	engine.OnFill(func(event *tradewind.EngineFillEvent) {
		if event != nil {
			fillChan <- *event
		}
	})

	// Passive Buy Limit order at 49800 (below best ask, does not cross)
	order := &tradewind.Order{
		ID:        "limit-1",
		UserID:    "user-2",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeLimit,
		Price:     49800.0,
		Quantity:  1.5,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	}

	executed, err := engine.ExecuteOrderDirect(ctx, order)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, executed.Status)
	assert.Equal(t, 0.0, executed.FilledQty)

	trade := &tradewind.Trade{
		Symbol:    "BTCUSDT",
		Price:     49800.0,
		Quantity:  2.0,
		Side:      tradewind.SideSell,
		Timestamp: time.Now(),
	}

	err = engine.ApplyTrade(trade)
	require.NoError(t, err)

	select {
	case fillEvent := <-fillChan:
		assert.Equal(t, "limit-1", fillEvent.OrderID)
		assert.Equal(t, "user-2", fillEvent.UserID)
		assert.Equal(t, tradewind.FeeTypeMaker, fillEvent.FeeType)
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

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	require.NoError(t, engine.ApplyDepth(depth))

	// Post-only buy order at 50100 crosses best ask (50100) -> should be rejected
	postOnlyOrder := &tradewind.Order{
		ID:          "po-1",
		UserID:      "user-1",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeLimit,
		Price:       50100.0,
		Quantity:    1.0,
		TimeInForce: tradewind.TimeInForcePostOnly,
	}

	_, err := engine.ExecuteOrderDirect(ctx, postOnlyOrder)
	assert.ErrorIs(t, err, tradewind.ErrPostOnlyWouldCross)

	// Post-only buy order at 49900 does NOT cross -> should be placed
	validPostOnly := &tradewind.Order{
		ID:          "po-2",
		UserID:      "user-1",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeLimit,
		Price:       49900.0,
		Quantity:    1.0,
		TimeInForce: tradewind.TimeInForcePostOnly,
	}

	placed, err := engine.ExecuteOrderDirect(ctx, validPostOnly)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, placed.Status)
}

func TestPaperMatchingEngine_ReduceOnlyFlagEnforcement(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	require.NoError(t, engine.ApplyDepth(depth))

	// Attempt reduce-only without open position -> should fail
	reduceOnlyOrder := &tradewind.Order{
		ID:         "ro-1",
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Side:       tradewind.SideSell,
		Type:       tradewind.OrderTypeMarket,
		Quantity:   2.0,
		ReduceOnly: true,
	}

	_, err := engine.PlaceOrder(ctx, reduceOnlyOrder)
	assert.ErrorIs(t, err, tradewind.ErrPositionNotFound)

	pos := &tradewind.MarginPosition{
		ID:         "pos-1",
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		Quantity:   1.5,
		EntryPrice: 50000.0,
	}
	engine.SetPosition(pos)

	retrievedPos, ok := engine.Position("user-1", "BTCUSDT")
	require.True(t, ok)
	assert.Equal(t, 1.5, retrievedPos.Quantity)

	// Submit reduce-only sell order for 3.0 BTC -> should be clamped to position size (1.5 BTC)
	clampedOrder := &tradewind.Order{
		ID:         "ro-2",
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Side:       tradewind.SideSell,
		Type:       tradewind.OrderTypeMarket,
		Quantity:   3.0,
		ReduceOnly: true,
	}

	executed, err := engine.ExecuteOrderDirect(ctx, clampedOrder)
	require.NoError(t, err)
	assert.Equal(t, 1.5, executed.FilledQty)

	// Reduce-only on the wrong side of an existing position is a
	// distinct error: the position exists, the side is wrong.
	wrongSideOrder := &tradewind.Order{
		ID:         "ro-3",
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Side:       tradewind.SideBuy,
		Type:       tradewind.OrderTypeMarket,
		Quantity:   1.0,
		ReduceOnly: true,
	}

	_, err = engine.PlaceOrder(ctx, wrongSideOrder)
	assert.ErrorIs(t, err, tradewind.ErrReduceOnlyWrongSide)
	assert.NotErrorIs(t, err, tradewind.ErrPositionNotFound)
}

func TestPaperMatchingEngine_ExecuteOrderDirect_RejectsNonPositiveQuantity(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	for _, qty := range []float64{0, -1.0} {
		order := &tradewind.Order{
			ID:       "direct-qty",
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     tradewind.SideBuy,
			Type:     tradewind.OrderTypeLimit,
			Price:    50000.0,
			Quantity: qty,
		}
		_, err := engine.ExecuteOrderDirect(ctx, order)
		assert.ErrorIs(t, err, tradewind.ErrInvalidQuantity, "quantity %v", qty)
	}
}

func TestPaperMatchingEngine_IOC_And_FOK_OrderFlags(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	// Depth has 10.0 BTC ask at 50100.0
	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	require.NoError(t, engine.ApplyDepth(depth))

	// 1. FOK order requiring 15.0 BTC (only 10.0 available at best ask) -> rejected
	fokOrder := &tradewind.Order{
		ID:          "fok-1",
		UserID:      "user-1",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeLimit,
		Price:       50100.0,
		Quantity:    15.0,
		TimeInForce: tradewind.TimeInForceFOK,
	}

	_, err := engine.ExecuteOrderDirect(ctx, fokOrder)
	assert.ErrorIs(t, err, tradewind.ErrOrderFOKFailed)

	// 2. FOK order requiring 5.0 BTC -> full fill
	fokOrder2 := &tradewind.Order{
		ID:          "fok-2",
		UserID:      "user-1",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeLimit,
		Price:       50100.0,
		Quantity:    5.0,
		TimeInForce: tradewind.TimeInForceFOK,
	}

	executedFOK, err := engine.ExecuteOrderDirect(ctx, fokOrder2)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusFilled, executedFOK.Status)
	assert.Equal(t, 5.0, executedFOK.FilledQty)

	// 3. IOC order for non-crossing price -> canceled without fill
	iocOrder := &tradewind.Order{
		ID:          "ioc-1",
		UserID:      "user-1",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeLimit,
		Price:       49000.0,
		Quantity:    2.0,
		TimeInForce: tradewind.TimeInForceIOC,
	}

	executedIOC, err := engine.ExecuteOrderDirect(ctx, iocOrder)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusCancelled, executedIOC.Status)
	assert.Equal(t, 0.0, executedIOC.FilledQty)
}

func TestPaperMatchingEngine_CancelOrder(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &tradewind.PaperEngineConfig{
		LatencyConfig: tradewind.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	}
	engine := tradewind.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	order := &tradewind.Order{
		ID:        "cancel-1",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeLimit,
		Price:     49000.0,
		Quantity:  1.0,
		Status:    tradewind.OrderStatusNew,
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

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	lastFunding := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	pos := &tradewind.MarginPosition{
		ID:              "pos-fund",
		UserID:          "user-1",
		Symbol:          "BTCUSDT",
		Side:            tradewind.PositionSideLong,
		Quantity:        2.0,
		EntryPrice:      50000.0,
		Collateral:      10000.0,
		LastFundingTime: lastFunding,
	}

	engine.SetPosition(pos)

	nowAtBoundary := time.Date(2025, 1, 1, 8, 0, 5, 0, time.UTC)
	err := engine.ApplyFunding("BTCUSDT", 50000.0, 0.0001, nowAtBoundary)
	require.NoError(t, err)

	updatedPos, ok := engine.Position("user-1", "BTCUSDT")
	require.True(t, ok)
	// Long pays funding magnitude 2.0 * 50000 * 0.0001 = 10.0 -> Collateral = 9990.0
	assert.InDelta(t, 9990.0, updatedPos.Collateral, 1e-6)
}

func TestPaperMatchingEngine_ApplyFunding_SymbolNormalisation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	lastFunding := time.Date(2025, 1, 1, 0, 0, 0, 0, time.UTC)
	engine.SetPosition(&tradewind.MarginPosition{
		ID:              "pos-fund",
		UserID:          "user-1",
		Symbol:          "BTC/USDT",
		Side:            tradewind.PositionSideLong,
		Quantity:        2.0,
		EntryPrice:      50000.0,
		Collateral:      10000.0,
		LastFundingTime: lastFunding,
	})

	nowAtBoundary := time.Date(2025, 1, 1, 8, 0, 5, 0, time.UTC)
	require.NoError(t, engine.ApplyFunding("btc_usdt", 50000.0, 0.0001, nowAtBoundary))

	updatedPos, ok := engine.Position("user-1", "BTCUSDT")
	require.True(t, ok)
	assert.InDelta(t, 9990.0, updatedPos.Collateral, 1e-6)
}

func TestPaperMatchingEngine_ApplyDepth_WiresDepthDeltaToQueue(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	fillEvents := make(chan *tradewind.EngineFillEvent, 1)
	engine.OnFill(func(event *tradewind.EngineFillEvent) {
		fillEvents <- event
	})

	// Rest a buy limit at 50000 with 10.0 of volume ahead of it.
	require.NoError(t, engine.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000.0, Quantity: 10.0}},
		Asks:      []tradewind.Level{{Price: 50100.0, Quantity: 10.0}},
		Timestamp: time.Now(),
	}))
	placed, err := engine.ExecuteOrderDirect(ctx, &tradewind.Order{
		ID:       "queue-delta-1",
		UserID:   "user-1",
		Symbol:   "BTCUSDT",
		Side:     tradewind.SideBuy,
		Type:     tradewind.OrderTypeLimit,
		Price:    50000.0,
		Quantity: 2.0,
	})
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, placed.Status)

	// The book thins at 50000 from 10.0 to 4.0: ApplyDepth reports the
	// drop to the queue tracker, which pulls the whole volume ahead.
	require.NoError(t, engine.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000.0, Quantity: 4.0}},
		Asks:      []tradewind.Level{{Price: 50100.0, Quantity: 10.0}},
		Timestamp: time.Now(),
	}))

	// A 1.0 sell trade now fills: without the depth-delta wiring the
	// 10.0 volume ahead would have absorbed it.
	require.NoError(t, engine.ApplyTrade(&tradewind.Trade{
		Symbol:    "BTCUSDT",
		Price:     50000.0,
		Quantity:  1.0,
		Side:      tradewind.SideSell,
		Timestamp: time.Now(),
	}))

	select {
	case event := <-fillEvents:
		assert.Equal(t, "queue-delta-1", event.OrderID)
		assert.Equal(t, 1.0, event.FillQty)
		assert.False(t, event.IsFull)
	case <-time.After(1 * time.Second):
		t.Fatal("expected a fill once the depth drop pulled the volume ahead")
	}
}

func TestPaperMatchingEngine_FillsPopulateOrderFeeAndNotional(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	require.NoError(t, engine.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000.0, Quantity: 10.0}},
		Asks:      []tradewind.Level{{Price: 50100.0, Quantity: 10.0}},
		Timestamp: time.Now(),
	}))

	// Market buy: the filled order itself carries the fee and the
	// filled notional, not just the fill event.
	market, err := engine.ExecuteOrderDirect(ctx, &tradewind.Order{
		ID: "fee-notional-1", UserID: "user-1", Symbol: "BTCUSDT",
		Side: tradewind.SideBuy, Type: tradewind.OrderTypeMarket,
		Quantity: 1.0,
	})
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusFilled, market.Status)
	assert.InDelta(t, market.FilledQty*market.AvgFillPrice, market.Notional, 1e-9)
	assert.InDelta(t, market.Notional*0.0005, market.Fee, 1e-9)

	// Resting limit buy: a passive fill accrues the maker fee and the
	// filled notional onto the same order pointer. The trade must
	// first burn the 10.0 of volume ahead at 50000.
	resting, err := engine.ExecuteOrderDirect(ctx, &tradewind.Order{
		ID: "fee-notional-2", UserID: "user-1", Symbol: "BTCUSDT",
		Side: tradewind.SideBuy, Type: tradewind.OrderTypeLimit,
		Price: 50000.0, Quantity: 1.0,
	})
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, resting.Status)
	require.NoError(t, engine.ApplyTrade(&tradewind.Trade{
		Symbol: "BTCUSDT", Price: 50000.0, Quantity: 11.0,
		Side: tradewind.SideSell, Timestamp: time.Now(),
	}))
	assert.Equal(t, tradewind.OrderStatusFilled, resting.Status)
	assert.InDelta(t, 50000.0, resting.Notional, 1e-9)
	assert.InDelta(t, 10.0, resting.Fee, 1e-9) // 50000 * 0.0002
}

func TestPaperMatchingEngine_ApplyFunding_InvalidMarkPrice(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	engine.SetPosition(&tradewind.MarginPosition{
		ID:         "pos-fund",
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		Quantity:   2.0,
		EntryPrice: 50000.0,
		Collateral: 10000.0,
	})

	now := time.Date(2025, 1, 1, 8, 0, 5, 0, time.UTC)
	require.Error(t, engine.ApplyFunding("BTCUSDT", 0, 0.0001, now))
	require.Error(t, engine.ApplyFunding("BTCUSDT", -1, 0.0001, now))
}

func TestPaperMatchingEngine_PrecisionRulesAndOrderValidation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	defer func() {
		_ = engine.Close()
	}()

	rule := tradewind.MarketRules{
		Symbol:      "BTCUSDT",
		TickSize:    0.1,
		StepSize:    0.01,
		MinNotional: 10.0,
	}
	require.NoError(t, engine.SetPrecisionRules(rule))

	// Order with invalid min notional requirement (price 5.0 * quantity 1.0 = 5.0 < minNotional 10.0)
	order := &tradewind.Order{
		ID:       "prec-1",
		Symbol:   "BTCUSDT",
		Side:     tradewind.SideBuy,
		Type:     tradewind.OrderTypeLimit,
		Price:    5.0,
		Quantity: 1.0,
	}

	_, err := engine.PlaceOrder(ctx, order)
	assert.ErrorIs(t, err, tradewind.ErrMinNotionalUnmet)
}

func TestPaperMatchingEngine_ClosedEngine(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	_ = engine.Close()
	cancel()

	order := &tradewind.Order{
		ID:       "closed-1",
		Symbol:   "BTCUSDT",
		Side:     tradewind.SideBuy,
		Type:     tradewind.OrderTypeMarket,
		Quantity: 1.0,
	}

	_, err := engine.PlaceOrder(ctx, order)
	assert.ErrorIs(t, err, tradewind.ErrEngineClosed)

	_, err = engine.ExecuteOrderDirect(ctx, order)
	assert.ErrorIs(t, err, tradewind.ErrEngineClosed)

	err = engine.CancelOrder(ctx, "closed-1")
	assert.ErrorIs(t, err, tradewind.ErrEngineClosed)
}

func BenchmarkPaperMatchingEngine_ApplyDepth(b *testing.B) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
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

	// Initial market depth: 10.0 BTC bid at 50000.0, best ask 50100.0
	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	err := engine.ApplyDepth(depth)
	require.NoError(t, err)

	fillEvents := make(chan tradewind.EngineFillEvent, 10)
	engine.OnFill(func(event *tradewind.EngineFillEvent) {
		if event != nil {
			fillEvents <- *event
		}
	})

	// Submit passive limit buy order at 50000.0 for 2.0 BTC.
	// Since order book already has 10.0 BTC bid ahead at 50000.0, queue tracker sets VolumeAhead = 10.0.
	limitOrder := &tradewind.Order{
		ID:        "fifo-order-1",
		UserID:    "user-fifo",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeLimit,
		Price:     50000.0,
		Quantity:  2.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	}

	placedOrder, err := engine.ExecuteOrderDirect(ctx, limitOrder)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, placedOrder.Status)
	assert.Equal(t, 0.0, placedOrder.FilledQty)

	// Step 1: Trade 1 at 50000.0 for 4.0 BTC. VolumeAhead drops from 10.0 to 6.0. No fill.
	trade1 := &tradewind.Trade{
		Symbol:    "BTCUSDT",
		Price:     50000.0,
		Quantity:  4.0,
		Side:      tradewind.SideSell,
		Timestamp: time.Now(),
	}
	require.NoError(t, engine.ApplyTrade(trade1))
	assert.Len(t, fillEvents, 0)

	// Step 2: Trade 2 at 50000.0 for 5.0 BTC. VolumeAhead drops from 6.0 to 1.0. No fill.
	trade2 := &tradewind.Trade{
		Symbol:    "BTCUSDT",
		Price:     50000.0,
		Quantity:  5.0,
		Side:      tradewind.SideSell,
		Timestamp: time.Now(),
	}
	require.NoError(t, engine.ApplyTrade(trade2))
	assert.Len(t, fillEvents, 0)

	// Step 3: Trade 3 at 50000.0 for 2.0 BTC. VolumeAhead is 1.0, excess volume is 1.0 BTC.
	// Fills 1.0 BTC partially (remaining order qty = 1.0 BTC).
	trade3 := &tradewind.Trade{
		Symbol:    "BTCUSDT",
		Price:     50000.0,
		Quantity:  2.0,
		Side:      tradewind.SideSell,
		Timestamp: time.Now(),
	}
	require.NoError(t, engine.ApplyTrade(trade3))

	select {
	case event := <-fillEvents:
		assert.Equal(t, "fifo-order-1", event.OrderID)
		assert.Equal(t, 1.0, event.FillQty)
		assert.Equal(t, 1.0, event.FilledQty)
		assert.False(t, event.IsFull)
		assert.Equal(t, tradewind.FeeTypeMaker, event.FeeType)
	case <-time.After(1 * time.Second):
		t.Fatal("expected partial fill event for trade 3 timed out")
	}

	// Step 4: Trade 4 at 50000.0 for 2.0 BTC. VolumeAhead is 0. Available fill is 2.0 BTC.
	// Fills remaining 1.0 BTC fully.
	trade4 := &tradewind.Trade{
		Symbol:    "BTCUSDT",
		Price:     50000.0,
		Quantity:  2.0,
		Side:      tradewind.SideSell,
		Timestamp: time.Now(),
	}
	require.NoError(t, engine.ApplyTrade(trade4))

	select {
	case event := <-fillEvents:
		assert.Equal(t, "fifo-order-1", event.OrderID)
		assert.Equal(t, 1.0, event.FillQty)
		assert.Equal(t, 2.0, event.FilledQty)
		assert.True(t, event.IsFull)
		assert.Equal(t, tradewind.FeeTypeMaker, event.FeeType)
	case <-time.After(1 * time.Second):
		t.Fatal("expected full fill event for trade 4 timed out")
	}
}

func TestPaperMatchingEngine_MultiSymbolOrderBookIsolation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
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
	orderBTC := &tradewind.Order{
		ID:        "mkt-btc",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeMarket,
		Quantity:  1.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	}

	execBTC, err := engine.ExecuteOrderDirect(ctx, orderBTC)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusFilled, execBTC.Status)
	assert.GreaterOrEqual(t, execBTC.AvgFillPrice, 80100.0)
}

func TestPaperMatchingEngine_PlaceOrder_LatencyBuffer(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &tradewind.PaperEngineConfig{
		LatencyConfig: tradewind.LatencyConfig{
			LatencyFunc: func() time.Duration { return 25 * time.Millisecond },
		},
	}

	engine := tradewind.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	require.NoError(t, engine.ApplyDepth(depth))

	fillChan := make(chan tradewind.EngineFillEvent, 1)
	engine.OnFill(func(event *tradewind.EngineFillEvent) {
		if event != nil {
			fillChan <- *event
		}
	})

	startTime := time.Now()
	order := &tradewind.Order{
		ID:        "lat-1",
		UserID:    "user-lat",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeMarket,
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

	cfg := &tradewind.PaperEngineConfig{
		LatencyConfig: tradewind.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	}
	engine := tradewind.NewPaperMatchingEngine(ctx, cfg)
	defer func() {
		_ = engine.Close()
	}()

	depth := createTestDepth("BTCUSDT", 50000.0, 50100.0)
	_ = engine.ApplyDepth(depth)

	order := &tradewind.Order{
		ID:       "bm-mkt",
		Symbol:   "BTCUSDT",
		Side:     tradewind.SideBuy,
		Type:     tradewind.OrderTypeMarket,
		Quantity: 0.1,
	}

	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_, _ = engine.ExecuteOrderDirect(ctx, order)
	}
}
