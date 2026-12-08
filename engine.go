package tradewind

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

// Standard paper-trading engine error definitions.
var (
	ErrPostOnlyWouldCross = errors.New("post-only order would cross order book; use a limit price that does not cross the book or drop the post-only flag")
	ErrOrderFOKFailed     = errors.New("fok order cannot be fully filled")
	ErrEngineClosed       = errors.New("paper matching engine is closed")

	// ErrUnsupportedOrderType is returned by PlaceOrder and matchOrder for an order type the engine cannot match. v1 supports market, limit, post-only and stop orders only.
	ErrUnsupportedOrderType = errors.New("unsupported order type: v1 supports market, limit, post-only and stop orders")

	// ErrStopPriceRequired is returned by PlaceOrder and ExecuteOrderDirect for a stop order with no stop price set.
	ErrStopPriceRequired = errors.New("stop order requires a stop price greater than zero")

	// ErrReduceOnlyWrongSide is returned by PlaceOrder and ExecuteOrderDirect for a reduce-only order on the same side as
	// the position: the position exists, but the order would add to it instead of reducing it.
	ErrReduceOnlyWrongSide = errors.New("reduce-only order is on the same side as the position; a reduce-only order must reduce the position")
)

// FeeType represents the role in execution (Maker vs Taker).
type FeeType string

// FeeType values: the role an order played in execution.
const (
	FeeTypeMaker FeeType = "MAKER"
	FeeTypeTaker FeeType = "TAKER"
)

// EngineFillEvent is the fill the matching engine reports to its handlers, carrying order, user, symbol, side, fill price and quantity, cumulative filled quantity, whether the order is now full, and the fee charged with its rate and maker/taker type.
type EngineFillEvent struct {
	OrderID   string    `json:"order_id"`
	UserID    string    `json:"user_id"`
	Symbol    string    `json:"symbol"`
	Side      Side      `json:"side"`
	Price     float64   `json:"price"`
	FillQty   float64   `json:"fill_qty"`
	TotalQty  float64   `json:"total_qty"`
	FilledQty float64   `json:"filled_qty"`
	IsFull    bool      `json:"is_full"`
	Fee       float64   `json:"fee"`
	FeeRate   float64   `json:"fee_rate"`
	FeeType   FeeType   `json:"fee_type"`
	Timestamp time.Time `json:"timestamp"`
}

// FillHandler is a callback the engine invokes with each EngineFillEvent, registered with PaperMatchingEngine.OnFill; the adapter installs one to update the order store and publish order events.
type FillHandler func(event *EngineFillEvent)

// PaperEngineConfig tunes a PaperMatchingEngine: maker and taker fee rates, simulated latency, market-impact settings, and margin tiers; a nil config takes the defaults of standard fee rates, no latency, and the default impact config. When SettingsStore is set, fill fees resolve per order from the user's settings instead of these rates, falling back to them when the store has no settings for the user.
type PaperEngineConfig struct {
	MakerFeeRate  float64
	TakerFeeRate  float64
	LatencyConfig LatencyConfig
	ImpactConfig  *ImpactConfig
	MarginTiers   []MarginTier
	// SettingsStore is the per-user settings the engine resolves fill
	// fee rates from; see feeRatesFor. It may be nil, in which case
	// the MakerFeeRate and TakerFeeRate above apply to every order.
	SettingsStore SettingsStore
}

// PaperMatchingEngine coordinates market primitives (OrderBook, QueueTracker, LatencyBuffer, ImpactEngine, MarginEngine).
// It is safe for concurrent use. The zero value is not usable; use NewPaperMatchingEngine.
type PaperMatchingEngine struct {
	mu sync.RWMutex

	makerFeeRate float64
	takerFeeRate float64

	// settingsStore resolves per-order fee rates; nil means the
	// configured maker/taker rates apply to every order.
	settingsStore SettingsStore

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

	currentDepths map[string]*Depth
	orderBooks    map[string]*OrderBook
	orders        map[string]*Order
	positions     map[string]*MarginPosition // key: userID:symbol

	fillHandlers []FillHandler
	closed       bool
}

