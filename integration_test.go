package tradewind_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/require"
)

// priceUpdateRecorder is a PositionWatcher that records every price
// update it receives, so the test can observe the real-time P&L that
// UpdatePrice broadcasts.
type priceUpdateRecorder struct {
	mu      sync.Mutex
	updates []recordedPriceUpdate
}

type recordedPriceUpdate struct {
	price float64
	pnl   float64
}

func (r *priceUpdateRecorder) OnPriceUpdate(_ context.Context, p *tradewind.Position, price float64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.updates = append(r.updates, recordedPriceUpdate{price: price, pnl: p.UnrealizedPnL})
}

// TestPaperFlowEndToEnd drives the full paper-trading lifecycle through the public API only: simulated adapter -> engine -> positions -> risk. Settings zero out fees so P&L is price movement minus exit slippage; slippage stays at the 0.001 default (a Slippage of 0 means the default), so close prices are the slippage-adjusted prices and P&L expectations derive from them. The market fill still carries sub-cent market impact, so the fill price is asserted within a cent of the ask and P&L expectations derive from the actual fill price.
func TestPaperFlowEndToEnd(t *testing.T) {
	ctx := context.Background()
	userID := "user-1"

	settings := tradewind.NewDefaultSettings(userID)
	settings.Slippage = 0
	settings.MakerFeeRate = 0
	settings.TakerFeeRate = 0

	posStore := tradewind.NewMemPositionStore()
	orderStore := tradewind.NewMemOrderStore()
	settingsStore := tradewind.NewMemSettingsStore()
	require.NoError(t, settingsStore.SaveSettings(ctx, settings))

	positions := tradewind.NewPositions(posStore, nil, nil)
	positions.SetSettingsStore(settingsStore)
	watcher := &priceUpdateRecorder{}
	positions.AddWatcher(watcher)

	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	require.NoError(t, err)
	defer func() { _ = adapter.Close() }()
	adapter.SetOrderStore(orderStore)

	// Feed depth: the market order fills against this book.
	require.NoError(t, adapter.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
		Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}},
		Timestamp: time.Now(),
	}))

	// Place a market buy. The fill price comes from the book, not the
	// order price: the order asks 50000, the ask is 50100.
	order, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:      userID,
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeMarket,
		Quantity:    0.01,
		Price:       50000,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	require.NoError(t, err)
	require.NotEmpty(t, order.ID)

	// Market orders fill asynchronously through the latency buffer.
	order = waitForOrderStatus(t, adapter, order.ID, tradewind.OrderStatusFilled)
	require.InDelta(t, 0.01, order.FilledQty, 1e-12)
	require.InDelta(t, 50100.0, order.AvgFillPrice, 0.01)
	fillPrice := order.AvgFillPrice

	// The filled order is persisted in the order store.
	stored, err := adapter.GetOrderStatus(ctx, order.ID)
	require.NoError(t, err)
	require.Equal(t, tradewind.OrderStatusFilled, stored.Status)
	require.InDelta(t, 0.01, stored.FilledQty, 1e-12)
	require.InDelta(t, fillPrice, stored.AvgFillPrice, 1e-12)

	pos, err := positions.OpenPosition(ctx, tradewind.OpenPositionParams{
		UserID:     userID,
		Exchange:   "binance",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		EntryPrice: fillPrice,
		Quantity:   order.FilledQty,
	})
	require.NoError(t, err)
	require.NotEmpty(t, pos.ID)
	require.Equal(t, tradewind.PositionStatusOpen, pos.Status)
	require.InDelta(t, fillPrice, pos.EntryPrice, 1e-12)
	require.InDelta(t, 0.01, pos.Quantity, 1e-12)
	require.InDelta(t, fillPrice*0.01, pos.Notional, 1e-9)
	require.InDelta(t, 0.0, pos.UnrealizedPnL, 1e-12)
	require.InDelta(t, fillPrice, pos.CurrentPrice, 1e-12)

	open, err := positions.ListOpen(ctx, userID)
	require.NoError(t, err)
	require.Len(t, open, 1)
	require.Equal(t, pos.ID, open[0].ID)

	// The funds check counts the open position's notional: 1 BTC at
	// 50100 is ~$50,100, far above the $10,000 paper funds.
	_, err = adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:      userID,
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeMarket,
		Quantity:    1.0,
		Price:       50100,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	require.ErrorIs(t, err, tradewind.ErrInsufficientFunds)

	// Risk: a $50 notional trade is allowed (max single size is 1% of
	// the $10,000 exposure, i.e. $100); a $1,000 notional trade is not.
	allowed, reason, err := risk.CanTrade(ctx, userID, 50)
	require.NoError(t, err)
	require.True(t, allowed)
	require.Empty(t, reason)

	allowed, reason, err = risk.CanTrade(ctx, userID, 1000)
	require.NoError(t, err)
	require.False(t, allowed)
	require.Equal(t, "Position size 1000.00 exceeds maximum allowed (100.00, 1% of portfolio)", reason)

	// Price update: the watcher sees the real-time P&L, about $9.00
	// for 0.01 BTC from ~50100 to 51000.
	require.NoError(t, positions.UpdatePrice(ctx, "BTCUSDT", 51000))
	require.Len(t, watcher.updates, 1)
	require.InDelta(t, 51000.0, watcher.updates[0].price, 1e-12)
	require.InDelta(t, (51000-fillPrice)*0.01, watcher.updates[0].pnl, 1e-9)

	// UpdatePrice broadcasts; it does not rewrite the stored position
	// (no save on ticks), so a later Get still shows the open-time P&L.
	storedPos, err := positions.Get(ctx, userID, pos.ID)
	require.NoError(t, err)
	require.InDelta(t, 0.0, storedPos.UnrealizedPnL, 1e-12)
	require.InDelta(t, fillPrice, storedPos.CurrentPrice, 1e-12)

	// Partial close: half the position at 51000, about $4.24 realised
	// after the 0.001 exit slippage (the exit fills at 50949).
	partialClosePrice := 51000.0 * (1 - 0.001)
	remaining, err := positions.ClosePartialPosition(ctx, userID, pos.ID, 51000, 0.005, "take-profit")
	require.NoError(t, err)
	require.Equal(t, tradewind.PositionStatusOpen, remaining.Status)
	require.InDelta(t, 0.005, remaining.Quantity, 1e-12)
	require.InDelta(t, (partialClosePrice-fillPrice)*0.005, remaining.RealizedPnL, 1e-9)
	require.InDelta(t, (partialClosePrice-fillPrice)*0.005, remaining.UnrealizedPnL, 1e-9)

	// The partial close is persisted: a fresh Get shows the same state.
	storedPos, err = positions.Get(ctx, userID, pos.ID)
	require.NoError(t, err)
	require.Equal(t, tradewind.PositionStatusOpen, storedPos.Status)
	require.InDelta(t, 0.005, storedPos.Quantity, 1e-12)
	require.InDelta(t, (partialClosePrice-fillPrice)*0.005, storedPos.RealizedPnL, 1e-9)

	// The closed leg is recorded as its own closed position, so the
	// circuit breaker and ListPositionsClosedSince see partial closes.
	closedSince, err := positions.ListPositionsClosedSince(ctx, userID, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	require.Len(t, closedSince, 1)
	require.Equal(t, tradewind.PositionStatusClosed, closedSince[0].Status)
	require.NotEqual(t, pos.ID, closedSince[0].ID)
	require.InDelta(t, 0.005, closedSince[0].Quantity, 1e-12)
	require.InDelta(t, (partialClosePrice-fillPrice)*0.005, closedSince[0].RealizedPnL, 1e-9)
	require.Equal(t, "take-profit", closedSince[0].CloseReason)

	// Full close of the rest at 52000, about $9.24 for the remaining
	// 0.005 BTC after exit slippage (the exit fills at 51948).
	// RealizedPnL accumulates across closes, so the returned position
	// holds the trade total: about $13.48 ($4.24 from the partial close
	// plus $9.24 from this close). The stored record carries only this
	// close's fraction (asserted below).
	finalClosePrice := 52000.0 * (1 - 0.001)
	closed, err := positions.ClosePosition(ctx, userID, pos.ID, 52000, "take-profit")
	require.NoError(t, err)
	require.Equal(t, tradewind.PositionStatusClosed, closed.Status)
	require.InDelta(t, finalClosePrice, closed.CurrentPrice, 1e-12)
	require.InDelta(t, (finalClosePrice-fillPrice)*0.005, closed.GrossPnL, 1e-9)
	require.InDelta(t, (partialClosePrice-fillPrice)*0.005+(finalClosePrice-fillPrice)*0.005, closed.RealizedPnL, 1e-9)
	require.InDelta(t, 0.0, closed.UnrealizedPnL, 1e-12)

	// The final close adds a second closed record; the partial leg is still there.
	closedSince, err = positions.ListPositionsClosedSince(ctx, userID, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	require.Len(t, closedSince, 2)

	// Each stored record carries only its own fraction: the partial leg
	// $4.24 and the final close $9.24, so the listing sums to the
	// $13.48 trade total without double-counting the leg.
	for _, c := range closedSince {
		if c.ID == pos.ID {
			require.InDelta(t, (finalClosePrice-fillPrice)*0.005, c.RealizedPnL, 1e-9)
		} else {
			require.InDelta(t, (partialClosePrice-fillPrice)*0.005, c.RealizedPnL, 1e-9)
		}
	}

	open, err = positions.ListOpen(ctx, userID)
	require.NoError(t, err)
	require.Empty(t, open)

	all, err := positions.List(ctx, userID)
	require.NoError(t, err)
	// Two rows for one trade: the partial-close leg and the final close.
	require.Len(t, all, 2)
	require.Equal(t, tradewind.PositionStatusClosed, all[0].Status)
}
