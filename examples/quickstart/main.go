// Command quickstart is the runnable version of the README quick start:
// one paper market order through the simulated adapter, then the open
// positions and their unrealised P&L.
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

	"github.com/alibaqbani/papertrade"
)

func main() {
	ctx := context.Background()

	// In-memory stores. A restart loses the live order book and open
	// orders; persist positions through your own PositionStore if you
	// need them to survive.
	posStore := papertrade.NewMemPositionStore()
	orderStore := papertrade.NewMemOrderStore()
	settingsStore := papertrade.NewMemSettingsStore()

	positions := papertrade.NewPositions(posStore, nil, nil)
	risk := papertrade.NewRisk(posStore, settingsStore, nil)

	adapter, err := papertrade.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	if err != nil {
		panic(err)
	}
	defer func() { _ = adapter.Close() }()
	adapter.SetOrderStore(orderStore)

	// Feed the book first: without market data a market order has
	// nothing to fill against.
	_ = adapter.ApplyDepth(&papertrade.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []papertrade.Level{{Price: 50000, Quantity: 10}},
		Asks:      []papertrade.Level{{Price: 50100, Quantity: 10}},
		Timestamp: time.Now(),
	})

	order, err := adapter.PlaceOrder(ctx, &papertrade.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        papertrade.SideBuy,
		Type:        papertrade.OrderTypeMarket,
		Quantity:    0.01,
		Price:       50000,
		TimeInForce: papertrade.TimeInForceGTC,
	})
	if err != nil {
		panic(err)
	}
	fmt.Printf("order %s: %s, filled %.4f @ %.2f\n", order.ID, order.Status, order.FilledQty, order.AvgFillPrice)

	// Open the position from the fill.
	_, err = positions.OpenPosition(ctx, papertrade.OpenPositionParams{
		UserID:     order.UserID,
		Exchange:   order.Exchange,
		Symbol:     order.Symbol,
		Side:       papertrade.PositionSideLong,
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
		fmt.Printf("open %s %s %.4f @ %.2f, unrealised PnL %.2f\n",
			p.Side, p.Symbol, p.Quantity, p.EntryPrice, p.UnrealizedPnL)
	}
}
