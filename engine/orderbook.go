package engine

import (
	"errors"
	"sort"
	"sync"

	"github.com/alibaqbani/papertrade/types"
)

var (
	// ErrInsufficientLiquidity is returned when the order book cannot satisfy a market order attempt.
	ErrInsufficientLiquidity = errors.New("insufficient liquidity")
	// ErrCrossedBook is returned when an updated depth results in BestBid >= BestAsk.
	ErrCrossedBook = errors.New("crossed order book anomaly detected")
	// ErrInvalidDepth is returned when a nil depth snapshot or invalid depth structure is provided.
	ErrInvalidDepth = errors.New("invalid depth structure")
)

// OrderBook maintains a thread-safe L2 order book with sorted bids and asks.
type OrderBook struct {
	mu   sync.RWMutex
	bids []types.Level // Sorted descending by Price
	asks []types.Level // Sorted ascending by Price

	// Staging slices for zero-allocation depth processing and atomic updates.
	tmpBids []types.Level
	tmpAsks []types.Level
}

// NewOrderBook initializes and returns a new OrderBook instance.
func NewOrderBook() *OrderBook {
	return &OrderBook{
		bids:    make([]types.Level, 0, 100),
		asks:    make([]types.Level, 0, 100),
		tmpBids: make([]types.Level, 0, 100),
		tmpAsks: make([]types.Level, 0, 100),
	}
}

// ApplyDepth replaces the order book with the given depth snapshot.
// It ensures thread safety and detects crossed order book anomalies
// (BestBid >= BestAsk). The shared Depth type carries no snapshot/delta
// flag, so incremental updates go through ApplyDepthDelta instead.
func (ob *OrderBook) ApplyDepth(depth *types.Depth) error {
	return ob.applyDepth(depth, true)
}

// ApplyDepthDelta applies an incremental depth update to the current
// book: levels in the update replace (or, at quantity <= 0, remove) the
// level at the same price, and levels absent from the update are kept.
func (ob *OrderBook) ApplyDepthDelta(depth *types.Depth) error {
	return ob.applyDepth(depth, false)
}

func (ob *OrderBook) applyDepth(depth *types.Depth, snapshot bool) error {
	if depth == nil {
		return ErrInvalidDepth
	}

	ob.mu.Lock()
	defer ob.mu.Unlock()

	ob.tmpBids = ob.tmpBids[:0]
	ob.tmpAsks = ob.tmpAsks[:0]

	if snapshot {
		ob.populateSnapshot(depth)
	} else {
		ob.populateDelta(depth)
	}

	ob.sortStagingLevels()

	if ob.isCrossed() {
		return ErrCrossedBook
	}

	ob.commitStagingLevels()

	return nil
}

func (ob *OrderBook) populateSnapshot(depth *types.Depth) {
	for _, bid := range depth.Bids {
		if bid.Price > 0 && bid.Quantity > 0 {
			ob.tmpBids = append(ob.tmpBids, bid)
		}
	}
	for _, ask := range depth.Asks {
		if ask.Price > 0 && ask.Quantity > 0 {
			ob.tmpAsks = append(ob.tmpAsks, ask)
		}
	}
}

func (ob *OrderBook) populateDelta(depth *types.Depth) {
	ob.tmpBids = append(ob.tmpBids, ob.bids...)
	ob.tmpAsks = append(ob.tmpAsks, ob.asks...)

	applyDeltas(&ob.tmpBids, depth.Bids)
	applyDeltas(&ob.tmpAsks, depth.Asks)
}

func (ob *OrderBook) sortStagingLevels() {
	sort.Slice(ob.tmpBids, func(i, j int) bool {
		return ob.tmpBids[i].Price > ob.tmpBids[j].Price
	})

	sort.Slice(ob.tmpAsks, func(i, j int) bool {
		return ob.tmpAsks[i].Price < ob.tmpAsks[j].Price
	})
}

func (ob *OrderBook) isCrossed() bool {
	if len(ob.tmpBids) > 0 && len(ob.tmpAsks) > 0 {
		return ob.tmpBids[0].Price >= ob.tmpAsks[0].Price
	}

	return false
}

