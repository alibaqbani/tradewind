package engine

import (
	"context"
	"errors"
	"math"
	"strings"
	"sync"
	"time"

	"github.com/alibaqbani/papertrade/types"
)

// Standard paper matching engine error definitions.
var (
	ErrPostOnlyWouldCross = errors.New("post-only order would cross order book")
	ErrOrderFOKFailed     = errors.New("fok order cannot be fully filled")
	ErrEngineClosed       = errors.New("paper matching engine is closed")
	ErrInvalidOrder       = errors.New("invalid order")
)

// FeeType represents the role in execution (Maker vs Taker).
type FeeType string

// FeeType values: the role an order played in execution.
const (
	FeeTypeMaker FeeType = "MAKER"
	FeeTypeTaker FeeType = "TAKER"
)

// EngineFillEvent represents an order fill event emitted by PaperMatchingEngine.
type EngineFillEvent struct {
	OrderID   string     `json:"order_id"`
	UserID    string     `json:"user_id"`
	Symbol    string     `json:"symbol"`
	Side      types.Side `json:"side"`
	Price     float64    `json:"price"`
	FillQty   float64    `json:"fill_qty"`
	TotalQty  float64    `json:"total_qty"`
	FilledQty float64    `json:"filled_qty"`
	IsFull    bool       `json:"is_full"`
	Fee       float64    `json:"fee"`
	FeeRate   float64    `json:"fee_rate"`
	FeeType   FeeType    `json:"fee_type"`
	Timestamp time.Time  `json:"timestamp"`
}

// FillHandler defines a callback function for fill events.
type FillHandler func(event *EngineFillEvent)

// PaperEngineConfig configures the PaperMatchingEngine instance.
type PaperEngineConfig struct {
	MakerFeeRate  float64
	TakerFeeRate  float64
	LatencyConfig LatencyConfig
	ImpactConfig  *ImpactConfig
	MarginTiers   []MarginTier
}

// PaperMatchingEngine coordinates market primitives (OrderBook, QueueTracker, LatencyBuffer, ImpactEngine, MarginEngine).
// It is safe for concurrent use.
type PaperMatchingEngine struct {
	mu sync.RWMutex

	makerFeeRate float64
	takerFeeRate float64

	latencyBuffer *LatencyBuffer
	orderBook     *OrderBook
	queueTracker  *QueueTracker
	marginEngine  *MarginEngine
	impactConfig  *ImpactConfig
	validator     *PrecisionValidator

	// ctx is a lifetime context, derived from the context passed to
	// NewPaperMatchingEngine: it is cancelled by Close and exists only
	// to stop the engine's background goroutine. It never carries a
	// request scope; every method takes its own context.
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	// Internal state tracking
	currentDepth  *types.Depth
	currentDepths map[string]*types.Depth
	orderBooks    map[string]*OrderBook
	orders        map[string]*types.Order
	positions     map[string]*MarginPosition // key: userID:symbol

	fillHandlers []FillHandler
	fillChan     chan EngineFillEvent
	closed       bool
}

// NewPaperMatchingEngine creates and initializes a PaperMatchingEngine instance.
func NewPaperMatchingEngine(ctx context.Context, cfg *PaperEngineConfig) *PaperMatchingEngine {
	subCtx, cancel := context.WithCancel(ctx)

	makerRate := types.DefaultMakerFeeRate
	takerRate := types.DefaultTakerFeeRate
	var latencyCfg LatencyConfig
	var impactCfg *ImpactConfig
	var marginTiers []MarginTier

	if cfg != nil {
		if cfg.MakerFeeRate > 0 {
			makerRate = cfg.MakerFeeRate
		}
		if cfg.TakerFeeRate > 0 {
			takerRate = cfg.TakerFeeRate
		}
		latencyCfg = cfg.LatencyConfig
		impactCfg = cfg.ImpactConfig
		marginTiers = cfg.MarginTiers
	}

	if impactCfg == nil {
		impactCfg = DefaultImpactConfig
	}

	lb := NewLatencyBuffer(subCtx, &latencyCfg)
	ob := NewOrderBook()
	qt := NewQueueTracker()
	me := NewMarginEngine(WithMarginTiers(marginTiers))
	pv := NewPrecisionValidator()

	engine := &PaperMatchingEngine{
		makerFeeRate:  makerRate,
		takerFeeRate:  takerRate,
		latencyBuffer: lb,
		orderBook:     ob,
		orderBooks:    make(map[string]*OrderBook),
		currentDepths: make(map[string]*types.Depth),
		queueTracker:  qt,
		marginEngine:  me,
		impactConfig:  impactCfg,
		validator:     pv,
		ctx:           subCtx,
		cancel:        cancel,
		orders:        make(map[string]*types.Order),
		positions:     make(map[string]*MarginPosition),
		fillChan:      make(chan EngineFillEvent, 1000),
	}

	engine.wg.Add(1)
	go engine.processOutboundOrders()

	return engine
}

