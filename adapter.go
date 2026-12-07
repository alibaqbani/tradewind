package tradewind

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrTradingHalted is returned when an order is placed while
	// trading is halted.
	ErrTradingHalted = errors.New("trading halted")
)

// Option defines a functional option for configuring SimulatedAdapter.
type Option func(*SimulatedAdapter)

// WithPaperEngine supplies a custom PaperMatchingEngine instance.
func WithPaperEngine(pe *PaperMatchingEngine) Option {
	return func(g *SimulatedAdapter) {
		g.paperEngine = pe
	}
}

// WithPaperEngineConfig supplies a PaperEngineConfig to build a
// PaperMatchingEngine instance.
func WithPaperEngineConfig(cfg *PaperEngineConfig) Option {
	return func(g *SimulatedAdapter) {
		g.paperConfig = cfg
	}
}

// WithOrderStore supplies the order store. Without one the adapter
// still fills and cancels orders, but it persists none of them: GetOrder
// and GetOrderStatus cannot find them afterwards. Prefer passing the
// store here over calling SetOrderStore after construction.
func WithOrderStore(store OrderStore) Option {
	return func(g *SimulatedAdapter) {
		g.orderStore = store
	}
}

// SimulatedAdapter implements a high-fidelity simulated execution
// environment using PaperMatchingEngine. It is paper-only: it never
// places a real order on any exchange. It is safe for concurrent use.
// The zero value is not usable; use NewSimulatedAdapter.
type SimulatedAdapter struct {
	mu            sync.RWMutex
	posService    PositionService
	riskManager   *Risk
	settingsStore SettingsStore
	orderStore    OrderStore
	bus           Bus
	paperEngine   *PaperMatchingEngine
	paperConfig   *PaperEngineConfig
	ownsEngine    bool
}

// NewSimulatedAdapter creates a new SimulatedAdapter. It returns an
// error (not a nil-wired adapter) when posService or riskManager is
// nil; bus and settingsStore are optional and may be nil.
//
//nolint:contextcheck // paperEngine is long-lived and initialized with background context if nil
func NewSimulatedAdapter(
	ctx context.Context,
	posService PositionService,
	riskManager *Risk,
	bus Bus,
	settingsStore SettingsStore,
	opts ...Option,
) (*SimulatedAdapter, error) {
	if posService == nil {
		return nil, errors.New("simulated adapter: posService is nil; pass a non-nil PositionService to NewSimulatedAdapter")
	}
	if riskManager == nil {
		return nil, errors.New("simulated adapter: riskManager is nil; pass a non-nil *Risk to NewSimulatedAdapter")
	}

	adapter := &SimulatedAdapter{
		posService:    posService,
		riskManager:   riskManager,
		settingsStore: settingsStore,
		orderStore:    nil,
		bus:           bus,
	}

	for _, opt := range opts {
		opt(adapter)
	}

	if adapter.paperEngine == nil {
		if ctx == nil {
			ctx = context.Background()
		}
		adapter.paperEngine = NewPaperMatchingEngine(ctx, adapter.paperConfig)
		adapter.ownsEngine = true
	}

	adapter.paperEngine.OnFill(adapter.handleFillEvent)

	return adapter, nil
}

// SetOrderStore sets the order store implementation.
func (g *SimulatedAdapter) SetOrderStore(store OrderStore) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.orderStore = store
}

// PaperEngine returns the underlying PaperMatchingEngine instance.
func (g *SimulatedAdapter) PaperEngine() *PaperMatchingEngine {
	return g.paperEngine
}

// ApplyDepth ingests normalized order book depth into the paper-trading engine.
func (g *SimulatedAdapter) ApplyDepth(depth *Depth) error {
	if g.paperEngine == nil {
		return nil
	}

	return g.paperEngine.ApplyDepth(depth)
}

func (g *SimulatedAdapter) getStores() (OrderStore, Bus) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	return g.orderStore, g.bus
}

func (g *SimulatedAdapter) calculateFillPrice(ctx context.Context, userID string, basePrice float64, direction string) float64 {
	slippage := 0.001
	if g.settingsStore != nil {
		set, err := g.settingsStore.GetSettings(ctx, userID)
		if err == nil && set != nil {
			slippage = set.Slippage
		}
	}

	if slippage > 0 {
		if strings.EqualFold(direction, "SHORT") {
			return basePrice * (1 - slippage)
		}

		return basePrice * (1 + slippage)
	}

	return basePrice
}

// PlaceOrder delegates placing an order to PaperMatchingEngine.
func (g *SimulatedAdapter) PlaceOrder(ctx context.Context, order *Order) (*Order, error) {
	if order == nil {
		return nil, ErrOrderNil
	}

	if err := g.checkSufficientFunds(ctx, order); err != nil {
		return nil, err
	}

	now := time.Now().UTC()
	if err := g.checkTradingHalted(ctx, order, now); err != nil {
		return nil, err
	}

	newOrder := g.prepareOrder(order, now)
	g.saveAndPublishNewOrder(ctx, &newOrder)

	if newOrder.Type == OrderTypeMarket {
		return g.executeMarketOrder(ctx, &newOrder)
	}

	return g.placeLimitOrder(ctx, &newOrder)
}