// NewPaperMatchingEngine creates and initializes a PaperMatchingEngine instance.
// cfg may be nil, in which case the defaults apply: the standard maker
// and taker fee rates, no latency, and the default impact config. When
// cfg carries a SettingsStore, fill fees resolve per order from the
// user's settings, falling back to the configured rates when the store
// has no settings for the user; see feeRatesFor.
func NewPaperMatchingEngine(ctx context.Context, cfg *PaperEngineConfig) *PaperMatchingEngine {
	subCtx, cancel := context.WithCancel(ctx)

	makerRate := DefaultMakerFeeRate
	takerRate := DefaultTakerFeeRate
	var latencyCfg LatencyConfig
	var impactCfg *ImpactConfig
	var marginTiers []MarginTier
	var settingsStore SettingsStore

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
		settingsStore = cfg.SettingsStore
	}

	if impactCfg == nil {
		impactCfg = defaultImpactConfig
	}

	lb := NewLatencyBuffer(subCtx, &latencyCfg)
	ob := NewOrderBook()
	qt := NewQueueTracker()
	me := NewMarginEngine(WithMarginTiers(marginTiers))
	pv := NewPrecisionValidator()

	engine := &PaperMatchingEngine{
		makerFeeRate:  makerRate,
		takerFeeRate:  takerRate,
		settingsStore: settingsStore,
		latencyBuffer: lb,
		orderBook:     ob,
		orderBooks:    make(map[string]*OrderBook),
		currentDepths: make(map[string]*Depth),
		queueTracker:  qt,
		marginEngine:  me,
		impactConfig:  impactCfg,
		validator:     pv,
		ctx:           subCtx,
		cancel:        cancel,
		orders:        make(map[string]*Order),
		positions:     make(map[string]*MarginPosition),
	}

	engine.wg.Add(1)
	go engine.processOutboundOrders()

	return engine
}

