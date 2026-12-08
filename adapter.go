package tradewind

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
)

var (
	// ErrTradingHalted is returned when an order is placed while
	// trading is halted.
	ErrTradingHalted = errors.New("trading halted")
)

// Option is a functional option passed to NewSimulatedAdapter, for example WithPaperEngine to supply a custom matching engine or WithOrderStore to persist orders; without an order store the adapter still fills and cancels but cannot find orders afterwards.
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

// NewSimulatedAdapter returns an error (not a nil-wired adapter)
// when posService or riskManager is nil; bus and settingsStore are
// optional and may be nil. When settingsStore is set it is wired into
// the engine too, so fill fees resolve from the same settings the
// positions manager uses.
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

	// The engine resolves fill fees from the same settings store the
	// positions manager uses, so a host that customises fee rates gets
	// one fee table everywhere; without a settings store the engine
	// keeps its configured rates.
	if adapter.settingsStore != nil {
		adapter.paperEngine.SetSettingsStore(adapter.settingsStore)
	}

	adapter.paperEngine.OnFill(adapter.handleFillEvent)

	return adapter, nil
}

// SetOrderStore replaces the adapter's order store under lock without touching the bus or position service; a nil store is accepted and stored as-is.
func (g *SimulatedAdapter) SetOrderStore(store OrderStore) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.orderStore = store
}

// PaperEngine returns the matching engine the adapter routes orders through, created by NewSimulatedAdapter when none was supplied, for direct depth and book access.
func (g *SimulatedAdapter) PaperEngine() *PaperMatchingEngine {
	return g.paperEngine
}

// ApplyDepth forwards the depth snapshot to the paper engine's order book, and returns ErrNoPaperEngine when the adapter has no engine instead of silently dropping the snapshot.
func (g *SimulatedAdapter) ApplyDepth(depth *Depth) error {
	if g.paperEngine == nil {
		return ErrNoPaperEngine
	}

	return g.paperEngine.ApplyDepth(depth)
}

func (g *SimulatedAdapter) getStores() (OrderStore, Bus) {
	g.mu.RLock()
	defer g.mu.RUnlock()

	return g.orderStore, g.bus
}

