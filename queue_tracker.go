package tradewind

import (
	"math"
	"sync"
	"time"
)

// TrackedOrder is a passive limit order waiting in the queue tracker's FIFO queue at one price level, carrying the volume ahead of it at that level that must trade before any of its own quantity fills.
type TrackedOrder struct {
	OrderID     string    `json:"order_id"`
	Symbol      string    `json:"symbol"`
	Side        Side      `json:"side"`
	Price       float64   `json:"price"`
	Quantity    float64   `json:"quantity"`
	FilledQty   float64   `json:"filled_qty"`
	VolumeAhead float64   `json:"volume_ahead"`
	CreatedAt   time.Time `json:"created_at"`
}

// FillEvent is the fill the queue tracker reports when a market trade consumes the volume ahead of a tracked passive order, carrying the fill quantity, cumulative filled quantity, and whether the order is now full.
type FillEvent struct {
	OrderID   string    `json:"order_id"`
	Symbol    string    `json:"symbol"`
	Side      Side      `json:"side"`
	Price     float64   `json:"price"`
	FillQty   float64   `json:"fill_qty"`
	TotalQty  float64   `json:"total_qty"`
	FilledQty float64   `json:"filled_qty"`
	IsFull    bool      `json:"is_full"`
	Timestamp time.Time `json:"timestamp"`
}

// QueueTracker tracks FIFO queue position and quote pulling for passive limit orders.
// The zero value is not usable; use NewQueueTracker.
type QueueTracker struct {
	mu      sync.RWMutex
	orders  map[string]*TrackedOrder        // orderID -> TrackedOrder
	byLevel map[string]map[float64][]string // symbol -> rounded price -> []orderID
}

// NewQueueTracker creates a new QueueTracker safe for concurrent use.
func NewQueueTracker() *QueueTracker {
	return &QueueTracker{
		orders:  make(map[string]*TrackedOrder),
		byLevel: make(map[string]map[float64][]string),
	}
}

// RegisterOrder registers a passive limit order with its initial depth ahead at that price level; the symbol is stored in its normalised form, so "BTC/USDT" and "BTCUSDT" are one level.
func (qt *QueueTracker) RegisterOrder(orderID, symbol string, side Side, price, quantity, depthAhead float64) TrackedOrder {
	qt.mu.Lock()
	defer qt.mu.Unlock()

	symbol = normalizeSymbol(symbol)
	pKey := roundPrice(price)
	if oldOrder, exists := qt.orders[orderID]; exists {
		qt.removeFromLevel(oldOrder.Symbol, roundPrice(oldOrder.Price), orderID)
	}

	order := &TrackedOrder{
		OrderID:     orderID,
		Symbol:      symbol,
		Side:        side,
		Price:       price,
		Quantity:    quantity,
		FilledQty:   0,
		VolumeAhead: math.Max(0, depthAhead),
		CreatedAt:   time.Now(),
	}

	qt.orders[orderID] = order
	if qt.byLevel[symbol] == nil {
		qt.byLevel[symbol] = make(map[float64][]string)
	}
	qt.byLevel[symbol][pKey] = append(qt.byLevel[symbol][pKey], orderID)

	return *order
}

// CancelOrder removes the order from tracking and from its price-level index, returning false when the order was never tracked.
func (qt *QueueTracker) CancelOrder(orderID string) bool {
	qt.mu.Lock()
	defer qt.mu.Unlock()

	order, exists := qt.orders[orderID]
	if !exists {
		return false
	}

	qt.removeFromLevel(order.Symbol, roundPrice(order.Price), orderID)
	delete(qt.orders, orderID)

	return true
}

// GetOrder returns a copy of the tracked order and true, or a zero TrackedOrder and false when the order is not tracked.
func (qt *QueueTracker) GetOrder(orderID string) (TrackedOrder, bool) {
	qt.mu.RLock()
	defer qt.mu.RUnlock()

	order, exists := qt.orders[orderID]
	if !exists {
		return TrackedOrder{}, false
	}

	return *order, true
}

// OrdersByLevel returns copies of the active orders at the rounded price level for symbol, or nil when the symbol has no tracked orders; the price is rounded to 8 decimal places, and the symbol is matched in its normalised form.
func (qt *QueueTracker) OrdersByLevel(symbol string, price float64) []TrackedOrder {
	qt.mu.RLock()
	defer qt.mu.RUnlock()

	var result []TrackedOrder
	symbolMap, ok := qt.byLevel[normalizeSymbol(symbol)]
	if !ok {
		return result
	}

	pKey := roundPrice(price)
	orderIDs := symbolMap[pKey]
	for _, id := range orderIDs {
		if order, ok := qt.orders[id]; ok {
			result = append(result, *order)
		}
	}

	return result
}

// ActiveOrderCount returns the number of orders currently tracked across all symbols and price levels.
func (qt *QueueTracker) ActiveOrderCount() int {
	qt.mu.RLock()
	defer qt.mu.RUnlock()

	return len(qt.orders)
}

