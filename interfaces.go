package tradewind

import (
	"context"
	"time"
)

// Bus publishes order and position events to the host application.
type Bus interface {
	PublishOrderEvent(ctx context.Context, order *Order, eventType string) error
	PublishPositionEvent(ctx context.Context, pos *Position, eventType string) error
}

// EventPublisher publishes risk and system-status events to the host.
type EventPublisher interface {
	PublishSystemStatus(ctx context.Context, event *SystemStatusEvent) error
	PublishRiskEvent(ctx context.Context, event *RiskEvent) error
	PublishPositionCloseRequest(ctx context.Context, req *PositionCloseRequest) error
}

// OpenPositionParams describes a new position to open, order-based.
// There is no setup-based entry point in the library.
type OpenPositionParams struct {
	UserID       string
	Exchange     string
	Symbol       string
	Side         PositionSide
	EntryPrice   float64
	Quantity     float64
	Notional     float64
	StopLoss     float64
	TakeProfit   float64
	OrderType    string  // OrderTypeLimitPassive or OrderTypeMarketableLimit
	ContextPrice float64 // 0 skips the price-sanity check
}

// PositionService is the interface the simulated adapter uses to manage
// positions. It is implemented by *Positions.
type PositionService interface {
	ListOpen(ctx context.Context, userID string) ([]*Position, error)
	ListOpenBySymbol(ctx context.Context, userID, symbol string) ([]*Position, error)
	List(ctx context.Context, userID string) ([]*Position, error)
	Get(ctx context.Context, userID, id string) (*Position, error)
	OpenPosition(ctx context.Context, params OpenPositionParams) (*Position, error)
	ClosePosition(ctx context.Context, userID, id string, price float64, reason string) (*Position, error)
	ClosePartialPosition(ctx context.Context, userID, id string, price, qty float64, reason string) (*Position, error)
	UpdateStopLoss(ctx context.Context, userID, id string, newStop float64, reason string) (*Position, error)
	UpdatePrice(ctx context.Context, symbol string, price float64) error
	UpdatePosition(ctx context.Context, p *Position) error
}

// ExecutionAdapter executes paper-trading orders against the simulated engine.
type ExecutionAdapter interface {
	PlaceOrder(ctx context.Context, order *Order) (*Order, error)
	CancelOrder(ctx context.Context, orderID string) (*Order, error)
	GetOrderStatus(ctx context.Context, orderID string) (*Order, error)
	Execute(ctx context.Context, order *Order) (*Order, error)
	FetchPositions(ctx context.Context, userID string) ([]*Position, error)
}

// ExecutionService is an ExecutionAdapter that can receive settings
// updates.
type ExecutionService interface {
	ExecutionAdapter
	HandleSettingsUpdate(ctx context.Context, settings *Settings) error
}

// FeeProvider resolves maker/taker fee rates for a user.
type FeeProvider interface {
	GetFeeRates(ctx context.Context, userID, exchange, symbol string) (FeeRates, error)
}

// Journaler records position lifecycle entries. Implementations are
// host-provided; the library ships none.
type Journaler interface {
	LogEntry(ctx context.Context, pos *Position) error
}

// PriceWatcher subscribes to price ticks for a symbol. Implementations
// are host-provided; the library ships none.
type PriceWatcher interface {
	WatchPrice(ctx context.Context, userID, exchange, symbol string, onTick func(ctx context.Context, symbol string, price float64) error) error
}

// EnforcerPositionManager is the position surface the risk enforcer needs.
type EnforcerPositionManager interface {
	ListOpen(ctx context.Context, userID string) ([]*Position, error)
	ClosePosition(ctx context.Context, userID, id string, price float64, reason string) (*Position, error)
	UpdateStopLoss(ctx context.Context, userID, id string, newStop float64, reason string) (*Position, error)
	ClosePartialPosition(ctx context.Context, userID, id string, price, qty float64, reason string) (*Position, error)
}

// EnforcerBus subscribes to position events. The returned function
// unsubscribes; the error reports a subscription failure.
type EnforcerBus interface {
	SubscribePositionEvents(ctx context.Context, handler func(ctx context.Context, event *PositionEvent)) (func(), error)
}

// PositionStore persists positions.
type PositionStore interface {
	Save(ctx context.Context, userID string, p *Position) error
	Get(ctx context.Context, userID string, id string) (*Position, error)
	List(ctx context.Context, userID string) ([]*Position, error)
	ListOpen(ctx context.Context, userID string) ([]*Position, error)
	ListOpenBySymbol(ctx context.Context, userID, symbol string) ([]*Position, error)
	ListPositionsClosedSince(ctx context.Context, userID string, since time.Time) ([]*Position, error)
	Delete(ctx context.Context, userID string, id string) error
	// ResetPaperWallet clears all simulated trading data (positions,
	// orders, trades) for a user.
	ResetPaperWallet(ctx context.Context, userID string) error
	// WithTx executes the provided function within a transaction if the
	// store supports it.
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// OrderStore persists orders.
type OrderStore interface {
	SaveOrder(ctx context.Context, userID string, order *Order) error
	GetOrder(ctx context.Context, userID string, id string) (*Order, error)
	ListOrders(ctx context.Context, userID string) ([]*Order, error)
	ListOpenOrders(ctx context.Context, userID string) ([]*Order, error)
	CancelOrder(ctx context.Context, userID string, id string) error
	DeleteOrder(ctx context.Context, userID string, id string) error
}

// SettingsStore persists per-user settings.
type SettingsStore interface {
	GetSettings(ctx context.Context, userID string) (*Settings, error)
	SaveSettings(ctx context.Context, s *Settings) error
	ListAll(ctx context.Context) ([]*Settings, error)
	GetSettingsBySymbol(ctx context.Context, exchange, symbol string) ([]*Settings, error)
}