// PlaceOrder checks the order against the kill switch first and then
// the user's paper funds, saves and publishes it, then hands it to the
// engine; market and limit orders alike enter the latency buffer and
// fill asynchronously, so a nil error means the order was accepted, not
// matched: wait for the fill via GetOrderStatus. A stop order rests
// unfilled until a depth update crosses its stop price, then executes
// as a market order; a stop whose price the current book already
// crossed executes at once. A market order that cannot fill (no depth,
// no crossing liquidity) stays NEW and never fills instead of failing
// synchronously. The order is prepared (its ID assigned) before either
// check, so a rejection event always carries the order ID. A nil order
// returns ErrOrderNil.
func (g *SimulatedAdapter) PlaceOrder(ctx context.Context, order *Order) (*Order, error) {
	if order == nil {
		return nil, ErrOrderNil
	}

	now := time.Now().UTC()
	newOrder := g.prepareOrder(order, now)
	if err := g.checkTradingHalted(ctx, &newOrder, now); err != nil {
		return nil, err
	}

	if err := g.checkSufficientFunds(ctx, &newOrder); err != nil {
		return nil, err
	}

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
// reference price is available (refPrice <= 0) the check fails with
// ErrNoReferencePrice: an order whose price cannot be determined never
// passes. A store error while loading settings or committed funds fails
// the check too. Reduce-only orders are exempt: they close exposure instead of
// adding to it.
func (g *SimulatedAdapter) checkSufficientFunds(ctx context.Context, order *Order) error {
	if order.ReduceOnly {
		return nil
	}

	refPrice := order.Price
	if refPrice <= 0 {
		if g.paperEngine == nil {
			return ErrNoReferencePrice
		}
		bid, ask := g.paperEngine.BestBidAsk(order.Symbol)
		if order.Side == SideBuy {
			refPrice = ask
		} else {
			refPrice = bid
		}
	}
	if refPrice <= 0 {
		return ErrNoReferencePrice
	}

	notional := order.Quantity * refPrice

	initialFunds, err := g.initialFunds(ctx, order.UserID)
	if err != nil {
		return err
	}
	committed, err := g.committedFunds(ctx, order.UserID, g.bookPrice)
	if err != nil {
		return err
	}

	if committed+notional > initialFunds {
		return ErrInsufficientFunds
	}

	return nil
}

// initialFunds returns the user's paper-trading funds:
// Settings.InitialFunds when the settings store knows the user,
// DefaultInitialFunds otherwise. A settings-store error other than
// ErrNotFound is returned instead of a balance computed from the
// default funds.
func (g *SimulatedAdapter) initialFunds(ctx context.Context, userID string) (float64, error) {
	if g.settingsStore != nil {
		set, err := g.settingsStore.GetSettings(ctx, userID)
		if err != nil && !errors.Is(err, ErrNotFound) {
			return 0, fmt.Errorf("failed to load settings for funds check: %w", err)
		}
		if err == nil && set != nil {
			return set.InitialFunds, nil
		}
	}
	return DefaultInitialFunds, nil
}

// committedFunds returns the notional already committed to the user's open
// positions and open orders. resolvePrice supplies a reference price for
// an open order with no price set; an order whose price still resolves
// to 0 or below is skipped, it cannot be priced. A store error is
// returned instead of a committed total computed from incomplete data.
func (g *SimulatedAdapter) committedFunds(ctx context.Context, userID string, resolvePrice func(*Order) float64) (float64, error) {
	committed := 0.0
	positions, err := g.posService.ListOpen(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("failed to list open positions for funds check: %w", err)
	}
	for _, p := range positions {
		n := p.Notional
		if n == 0 && p.EntryPrice > 0 {
			n = p.EntryPrice * p.Quantity
		}
		committed += n
	}

	store, _ := g.getStores()
	if store != nil {
		orders, err := store.ListOpenOrders(ctx, userID)
		if err != nil {
			return 0, fmt.Errorf("failed to list open orders for funds check: %w", err)
		}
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

	return committed, nil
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
	// Market orders go through the same latency buffer as limit
	// orders, so they fill asynchronously after the configured delay
	// instead of instantly. A nil error means accepted, not matched.
	resOrder, err := g.paperEngine.PlaceOrder(ctx, newOrder)
	if err != nil {
		g.rejectOrder(ctx, newOrder)

		return nil, err
	}

	return resOrder, nil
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

// FetchPositions returns the user's open positions from the position service; closed positions are never included.
func (g *SimulatedAdapter) FetchPositions(ctx context.Context, userID string) ([]*Position, error) {
	return g.posService.ListOpen(ctx, userID)
}

// CancelOrder cancels the order in the engine first, then marks it cancelled in the store and publishes a cancellation event, returning a synthetic order carrying only the ID, cancelled status, and timestamp;
// store and bus errors are ignored.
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
// store it returns ErrOrderNotFound: an unknown ID is never reported
// as FILLED.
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

	return nil, ErrOrderNotFound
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
		Fee:          event.Fee,
		Notional:     event.FillQty * event.Price,
		Status:       status,
		UpdatedAt:    event.Timestamp,
	}

	if store != nil {
		if existing, err := store.GetOrder(ctx, event.UserID, event.OrderID); err == nil && existing != nil {
			// A market order does not rest on the book: a partial fill
			// cancels the remainder, so the stored order ends
			// cancelled, not partially filled. An IOC/FOK limit order
			// is the same, and so is a triggered stop order, which
			// executes as a market order: the engine cancels its
			// remainder, so the store must agree instead of keeping
			// PARTIALLY_FILLED.
			if !event.IsFull && (existing.Type == OrderTypeMarket || existing.Type == OrderTypeStop ||
				existing.TimeInForce == TimeInForceIOC || existing.TimeInForce == TimeInForceFOK) {
				status = OrderStatusCancelled
			}
			order = existing
			order.FilledQty = event.FilledQty
			order.AvgFillPrice = event.Price
			order.Fee += event.Fee
			order.Notional += event.FillQty * event.Price
			order.Status = status
			order.UpdatedAt = event.Timestamp
		}
		_ = store.SaveOrder(ctx, event.UserID, order)
	}

	if b != nil {
		_ = b.PublishOrderEvent(ctx, order, eventType)
	}
}