// OnTrade applies a trade to the orders waiting at its exact rounded price, consuming each order's volume ahead first and returning the fill events produced;
// only orders on the opposite side of the trade can fill (a sell trade hits resting buys, a buy trade hits resting sells);
// fully filled orders leave tracking, and a nil trade, a non-positive quantity, or a trade with no side returns nil.
func (qt *QueueTracker) OnTrade(trade *Trade) []FillEvent {
	if trade == nil || trade.Quantity <= 0 {
		return nil
	}
	if trade.Side != SideBuy && trade.Side != SideSell {
		return nil
	}

	qt.mu.Lock()
	defer qt.mu.Unlock()

	symbolMap, ok := qt.byLevel[normalizeSymbol(trade.Symbol)]
	if !ok {
		return nil
	}

	pKey := roundPrice(trade.Price)
	orderIDs, ok := symbolMap[pKey]
	if !ok || len(orderIDs) == 0 {
		return nil
	}

	var fillEvents []FillEvent
	var remainingOrderIDs []string

	for _, orderID := range orderIDs {
		order, exists := qt.orders[orderID]
		if !exists {
			continue
		}

		// A trade only fills the opposite side: a buy trade never
		// fills a resting buy, and a sell trade never fills a resting
		// sell. Same-side orders stay tracked.
		if order.Side == trade.Side {
			remainingOrderIDs = append(remainingOrderIDs, orderID)

			continue
		}

		event, isFilled := qt.processOrderTrade(order, trade)
		if event != nil {
			fillEvents = append(fillEvents, *event)
		}

		if isFilled {
			delete(qt.orders, order.OrderID)
		} else {
			remainingOrderIDs = append(remainingOrderIDs, orderID)
		}
	}

	if len(remainingOrderIDs) == 0 {
		delete(symbolMap, pKey)
	} else {
		symbolMap[pKey] = remainingOrderIDs
	}

	return fillEvents
}

func (qt *QueueTracker) processOrderTrade(order *TrackedOrder, trade *Trade) (*FillEvent, bool) {
	newVolAhead := order.VolumeAhead - trade.Quantity
	if newVolAhead > 0 {
		order.VolumeAhead = newVolAhead

		return nil, false
	}

	availableFill := -newVolAhead
	order.VolumeAhead = 0

	remainingQty := order.Quantity - order.FilledQty
	if remainingQty <= 0 || availableFill <= 0 {
		return nil, false
	}

	fillQty := math.Min(remainingQty, availableFill)
	order.FilledQty += fillQty

	isFull := (order.Quantity-order.FilledQty) < 1e-9 || order.FilledQty >= order.Quantity
	if isFull {
		order.FilledQty = order.Quantity
	}

	event := &FillEvent{
		OrderID:   order.OrderID,
		Symbol:    order.Symbol,
		Side:      order.Side,
		Price:     order.Price,
		FillQty:   fillQty,
		TotalQty:  order.Quantity,
		FilledQty: order.FilledQty,
		IsFull:    isFull,
		Timestamp: trade.Timestamp,
	}

	return event, isFull
}

// OnDepthDelta calculates quote pulling and updates VolumeAhead proportionally when depth drops without trades.
func (qt *QueueTracker) OnDepthDelta(symbol string, price, deltaDepth, totalLevelDepth, tradeVolumeAtLevel float64) {
	if deltaDepth >= 0 {
		return
	}

	qt.mu.Lock()
	defer qt.mu.Unlock()

	symbolMap, ok := qt.byLevel[normalizeSymbol(symbol)]
	if !ok {
		return
	}

	pKey := roundPrice(price)
	orderIDs, ok := symbolMap[pKey]
	if !ok || len(orderIDs) == 0 {
		return
	}

	for _, orderID := range orderIDs {
		order, exists := qt.orders[orderID]
		if !exists || order.VolumeAhead <= 0 {
			continue
		}

		if totalLevelDepth <= 0 {
			order.VolumeAhead = 0

			continue
		}

		canceledVol := math.Max(0, -deltaDepth-tradeVolumeAtLevel)
		if canceledVol <= 0 {
			continue
		}

		cancellationsAhead := canceledVol * (order.VolumeAhead / totalLevelDepth)
		order.VolumeAhead = math.Max(0, order.VolumeAhead-cancellationsAhead)
	}
}

func (qt *QueueTracker) removeFromLevel(symbol string, priceKey float64, orderID string) {
	symbolMap, ok := qt.byLevel[symbol]
	if !ok {
		return
	}

	ids, ok := symbolMap[priceKey]
	if !ok {
		return
	}

	newIDs := make([]string, 0, len(ids))
	for _, id := range ids {
		if id != orderID {
			newIDs = append(newIDs, id)
		}
	}

	if len(newIDs) == 0 {
		delete(symbolMap, priceKey)
	} else {
		symbolMap[priceKey] = newIDs
	}
}

func roundPrice(price float64) float64 {
	return math.Round(price*1e8) / 1e8
}