func (pme *PaperMatchingEngine) getOrderBook(symbol string) *OrderBook {
	pme.mu.Lock()
	defer pme.mu.Unlock()

	symKey := normalizeSymbol(symbol)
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

func (pme *PaperMatchingEngine) getDepth(symbol string) *Depth {
	pme.mu.RLock()
	defer pme.mu.RUnlock()

	symKey := normalizeSymbol(symbol)
	if symKey != "" && pme.currentDepths != nil {
		if d, exists := pme.currentDepths[symKey]; exists {
			return d
		}
	}

	// No depth for this symbol: do not fall back to another symbol's
	// depth. Callers treat a nil depth as no market data for the symbol.
	return nil
}

// SetSettingsStore sets the settings store fill fee rates resolve
// from; see feeRatesFor. The simulated adapter wires its own settings
// store in at construction.
func (pme *PaperMatchingEngine) SetSettingsStore(s SettingsStore) {
	pme.mu.Lock()
	defer pme.mu.Unlock()

	pme.settingsStore = s
}

// feeRatesFor resolves the maker and taker fee rates for one user's
// order from the engine's settings store when one is wired in, so the
// engine and the positions manager charge from the same settings. Settings
// saved for the user are authoritative, even at zero: a host that sets
// both rates to 0 runs fee-free on purpose. Without a store, or when the
// store has no settings for the user or the lookup fails, the engine's
// configured rates apply. Only passive limit orders earn the maker rate;
// every other order type pays the taker rate, and the caller picks which
// of the two rates applies to its fill.
func (pme *PaperMatchingEngine) feeRatesFor(ctx context.Context, userID string) (maker, taker float64) {
	pme.mu.RLock()
	store := pme.settingsStore
	makerRate, takerRate := pme.makerFeeRate, pme.takerFeeRate
	pme.mu.RUnlock()

	if store == nil {
		return makerRate, takerRate
	}
	set, err := store.GetSettings(ctx, userID)
	if err != nil || set == nil {
		return makerRate, takerRate
	}

	return set.MakerFeeRate, set.TakerFeeRate
}

// SetPrecisionRules installs rule in the engine's precision validator, replacing any rule already held for the same symbol;
// a different spelling of a symbol already held returns ErrRuleCollision and changes nothing.
func (pme *PaperMatchingEngine) SetPrecisionRules(rule MarketRules) error {
	return pme.validator.SetRule(rule)
}

// BestBidAsk returns the best bid and ask for the first symbol given, or for the default book when none is given; a nil receiver or an unknown symbol yields 0, 0.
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

// OnFill appends handler to the handlers invoked on every fill event, in registration order.
func (pme *PaperMatchingEngine) OnFill(handler FillHandler) {
	pme.mu.Lock()
	defer pme.mu.Unlock()

	pme.fillHandlers = append(pme.fillHandlers, handler)
}

// SetPosition sets or updates an internal margin position for ReduceOnly and margin evaluation.
func (pme *PaperMatchingEngine) SetPosition(pos *MarginPosition) {
	if pos == nil {
		return
	}

	pme.mu.Lock()
	defer pme.mu.Unlock()

	key := pos.UserID + ":" + normalizeSymbol(pos.Symbol)
	pme.positions[key] = pos
}

// Position returns a copy of the internal margin position for userID and symbol, and false when no such position is held; mutating the copy never affects the engine.
func (pme *PaperMatchingEngine) Position(userID, symbol string) (*MarginPosition, bool) {
	pme.mu.RLock()
	defer pme.mu.RUnlock()

	key := userID + ":" + normalizeSymbol(symbol)
	pos, ok := pme.positions[key]
	if !ok {
		return nil, false
	}

	posCopy := *pos

	return &posCopy, true
}

// ApplyDepth ingests market depth snapshots or updates.
// Lock hierarchy: LatencyBuffer -> OrderBook -> QueueTracker
func (pme *PaperMatchingEngine) ApplyDepth(depth *Depth) error {
	if depth == nil {
		return ErrInvalidDepth
	}

	ob := pme.getOrderBook(depth.Symbol)

	// 1. OrderBook Lock
	if err := ob.ApplyDepth(depth); err != nil {
		return err
	}

	symKey := normalizeSymbol(depth.Symbol)

	pme.mu.Lock()
	prev := pme.currentDepths[symKey]
	if pme.currentDepths == nil {
		pme.currentDepths = make(map[string]*Depth)
	}
	if symKey != "" {
		pme.currentDepths[symKey] = depth
	}
	pme.orderBook = ob
	pme.mu.Unlock()

	pme.applyQueueDepthDeltas(symKey, prev, depth)

	// Depth is the price-update path: a new best bid or ask may
	// cross a resting stop price.
	pme.triggerStopOrders(symKey)

	return nil
}

// applyQueueDepthDeltas reports depth drops between two snapshots to
// the queue tracker, so resting orders lose volume ahead to quote
// pulling. A snapshot carries no trade volume, so tradeVolumeAtLevel
// is 0 and the whole drop counts as cancelled volume.
func (pme *PaperMatchingEngine) applyQueueDepthDeltas(symKey string, prev, next *Depth) {
	if prev == nil || next == nil || symKey == "" {
		return
	}
	nextByPrice := make(map[float64]float64, len(next.Bids)+len(next.Asks))
	for _, lvl := range next.Bids {
		nextByPrice[lvl.Price] = lvl.Quantity
	}
	for _, lvl := range next.Asks {
		nextByPrice[lvl.Price] = lvl.Quantity
	}
	for _, lvl := range append(append([]Level{}, prev.Bids...), prev.Asks...) {
		now, ok := nextByPrice[lvl.Price]
		if !ok {
			now = 0
		}
		if delta := now - lvl.Quantity; delta < 0 {
			pme.queueTracker.OnDepthDelta(next.Symbol, lvl.Price, delta, now, 0)
		}
	}
}

// ApplyTrade ingests incoming public trades and matches against passive limit orders.
// Lock hierarchy: LatencyBuffer -> OrderBook -> QueueTracker
func (pme *PaperMatchingEngine) ApplyTrade(trade *Trade) error {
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
				ord.Status = OrderStatusFilled
			} else {
				ord.Status = OrderStatusPartiallyFilled
			}
			ord.AvgFillPrice = fill.Price
			ord.UpdatedAt = now
		}
		userID := ""
		if exists {
			userID = ord.UserID
		}
		pme.mu.Unlock()

		// ApplyTrade carries no request context, so the fee resolves
		// against the engine's lifetime context.
		makerRate, _ := pme.feeRatesFor(pme.ctx, userID)

		feeAmount := fill.FillQty * fill.Price * makerRate

		// The fee rate needs the user, which only the stored order
		// knows, so the order's fee and notional are updated under a
		// second short lock once the rate is resolved.
		if exists {
			pme.mu.Lock()
			ord.Fee += feeAmount
			ord.Notional += fill.FillQty * fill.Price
			pme.mu.Unlock()
		}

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
			FeeRate:   makerRate,
			FeeType:   FeeTypeMaker,
			Timestamp: fill.Timestamp,
		}

		pme.emitFillEvent(&event)
	}

	return nil
}