func normalizeSymbolKey(symbol string) string {
	s := strings.ToUpper(symbol)
	s = strings.ReplaceAll(s, "/", "")

	return strings.TrimSpace(s)
}

func (pme *PaperMatchingEngine) getOrderBook(symbol string) *OrderBook {
	pme.mu.Lock()
	defer pme.mu.Unlock()

	symKey := normalizeSymbolKey(symbol)
	if symKey == "" {
		if pme.orderBook == nil {
			pme.orderBook = NewOrderBook()
		}

		return pme.orderBook
	}

	if pme.orderBooks == nil {
		pme.orderBooks = make(map[string]*OrderBook)
	}

	ob, exists := pme.orderBooks[symKey]
	if !exists {
		ob = NewOrderBook()
		pme.orderBooks[symKey] = ob
	}

	if pme.orderBook == nil {
		pme.orderBook = ob
	}

	return ob
}

func (pme *PaperMatchingEngine) getDepth(symbol string) *types.Depth {
	pme.mu.RLock()
	defer pme.mu.RUnlock()

	symKey := normalizeSymbolKey(symbol)
	if symKey != "" && pme.currentDepths != nil {
		if d, exists := pme.currentDepths[symKey]; exists {
			return d
		}
	}

	return pme.currentDepth
}

// SetPrecisionRules updates the precision validator rules for a symbol.
func (pme *PaperMatchingEngine) SetPrecisionRules(rule types.MarketRules) {
	pme.validator.SetRule(rule)
}

// BestBidAsk returns the current best bid and ask prices from the order book.
func (pme *PaperMatchingEngine) BestBidAsk(symbols ...string) (bestBid, bestAsk float64) {
	if pme == nil {
		return 0, 0
	}

	sym := ""
	if len(symbols) > 0 {
		sym = symbols[0]
	}

	ob := pme.getOrderBook(sym)
	if ob == nil {
		return 0, 0
	}

	return ob.BestBidAsk()
}

// OnFill registers a callback for fill events.
func (pme *PaperMatchingEngine) OnFill(handler FillHandler) {
	pme.mu.Lock()
	defer pme.mu.Unlock()

	pme.fillHandlers = append(pme.fillHandlers, handler)
}

// FillEvents returns a read-only channel of fill events.
func (pme *PaperMatchingEngine) FillEvents() <-chan EngineFillEvent {
	return pme.fillChan
}

// SetPosition sets or updates an internal margin position for ReduceOnly and margin evaluation.
func (pme *PaperMatchingEngine) SetPosition(pos *MarginPosition) {
	if pos == nil {
		return
	}

	pme.mu.Lock()
	defer pme.mu.Unlock()

	key := pos.UserID + ":" + pos.Symbol
	pme.positions[key] = pos
}

// GetPosition retrieves an internal margin position by userID and symbol.
func (pme *PaperMatchingEngine) GetPosition(userID, symbol string) (*MarginPosition, bool) {
	pme.mu.RLock()
	defer pme.mu.RUnlock()

	key := userID + ":" + symbol
	pos, ok := pme.positions[key]
	if !ok {
		return nil, false
	}

	posCopy := *pos

	return &posCopy, true
}

