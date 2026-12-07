package tradewind

import (
	"context"
	"fmt"
	"testing"
	"time"
)

func benchmarkDepth() *Depth {
	return &Depth{
		Symbol: "BTCUSDT",
		Bids: []Level{
			{Price: 50000, Quantity: 1000000000},
			{Price: 49999, Quantity: 1000000000},
			{Price: 49998, Quantity: 1000000000},
			{Price: 49997, Quantity: 1000000000},
			{Price: 49996, Quantity: 1000000000},
		},
		Asks: []Level{
			{Price: 50100, Quantity: 1000000000},
			{Price: 50101, Quantity: 1000000000},
			{Price: 50102, Quantity: 1000000000},
			{Price: 50103, Quantity: 1000000000},
			{Price: 50104, Quantity: 1000000000},
		},
		Timestamp: time.Now(),
	}
}

// BenchmarkOrderBook_ApplyDepth measures applying a 10-level snapshot to
// an order book. The book is pre-filled so each iteration replaces the
// same levels.
func BenchmarkOrderBook_ApplyDepth(b *testing.B) {
	ob := NewOrderBook()
	if err := ob.ApplyDepth(benchmarkDepth()); err != nil {
		b.Fatal(err)
	}
	depth := benchmarkDepth()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		if err := ob.ApplyDepth(depth); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkPaperMatchingEngine_ExecuteOrderDirect measures the hot path:
// a market order matched synchronously against a deep book.
func BenchmarkPaperMatchingEngine_ExecuteOrderDirect(b *testing.B) {
	ctx := context.Background()
	engine := NewPaperMatchingEngine(ctx, &PaperEngineConfig{
		MakerFeeRate: 0.0002,
		TakerFeeRate: 0.0005,
		LatencyConfig: LatencyConfig{
			LatencyFunc: func() time.Duration { return 0 },
		},
	})
	defer func() { _ = engine.Close() }()
	if err := engine.ApplyDepth(benchmarkDepth()); err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	i := 0
	for b.Loop() {
		i++
		_, err := engine.ExecuteOrderDirect(ctx, &Order{
			ID:        fmt.Sprintf("bench-%d", i),
			UserID:    "user-1",
			Symbol:    "BTCUSDT",
			Side:      SideBuy,
			Type:      OrderTypeMarket,
			Quantity:  0.01,
			Status:    OrderStatusNew,
			CreatedAt: time.Now(),
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}
