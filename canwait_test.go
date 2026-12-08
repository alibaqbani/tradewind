package tradewind_test

import (
	"context"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

// canWaitRecordingLogger records every entry per level, for asserting
// which logger a component wrote to.
type canWaitRecordingLogger struct {
	mu         sync.Mutex
	errors     []string
	warns      []string
	infos      []string
	activities []string
}

func (l *canWaitRecordingLogger) Error(_ context.Context, msg string, _ ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errors = append(l.errors, msg)
}

func (l *canWaitRecordingLogger) Warn(_ context.Context, msg string, _ ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.warns = append(l.warns, msg)
}

func (l *canWaitRecordingLogger) Info(_ context.Context, msg string, _ ...any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.infos = append(l.infos, msg)
}

func (l *canWaitRecordingLogger) Activity(_ context.Context, _, _, message, _ string, _ map[string]any) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.activities = append(l.activities, message)
}

func (l *canWaitRecordingLogger) saw(sub string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, msgs := range [][]string{l.errors, l.warns, l.infos, l.activities} {
		for _, msg := range msgs {
			if strings.Contains(msg, sub) {
				return true
			}
		}
	}

	return false
}

func canWaitDepth(symbol string, bestBid, bestAsk float64) *tradewind.Depth {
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

func canWaitStopEngine(t *testing.T) (*tradewind.PaperMatchingEngine, chan tradewind.EngineFillEvent) {
	t.Helper()
	ctx := context.Background()
	engine := tradewind.NewPaperMatchingEngine(ctx, nil)
	t.Cleanup(func() { _ = engine.Close() })

	fills := make(chan tradewind.EngineFillEvent, 4)
	engine.OnFill(func(event *tradewind.EngineFillEvent) {
		if event != nil {
			fills <- *event
		}
	})

	return engine, fills
}

func canWaitNoFill(t *testing.T, fills chan tradewind.EngineFillEvent) {
	t.Helper()
	select {
	case fill := <-fills:
		t.Fatalf("unexpected fill: %+v", fill)
	default:
	}
}

func TestStopOrder_RestsUntilCross(t *testing.T) {
	ctx := context.Background()
	engine, fills := canWaitStopEngine(t)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50000.0, 50100.0)))

	placed, err := engine.PlaceOrder(ctx, &tradewind.Order{
		ID:        "stop-1",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeStop,
		Quantity:  1.0,
		Price:     50200.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, placed.Status)
	canWaitNoFill(t, fills)

	// Same book: no cross, still resting.
	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50000.0, 50100.0)))
	assert.Equal(t, tradewind.OrderStatusNew, placed.Status)
	canWaitNoFill(t, fills)

	// Ask reaches the stop price: triggers and fills at the book VWAP.
	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50100.0, 50200.0)))
	assert.Equal(t, tradewind.OrderStatusFilled, placed.Status)
	assert.InDelta(t, 50200.0, placed.AvgFillPrice, 1.0)
	assert.InDelta(t, 1.0, placed.FilledQty, 1e-9)

	select {
	case fill := <-fills:
		assert.Equal(t, "stop-1", fill.OrderID)
		assert.True(t, fill.IsFull)
		assert.InDelta(t, 50200.0, fill.Price, 1.0)
	default:
		t.Fatal("expected a fill event on trigger")
	}
}

func TestStopOrder_SellTriggersOnBidCross(t *testing.T) {
	ctx := context.Background()
	engine, fills := canWaitStopEngine(t)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50000.0, 50100.0)))

	placed, err := engine.PlaceOrder(ctx, &tradewind.Order{
		ID:        "stop-sell-1",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideSell,
		Type:      tradewind.OrderTypeStop,
		Quantity:  1.0,
		Price:     49500.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, placed.Status)

	// Bid falls to the stop price: triggers and fills at the bid VWAP.
	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 49500.0, 49600.0)))
	assert.Equal(t, tradewind.OrderStatusFilled, placed.Status)
	assert.InDelta(t, 49500.0, placed.AvgFillPrice, 1.0)

	select {
	case fill := <-fills:
		assert.Equal(t, "stop-sell-1", fill.OrderID)
		assert.True(t, fill.IsFull)
	default:
		t.Fatal("expected a fill event on trigger")
	}
}