// ApplyFunding settles funding only for open margin positions in symbol, and only once an 8-hour boundary has passed since each position's last funding time;
// the first ProcessFunding error aborts the rest and is returned.
// The 8-hour boundaries are Binance's (00:00, 08:00, 16:00 UTC), and each position settles at most one boundary per call.
func (pme *PaperMatchingEngine) ApplyFunding(symbol string, markPrice, fundingRate float64, now time.Time) error {
	pme.mu.Lock()
	defer pme.mu.Unlock()

	for _, pos := range pme.positions {
		if normalizeSymbol(pos.Symbol) == normalizeSymbol(symbol) {
			if _, _, err := ProcessFunding(pos, markPrice, fundingRate, now); err != nil {
				return err
			}
		}
	}

	return nil
}

// PlaceOrder validates precision and the order type, enforces reduce-only and post-only rules, then submits the order to the latency buffer and returns it.
// Matching is asynchronous: processOutboundOrders matches orders as they leave the buffer, so a nil error means the order was accepted into the buffer, not that it matched.
// A reduce-only order on the wrong side of its position is rejected with ErrReduceOnlyWrongSide; one larger than the
// position is clamped to the position size instead of rejected.
// Lock hierarchy: LatencyBuffer -> OrderBook -> QueueTracker
func (pme *PaperMatchingEngine) PlaceOrder(ctx context.Context, order *Order) (*Order, error) {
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
		return nil, ErrInvalidQuantity
	}

	if err := validateOrderType(formattedOrder.Type); err != nil {
		return nil, err
	}

	// 2. ReduceOnly Enforcement
	if formattedOrder.ReduceOnly {
		if err := pme.enforceReduceOnly(formattedOrder); err != nil {
			return nil, err
		}
	}

	// 3. Stop orders rest until the reference price crosses the stop
	// price; they never enter the latency buffer before triggering.
	if formattedOrder.Type == OrderTypeStop {
		return pme.restStopOrder(formattedOrder)
	}

	// 4. PostOnly Enforcement against current OrderBook state
	if formattedOrder.TimeInForce == TimeInForcePostOnly || formattedOrder.Type == OrderTypePostOnly {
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

// restStopOrder stores a stop order as resting and unfilled, without
// submitting it to the latency buffer: a stop must not match before
// its trigger. A stop whose price the current book already crossed
// triggers at once instead of resting. A stop with no stop price is
// rejected with ErrStopPriceRequired.
func (pme *PaperMatchingEngine) restStopOrder(order *Order) (*Order, error) {
	if order.Price <= 0 {
		order.Status = OrderStatusRejected
		order.UpdatedAt = time.Now()

		return order, ErrStopPriceRequired
	}

	order.Status = OrderStatusNew
	order.UpdatedAt = time.Now()

	pme.mu.Lock()
	pme.orders[order.ID] = order
	pme.mu.Unlock()

	pme.triggerStopOrders(order.Symbol)

	return order, nil
}

// triggerStopOrders executes resting stop orders for symbol whose stop
// price the current best bid or ask has crossed: a buy stop triggers
// when the ask reaches the stop price, a sell stop when the bid
// reaches it. A triggered stop executes as a market order through
// matchMarketOrder, keeping its STOP type; the fill event carries the
// execution. Orders whose price has not crossed stay resting, and an
// order already cancelled, filled or triggered is left alone.
func (pme *PaperMatchingEngine) triggerStopOrders(symbol string) {
	bestBid, bestAsk := pme.BestBidAsk(symbol)
	if bestBid <= 0 && bestAsk <= 0 {
		return
	}

	pme.mu.RLock()
	candidates := make([]*Order, 0)
	for _, ord := range pme.orders {
		if ord.Type != OrderTypeStop || ord.Status != OrderStatusNew {
			continue
		}
		if normalizeSymbol(ord.Symbol) != normalizeSymbol(symbol) {
			continue
		}
		candidates = append(candidates, ord)
	}
	pme.mu.RUnlock()

	for _, ord := range candidates {
		triggered := false
		if ord.Side == SideBuy && bestAsk > 0 && bestAsk >= ord.Price {
			triggered = true
		}
		if ord.Side == SideSell && bestBid > 0 && bestBid <= ord.Price {
			triggered = true
		}
		if !triggered {
			continue
		}

		pme.mu.Lock()
		current, ok := pme.orders[ord.ID]
		stillResting := ok && current.Status == OrderStatusNew && current.Type == OrderTypeStop
		pme.mu.Unlock()
		if !stillResting {
			continue
		}

		_, _ = pme.matchMarketOrder(pme.ctx, current, pme.getDepth(current.Symbol), pme.getOrderBook(current.Symbol))
	}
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

	// Resting stop orders never entered the latency buffer, so a
	// buffer cancel would fail with ErrOrderNotFound: cancel them
	// directly in the orders map instead.
	pme.mu.Lock()
	if ord, ok := pme.orders[orderID]; ok && ord.Type == OrderTypeStop && ord.Status == OrderStatusNew {
		ord.Status = OrderStatusCancelled
		ord.UpdatedAt = time.Now()
		pme.mu.Unlock()
		pme.queueTracker.CancelOrder(orderID)

		return nil
	}
	pme.mu.Unlock()

	// A triggered stop never entered the latency buffer: report its
	// terminal state instead of not-found.
	pme.mu.RLock()
	if ord, ok := pme.orders[orderID]; ok && ord.Type == OrderTypeStop {
		switch ord.Status {
		case OrderStatusFilled:
			pme.mu.RUnlock()

			return ErrOrderAlreadyFilled
		case OrderStatusCancelled:
			pme.mu.RUnlock()

			return ErrOrderAlreadyCanceled
		}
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
		ord.Status = OrderStatusCancelled
		ord.UpdatedAt = time.Now()
	}
	pme.mu.Unlock()

	return nil
}

// ExecuteOrderDirect executes an order directly without latency delay (useful for direct matching/testing).
// Lock hierarchy: LatencyBuffer -> OrderBook -> QueueTracker
func (pme *PaperMatchingEngine) ExecuteOrderDirect(ctx context.Context, order *Order) (*Order, error) {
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

	if formattedOrder.Quantity <= 0 {
		return nil, ErrInvalidQuantity
	}

	if formattedOrder.ReduceOnly {
		if err := pme.enforceReduceOnly(formattedOrder); err != nil {
			return nil, err
		}
	}

	// A stop order rests even on the direct path: it executes only
	// when a depth update crosses its stop price.
	if formattedOrder.Type == OrderTypeStop {
		return pme.restStopOrder(formattedOrder)
	}

	return pme.matchOrder(ctx, formattedOrder)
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
			_, _ = pme.matchOrder(pme.ctx, ord)
		}
	}
}

