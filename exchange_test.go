package tradewind_test

import (
	"context"
	"testing"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newExchangeTestAdapter(t *testing.T, ctx context.Context) (*tradewind.SimulatedAdapter, *tradewind.Positions) {
	t.Helper()

	posStore := tradewind.NewMemPositionStore()
	orderStore := tradewind.NewMemOrderStore()
	settingsStore := tradewind.NewMemSettingsStore()

	positions := tradewind.NewPositions(posStore, nil, nil)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore,
		tradewind.WithOrderStore(orderStore))
	require.NoError(t, err)
	t.Cleanup(func() { _ = adapter.Close() })

	require.NoError(t, adapter.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
		Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}},
		Timestamp: time.Now(),
	}))

	return adapter, positions
}

func TestExchangeName(t *testing.T) {
	ctx := context.Background()
	adapter, _ := newExchangeTestAdapter(t, ctx)

	var venue tradewind.Exchange = adapter
	assert.Equal(t, "paper", venue.Name())
}

func TestExchangePlaceOrder(t *testing.T) {
	ctx := context.Background()
	adapter, _ := newExchangeTestAdapter(t, ctx)

	var venue tradewind.Exchange = adapter
	order, err := venue.PlaceOrder(ctx, &tradewind.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeMarket,
		Quantity:    0.01,
		Price:       50000,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	require.NoError(t, err)
	// Market orders fill asynchronously through the latency buffer.
	order = waitForOrderStatus(t, adapter, order.ID, tradewind.OrderStatusFilled)
	require.InDelta(t, 0.01, order.FilledQty, 1e-12)

	// The same order through the concrete adapter fills the same way.
	same, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeMarket,
		Quantity:    0.01,
		Price:       50000,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	require.NoError(t, err)
	same = waitForOrderStatus(t, adapter, same.ID, tradewind.OrderStatusFilled)
	assert.Equal(t, order.Status, same.Status)
	assert.InDelta(t, order.FilledQty, same.FilledQty, 1e-12)
	assert.InDelta(t, order.AvgFillPrice, same.AvgFillPrice, 1e-12)
}

func TestExchangeCancelOrder(t *testing.T) {
	ctx := context.Background()
	adapter, _ := newExchangeTestAdapter(t, ctx)

	var venue tradewind.Exchange = adapter
	order, err := venue.PlaceOrder(ctx, &tradewind.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeLimit,
		Quantity:    0.01,
		Price:       49000,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	require.NoError(t, err)
	require.Equal(t, tradewind.OrderStatusNew, order.Status)

	cancelled, err := venue.CancelOrder(ctx, order.ID)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusCancelled, cancelled.Status)

	stored, err := venue.GetOrderStatus(ctx, order.ID)
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusCancelled, stored.Status)
}