func TestStopOrder_NoTriggerBeforeCross(t *testing.T) {
	ctx := context.Background()
	engine, fills := canWaitStopEngine(t)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50000.0, 50100.0)))

	placed, err := engine.PlaceOrder(ctx, &tradewind.Order{
		ID:        "stop-2",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeStop,
		Quantity:  1.0,
		Price:     50200.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	require.NoError(t, err)

	// Ask one tick below the stop: still resting, no fill.
	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50099.0, 50199.0)))
	assert.Equal(t, tradewind.OrderStatusNew, placed.Status)
	canWaitNoFill(t, fills)
}

func TestStopOrder_TriggersAtPlacementWhenAlreadyCrossed(t *testing.T) {
	ctx := context.Background()
	engine, fills := canWaitStopEngine(t)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50200.0, 50300.0)))

	placed, err := engine.PlaceOrder(ctx, &tradewind.Order{
		ID:        "stop-3",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeStop,
		Quantity:  1.0,
		Price:     50200.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusFilled, placed.Status)

	select {
	case fill := <-fills:
		assert.Equal(t, "stop-3", fill.OrderID)
	default:
		t.Fatal("expected a fill event for an already-crossed stop")
	}
}

func TestStopOrder_RequiresStopPrice(t *testing.T) {
	ctx := context.Background()
	engine, _ := canWaitStopEngine(t)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50000.0, 50100.0)))

	placed, err := engine.PlaceOrder(ctx, &tradewind.Order{
		ID:        "stop-4",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeStop,
		Quantity:  1.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	assert.ErrorIs(t, err, tradewind.ErrStopPriceRequired)
	require.NotNil(t, placed)
	assert.Equal(t, tradewind.OrderStatusRejected, placed.Status)

	direct, err := engine.ExecuteOrderDirect(ctx, &tradewind.Order{
		ID:        "stop-5",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeStop,
		Quantity:  1.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	assert.ErrorIs(t, err, tradewind.ErrStopPriceRequired)
	require.NotNil(t, direct)
	assert.Equal(t, tradewind.OrderStatusRejected, direct.Status)
}

func TestStopOrder_CancelBeforeTrigger(t *testing.T) {
	ctx := context.Background()
	engine, fills := canWaitStopEngine(t)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50000.0, 50100.0)))

	placed, err := engine.PlaceOrder(ctx, &tradewind.Order{
		ID:        "stop-6",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeStop,
		Quantity:  1.0,
		Price:     50200.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	require.NoError(t, err)

	require.NoError(t, engine.CancelOrder(ctx, "stop-6"))
	assert.Equal(t, tradewind.OrderStatusCancelled, placed.Status)

	// A later cross must not fill a cancelled stop.
	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50100.0, 50200.0)))
	assert.Equal(t, tradewind.OrderStatusCancelled, placed.Status)
	canWaitNoFill(t, fills)
}

func TestStopOrder_PartialFillCancelsRemainder(t *testing.T) {
	ctx := context.Background()
	engine, fills := canWaitStopEngine(t)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50000.0, 50100.0)))

	// Book holds 30 at the ask (10 + 20); a 40 stop fills 30 and
	// cancels the remainder, like a market order.
	placed, err := engine.PlaceOrder(ctx, &tradewind.Order{
		ID:        "stop-7",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeStop,
		Quantity:  40.0,
		Price:     50200.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	require.NoError(t, err)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50100.0, 50200.0)))
	assert.Equal(t, tradewind.OrderStatusCancelled, placed.Status)
	assert.InDelta(t, 30.0, placed.FilledQty, 1e-9)

	select {
	case fill := <-fills:
		assert.Equal(t, "stop-7", fill.OrderID)
		assert.False(t, fill.IsFull)
		assert.InDelta(t, 30.0, fill.FilledQty, 1e-9)
	default:
		t.Fatal("expected a partial fill event on trigger")
	}
}