// validateOrderType rejects order types the engine cannot match.
// v1 supports market, limit, post-only and stop orders only.
func validateOrderType(orderType OrderType) error {
	switch orderType {
	case OrderTypeMarket, OrderTypeLimit, OrderTypePostOnly, OrderTypeStop:
		return nil
	default:
		return fmt.Errorf("%w: %q", ErrUnsupportedOrderType, orderType)
	}
}

func (pme *PaperMatchingEngine) matchOrder(ctx context.Context, ord *Order) (*Order, error) {
	ob := pme.getOrderBook(ord.Symbol)
	depth := pme.getDepth(ord.Symbol)

	switch ord.Type {
	case OrderTypeMarket:
		return pme.matchMarketOrder(ctx, ord, depth, ob)
	case OrderTypeLimit, OrderTypePostOnly:
		return pme.matchLimitOrder(ctx, ord, depth, ob)
	default:
		ord.Status = OrderStatusRejected
		ord.UpdatedAt = time.Now()

		return ord, validateOrderType(ord.Type)
	}
}

func (pme *PaperMatchingEngine) matchMarketOrder(ctx context.Context, ord *Order, depth *Depth, ob *OrderBook) (*Order, error) {
	if ord.Side != SideBuy && ord.Side != SideSell {
		ord.Status = OrderStatusRejected
		ord.UpdatedAt = time.Now()

		return ord, fmt.Errorf("%w: %q", ErrInvalidSide, ord.Side)
	}

	vwap, filledQty, _, err := ob.WalkMarketOrder(ord.Side, ord.Quantity)
	if err != nil && !errors.Is(err, ErrInsufficientLiquidity) {
		return nil, err
	}

	if filledQty == 0 {
		ord.Status = OrderStatusRejected
		ord.UpdatedAt = time.Now()

		return ord, ErrInsufficientLiquidity
	}

	effectivePrice, _, err := pme.impactConfig.ApplyImpact(vwap, filledQty, ord.Side, depth)
	if err != nil {
		ord.Status = OrderStatusRejected
		ord.UpdatedAt = time.Now()

		return ord, err
	}

	_, takerRate := pme.feeRatesFor(ctx, ord.UserID)
	feeAmount := filledQty * effectivePrice * takerRate

	isFull := (ord.Quantity - filledQty) < 1e-9
	ord.FilledQty = filledQty
	ord.AvgFillPrice = effectivePrice
	// Fee and Notional accumulate on the order itself, not just on the
	// fill event: a filled order reports what it paid and filled for.
	ord.Fee += feeAmount
	ord.Notional += filledQty * effectivePrice
	if isFull {
		ord.Status = OrderStatusFilled
	} else {
		// A market order does not rest on the book: the unfilled remainder is cancelled, so a partial fill is terminal.
		ord.Status = OrderStatusCancelled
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
		FeeRate:   takerRate,
		FeeType:   FeeTypeTaker,
		Timestamp: time.Now(),
	})

	return ord, nil
}