// ApplyDepth ingests market depth snapshots or updates.
// Lock hierarchy: LatencyBuffer -> OrderBook -> QueueTracker
func (pme *PaperMatchingEngine) ApplyDepth(depth *types.Depth) error {
	if depth == nil {
		return ErrInvalidDepth
	}

	ob := pme.getOrderBook(depth.Symbol)

	// 1. OrderBook Lock
	if err := ob.ApplyDepth(depth); err != nil {
		return err
	}

	symKey := normalizeSymbolKey(depth.Symbol)

	pme.mu.Lock()
	if pme.currentDepths == nil {
		pme.currentDepths = make(map[string]*types.Depth)
	}
	if symKey != "" {
		pme.currentDepths[symKey] = depth
	}
	pme.currentDepth = depth
	pme.orderBook = ob
	pme.mu.Unlock()

	return nil
}

// ApplyTrade ingests incoming public trades and matches against passive limit orders.
// Lock hierarchy: LatencyBuffer -> OrderBook -> QueueTracker
func (pme *PaperMatchingEngine) ApplyTrade(trade *types.Trade) error {
	if trade == nil {
		return nil
	}

	// 1. QueueTracker Lock
	fills := pme.queueTracker.OnTrade(trade)
	if len(fills) == 0 {
		return nil
	}

	now := time.Now()
	for _, fill := range fills {
		pme.mu.Lock()
		ord, exists := pme.orders[fill.OrderID]
		if exists {
			ord.FilledQty = fill.FilledQty
			if fill.IsFull {
				ord.Status = types.OrderStatusFilled
			} else {
				ord.Status = types.OrderStatusPartiallyFilled
			}
			ord.AvgFillPrice = fill.Price
			ord.UpdatedAt = now
		}
		userID := ""
		if exists {
			userID = ord.UserID
		}
		pme.mu.Unlock()

		// Calculate Maker fee (0.02%)
		feeAmount := fill.FillQty * fill.Price * pme.makerFeeRate

		// Mark in LatencyBuffer if full/partial
		_, _ = pme.latencyBuffer.FillOrder(fill.OrderID, fill.FilledQty, fill.Price)

		event := EngineFillEvent{
			OrderID:   fill.OrderID,
			UserID:    userID,
			Symbol:    fill.Symbol,
			Side:      fill.Side,
			Price:     fill.Price,
			FillQty:   fill.FillQty,
			TotalQty:  fill.TotalQty,
			FilledQty: fill.FilledQty,
			IsFull:    fill.IsFull,
			Fee:       feeAmount,
			FeeRate:   pme.makerFeeRate,
			FeeType:   FeeTypeMaker,
			Timestamp: fill.Timestamp,
		}

		pme.emitFillEvent(&event)
	}

	return nil
}

// ApplyFunding updates funding payments for open margin positions.
func (pme *PaperMatchingEngine) ApplyFunding(symbol string, markPrice, fundingRate float64, now time.Time) error {
	pme.mu.Lock()
	defer pme.mu.Unlock()

	for _, pos := range pme.positions {
		if pos.Symbol == symbol {
			_, _, _ = ProcessFunding(pos, markPrice, fundingRate, now)
		}
	}

	return nil
}

// PlaceOrder validates precision, submits order to LatencyBuffer, and matches execution.
// Lock hierarchy: LatencyBuffer -> OrderBook -> QueueTracker
func (pme *PaperMatchingEngine) PlaceOrder(ctx context.Context, order *types.Order) (*types.Order, error) {
	if order == nil {
		return nil, ErrNilOrder
	}

	pme.mu.RLock()
	if pme.closed {
		pme.mu.RUnlock()

		return nil, ErrEngineClosed
	}
	pme.mu.RUnlock()

	// 1. Precision Validation & Formatting
	formattedOrder, err := pme.validator.ProcessOrder(order)
	if err != nil {
		// If symbol rules not set, use order as-is if valid
		if !errors.Is(err, ErrMissingRules) {
			return nil, err
		}
		formattedOrder = order
	}

	if formattedOrder.Quantity <= 0 {
		return nil, types.ErrInvalidQuantity
	}

	// 2. ReduceOnly Enforcement
	if formattedOrder.ReduceOnly {
		if err := pme.enforceReduceOnly(formattedOrder); err != nil {
			return nil, err
		}
	}

	// 3. PostOnly Enforcement against current OrderBook state
	if formattedOrder.TimeInForce == types.TimeInForcePostOnly || formattedOrder.Type == "POST_ONLY" {
		ob := pme.getOrderBook(formattedOrder.Symbol)
		if pme.wouldCrossOrderBook(formattedOrder, ob) {
			return nil, ErrPostOnlyWouldCross
		}
	}

	// 4. Submit to LatencyBuffer
	if err := pme.latencyBuffer.SubmitOrder(ctx, formattedOrder); err != nil {
		return nil, err
	}

	pme.mu.Lock()
	pme.orders[formattedOrder.ID] = formattedOrder
	pme.mu.Unlock()

	return formattedOrder, nil
}