func (ob *OrderBook) commitStagingLevels() {
	ob.bids = append(ob.bids[:0], ob.tmpBids...)
	ob.asks = append(ob.asks[:0], ob.tmpAsks...)
}

// WalkMarketOrder consumes available liquidity level by level to execute a market order.
// Returns computed VWAP, filled quantity, remaining unfilled quantity, and error if liquidity is insufficient.
func (ob *OrderBook) WalkMarketOrder(side types.Side, qty float64) (vwap, filledQty, remainingQty float64, err error) {
	if qty <= 0 {
		return 0, 0, qty, types.ErrInvalidQuantity
	}

	ob.mu.Lock()
	defer ob.mu.Unlock()

	if ob.checkActiveCrossed() {
		return 0, 0, qty, ErrCrossedBook
	}

	switch side {
	case types.SideBuy:
		totalCost, filled, remaining := ob.walkLevels(&ob.asks, qty)
		if filled == 0 {
			return 0, 0, qty, ErrInsufficientLiquidity
		}

		return totalCost / filled, filled, remaining, nil

	case types.SideSell:
		totalCost, filled, remaining := ob.walkLevels(&ob.bids, qty)
		if filled == 0 {
			return 0, 0, qty, ErrInsufficientLiquidity
		}

		return totalCost / filled, filled, remaining, nil

	default:
		return 0, 0, qty, ErrInsufficientLiquidity
	}
}

func (ob *OrderBook) checkActiveCrossed() bool {
	if len(ob.bids) > 0 && len(ob.asks) > 0 {
		return ob.bids[0].Price >= ob.asks[0].Price
	}

	return false
}

func (ob *OrderBook) walkLevels(levels *[]types.Level, requestedQty float64) (totalCost, filledQty, remainingQty float64) {
	remainingQty = requestedQty
	consumedLevels := 0

	for i := 0; i < len(*levels); i++ {
		level := &(*levels)[i]
		fill := remainingQty
		if level.Quantity < fill {
			fill = level.Quantity
		}

		totalCost += fill * level.Price
		filledQty += fill
		remainingQty -= fill
		level.Quantity -= fill

		if level.Quantity == 0 {
			consumedLevels++
		}

		if remainingQty <= 0 {
			break
		}
	}

	if consumedLevels > 0 {
		copy(*levels, (*levels)[consumedLevels:])
		*levels = (*levels)[:len(*levels)-consumedLevels]
	}

	return totalCost, filledQty, remainingQty
}

// BestBidAsk returns the current best bid and ask prices.
func (ob *OrderBook) BestBidAsk() (bestBid, bestAsk float64) {
	ob.mu.RLock()
	defer ob.mu.RUnlock()

	if len(ob.bids) > 0 {
		bestBid = ob.bids[0].Price
	}
	if len(ob.asks) > 0 {
		bestAsk = ob.asks[0].Price
	}

	return bestBid, bestAsk
}

// Bids returns a copy of the current bid levels sorted descending.
func (ob *OrderBook) Bids() []types.Level {
	ob.mu.RLock()
	defer ob.mu.RUnlock()

	result := make([]types.Level, len(ob.bids))
	copy(result, ob.bids)

	return result
}

// Asks returns a copy of the current ask levels sorted ascending.
func (ob *OrderBook) Asks() []types.Level {
	ob.mu.RLock()
	defer ob.mu.RUnlock()

	result := make([]types.Level, len(ob.asks))
	copy(result, ob.asks)

	return result
}

// applyDeltas applies incremental updates to a list of price levels.
func applyDeltas(levels *[]types.Level, deltas []types.Level) {
	for _, delta := range deltas {
		found := false
		for i := 0; i < len(*levels); i++ {
			if (*levels)[i].Price == delta.Price {
				found = true
				if delta.Quantity <= 0 {
					// Remove level
					*levels = append((*levels)[:i], (*levels)[i+1:]...)
				} else {
					// Update quantity
					(*levels)[i].Quantity = delta.Quantity
				}

				break
			}
		}
		if !found && delta.Quantity > 0 && delta.Price > 0 {
			*levels = append(*levels, delta)
		}
	}
}