func TestStopOrder_CancelAfterTrigger(t *testing.T) {
	ctx := context.Background()
	engine, fills := canWaitStopEngine(t)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50000.0, 50100.0)))

	// Full fill on trigger: cancel reports already-filled, not not-found.
	placed, err := engine.PlaceOrder(ctx, &tradewind.Order{
		ID:        "stop-8",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeStop,
		Quantity:  1.0,
		Price:     50200.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	require.NoError(t, err)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50100.0, 50200.0)))
	assert.Equal(t, tradewind.OrderStatusFilled, placed.Status)
	assert.ErrorIs(t, engine.CancelOrder(ctx, "stop-8"), tradewind.ErrOrderAlreadyFilled)

	// Partial fill on trigger: the remainder is cancelled, so cancel
	// reports already-cancelled.
	placed, err = engine.PlaceOrder(ctx, &tradewind.Order{
		ID:        "stop-9",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeStop,
		Quantity:  40.0,
		Price:     50300.0,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	require.NoError(t, err)

	require.NoError(t, engine.ApplyDepth(canWaitDepth("BTCUSDT", 50200.0, 50300.0)))
	assert.Equal(t, tradewind.OrderStatusCancelled, placed.Status)
	assert.InDelta(t, 30.0, placed.FilledQty, 1e-9)
	assert.ErrorIs(t, engine.CancelOrder(ctx, "stop-9"), tradewind.ErrOrderAlreadyCanceled)

	// Both triggers produced their fill events.
	for range 2 {
		select {
		case <-fills:
		default:
			t.Fatal("expected a fill event for each triggered stop")
		}
	}
	canWaitNoFill(t, fills)
}

func TestStopOrder_AdapterCancelAfterTrigger(t *testing.T) {
	ctx := context.Background()

	posSvc := new(mockPosService)
	posSvc.On("ListOpen", mock.Anything, "user-1").Return([]*tradewind.Position{}, nil)
	risk := tradewind.NewRisk(tradewind.NewMemPositionStore(), nil, nil)
	store := tradewind.NewMemOrderStore()
	adapter, err := tradewind.NewSimulatedAdapter(ctx, posSvc, risk, nil, nil, tradewind.WithOrderStore(store))
	require.NoError(t, err)
	defer func() { _ = adapter.Close() }()

	require.NoError(t, adapter.ApplyDepth(canWaitDepth("BTCUSDT", 50000.0, 50100.0)))

	placed, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:   "user-1",
		Symbol:   "BTCUSDT",
		Side:     tradewind.SideBuy,
		Type:     tradewind.OrderTypeStop,
		Quantity: 0.1,
		Price:    50200.0,
	})
	require.NoError(t, err)

	require.NoError(t, adapter.ApplyDepth(canWaitDepth("BTCUSDT", 50100.0, 50200.0)))

	stored, err := adapter.GetOrderStatus(ctx, placed.ID)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusFilled, stored.Status)

	_, err = adapter.CancelOrder(ctx, placed.ID)
	assert.ErrorIs(t, err, tradewind.ErrOrderAlreadyFilled)

	posSvc.AssertExpectations(t)
}

func TestStopOrder_AdapterFillsOnCross(t *testing.T) {
	ctx := context.Background()

	posSvc := new(mockPosService)
	posSvc.On("ListOpen", mock.Anything, "user-1").Return([]*tradewind.Position{}, nil)
	risk := tradewind.NewRisk(tradewind.NewMemPositionStore(), nil, nil)
	store := tradewind.NewMemOrderStore()
	adapter, err := tradewind.NewSimulatedAdapter(ctx, posSvc, risk, nil, nil, tradewind.WithOrderStore(store))
	require.NoError(t, err)
	defer func() { _ = adapter.Close() }()

	require.NoError(t, adapter.ApplyDepth(canWaitDepth("BTCUSDT", 50000.0, 50100.0)))

	placed, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:   "user-1",
		Symbol:   "BTCUSDT",
		Side:     tradewind.SideBuy,
		Type:     tradewind.OrderTypeStop,
		Quantity: 0.1,
		Price:    50200.0,
	})
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, placed.Status)

	stored, err := adapter.GetOrderStatus(ctx, placed.ID)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, stored.Status)

	require.NoError(t, adapter.ApplyDepth(canWaitDepth("BTCUSDT", 50100.0, 50200.0)))

	stored, err = adapter.GetOrderStatus(ctx, placed.ID)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusFilled, stored.Status)
	assert.Equal(t, tradewind.OrderTypeStop, stored.Type)
	assert.InDelta(t, 0.1, stored.FilledQty, 1e-9)
	assert.InDelta(t, 50200.0, stored.AvgFillPrice, 1.0)

	posSvc.AssertExpectations(t)
}