// CancelOrder submits cancellation request to LatencyBuffer and removes from QueueTracker.
// Lock hierarchy: LatencyBuffer -> OrderBook -> QueueTracker
func (pme *PaperMatchingEngine) CancelOrder(ctx context.Context, orderID string) error {
	pme.mu.RLock()
	if pme.closed {
		pme.mu.RUnlock()

		return ErrEngineClosed
	}
	pme.mu.RUnlock()

	// 1. LatencyBuffer cancel
	err := pme.latencyBuffer.CancelOrder(ctx, orderID)

	// 2. QueueTracker cancel regardless of latency buffer response if present
	pme.queueTracker.CancelOrder(orderID)

	if err != nil {
		return err
	}

	pme.mu.Lock()
	if ord, ok := pme.orders[orderID]; ok {
		ord.Status = types.OrderStatusCancelled
		ord.UpdatedAt = time.Now()
	}
	pme.mu.Unlock()

	return nil
}

// ExecuteOrderDirect executes an order directly without latency delay (useful for direct matching/testing).
// Lock hierarchy: LatencyBuffer -> OrderBook -> QueueTracker
func (pme *PaperMatchingEngine) ExecuteOrderDirect(ctx context.Context, order *types.Order) (*types.Order, error) {
	if order == nil {
		return nil, ErrNilOrder
	}

	pme.mu.RLock()
	if pme.closed {
		pme.mu.RUnlock()

		return nil, ErrEngineClosed
	}
	pme.mu.RUnlock()

	formattedOrder, err := pme.validator.ProcessOrder(order)
	if err != nil {
		if !errors.Is(err, ErrMissingRules) {
			return nil, err
		}
		formattedOrder = order
	}

	if formattedOrder.ReduceOnly {
		if err := pme.enforceReduceOnly(formattedOrder); err != nil {
			return nil, err
		}
	}

	return pme.matchOrder(formattedOrder)
}

func (pme *PaperMatchingEngine) processOutboundOrders() {
	defer pme.wg.Done()

	for {
		select {
		case <-pme.ctx.Done():
			return
		case ord, ok := <-pme.latencyBuffer.OutboundOrders():
			if !ok {
				return
			}
			_, _ = pme.matchOrder(ord)
		}
	}
}

func (pme *PaperMatchingEngine) matchOrder(ord *types.Order) (*types.Order, error) {
	ob := pme.getOrderBook(ord.Symbol)
	depth := pme.getDepth(ord.Symbol)

	switch ord.Type {
	case types.OrderTypeMarket:
		return pme.matchMarketOrder(ord, depth, ob)
	case types.OrderTypeLimit:
		return pme.matchLimitOrder(ord, depth, ob)
	default:
		// Default to limit matching logic for custom types
		return pme.matchLimitOrder(ord, depth, ob)
	}
}