func (pme *PaperMatchingEngine) matchLimitOrder(ctx context.Context, ord *Order, depth *Depth, ob *OrderBook) (*Order, error) {
	isPostOnly := ord.TimeInForce == TimeInForcePostOnly || ord.Type == OrderTypePostOnly
	wouldCross := pme.wouldCrossOrderBook(ord, ob)

	if isPostOnly && wouldCross {
		ord.Status = OrderStatusRejected
		ord.UpdatedAt = time.Now()

		return ord, ErrPostOnlyWouldCross
	}

	if ord.TimeInForce == TimeInForceFOK && !pme.canFulfillFOK(ord, ob) {
		ord.Status = OrderStatusRejected
		ord.UpdatedAt = time.Now()

		return ord, ErrOrderFOKFailed
	}

	if wouldCross {
		return pme.executeCrossingLimit(ctx, ord, depth, ob)
	}

	if ord.TimeInForce == TimeInForceIOC || ord.TimeInForce == TimeInForceFOK {
		ord.Status = OrderStatusCancelled
		ord.UpdatedAt = time.Now()

		return ord, nil
	}

	pme.registerInQueue(ord, ord.Quantity-ord.FilledQty, depth)

	return ord, nil
}

func (pme *PaperMatchingEngine) executeCrossingLimit(ctx context.Context, ord *Order, depth *Depth, ob *OrderBook) (*Order, error) {
	vwap, filledQty, remainingQty, err := ob.WalkMarketOrder(ord.Side, ord.Quantity)
	if err != nil || filledQty == 0 {
		if ord.TimeInForce == TimeInForceIOC || ord.TimeInForce == TimeInForceFOK {
			ord.Status = OrderStatusCancelled
			ord.UpdatedAt = time.Now()

			return ord, nil
		}
		pme.registerInQueue(ord, ord.Quantity-ord.FilledQty, depth)

		return ord, nil
	}

	_, takerRate := pme.feeRatesFor(ctx, ord.UserID)
	feeAmount := filledQty * vwap * takerRate
	isFull := remainingQty <= 1e-9

	ord.FilledQty = filledQty
	ord.AvgFillPrice = vwap
	ord.Fee += feeAmount
	ord.Notional += filledQty * vwap
	if isFull {
		ord.Status = OrderStatusFilled
	} else {
		ord.Status = OrderStatusPartiallyFilled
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
		FeeRate:   takerRate,
		FeeType:   FeeTypeTaker,
		Timestamp: time.Now(),
	})

	if isFull || ord.TimeInForce == TimeInForceIOC || ord.TimeInForce == TimeInForceFOK {
		if !isFull && ord.TimeInForce == TimeInForceIOC {
			ord.Status = OrderStatusCancelled
			ord.UpdatedAt = time.Now()
		}

		return ord, nil
	}

	pme.registerInQueue(ord, remainingQty, depth)

	return ord, nil
}