func canWaitOpenPosition(t *testing.T, positions *tradewind.Positions, entryPrice, contextPrice float64) (*tradewind.Position, error) {
	t.Helper()
	return positions.OpenPosition(context.Background(), tradewind.OpenPositionParams{
		UserID:       "user-1",
		Symbol:       "BTCUSDT",
		Side:         tradewind.PositionSideLong,
		EntryPrice:   entryPrice,
		Quantity:     1.0,
		ContextPrice: contextPrice,
	})
}

func TestPositions_UpdateStopLoss_AllowsWideningWithOption(t *testing.T) {
	ctx := context.Background()

	openLongWithStop := func(positions *tradewind.Positions) *tradewind.Position {
		pos, err := positions.OpenPosition(ctx, tradewind.OpenPositionParams{
			UserID: "user-1", Symbol: "BTCUSDT", Side: tradewind.PositionSideLong,
			EntryPrice: 50000.0, Quantity: 1.0, ContextPrice: 50000.0, StopLoss: 49000.0,
		})
		require.NoError(t, err)

		return pos
	}

	// Default: widening is rejected.
	positions := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil)
	pos := openLongWithStop(positions)
	_, err := positions.UpdateStopLoss(ctx, "user-1", pos.ID, 48500.0, "")
	assert.ErrorIs(t, err, tradewind.ErrInvalidStopLoss)

	// Opt-out: widening is accepted.
	positions2 := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil, tradewind.WithAllowStopWidening(true))
	pos2 := openLongWithStop(positions2)
	updated, err := positions2.UpdateStopLoss(ctx, "user-1", pos2.ID, 48500.0, "")
	require.NoError(t, err)
	assert.InDelta(t, 48500.0, updated.StopLoss, 1e-9)
}

func TestPositions_UpdateStopLoss_WideningStillNeedsValidBracket(t *testing.T) {
	ctx := context.Background()
	positions := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil, tradewind.WithAllowStopWidening(true))

	pos, err := positions.OpenPosition(ctx, tradewind.OpenPositionParams{
		UserID: "user-1", Symbol: "BTCUSDT", Side: tradewind.PositionSideLong,
		EntryPrice: 50000.0, Quantity: 1.0, ContextPrice: 50000.0, StopLoss: 49000.0,
	})
	require.NoError(t, err)

	// A widened stop above entry is still rejected: the bracket
	// check stays in place even with the opt-out.
	_, err = positions.UpdateStopLoss(ctx, "user-1", pos.ID, 50500.0, "")
	assert.ErrorIs(t, err, tradewind.ErrInvalidBracketPrices)
}

func TestPositions_OpenPosition_PriceSanityBand(t *testing.T) {
	// Default band is 10%: a 12% deviation is rejected.
	positions := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil)
	_, err := canWaitOpenPosition(t, positions, 56000.0, 50000.0)
	assert.ErrorIs(t, err, tradewind.ErrPriceDeviation)
	assert.Contains(t, err.Error(), ">10%")

	// A 20% band allows the same open.
	wide := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil, tradewind.WithPriceSanityBand(0.20))
	pos, err := canWaitOpenPosition(t, wide, 56000.0, 50000.0)
	require.NoError(t, err)
	assert.InDelta(t, 56000.0, pos.EntryPrice, 1e-9)

	// The error names the configured band.
	_, err = canWaitOpenPosition(t, wide, 62500.0, 50000.0)
	assert.ErrorIs(t, err, tradewind.ErrPriceDeviation)
	assert.Contains(t, err.Error(), ">20%")

	// A negative band is ignored: the 10% default still applies.
	negative := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil, tradewind.WithPriceSanityBand(-0.5))
	_, err = canWaitOpenPosition(t, negative, 56000.0, 50000.0)
	assert.ErrorIs(t, err, tradewind.ErrPriceDeviation)
}