// checkSufficientFunds rejects an order whose notional, added to the
// notional already committed to the user's open positions and open
// orders, would exceed the user's initial paper-trading funds. It is a check
// only: no ledger is kept and no funds are reserved.
//
// The reference price is the order price when set, otherwise the best
// bid/ask from the engine (ask for BUY, bid for SELL). When no
// reference price is available (refPrice <= 0) the check is skipped.
// Reduce-only orders are exempt: they close exposure instead of
// adding to it.
func (g *SimulatedAdapter) checkSufficientFunds(ctx context.Context, order *Order) error {
	if order.ReduceOnly {
		return nil
	}

	refPrice := order.Price
	if refPrice <= 0 {
		if g.paperEngine == nil {
			return nil
		}
		bid, ask := g.paperEngine.BestBidAsk(order.Symbol)
		if order.Side == SideBuy {
			refPrice = ask
		} else {
			refPrice = bid
		}
	}
	if refPrice <= 0 {
		return nil
	}

	notional := order.Quantity * refPrice

	initialFunds := g.initialFunds(ctx, order.UserID)
	committed := g.committedFunds(ctx, order.UserID, func(*Order) float64 { return refPrice })

	if committed+notional > initialFunds {
		return ErrInsufficientFunds
	}

	return nil
}

// initialFunds returns the user's paper-trading funds:
// Settings.InitialFunds when the settings store knows the user,
// DefaultInitialFunds otherwise.
func (g *SimulatedAdapter) initialFunds(ctx context.Context, userID string) float64 {
	initialFunds := DefaultInitialFunds
	if g.settingsStore != nil {
		if set, err := g.settingsStore.GetSettings(ctx, userID); err == nil && set != nil {
			initialFunds = set.InitialFunds
		}
	}
	return initialFunds
}

// committedFunds returns the notional already committed to the user's open
// positions and open orders. resolvePrice supplies a reference price for
// an open order with no price set; an order whose price still resolves
// to 0 or below is skipped, it cannot be priced.
func (g *SimulatedAdapter) committedFunds(ctx context.Context, userID string, resolvePrice func(*Order) float64) float64 {
	committed := 0.0
	positions, err := g.posService.ListOpen(ctx, userID)
	if err == nil {
		for _, p := range positions {
			n := p.Notional
			if n == 0 && p.EntryPrice > 0 {
				n = p.EntryPrice * p.Quantity
			}
			committed += n
		}
	}

	store, _ := g.getStores()
	if store != nil {
		orders, err := store.ListOpenOrders(ctx, userID)
		if err == nil {
			for _, o := range orders {
				remaining := o.Quantity - o.FilledQty
				if remaining <= 0 {
					continue
				}
				price := o.Price
				if price <= 0 {
					price = resolvePrice(o)
				}
				if price <= 0 {
					continue
				}
				committed += remaining * price
			}
		}
	}

	return committed
}

func (g *SimulatedAdapter) checkTradingHalted(ctx context.Context, order *Order, now time.Time) error {
	if g.riskManager == nil || order.ReduceOnly {
		return nil
	}

	halted, reason := g.riskManager.IsHalted()
	if !halted {
		return nil
	}

	_, b := g.getStores()
	if b != nil {
		rejectedOrder := *order
		rejectedOrder.Status = OrderStatusRejected
		rejectedOrder.CreatedAt = now
		rejectedOrder.UpdatedAt = now
		_ = b.PublishOrderEvent(ctx, &rejectedOrder, OrderEventTypeRejected)
	}

	return fmt.Errorf("%w: %s", ErrTradingHalted, reason)
}

func (g *SimulatedAdapter) prepareOrder(order *Order, now time.Time) Order {
	newOrder := *order
	if newOrder.ID == "" {
		newOrder.ID = "paper-" + uuid.New().String()
	}
	if newOrder.Status == "" {
		newOrder.Status = OrderStatusNew
	}
	newOrder.CreatedAt = now
	newOrder.UpdatedAt = now

	return newOrder
}

func (g *SimulatedAdapter) saveAndPublishNewOrder(ctx context.Context, order *Order) {
	store, b := g.getStores()
	if store != nil {
		_ = store.SaveOrder(ctx, order.UserID, order)
	}
	if b != nil {
		_ = b.PublishOrderEvent(ctx, order, OrderEventTypePlaced)
	}
}

func (g *SimulatedAdapter) executeMarketOrder(ctx context.Context, newOrder *Order) (*Order, error) {
	resOrder, err := g.paperEngine.ExecuteOrderDirect(ctx, newOrder)
	if err != nil {
		return g.handleMarketOrderError(ctx, newOrder, err)
	}

	return resOrder, nil
}

func (g *SimulatedAdapter) handleMarketOrderError(ctx context.Context, newOrder *Order, err error) (*Order, error) {
	if errors.Is(err, ErrInsufficientLiquidity) && newOrder.Price > 0 {
		return g.executeFallbackMarketFill(ctx, newOrder)
	}

	g.rejectOrder(ctx, newOrder)

	return nil, err
}

