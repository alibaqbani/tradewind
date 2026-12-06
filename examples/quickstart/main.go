// Command quickstart is the runnable version of the README quick start:
// one paper market order through the simulated adapter.
//
// Run it with: go run ./examples/quickstart
package main

import (
	"context"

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
	_ = order
}