func (pme *PaperMatchingEngine) matchMarketOrder(ord *types.Order, depth *types.Depth, ob *OrderBook) (*types.Order, error) {
	vwap, filledQty, _, err := ob.WalkMarketOrder(ord.Side, ord.Quantity)
	if err != nil && !errors.Is(err, ErrInsufficientLiquidity) {
		return nil, err
	}

	if filledQty == 0 {
		ord.Status = types.OrderStatusRejected
		ord.UpdatedAt = time.Now()

		return ord, ErrInsufficientLiquidity
	}

	// Apply Almgren-Chriss Market Impact
	effectivePrice, _, _ := pme.impactConfig.ApplyImpact(vwap, filledQty, ord.Side, depth)

	// Calculate Taker Fee (0.05%)
	feeAmount := filledQty * effectivePrice * pme.takerFeeRate

	isFull := (ord.Quantity - filledQty) < 1e-9
	ord.FilledQty = filledQty
	ord.AvgFillPrice = effectivePrice
	if isFull {
		ord.Status = types.OrderStatusFilled
	} else {
		ord.Status = types.OrderStatusPartiallyFilled
	}
	ord.UpdatedAt = time.Now()

	pme.mu.Lock()
	pme.orders[ord.ID] = ord
	pme.mu.Unlock()

	_, _ = pme.latencyBuffer.FillOrder(ord.ID, filledQty, effectivePrice)

	pme.emitFillEvent(&EngineFillEvent{
		OrderID:   ord.ID,
		UserID:    ord.UserID,
		Symbol:    ord.Symbol,
		Side:      ord.Side,
		Price:     effectivePrice,
		FillQty:   filledQty,
		TotalQty:  ord.Quantity,
		FilledQty: filledQty,
		IsFull:    isFull,
		Fee:       feeAmount,
		FeeRate:   pme.takerFeeRate,
		FeeType:   FeeTypeTaker,
		Timestamp: time.Now(),
	})

	return ord, nil
}

func (pme *PaperMatchingEngine) matchLimitOrder(ord *types.Order, depth *types.Depth, ob *OrderBook) (*types.Order, error) {
	isPostOnly := ord.TimeInForce == types.TimeInForcePostOnly || ord.Type == "POST_ONLY"
	wouldCross := pme.wouldCrossOrderBook(ord, ob)

	if isPostOnly && wouldCross {
		ord.Status = types.OrderStatusRejected
		ord.UpdatedAt = time.Now()

		return ord, ErrPostOnlyWouldCross
	}

	if ord.TimeInForce == types.TimeInForceFOK && !pme.canFulfillFOK(ord, ob) {
		ord.Status = types.OrderStatusRejected
		ord.UpdatedAt = time.Now()

		return ord, ErrOrderFOKFailed
	}

	if wouldCross {
		return pme.executeCrossingLimit(ord, depth, ob)
	}

	if ord.TimeInForce == types.TimeInForceIOC || ord.TimeInForce == types.TimeInForceFOK {
		ord.Status = types.OrderStatusCancelled
		ord.UpdatedAt = time.Now()

		return ord, nil
	}

	pme.registerInQueue(ord, ord.Quantity-ord.FilledQty, depth)

	return ord, nil
}

func (pme *PaperMatchingEngine) executeCrossingLimit(ord *types.Order, depth *types.Depth, ob *OrderBook) (*types.Order, error) {
	vwap, filledQty, remainingQty, err := ob.WalkMarketOrder(ord.Side, ord.Quantity)
	if err != nil || filledQty == 0 {
		if ord.TimeInForce == types.TimeInForceIOC || ord.TimeInForce == types.TimeInForceFOK {
			ord.Status = types.OrderStatusCancelled
			ord.UpdatedAt = time.Now()

			return ord, nil
		}
		pme.registerInQueue(ord, ord.Quantity-ord.FilledQty, depth)

		return ord, nil
	}

	feeAmount := filledQty * vwap * pme.takerFeeRate
	isFull := remainingQty <= 1e-9

	ord.FilledQty = filledQty
	ord.AvgFillPrice = vwap
	if isFull {
		ord.Status = types.OrderStatusFilled
	} else {
		ord.Status = types.OrderStatusPartiallyFilled
	}
	ord.UpdatedAt = time.Now()

	pme.mu.Lock()
	pme.orders[ord.ID] = ord
	pme.mu.Unlock()

	_, _ = pme.latencyBuffer.FillOrder(ord.ID, filledQty, vwap)

	pme.emitFillEvent(&EngineFillEvent{
		OrderID:   ord.ID,
		UserID:    ord.UserID,
		Symbol:    ord.Symbol,
		Side:      ord.Side,
		Price:     vwap,
		FillQty:   filledQty,
		TotalQty:  ord.Quantity,
		FilledQty: filledQty,
		IsFull:    isFull,
		Fee:       feeAmount,
		FeeRate:   pme.takerFeeRate,
		FeeType:   FeeTypeTaker,
		Timestamp: time.Now(),
	})

	if isFull || ord.TimeInForce == types.TimeInForceIOC || ord.TimeInForce == types.TimeInForceFOK {
		if !isFull && ord.TimeInForce == types.TimeInForceIOC {
			ord.Status = types.OrderStatusCancelled
			ord.UpdatedAt = time.Now()
		}

		return ord, nil
	}

	pme.registerInQueue(ord, remainingQty, depth)

	return ord, nil
}