func (g *SimulatedAdapter) executeFallbackMarketFill(ctx context.Context, newOrder *Order) (*Order, error) {
	dir := "LONG"
	if newOrder.Side == SideSell {
		dir = "SHORT"
	}

	fillPrice := g.calculateFillPrice(ctx, newOrder.UserID, newOrder.Price, dir)
	filledOrder := *newOrder
	filledOrder.Status = OrderStatusFilled
	filledOrder.FilledQty = newOrder.Quantity
	filledOrder.AvgFillPrice = fillPrice
	filledOrder.UpdatedAt = time.Now().UTC()

	store, b := g.getStores()
	if store != nil {
		_ = store.SaveOrder(ctx, filledOrder.UserID, &filledOrder)
	}
	if b != nil {
		_ = b.PublishOrderEvent(ctx, &filledOrder, OrderEventTypeFilled)
	}

	return &filledOrder, nil
}

func (g *SimulatedAdapter) placeLimitOrder(ctx context.Context, newOrder *Order) (*Order, error) {
	resOrder, err := g.paperEngine.PlaceOrder(ctx, newOrder)
	if err != nil {
		g.rejectOrder(ctx, newOrder)

		return nil, err
	}

	return resOrder, nil
}

func (g *SimulatedAdapter) rejectOrder(ctx context.Context, newOrder *Order) {
	store, b := g.getStores()
	rejectedOrder := *newOrder
	rejectedOrder.Status = OrderStatusRejected

	if store != nil {
		_ = store.SaveOrder(ctx, rejectedOrder.UserID, &rejectedOrder)
	}
	if b != nil {
		_ = b.PublishOrderEvent(ctx, &rejectedOrder, OrderEventTypeRejected)
	}
}

// FetchPositions returns all open positions for a user.
func (g *SimulatedAdapter) FetchPositions(ctx context.Context, userID string) ([]*Position, error) {
	return g.posService.ListOpen(ctx, userID)
}

// CancelOrder delegates order cancellation to PaperMatchingEngine.
func (g *SimulatedAdapter) CancelOrder(ctx context.Context, orderID string) (*Order, error) {
	err := g.paperEngine.CancelOrder(ctx, orderID)
	if err != nil {
		return nil, err
	}

	g.mu.RLock()
	store := g.orderStore
	b := g.bus
	g.mu.RUnlock()

	if store != nil {
		_ = store.CancelOrder(ctx, "", orderID)
	}
	canceledOrder := &Order{
		ID:        orderID,
		Status:    OrderStatusCancelled,
		UpdatedAt: time.Now().UTC(),
	}
	if b != nil {
		_ = b.PublishOrderEvent(ctx, canceledOrder, OrderEventTypeCancelled)
	}

	return canceledOrder, nil
}

// GetOrderStatus retrieves order status. When the order is not in the
// store it falls back to reporting it FILLED, as before.
func (g *SimulatedAdapter) GetOrderStatus(ctx context.Context, orderID string) (*Order, error) {
	g.mu.RLock()
	store := g.orderStore
	g.mu.RUnlock()

	if store != nil {
		ord, err := store.GetOrder(ctx, "", orderID)
		if err == nil && ord != nil {
			return ord, nil
		}
	}

	return &Order{
		ID:     orderID,
		Status: OrderStatusFilled,
	}, nil
}

// Execute is a convenience wrapper for PlaceOrder.
func (g *SimulatedAdapter) Execute(ctx context.Context, order *Order) (*Order, error) {
	return g.PlaceOrder(ctx, order)
}

// Close gracefully closes the underlying PaperMatchingEngine if owned.
func (g *SimulatedAdapter) Close() error {
	if g.ownsEngine && g.paperEngine != nil {
		return g.paperEngine.Close()
	}

	return nil
}

func (g *SimulatedAdapter) handleFillEvent(event *EngineFillEvent) {
	if event == nil {
		return
	}
	ctx := context.Background()

	g.mu.RLock()
	store := g.orderStore
	b := g.bus
	g.mu.RUnlock()

	status := OrderStatusPartiallyFilled
	eventType := "UPDATED"
	if event.IsFull {
		status = OrderStatusFilled
		eventType = OrderEventTypeFilled
	}

	order := &Order{
		ID:           event.OrderID,
		UserID:       event.UserID,
		Symbol:       event.Symbol,
		Side:         event.Side,
		Quantity:     event.TotalQty,
		FilledQty:    event.FilledQty,
		AvgFillPrice: event.Price,
		Status:       status,
		UpdatedAt:    event.Timestamp,
	}

	if store != nil {
		if existing, err := store.GetOrder(ctx, event.UserID, event.OrderID); err == nil && existing != nil {
			order = existing
			order.FilledQty = event.FilledQty
			order.AvgFillPrice = event.Price
			order.Status = status
			order.UpdatedAt = event.Timestamp
		}
		_ = store.SaveOrder(ctx, event.UserID, order)
	}

	if b != nil {
		_ = b.PublishOrderEvent(ctx, order, eventType)
	}
}