func TestExchangeGetOrderStatus(t *testing.T) {
	ctx := context.Background()
	adapter, _ := newExchangeTestAdapter(t, ctx)

	var venue tradewind.Exchange = adapter
	order, err := venue.PlaceOrder(ctx, &tradewind.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeMarket,
		Quantity:    0.01,
		Price:       50000,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	require.NoError(t, err)

	// Market orders fill asynchronously through the latency buffer.
	status := waitForOrderStatus(t, adapter, order.ID, tradewind.OrderStatusFilled)
	assert.Equal(t, order.ID, status.ID)
	assert.Equal(t, tradewind.OrderStatusFilled, status.Status)
	assert.InDelta(t, 50100.0, status.AvgFillPrice, 0.01)
}

func TestExchangeBalances(t *testing.T) {
	ctx := context.Background()
	userID := "user-1"
	adapter, positions := newExchangeTestAdapter(t, ctx)

	var venue tradewind.Exchange = adapter

	balances, err := venue.Balances(ctx, userID)
	require.NoError(t, err)
	require.Len(t, balances, 1)
	assert.Equal(t, "USDT", balances[0].Asset)
	assert.InDelta(t, 10000, balances[0].Available, 1e-9)
	assert.InDelta(t, 0, balances[0].Frozen, 1e-9)
	assert.InDelta(t, 10000, balances[0].Total, 1e-9)

	// A resting limit order commits its notional: 0.01 x 49000 = 490.
	order, err := venue.PlaceOrder(ctx, &tradewind.Order{
		UserID:      userID,
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeLimit,
		Quantity:    0.01,
		Price:       49000,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	require.NoError(t, err)
	require.Equal(t, tradewind.OrderStatusNew, order.Status)

	balances, err = venue.Balances(ctx, userID)
	require.NoError(t, err)
	assert.InDelta(t, 9510, balances[0].Available, 1e-9)
	assert.InDelta(t, 490, balances[0].Frozen, 1e-9)
	assert.InDelta(t, 10000, balances[0].Total, 1e-9)

	// An open position commits its notional too: 0.01 x 50000 = 500.
	pos, err := positions.OpenPosition(ctx, tradewind.OpenPositionParams{
		UserID:     userID,
		Exchange:   "binance",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		EntryPrice: 50000,
		Quantity:   0.01,
	})
	require.NoError(t, err)

	balances, err = venue.Balances(ctx, userID)
	require.NoError(t, err)
	assert.InDelta(t, 9010, balances[0].Available, 1e-9)
	assert.InDelta(t, 990, balances[0].Frozen, 1e-9)
	assert.InDelta(t, 10000, balances[0].Total, 1e-9)

	// Cancelling the order frees its notional; closing the position
	// frees the rest.
	_, err = venue.CancelOrder(ctx, order.ID)
	require.NoError(t, err)

	balances, err = venue.Balances(ctx, userID)
	require.NoError(t, err)
	assert.InDelta(t, 9500, balances[0].Available, 1e-9)
	assert.InDelta(t, 500, balances[0].Frozen, 1e-9)

	_, err = positions.ClosePosition(ctx, userID, pos.ID, 50000, "test")
	require.NoError(t, err)

	// Closing realises a small loss: the exit slips to 49950 and both
	// legs pay the taker fee, so the wallet total drops by 0.99975.
	balances, err = venue.Balances(ctx, userID)
	require.NoError(t, err)
	assert.InDelta(t, 9999.00025, balances[0].Available, 1e-9)
	assert.InDelta(t, 0, balances[0].Frozen, 1e-9)
	assert.InDelta(t, 9999.00025, balances[0].Total, 1e-9)
}

func TestExchangeBalancesRealisedPnL(t *testing.T) {
	ctx := context.Background()
	userID := "user-1"
	adapter, positions := newExchangeTestAdapter(t, ctx)

	var venue tradewind.Exchange = adapter

	// A winning close raises the wallet total by the net realised P&L:
	// entry fee 0.25 (taker), exit fee 0.101898 (maker, take-profit),
	// gross 9.49, net realised 9.138102.
	pos, err := positions.OpenPosition(ctx, tradewind.OpenPositionParams{
		UserID:     userID,
		Exchange:   "binance",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		EntryPrice: 50000,
		Quantity:   0.01,
	})
	require.NoError(t, err)

	_, err = positions.ClosePosition(ctx, userID, pos.ID, 51000, "take-profit")
	require.NoError(t, err)

	balances, err := venue.Balances(ctx, userID)
	require.NoError(t, err)
	require.Len(t, balances, 1)
	assert.InDelta(t, 10009.138102, balances[0].Total, 1e-6)
	assert.InDelta(t, 10009.138102, balances[0].Available, 1e-6)
	assert.InDelta(t, 0, balances[0].Frozen, 1e-9)
}

func TestExchangeBalancesAvailableFlooredAtZeroOverCommitted(t *testing.T) {
	ctx := context.Background()
	userID := "user-1"

	posStore := tradewind.NewMemPositionStore()
	settingsStore := tradewind.NewMemSettingsStore()
	settings := tradewind.NewDefaultSettings(userID)
	settings.InitialFunds = 100
	require.NoError(t, settingsStore.SaveSettings(ctx, settings))

	positions := tradewind.NewPositions(posStore, nil, nil)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	require.NoError(t, err)
	t.Cleanup(func() { _ = adapter.Close() })

	// Opened directly: OpenPosition runs no funds check, so 1 BTC at
	// 50000 commits 50000 against 100 funds.
	_, err = positions.OpenPosition(ctx, tradewind.OpenPositionParams{
		UserID:     userID,
		Exchange:   "binance",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		EntryPrice: 50000,
		Quantity:   1,
	})
	require.NoError(t, err)

	var venue tradewind.Exchange = adapter
	balances, err := venue.Balances(ctx, userID)
	require.NoError(t, err)
	require.Len(t, balances, 1)
	assert.InDelta(t, 0, balances[0].Available, 1e-9)
	assert.InDelta(t, 50000, balances[0].Frozen, 1e-9)
	assert.InDelta(t, 100, balances[0].Total, 1e-9)
}

func TestExchangeBalancesAvailableFlooredAtZero(t *testing.T) {
	ctx := context.Background()
	userID := "user-1"

	posStore := tradewind.NewMemPositionStore()
	settingsStore := tradewind.NewMemSettingsStore()

	positions := tradewind.NewPositions(posStore, nil, nil)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	require.NoError(t, err)
	t.Cleanup(func() { _ = adapter.Close() })

	// Open a position committing 500 notional against the default
	// 10000 funds, then lower InitialFunds below the committed
	// notional: without the floor Available would be -400.
	_, err = positions.OpenPosition(ctx, tradewind.OpenPositionParams{
		UserID:     userID,
		Exchange:   "binance",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		EntryPrice: 50000,
		Quantity:   0.01,
	})
	require.NoError(t, err)

	settings := tradewind.NewDefaultSettings(userID)
	settings.InitialFunds = 100
	require.NoError(t, settingsStore.SaveSettings(ctx, settings))

	var venue tradewind.Exchange = adapter
	balances, err := venue.Balances(ctx, userID)
	require.NoError(t, err)
	require.Len(t, balances, 1)
	assert.Equal(t, "USDT", balances[0].Asset)
	assert.InDelta(t, 0, balances[0].Available, 1e-9)
	assert.InDelta(t, 500, balances[0].Frozen, 1e-9)
	assert.InDelta(t, 100, balances[0].Total, 1e-9)
}

func TestExchangeBalancesCustomFunds(t *testing.T) {
	ctx := context.Background()
	userID := "user-1"

	posStore := tradewind.NewMemPositionStore()
	settingsStore := tradewind.NewMemSettingsStore()
	settings := tradewind.NewDefaultSettings(userID)
	settings.InitialFunds = 50000
	require.NoError(t, settingsStore.SaveSettings(ctx, settings))

	positions := tradewind.NewPositions(posStore, nil, nil)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	require.NoError(t, err)
	t.Cleanup(func() { _ = adapter.Close() })

	var venue tradewind.Exchange = adapter
	balances, err := venue.Balances(ctx, userID)
	require.NoError(t, err)
	require.Len(t, balances, 1)
	assert.InDelta(t, 50000, balances[0].Available, 1e-9)
	assert.InDelta(t, 0, balances[0].Frozen, 1e-9)
	assert.InDelta(t, 50000, balances[0].Total, 1e-9)
}
