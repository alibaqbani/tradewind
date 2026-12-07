// Command quickstart is the runnable version of the README quick start:
// one paper market order through the simulated adapter, then the open
// positions and their unrealized P&L.
//
// A fill does not open a position by itself: the host opens positions
// from fills, so this program opens the position explicitly from the
// filled order.
//
// Run it with: go run ./examples/quickstart
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/alibaqbani/tradewind"
)

func main() {
	ctx := context.Background()

	// In-memory stores. A restart loses the live order book and open
	// orders; persist positions through your own PositionStore if you
	// need them to survive.
	posStore := tradewind.NewMemPositionStore()
	orderStore := tradewind.NewMemOrderStore()
	settingsStore := tradewind.NewMemSettingsStore()

	// The nils mean "no publishing, no journaling": positions are
	// tracked in memory either way, and no events leave the library.
	positions := tradewind.NewPositions(posStore, nil, nil)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	// The nil is the event bus: with no bus the adapter publishes nothing.
	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore,
		tradewind.WithOrderStore(orderStore))
	if err != nil {
		panic(err)
	}
	defer func() { _ = adapter.Close() }()

	// Feed the book first: the fill price comes from the book. Without
	// depth a market order cannot fill: it stays NEW and never fills.
	_ = adapter.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
		Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}},
		Timestamp: time.Now(),
	})

	order, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeMarket,
		Quantity:    0.01,
		Price:       50000,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	if err != nil {
		panic(err)
	}

	// Market orders fill asynchronously through the latency buffer:
	// wait for the fill before opening the position from it.
	deadline := time.Now().Add(5 * time.Second)
	for order.Status != tradewind.OrderStatusFilled {
		if time.Now().After(deadline) {
			panic("quickstart: market order did not fill in time")
		}
		time.Sleep(10 * time.Millisecond)
		stored, err := adapter.GetOrderStatus(ctx, order.ID)
		if err != nil {
			panic(err)
		}
		order = stored
	}
	fmt.Printf("order %s: %s, filled %.4f @ %.2f\n", order.ID, order.Status, order.FilledQty, order.AvgFillPrice)

	_, err = positions.OpenPosition(ctx, tradewind.OpenPositionParams{
		UserID:     order.UserID,
		Exchange:   order.Exchange,
		Symbol:     order.Symbol,
		Side:       tradewind.PositionSideLong,
		EntryPrice: order.AvgFillPrice,
		Quantity:   order.FilledQty,
	})
	if err != nil {
		panic(err)
	}

	open, err := positions.ListOpen(ctx, "user-1")
	if err != nil {
		panic(err)
	}
	for _, p := range open {
		fmt.Printf("open %s %s %.4f @ %.2f, unrealized PnL %.2f\n",
			p.Side, p.Symbol, p.Quantity, p.EntryPrice, p.UnrealizedPnL)
	}
}
