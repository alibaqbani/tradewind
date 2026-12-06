package papertrade_test

import (
	"context"
	"fmt"
	"time"

	"github.com/alibaqbani/papertrade"
)

// ExampleNewDefaultSettings shows the defaults a new user starts with.
func ExampleNewDefaultSettings() {
	s := papertrade.NewDefaultSettings("user-1")
	fmt.Println(s.UserID, s.InitialFunds, s.RiskProfilePreset)
	// Output: user-1 10000 moderate
}

// ExampleDefaultSizer shows volatility-scaled sizing for one setup.
func ExampleDefaultSizer() {
	ctx := context.Background()
	sizer := papertrade.NewDefaultSizer(nil)
	size, err := sizer.CalculateSize(ctx, &papertrade.Setup{
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Exchange:   "binance",
		Direction:  papertrade.DirectionLong,
		EntryZone:  [2]float64{50000, 50100},
		StopLoss:   49000,
		Confidence: 0.8,
		Context: papertrade.SetupContext{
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
	engine := papertrade.NewPaperMatchingEngine(ctx, &papertrade.PaperEngineConfig{
		MakerFeeRate: 0.0002,
		TakerFeeRate: 0.0005,
		LatencyConfig: papertrade.LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	})
	defer func() { _ = engine.Close() }()

	_ = engine.ApplyDepth(&papertrade.Depth{
		Symbol: "BTCUSDT",
		Bids: []papertrade.Level{
			{Price: 50000, Quantity: 10},
		},
		Asks: []papertrade.Level{
			{Price: 50100, Quantity: 10},
		},
		Timestamp: time.Now(),
	})

	order, err := engine.ExecuteOrderDirect(ctx, &papertrade.Order{
		ID:        "mkt-1",
		UserID:    "user-1",
		Symbol:    "BTCUSDT",
		Side:      papertrade.SideBuy,
		Type:      papertrade.OrderTypeMarket,
		Quantity:  2,
		Status:    papertrade.OrderStatusNew,
		CreatedAt: time.Now(),
	})
	fmt.Println(order.Status, order.FilledQty, err)
	// Output: FILLED 2 <nil>
}

// ExampleSimulatedAdapter places a market order through the full stack:
// adapter, engine, positions and risk, all in memory.
func ExampleSimulatedAdapter() {
	ctx := context.Background()

	posStore := papertrade.NewMemPositionStore()
	settingsStore := papertrade.NewMemSettingsStore()
	positions := papertrade.NewPositions(posStore, nil, nil)
	risk := papertrade.NewRisk(posStore, settingsStore, nil)

	adapter, err := papertrade.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	if err != nil {
		panic(err)
	}
	defer func() { _ = adapter.Close() }()

	_ = adapter.ApplyDepth(&papertrade.Depth{
		Symbol: "BTCUSDT",
		Bids: []papertrade.Level{
			{Price: 50000, Quantity: 10},
		},
		Asks: []papertrade.Level{
			{Price: 50100, Quantity: 10},
		},
		Timestamp: time.Now(),
	})

	order, err := adapter.PlaceOrder(ctx, &papertrade.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        papertrade.SideBuy,
		Type:        papertrade.OrderTypeMarket,
		Quantity:    0.01,
		TimeInForce: papertrade.TimeInForceGTC,
	})
	fmt.Println(order.Status, order.FilledQty, err)
	// Output: FILLED 0.01 <nil>
}