func (pme *PaperMatchingEngine) registerInQueue(ord *Order, qty float64, depth *Depth) {
	depthAhead := calculateDepthAhead(ord, depth)

	pme.queueTracker.RegisterOrder(ord.ID, ord.Symbol, ord.Side, ord.Price, qty, depthAhead)

	pme.mu.Lock()
	if ord.Status != OrderStatusPartiallyFilled {
		ord.Status = OrderStatusNew
	}
	ord.UpdatedAt = time.Now()
	pme.orders[ord.ID] = ord
	pme.mu.Unlock()
}

func calculateDepthAhead(ord *Order, depth *Depth) float64 {
	if depth == nil {
		return 0.0
	}

	levels := depth.Asks
	if ord.Side == SideBuy {
		levels = depth.Bids
	}

	for _, lvl := range levels {
		if math.Abs(lvl.Price-ord.Price) < 1e-8 {
			return lvl.Quantity
		}
	}

	return 0.0
}

func (pme *PaperMatchingEngine) wouldCrossOrderBook(ord *Order, ob *OrderBook) bool {
	if ob == nil {
		return false
	}
	bestBid, bestAsk := ob.BestBidAsk()

	if ord.Side == SideBuy {
		return bestAsk > 0 && ord.Price >= bestAsk
	}

	return bestBid > 0 && ord.Price <= bestBid
}

func (pme *PaperMatchingEngine) canFulfillFOK(ord *Order, ob *OrderBook) bool {
	if ob == nil {
		return false
	}
	levels := ob.Asks()
	if ord.Side == SideSell {
		levels = ob.Bids()
	}

	availableQty := 0.0
	for _, lvl := range levels {
		if ord.Side == SideBuy && lvl.Price > ord.Price {
			break
		}
		if ord.Side == SideSell && lvl.Price < ord.Price {
			break
		}
		availableQty += lvl.Quantity
		if availableQty >= ord.Quantity {
			return true
		}
	}

	return false
}

// enforceReduceOnly rejects a reduce-only order with no position to
// reduce and one on the wrong side of its position, and clamps an
// oversized reduce-only order to the position size (documented, not
// rejected: the host asked to close, and closing less is safe).
func (pme *PaperMatchingEngine) enforceReduceOnly(ord *Order) error {
	pme.mu.Lock()
	defer pme.mu.Unlock()

	key := ord.UserID + ":" + normalizeSymbol(ord.Symbol)
	pos, exists := pme.positions[key]
	if !exists || pos.Quantity <= 0 {
		return ErrPositionNotFound
	}

	// ReduceOnly must be in opposite side of position
	if (pos.Side == PositionSideLong && ord.Side != SideSell) ||
		(pos.Side == PositionSideShort && ord.Side != SideBuy) {
		return ErrReduceOnlyWrongSide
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
}

// Close marks the engine closed, cancels its context, closes the latency buffer, and waits for in-flight work; a second call returns nil immediately.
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

	return nil
}
