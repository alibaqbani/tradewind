package tradewind

import (
	"errors"
	"sort"
	"sync"
)

var (
	// ErrInsufficientLiquidity is returned when the order book cannot satisfy a market order attempt.
	ErrInsufficientLiquidity = errors.New("insufficient liquidity: reduce the order quantity or add depth with ApplyDepth")
	// ErrCrossedBook is returned when an updated depth results in BestBid >= BestAsk.
	ErrCrossedBook = errors.New("crossed order book anomaly detected")
	// ErrInvalidDepth is returned when a nil depth is provided.
	ErrInvalidDepth = errors.New("invalid depth: depth must not be nil")
	// ErrNoPaperEngine is returned when an adapter method needs the paper engine and the adapter has none.
	ErrNoPaperEngine = errors.New("no paper engine: adapter was not created with NewSimulatedAdapter")
)

// OrderBook maintains a thread-safe L2 order book with sorted bids and asks.
type OrderBook struct {
	mu   sync.RWMutex
	bids []Level // Sorted descending by Price
	asks []Level // Sorted ascending by Price

	// Staging slices for zero-allocation depth processing and atomic updates.
	tmpBids []Level
	tmpAsks []Level
}

// NewOrderBook returns an empty book with bids sorted highest-first and asks lowest-first, preallocating room for 100 levels a side.
func NewOrderBook() *OrderBook {
	return &OrderBook{
		bids:    make([]Level, 0, 100),
		asks:    make([]Level, 0, 100),
		tmpBids: make([]Level, 0, 100),
		tmpAsks: make([]Level, 0, 100),
	}
}

// ApplyDepth replaces the order book with the given depth snapshot.
// It ensures thread safety and detects crossed order book anomalies
// (BestBid >= BestAsk). The shared Depth type carries no snapshot/delta
// flag, so incremental updates go through ApplyDepthDelta instead.
// A snapshot silently drops levels with price <= 0 or quantity <= 0;
// they are not reported as an error.
func (ob *OrderBook) ApplyDepth(depth *Depth) error {
	return ob.applyDepth(depth, true)
}

// ApplyDepthDelta applies an incremental depth update to the current
// book: levels in the update replace (or, at quantity <= 0, remove) the
// level at the same price, and levels absent from the update are kept.
func (ob *OrderBook) ApplyDepthDelta(depth *Depth) error {
	return ob.applyDepth(depth, false)
}

func (ob *OrderBook) applyDepth(depth *Depth, snapshot bool) error {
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

func (ob *OrderBook) populateSnapshot(depth *Depth) {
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

func (ob *OrderBook) populateDelta(depth *Depth) {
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
// It is destructive: consumed levels are permanently removed from the book, so do not
// call it to quote a market order; the book only recovers when the next ApplyDepth replaces it.
func (ob *OrderBook) WalkMarketOrder(side Side, qty float64) (vwap, filledQty, remainingQty float64, err error) {
	if qty <= 0 {
		return 0, 0, qty, ErrInvalidQuantity
	}

	ob.mu.Lock()
	defer ob.mu.Unlock()

	if ob.checkActiveCrossed() {
		return 0, 0, qty, ErrCrossedBook
	}

	switch side {
	case SideBuy:
		totalCost, filled, remaining := ob.walkLevels(&ob.asks, qty)
		if filled == 0 {
			return 0, 0, qty, ErrInsufficientLiquidity
		}

		return totalCost / filled, filled, remaining, nil

	case SideSell:
		totalCost, filled, remaining := ob.walkLevels(&ob.bids, qty)
		if filled == 0 {
			return 0, 0, qty, ErrInsufficientLiquidity
		}

		return totalCost / filled, filled, remaining, nil

	default:
		return 0, 0, qty, ErrInvalidSide
	}
}

func (ob *OrderBook) checkActiveCrossed() bool {
	if len(ob.bids) > 0 && len(ob.asks) > 0 {
		return ob.bids[0].Price >= ob.asks[0].Price
	}

	return false
}

func (ob *OrderBook) walkLevels(levels *[]Level, requestedQty float64) (totalCost, filledQty, remainingQty float64) {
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

// BestBidAsk returns the highest bid and lowest ask currently in the book, or 0 for a side that has no levels.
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
func (ob *OrderBook) Bids() []Level {
	ob.mu.RLock()
	defer ob.mu.RUnlock()

	result := make([]Level, len(ob.bids))
	copy(result, ob.bids)

	return result
}

// Asks returns a copy of the current ask levels sorted ascending.
func (ob *OrderBook) Asks() []Level {
	ob.mu.RLock()
	defer ob.mu.RUnlock()

	result := make([]Level, len(ob.asks))
	copy(result, ob.asks)

	return result
}

func applyDeltas(levels *[]Level, deltas []Level) {
	for _, delta := range deltas {
		found := false
		for i := 0; i < len(*levels); i++ {
			if (*levels)[i].Price == delta.Price {
				found = true
				if delta.Quantity <= 0 {
					*levels = append((*levels)[:i], (*levels)[i+1:]...)
				} else {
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
