package tradewind_test

import (
	"sync"
	"testing"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestQueueTracker_RegisterAndGetOrder(t *testing.T) {
	qt := tradewind.NewQueueTracker()

	order := qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50000.0, 1.5, 10.0)
	assert.Equal(t, "ord-1", order.OrderID)
	assert.Equal(t, "BTCUSDT", order.Symbol)
	assert.Equal(t, tradewind.SideBuy, order.Side)
	assert.Equal(t, 50000.0, order.Price)
	assert.Equal(t, 1.5, order.Quantity)
	assert.Equal(t, 0.0, order.FilledQty)
	assert.Equal(t, 10.0, order.VolumeAhead)

	fetched, exists := qt.GetOrder("ord-1")
	require.True(t, exists)
	assert.Equal(t, order, fetched)

	ordersAtLevel := qt.OrdersByLevel("BTC/USDT", 50000.0)
	require.Len(t, ordersAtLevel, 1)
	assert.Equal(t, "ord-1", ordersAtLevel[0].OrderID)

	assert.Equal(t, 1, qt.ActiveOrderCount())
}

func TestQueueTracker_SymbolNormalisation(t *testing.T) {
	qt := tradewind.NewQueueTracker()

	qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50000.0, 1.0, 10.0)

	// Every spelling of the symbol finds the same level.
	for _, spelling := range []string{"BTCUSDT", "btc-usdt", "btc_usdt", "BTC USDT"} {
		orders := qt.OrdersByLevel(spelling, 50000.0)
		require.Len(t, orders, 1, "spelling %q", spelling)
		assert.Equal(t, "ord-1", orders[0].OrderID)
	}
}

func TestQueueTracker_RegisterNegativeDepthAhead(t *testing.T) {
	qt := tradewind.NewQueueTracker()

	order := qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50000.0, 1.0, -5.0)
	assert.Equal(t, 0.0, order.VolumeAhead)
}

func TestQueueTracker_ReRegisterOrder(t *testing.T) {
	qt := tradewind.NewQueueTracker()

	qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50000.0, 1.0, 10.0)
	qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50100.0, 2.0, 5.0)

	assert.Equal(t, 1, qt.ActiveOrderCount())
	require.Empty(t, qt.OrdersByLevel("BTC/USDT", 50000.0))

	ordersAtNew := qt.OrdersByLevel("BTC/USDT", 50100.0)
	require.Len(t, ordersAtNew, 1)
	assert.Equal(t, 2.0, ordersAtNew[0].Quantity)
	assert.Equal(t, 5.0, ordersAtNew[0].VolumeAhead)
}

func TestQueueTracker_CancelOrder(t *testing.T) {
	qt := tradewind.NewQueueTracker()

	qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50000.0, 1.0, 10.0)
	assert.True(t, qt.CancelOrder("ord-1"))
	assert.False(t, qt.CancelOrder("ord-1"))

	_, exists := qt.GetOrder("ord-1")
	assert.False(t, exists)
	assert.Empty(t, qt.OrdersByLevel("BTC/USDT", 50000.0))
	assert.Equal(t, 0, qt.ActiveOrderCount())
}

func TestQueueTracker_OnTrade_VolumeAheadDecrement(t *testing.T) {
	qt := tradewind.NewQueueTracker()

	qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50000.0, 2.0, 10.0)

	// Trade with volume less than VolumeAhead -> decrement VolumeAhead, no fill
	trades := qt.OnTrade(&tradewind.Trade{
		Symbol:    "BTC/USDT",
		Price:     50000.0,
		Quantity:  4.0,
		Side:      tradewind.SideSell,
		Timestamp: time.Now(),
	})
	assert.Empty(t, trades)

	ord, exists := qt.GetOrder("ord-1")
	require.True(t, exists)
	assert.Equal(t, 6.0, ord.VolumeAhead)
	assert.Equal(t, 0.0, ord.FilledQty)
}

func TestQueueTracker_OnTrade_PartialAndFullFill(t *testing.T) {
	qt := tradewind.NewQueueTracker()

	qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50000.0, 2.0, 10.0)

	// Trade of 11.0 volume: depletes 10.0 VolumeAhead, leaving 1.0 excess volume for fill -> partial fill of 1.0
	now := time.Now()
	events := qt.OnTrade(&tradewind.Trade{
		Symbol:    "BTC/USDT",
		Price:     50000.0,
		Quantity:  11.0,
		Side:      tradewind.SideSell,
		Timestamp: now,
	})

	require.Len(t, events, 1)
	assert.Equal(t, "ord-1", events[0].OrderID)
	assert.Equal(t, 1.0, events[0].FillQty)
	assert.Equal(t, 1.0, events[0].FilledQty)
	assert.Equal(t, 2.0, events[0].TotalQty)
	assert.False(t, events[0].IsFull)

	ord, exists := qt.GetOrder("ord-1")
	require.True(t, exists)
	assert.Equal(t, 0.0, ord.VolumeAhead)
	assert.Equal(t, 1.0, ord.FilledQty)

	// Second trade of 2.0 volume at same level: VolumeAhead is 0, available fill is 2.0.
	// Order remaining quantity is 1.0 -> full fill of 1.0.
	events2 := qt.OnTrade(&tradewind.Trade{
		Symbol:    "BTC/USDT",
		Price:     50000.0,
		Quantity:  2.0,
		Side:      tradewind.SideSell,
		Timestamp: now,
	})

	require.Len(t, events2, 1)
	assert.Equal(t, "ord-1", events2[0].OrderID)
	assert.Equal(t, 1.0, events2[0].FillQty)
	assert.Equal(t, 2.0, events2[0].FilledQty)
	assert.True(t, events2[0].IsFull)

	_, exists = qt.GetOrder("ord-1")
	assert.False(t, exists)
	assert.Equal(t, 0, qt.ActiveOrderCount())
}

