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

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore,
		tradewind.WithOrderStore(tradewind.NewMemOrderStore()))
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
	// Market orders fill asynchronously through the latency buffer.
	deadline := time.Now().Add(5 * time.Second)
	for order.Status != tradewind.OrderStatusFilled {
		if time.Now().After(deadline) {
			panic("example: market order did not fill in time")
		}
		time.Sleep(10 * time.Millisecond)
		stored, err := adapter.GetOrderStatus(ctx, order.ID)
		if err != nil {
			panic(err)
		}
		order = stored
	}
	fmt.Println(order.Status, order.FilledQty, err)
	// Output: FILLED 0.01 <nil>
}

// memExchange is a test-only Exchange that fills market orders at the order price; a real venue talks to an exchange API.
type memExchange struct {
	orders map[string]*tradewind.Order
}

func newMemExchange() *memExchange {
	return &memExchange{orders: map[string]*tradewind.Order{}}
}

func (m *memExchange) Name() string { return "mem" }

func (m *memExchange) PlaceOrder(_ context.Context, order *tradewind.Order) (*tradewind.Order, error) {
	if order == nil {
		return nil, tradewind.ErrOrderNil
	}
	filled := *order
	filled.ID = "mem-1"
	filled.Status = tradewind.OrderStatusFilled
	filled.FilledQty = order.Quantity
	filled.AvgFillPrice = order.Price
	m.orders[filled.ID] = &filled
	return &filled, nil
}

func (m *memExchange) CancelOrder(_ context.Context, orderID string) (*tradewind.Order, error) {
	order, ok := m.orders[orderID]
	if !ok {
		return nil, tradewind.ErrOrderNotFound
	}
	order.Status = tradewind.OrderStatusCancelled
	return order, nil
}

func (m *memExchange) GetOrderStatus(_ context.Context, orderID string) (*tradewind.Order, error) {
	order, ok := m.orders[orderID]
	if !ok {
		return nil, tradewind.ErrOrderNotFound
	}
	return order, nil
}

func (m *memExchange) Balances(_ context.Context, _ string) ([]tradewind.Balance, error) {
	return []tradewind.Balance{{Asset: "USDT", Available: 10000, Frozen: 0, Total: 10000}}, nil
}

// ExampleExchange shows a host wiring its own Exchange implementation:
// the same calls work against the simulated adapter and a live venue.
func ExampleExchange() {
	ctx := context.Background()

	var venue tradewind.Exchange = newMemExchange()
	order, err := venue.PlaceOrder(ctx, &tradewind.Order{
		UserID:   "user-1",
		Exchange: venue.Name(),
		Symbol:   "BTCUSDT",
		Side:     tradewind.SideBuy,
		Type:     tradewind.OrderTypeMarket,
		Quantity: 0.01,
		Price:    50000,
	})
	fmt.Println(order.Status, order.FilledQty, err)

	balances, err := venue.Balances(ctx, "user-1")
	fmt.Println(balances[0].Asset, balances[0].Available, err)
	// Output: FILLED 0.01 <nil>
	// USDT 10000 <nil>
}
