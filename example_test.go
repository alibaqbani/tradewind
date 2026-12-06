package tradewind_test

import (
	"context"
	"fmt"
	"time"

	"github.com/alibaqbani/tradewind"
)

// ExampleNewDefaultSettings shows the defaults a new user starts with.
func ExampleNewDefaultSettings() {
	s := tradewind.NewDefaultSettings("user-1")
	fmt.Println(s.UserID, s.InitialFunds, s.RiskProfilePreset)
	// Output: user-1 10000 moderate
}

// ExampleDefaultSizer shows volatility-scaled sizing for one setup.
func ExampleDefaultSizer() {
	ctx := context.Background()
	sizer := tradewind.NewDefaultSizer(nil)
	size, err := sizer.CalculateSize(ctx, &tradewind.Setup{
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Exchange:   "binance",
		Direction:  tradewind.DirectionLong,
		EntryZone:  [2]float64{50000, 50100},
		StopLoss:   49000,
		Confidence: 0.8,
		Context: tradewind.SetupContext{
			Price:         50000,
			Sigma:         0.02,
			RealizedVol:   0.02,
			BaselineSigma: 0.02,
		},
	}, 10000)
	fmt.Printf("%.2f %v\n", size, err)
	// Output: 2500.00 <nil>
}

// ExamplePaperMatchingEngine places a market order against a local book.
func ExamplePaperMatchingEngine() {
	ctx := context.Background()
	engine := tradewind.NewPaperMatchingEngine(ctx, &tradewind.PaperEngineConfig{
		MakerFeeRate: 0.0002,
		TakerFeeRate: 0.0005,
		LatencyConfig: tradewind.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	})
	defer func() { _ = engine.Close() }()

	_ = engine.ApplyDepth(&tradewind.Depth{
		Symbol: "BTCUSDT",
		Bids: []tradewind.Level{
			{Price: 50000, Quantity: 10},
		},
		Asks: []tradewind.Level{
			{Price: 50100, Quantity: 10},
		},
		Timestamp: time.Now(),
	})

	order, err := engine.ExecuteOrderDirect(ctx, &tradewind.Order{
		ID:        "mkt-1",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      tradewind.SideBuy,
		Type:      tradewind.OrderTypeMarket,
		Quantity:  2,
		Status:    tradewind.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	fmt.Println(order.Status, order.FilledQty, err)
	// Output: FILLED 2 <nil>
}

// ExampleSimulatedAdapter places a market order through the full stack:
// adapter, engine, positions and risk, all in memory.
func ExampleSimulatedAdapter() {
	ctx := context.Background()

	posStore := tradewind.NewMemPositionStore()
	settingsStore := tradewind.NewMemSettingsStore()
	positions := tradewind.NewPositions(posStore, nil, nil)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	if err != nil {
		panic(err)
	}
	defer func() { _ = adapter.Close() }()

	_ = adapter.ApplyDepth(&tradewind.Depth{
		Symbol: "BTCUSDT",
		Bids: []tradewind.Level{
			{Price: 50000, Quantity: 10},
		},
		Asks: []tradewind.Level{
			{Price: 50100, Quantity: 10},
		},
		Timestamp: time.Now(),
	})

	order, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeMarket,
		Quantity:    0.01,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	fmt.Println(order.Status, order.FilledQty, err)
	// Output: FILLED 0.01 <nil>
}