func TestPositions_Logger_RoutesToInstanceLogger(t *testing.T) {
	global := &canWaitRecordingLogger{}
	tradewind.SetLogger(global)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	rec := &canWaitRecordingLogger{}
	positions := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil, tradewind.WithPositionsLogger(rec))

	_, err := canWaitOpenPosition(t, positions, 50000.0, 50000.0)
	require.NoError(t, err)

	assert.True(t, rec.saw("Opened LONG position for BTCUSDT"))
	assert.False(t, global.saw("Opened LONG position for BTCUSDT"))
}

func TestPositions_Logger_TwoInstancesSeparate(t *testing.T) {
	tradewind.SetLogger(nil)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	recBTC := &canWaitRecordingLogger{}
	recETH := &canWaitRecordingLogger{}
	posBTC := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil, tradewind.WithPositionsLogger(recBTC))
	posETH := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil, tradewind.WithPositionsLogger(recETH))

	_, err := posBTC.OpenPosition(context.Background(), tradewind.OpenPositionParams{
		UserID: "user-1", Symbol: "BTCUSDT", Side: tradewind.PositionSideLong,
		EntryPrice: 50000.0, Quantity: 1.0, ContextPrice: 50000.0,
	})
	require.NoError(t, err)
	_, err = posETH.OpenPosition(context.Background(), tradewind.OpenPositionParams{
		UserID: "user-1", Symbol: "ETHUSDT", Side: tradewind.PositionSideLong,
		EntryPrice: 3000.0, Quantity: 1.0, ContextPrice: 3000.0,
	})
	require.NoError(t, err)

	assert.True(t, recBTC.saw("Opened LONG position for BTCUSDT"))
	assert.False(t, recBTC.saw("Opened LONG position for ETHUSDT"))
	assert.True(t, recETH.saw("Opened LONG position for ETHUSDT"))
	assert.False(t, recETH.saw("Opened LONG position for BTCUSDT"))
}

func TestPositions_Logger_FallsBackToGlobal(t *testing.T) {
	global := &canWaitRecordingLogger{}
	tradewind.SetLogger(global)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	positions := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil)
	_, err := canWaitOpenPosition(t, positions, 50000.0, 50000.0)
	require.NoError(t, err)

	assert.True(t, global.saw("Opened LONG position for BTCUSDT"))
}

func TestRisk_Logger_RoutesToInstanceLogger(t *testing.T) {
	global := &canWaitRecordingLogger{}
	tradewind.SetLogger(global)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	rec := &canWaitRecordingLogger{}
	risk := tradewind.NewRisk(tradewind.NewMemPositionStore(), nil, nil, tradewind.WithRiskLogger(rec))

	risk.HandleSettingsUpdate(context.Background(), tradewind.NewDefaultSettings("user-1"))

	assert.True(t, rec.saw("Risk Manager: Updating cached settings"))
	assert.False(t, global.saw("Risk Manager: Updating cached settings"))
}

func TestRisk_Logger_PropagatesToKillSwitch(t *testing.T) {
	tradewind.SetLogger(nil)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	rec := &canWaitRecordingLogger{}
	risk := tradewind.NewRisk(tradewind.NewMemPositionStore(), nil, nil, tradewind.WithRiskLogger(rec))

	risk.KillSwitch().Halt(context.Background(), "test halt", "TEST")

	assert.True(t, rec.saw("Trading HALTED"))
}

func TestKillSwitch_Logger_RoutesToInstanceLogger(t *testing.T) {
	global := &canWaitRecordingLogger{}
	tradewind.SetLogger(global)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	rec := &canWaitRecordingLogger{}
	ks := tradewind.NewKillSwitch(nil, tradewind.WithKillSwitchLogger(rec))

	ks.Halt(context.Background(), "test halt", "TEST")
	assert.True(t, rec.saw("Trading HALTED"))
	assert.False(t, global.saw("Trading HALTED"))

	ks.Resume(context.Background())
	assert.True(t, rec.saw("Trading RESUMED"))
}