func TestQueueTracker_OnTrade_EdgeCases(t *testing.T) {
	qt := tradewind.NewQueueTracker()

	assert.Nil(t, qt.OnTrade(nil))
	assert.Nil(t, qt.OnTrade(&tradewind.Trade{Symbol: "BTC/USDT", Price: 50000.0, Quantity: 0}))

	assert.Nil(t, qt.OnTrade(&tradewind.Trade{Symbol: "ETH/USDT", Price: 3000.0, Quantity: 1.0, Side: tradewind.SideSell}))

	qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50000.0, 1.0, 5.0)
	assert.Nil(t, qt.OnTrade(&tradewind.Trade{Symbol: "BTC/USDT", Price: 50001.0, Quantity: 10.0, Side: tradewind.SideSell}))
}

func TestQueueTracker_OnTrade_RespectsSide(t *testing.T) {
	qt := tradewind.NewQueueTracker()

	qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50000.0, 1.0, 0.0)

	// A buy trade never fills a resting buy, even with no volume ahead.
	assert.Nil(t, qt.OnTrade(&tradewind.Trade{
		Symbol:    "BTC/USDT",
		Price:     50000.0,
		Quantity:  10.0,
		Side:      tradewind.SideBuy,
		Timestamp: time.Now(),
	}))
	ord, exists := qt.GetOrder("ord-1")
	require.True(t, exists)
	assert.Equal(t, 0.0, ord.FilledQty)

	// A trade with no side fills nothing either.
	assert.Nil(t, qt.OnTrade(&tradewind.Trade{
		Symbol:    "BTC/USDT",
		Price:     50000.0,
		Quantity:  10.0,
		Timestamp: time.Now(),
	}))

	// A sell trade fills the resting buy.
	events := qt.OnTrade(&tradewind.Trade{
		Symbol:    "BTC/USDT",
		Price:     50000.0,
		Quantity:  10.0,
		Side:      tradewind.SideSell,
		Timestamp: time.Now(),
	})
	require.Len(t, events, 1)
	assert.True(t, events[0].IsFull)
}

func TestQueueTracker_OnDepthDelta_QuotePulling(t *testing.T) {
	qt := tradewind.NewQueueTracker()

	qt.RegisterOrder("ord-1", "BTC/USDT", tradewind.SideBuy, 50000.0, 1.0, 40.0)

	// Total level depth = 100.0.
	// Depth drops by 30 (-30.0), matching trades = 10.0.
	// CanceledVol = max(0, -(-30) - 10) = 20.0.
	// CancellationsAhead = 20.0 * (40.0 / 100.0) = 8.0.
	// Expected VolumeAhead = 40.0 - 8.0 = 32.0.
	qt.OnDepthDelta("BTC/USDT", 50000.0, -30.0, 100.0, 10.0)

	ord, exists := qt.GetOrder("ord-1")
	require.True(t, exists)
	assert.InDelta(t, 32.0, ord.VolumeAhead, 1e-6)

	// Ignore positive deltaDepth or when deltaDepth matched by trades
	qt.OnDepthDelta("BTC/USDT", 50000.0, 10.0, 100.0, 0.0)
	ord, _ = qt.GetOrder("ord-1")
	assert.InDelta(t, 32.0, ord.VolumeAhead, 1e-6)

	// Depth drops by 20 with 20 trade volume -> CanceledVol = 0 -> no change
	qt.OnDepthDelta("BTC/USDT", 50000.0, -20.0, 100.0, 20.0)
	ord, _ = qt.GetOrder("ord-1")
	assert.InDelta(t, 32.0, ord.VolumeAhead, 1e-6)

	// Zero or negative totalLevelDepth resets VolumeAhead to 0
	qt.OnDepthDelta("BTC/USDT", 50000.0, -10.0, 0.0, 0.0)
	ord, _ = qt.GetOrder("ord-1")
	assert.Equal(t, 0.0, ord.VolumeAhead)
}

func TestQueueTracker_ConcurrencySafety(t *testing.T) {
	qt := tradewind.NewQueueTracker()
	var wg sync.WaitGroup

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			qt.RegisterOrder("ord-id", "BTC/USDT", tradewind.SideBuy, 50000.0, 1.0, 100.0)
		}(i)
	}

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			qt.OnTrade(&tradewind.Trade{
				Symbol:   "BTC/USDT",
				Price:    50000.0,
				Quantity: 2.0,
				Side:     tradewind.SideSell,
			})
		}()
	}

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			qt.OnDepthDelta("BTC/USDT", 50000.0, -10.0, 100.0, 2.0)
		}()
	}

	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			qt.GetOrder("ord-id")
			qt.OrdersByLevel("BTC/USDT", 50000.0)
			qt.ActiveOrderCount()
		}()
	}

	wg.Wait()
}