func (pme *PaperMatchingEngine) registerInQueue(ord *types.Order, qty float64, depth *types.Depth) {
	depthAhead := calculateDepthAhead(ord, depth)

	pme.queueTracker.RegisterOrder(ord.ID, ord.Symbol, ord.Side, ord.Price, qty, depthAhead)

	pme.mu.Lock()
	if ord.Status != types.OrderStatusPartiallyFilled {
		ord.Status = types.OrderStatusNew
	}
	ord.UpdatedAt = time.Now()
	pme.orders[ord.ID] = ord
	pme.mu.Unlock()
}

func calculateDepthAhead(ord *types.Order, depth *types.Depth) float64 {
	if depth == nil {
		return 0.0
	}

	levels := depth.Asks
	if ord.Side == types.SideBuy {
		levels = depth.Bids
	}

	for _, lvl := range levels {
		if math.Abs(lvl.Price-ord.Price) < 1e-8 {
			return lvl.Quantity
		}
	}

	return 0.0
}

func (pme *PaperMatchingEngine) wouldCrossOrderBook(ord *types.Order, ob *OrderBook) bool {
	if ob == nil {
		return false
	}
	bestBid, bestAsk := ob.BestBidAsk()

	if ord.Side == types.SideBuy {
		return bestAsk > 0 && ord.Price >= bestAsk
	}

	return bestBid > 0 && ord.Price <= bestBid
}

func (pme *PaperMatchingEngine) canFulfillFOK(ord *types.Order, ob *OrderBook) bool {
	if ob == nil {
		return false
	}
	levels := ob.Asks()
	if ord.Side == types.SideSell {
		levels = ob.Bids()
	}

	availableQty := 0.0
	for _, lvl := range levels {
		if ord.Side == types.SideBuy && lvl.Price > ord.Price {
			break
		}
		if ord.Side == types.SideSell && lvl.Price < ord.Price {
			break
		}
		availableQty += lvl.Quantity
		if availableQty >= ord.Quantity {
			return true
		}
	}

	return false
}

func (pme *PaperMatchingEngine) enforceReduceOnly(ord *types.Order) error {
	pme.mu.Lock()
	defer pme.mu.Unlock()

	key := ord.UserID + ":" + ord.Symbol
	pos, exists := pme.positions[key]
	if !exists || pos.Quantity <= 0 {
		return types.ErrPositionNotFound
	}

	// ReduceOnly must be in opposite side of position
	if (pos.Side == types.PositionSideLong && ord.Side != types.SideSell) ||
		(pos.Side == types.PositionSideShort && ord.Side != types.SideBuy) {
		return types.ErrPositionNotFound
	}

	if ord.Quantity > pos.Quantity {
		ord.Quantity = pos.Quantity
	}

	return nil
}

func (pme *PaperMatchingEngine) emitFillEvent(event *EngineFillEvent) {
	if event == nil {
		return
	}

	pme.mu.RLock()
	handlers := make([]FillHandler, len(pme.fillHandlers))
	copy(handlers, pme.fillHandlers)
	pme.mu.RUnlock()

	for _, handler := range handlers {
		handler(event)
	}

	select {
	case pme.fillChan <- *event:
	default:
	}
}

// Close gracefully stops the PaperMatchingEngine.
func (pme *PaperMatchingEngine) Close() error {
	pme.mu.Lock()
	if pme.closed {
		pme.mu.Unlock()

		return nil
	}
	pme.closed = true
	pme.mu.Unlock()

	pme.cancel()
	_ = pme.latencyBuffer.Close()
	pme.wg.Wait()
	close(pme.fillChan)

	return nil
}