func TestCircuitBreaker_Logger_RoutesToInstanceLogger(t *testing.T) {
	ctx := context.Background()
	tradewind.SetLogger(nil)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	store := tradewind.NewMemPositionStore()
	require.NoError(t, store.Save(ctx, "user-1", &tradewind.Position{
		ID: "p1", UserID: "user-1", Status: tradewind.PositionStatusClosed,
		RealizedPnL: -1.0, UpdatedAt: time.Now().UTC(),
	}))

	rec := &canWaitRecordingLogger{}
	cb := tradewind.NewCircuitBreaker(store, nil, tradewind.WithCircuitBreakerLogger(rec))

	tripped, _, haltType, err := cb.Check(ctx, "user-1", 10000, 0, 0)
	require.NoError(t, err)
	assert.True(t, tripped)
	assert.Equal(t, tradewind.HaltTypeCircuitBreaker, haltType)
	assert.True(t, rec.saw("Daily loss limit reached"))
}

func TestThrottler_Logger_RoutesToInstanceLogger(t *testing.T) {
	ctx := context.Background()
	userID := "throttler-logger-user"
	tradewind.SetLogger(nil)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	store := tradewind.NewMemPositionStore()
	shadowEngine := tradewind.NewShadowRecoveryEngine()
	throttler := tradewind.NewThrottler(store, shadowEngine)
	rec := &canWaitRecordingLogger{}
	throttler.SetLogger(rec)

	s := tradewind.NewDefaultSettings(userID)
	s.DrawdownDefenseEnabled = true
	s.ShadowRecoveryEnabled = true

	// Losses on three different symbols, so the single-symbol
	// quarantine path does not apply and the shadow path runs.
	symbols := []string{"BTCUSDT", "ETHUSDT", "SOLUSDT"}
	for i, symbol := range symbols {
		require.NoError(t, store.Save(ctx, userID, &tradewind.Position{
			ID:          fmt.Sprintf("loss-%d", i),
			UserID:      userID,
			Symbol:      symbol,
			Status:      tradewind.PositionStatusClosed,
			RealizedPnL: -100.0,
			UpdatedAt:   time.Now().Add(time.Duration(i-3) * time.Minute),
		}))
	}

	_, _, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
	require.NoError(t, err)
	assert.Contains(t, reason, "shadow recovery mode")
	assert.True(t, rec.saw("shifted system to shadow recovery mode"))
}

func TestShadowRecoveryEngine_Logger_RoutesToInstanceLogger(t *testing.T) {
	ctx := context.Background()
	tradewind.SetLogger(nil)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	rec := &canWaitRecordingLogger{}
	engine := tradewind.NewShadowRecoveryEngine(tradewind.WithShadowLogger(rec))

	_, err := engine.UpdateLossStreak(ctx, 3)
	require.NoError(t, err)

	verified, err := engine.RecordShadowOutcome(ctx, 10.0)
	require.NoError(t, err)
	assert.False(t, verified)

	verified, err = engine.RecordShadowOutcome(ctx, 10.0)
	require.NoError(t, err)
	assert.True(t, verified)
	assert.True(t, rec.saw("verified 2 consecutive paper wins"))
}

type stubEnforcerPositionManager struct{}

func (stubEnforcerPositionManager) ListOpen(_ context.Context, _ string) ([]*tradewind.Position, error) {
	return []*tradewind.Position{}, nil
}

func (stubEnforcerPositionManager) ClosePosition(_ context.Context, _, _ string, _ float64, _ string) (*tradewind.Position, error) {
	return nil, nil
}

func (stubEnforcerPositionManager) UpdateStopLoss(_ context.Context, _, _ string, _ float64, _ string) (*tradewind.Position, error) {
	return nil, nil
}

func (stubEnforcerPositionManager) ClosePartialPosition(_ context.Context, _, _ string, _, _ float64, _ string) (*tradewind.Position, error) {
	return nil, nil
}

func TestRiskEnforcer_Logger_RoutesToInstanceLogger(t *testing.T) {
	ctx := context.Background()
	tradewind.SetLogger(nil)
	t.Cleanup(func() { tradewind.SetLogger(nil) })

	rec := &canWaitRecordingLogger{}
	enforcer := tradewind.NewRiskEnforcer(stubEnforcerPositionManager{}, nil, tradewind.WithEnforcerLogger(rec))

	ctxTimeout, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
	defer cancel()
	_ = enforcer.Start(ctxTimeout)

	assert.True(t, rec.saw("Risk Enforcer Started"))
}
