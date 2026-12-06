package engine

import (
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/alibaqbani/papertrade/types"
)

func TestOrderBook_ApplyDepth_SortingAndSnapshots(t *testing.T) {
	ob := NewOrderBook()

	depth := &types.Depth{
		Bids: []types.Level{
			{Price: 99.0, Quantity: 2.0},
			{Price: 100.0, Quantity: 1.0},
			{Price: 98.5, Quantity: 5.0},
		},
		Asks: []types.Level{
			{Price: 102.0, Quantity: 3.0},
			{Price: 100.5, Quantity: 1.5},
			{Price: 101.0, Quantity: 2.0},
		},
	}

	err := ob.ApplyDepth(depth)
	require.NoError(t, err)

	bestBid, bestAsk := ob.BestBidAsk()
	assert.Equal(t, 100.0, bestBid)
	assert.Equal(t, 100.5, bestAsk)

	bids := ob.Bids()
	require.Len(t, bids, 3)
	assert.Equal(t, 100.0, bids[0].Price)
	assert.Equal(t, 99.0, bids[1].Price)
	assert.Equal(t, 98.5, bids[2].Price)

	asks := ob.Asks()
	require.Len(t, asks, 3)
	assert.Equal(t, 100.5, asks[0].Price)
	assert.Equal(t, 101.0, asks[1].Price)
	assert.Equal(t, 102.0, asks[2].Price)
}

func TestOrderBook_ApplyDepth_DeltaUpdates(t *testing.T) {
	ob := NewOrderBook()

	// Initial snapshot
	snapshot := &types.Depth{
		Bids: []types.Level{
			{Price: 100.0, Quantity: 2.0},
			{Price: 99.0, Quantity: 3.0},
		},
		Asks: []types.Level{
			{Price: 101.0, Quantity: 1.0},
			{Price: 102.0, Quantity: 4.0},
		},
	}
	require.NoError(t, ob.ApplyDepth(snapshot))

	// Delta update: remove bid 99.0, update ask 101.0 qty, add bid 100.5
	delta := &types.Depth{
		Bids: []types.Level{
			{Price: 99.0, Quantity: 0.0},  // remove
			{Price: 100.5, Quantity: 1.0}, // new level
		},
		Asks: []types.Level{
			{Price: 101.0, Quantity: 2.5}, // update
		},
	}
	require.NoError(t, ob.ApplyDepthDelta(delta))

	bids := ob.Bids()
	require.Len(t, bids, 2)
	assert.Equal(t, 100.5, bids[0].Price)
	assert.Equal(t, 1.0, bids[0].Quantity)
	assert.Equal(t, 100.0, bids[1].Price)
	assert.Equal(t, 2.0, bids[1].Quantity)

	asks := ob.Asks()
	require.Len(t, asks, 2)
	assert.Equal(t, 101.0, asks[0].Price)
	assert.Equal(t, 2.5, asks[0].Quantity)
}

func TestOrderBook_ApplyDepth_CrossedBookAnomaly(t *testing.T) {
	ob := NewOrderBook()

	// Valid initial snapshot
	validSnapshot := &types.Depth{
		Bids: []types.Level{
			{Price: 100.0, Quantity: 1.0},
		},
		Asks: []types.Level{
			{Price: 101.0, Quantity: 1.0},
		},
	}
	require.NoError(t, ob.ApplyDepth(validSnapshot))

	// Crossed snapshot (BestBid >= BestAsk)
	crossedSnapshot := &types.Depth{
		Bids: []types.Level{
			{Price: 102.0, Quantity: 1.0},
		},
		Asks: []types.Level{
			{Price: 101.0, Quantity: 1.0},
		},
	}
	err := ob.ApplyDepth(crossedSnapshot)
	assert.ErrorIs(t, err, ErrCrossedBook)

	// State should remain unchanged
	bestBid, bestAsk := ob.BestBidAsk()
	assert.Equal(t, 100.0, bestBid)
	assert.Equal(t, 101.0, bestAsk)

	// Crossed delta update
	crossedDelta := &types.Depth{
		Bids: []types.Level{
			{Price: 101.5, Quantity: 1.0},
		},
	}
	err = ob.ApplyDepthDelta(crossedDelta)
	assert.ErrorIs(t, err, ErrCrossedBook)

	// State still unchanged
	bestBid, bestAsk = ob.BestBidAsk()
	assert.Equal(t, 100.0, bestBid)
	assert.Equal(t, 101.0, bestAsk)
}

func TestOrderBook_ZeroAllocationSliceReuse(t *testing.T) {
	ob := NewOrderBook()

	// Initial depth snapshot creates slice capacity
	largeDepth := &types.Depth{
		Bids: make([]types.Level, 50),
		Asks: make([]types.Level, 50),
	}
	for i := 0; i < 50; i++ {
		largeDepth.Bids[i] = types.Level{Price: float64(100 - i), Quantity: 1.0}
		largeDepth.Asks[i] = types.Level{Price: float64(101 + i), Quantity: 1.0}
	}

	require.NoError(t, ob.ApplyDepth(largeDepth))
	bidCapInitial := cap(ob.bids)
	askCapInitial := cap(ob.asks)
	assert.GreaterOrEqual(t, bidCapInitial, 50)
	assert.GreaterOrEqual(t, askCapInitial, 50)

	// Smaller depth update reusing existing capacity
	smallDepth := &types.Depth{
		Bids: []types.Level{
			{Price: 99.0, Quantity: 1.0},
		},
		Asks: []types.Level{
			{Price: 102.0, Quantity: 1.0},
		},
	}

	require.NoError(t, ob.ApplyDepth(smallDepth))
	assert.Equal(t, bidCapInitial, cap(ob.bids))
	assert.Equal(t, askCapInitial, cap(ob.asks))
	assert.Len(t, ob.bids, 1)
	assert.Len(t, ob.asks, 1)
}

func TestOrderBook_WalkMarketOrder_Buy(t *testing.T) {
	ob := NewOrderBook()

	depth := &types.Depth{
		Bids: []types.Level{
			{Price: 99.0, Quantity: 10.0},
		},
		Asks: []types.Level{
			{Price: 100.0, Quantity: 1.0},
			{Price: 101.0, Quantity: 2.0},
			{Price: 102.0, Quantity: 3.0},
		},
	}
	require.NoError(t, ob.ApplyDepth(depth))

	// Walk BUY market order for qty 2.5
	// Fills 1.0 @ 100.0 = 100.0
	// Fills 1.5 @ 101.0 = 151.5
	// Total cost = 251.5, VWAP = 251.5 / 2.5 = 100.6
	vwap, filledQty, remainingQty, err := ob.WalkMarketOrder(types.SideBuy, 2.5)
	require.NoError(t, err)
	assert.InDelta(t, 100.6, vwap, 1e-6)
	assert.Equal(t, 2.5, filledQty)
	assert.Equal(t, 0.0, remainingQty)

	// Verify remaining asks
	asks := ob.Asks()
	require.Len(t, asks, 2)
	assert.Equal(t, 101.0, asks[0].Price)
	assert.InDelta(t, 0.5, asks[0].Quantity, 1e-6)
	assert.Equal(t, 102.0, asks[1].Price)
	assert.Equal(t, 3.0, asks[1].Quantity)
}

func TestOrderBook_WalkMarketOrder_Sell(t *testing.T) {
	ob := NewOrderBook()

	depth := &types.Depth{
		Bids: []types.Level{
			{Price: 99.0, Quantity: 1.0},
			{Price: 98.0, Quantity: 2.0},
			{Price: 97.0, Quantity: 3.0},
		},
		Asks: []types.Level{
			{Price: 101.0, Quantity: 10.0},
		},
	}
	require.NoError(t, ob.ApplyDepth(depth))

	// Walk SELL market order for qty 2.0
	// Fills 1.0 @ 99.0 = 99.0
	// Fills 1.0 @ 98.0 = 98.0
	// Total cost = 197.0, VWAP = 197.0 / 2.0 = 98.5
	vwap, filledQty, remainingQty, err := ob.WalkMarketOrder(types.SideSell, 2.0)
	require.NoError(t, err)
	assert.InDelta(t, 98.5, vwap, 1e-6)
	assert.Equal(t, 2.0, filledQty)
	assert.Equal(t, 0.0, remainingQty)

	// Verify remaining bids
	bids := ob.Bids()
	require.Len(t, bids, 2)
	assert.Equal(t, 98.0, bids[0].Price)
	assert.InDelta(t, 1.0, bids[0].Quantity, 1e-6)
	assert.Equal(t, 97.0, bids[1].Price)
	assert.Equal(t, 3.0, bids[1].Quantity)
}

func TestOrderBook_WalkMarketOrder_InsufficientLiquidityAndPartialFill(t *testing.T) {
	ob := NewOrderBook()

	// Walk empty book
	_, _, _, err := ob.WalkMarketOrder(types.SideBuy, 1.0)
	assert.ErrorIs(t, err, ErrInsufficientLiquidity)

	// Single ask level with qty 2.0
	depth := &types.Depth{
		Asks: []types.Level{
			{Price: 100.0, Quantity: 2.0},
		},
	}
	require.NoError(t, ob.ApplyDepth(depth))

	// Request 5.0 -> partial fill of 2.0, remaining 3.0
	vwap, filledQty, remainingQty, err := ob.WalkMarketOrder(types.SideBuy, 5.0)
	require.NoError(t, err)
	assert.Equal(t, 100.0, vwap)
	assert.Equal(t, 2.0, filledQty)
	assert.Equal(t, 3.0, remainingQty)

	// Now book is empty, subsequent walk fails
	_, _, _, err = ob.WalkMarketOrder(types.SideBuy, 1.0)
	assert.ErrorIs(t, err, ErrInsufficientLiquidity)
}

func TestOrderBook_WalkMarketOrder_InvalidInputs(t *testing.T) {
	ob := NewOrderBook()

	// Nil depth
	err := ob.ApplyDepth(nil)
	assert.ErrorIs(t, err, ErrInvalidDepth)

	// Zero or negative quantity walk
	_, _, _, err = ob.WalkMarketOrder(types.SideBuy, 0)
	assert.ErrorIs(t, err, types.ErrInvalidQuantity)

	_, _, _, err = ob.WalkMarketOrder(types.SideBuy, -1.5)
	assert.ErrorIs(t, err, types.ErrInvalidQuantity)

	// Unsupported side
	depth := &types.Depth{
		Bids: []types.Level{{Price: 100.0, Quantity: 1.0}},
		Asks: []types.Level{{Price: 101.0, Quantity: 1.0}},
	}
	require.NoError(t, ob.ApplyDepth(depth))
	_, _, _, err = ob.WalkMarketOrder("INVALID_SIDE", 1.0)
	assert.ErrorIs(t, err, ErrInsufficientLiquidity)
}

func TestOrderBook_ConcurrentAccess(t *testing.T) {
	ob := NewOrderBook()

	// Seed book
	require.NoError(t, ob.ApplyDepth(&types.Depth{
		Bids: []types.Level{{Price: 100.0, Quantity: 1000.0}},
		Asks: []types.Level{{Price: 101.0, Quantity: 1000.0}},
	}))

	var wg sync.WaitGroup
	stopChan := make(chan struct{})

	// Goroutine writing depth updates
	wg.Add(1)
	go func() {
		defer wg.Done()
		ticker := time.NewTicker(1 * time.Millisecond)
		defer ticker.Stop()
		i := 0.0
		for {
			select {
			case <-stopChan:
				return
			case <-ticker.C:
				i += 0.1
				_ = ob.ApplyDepthDelta(&types.Depth{
					Bids: []types.Level{{Price: 100.0, Quantity: 1000.0 + i}},
					Asks: []types.Level{{Price: 101.0, Quantity: 1000.0 + i}},
				})
			}
		}
	}()

	// Goroutines walking market orders and querying prices
	for worker := 0; worker < 5; worker++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 50; j++ {
				if id%2 == 0 {
					_, _, _, _ = ob.WalkMarketOrder(types.SideBuy, 0.5)
				} else {
					_, _, _, _ = ob.WalkMarketOrder(types.SideSell, 0.5)
				}
				_, _ = ob.BestBidAsk()
				_ = ob.Bids()
				_ = ob.Asks()
				time.Sleep(500 * time.Microsecond)
			}
		}(worker)
	}

	time.Sleep(50 * time.Millisecond)
	close(stopChan)
	wg.Wait()
}
