package tradewind

import (
	"errors"
	"time"
)

// Side is the direction of an order: buy or sell.
type Side string

// Side values for an order: buy or sell.
const (
	SideBuy  Side = "BUY"
	SideSell Side = "SELL"
)

// PositionSide is the direction of a position: long or short.
type PositionSide string

// PositionSide values for a position: long or short.
const (
	PositionSideLong  PositionSide = "LONG"
	PositionSideShort PositionSide = "SHORT"
)

// OrderType is the type of an order. v1 supports market, limit,
// post-only and stop orders; a stop order rests until the reference
// price crosses its stop price, then executes as a market order.
type OrderType string

// Order type values.
const (
	OrderTypeMarket OrderType = "MARKET"
	OrderTypeLimit  OrderType = "LIMIT"

	// OrderTypeStop marks a stop order: it rests unfilled until the
	// reference price crosses Price, the stop price — the ask at or
	// above Price for a buy, the bid at or below Price for a sell —
	// and then executes as a market order at the book VWAP. The order
	// never enters the latency buffer before it triggers, and a
	// triggered stop executes without the configured latency delay.
	// Triggering is driven by depth updates (best bid/ask); trade
	// prints do not trigger stops. TimeInForce post-only does not
	// apply to stop orders.
	OrderTypeStop OrderType = "STOP"

	// OrderTypePostOnly marks a limit order that must not cross the
	// book; it is rejected instead of filling as a taker.
	OrderTypePostOnly OrderType = "POST_ONLY"

	// OrderTypeLimitPassive marks a limit order expected to rest in the
	// book (maker). Used for fee resolution: only this type earns the
	// maker rate; every other order type pays the taker rate.
	OrderTypeLimitPassive OrderType = "LIMIT_PASSIVE"
	// OrderTypeMarketableLimit marks a limit order expected to cross the
	// spread (taker). Used for fee resolution.
	OrderTypeMarketableLimit OrderType = "MARKETABLE_LIMIT"
)

// OrderStatus is the lifecycle state of an order.
type OrderStatus string

// Order status values.
const (
	OrderStatusNew             OrderStatus = "NEW"
	OrderStatusPartiallyFilled OrderStatus = "PARTIALLY_FILLED"
	OrderStatusFilled          OrderStatus = "FILLED"
	OrderStatusCancelled       OrderStatus = "CANCELLED"
	OrderStatusRejected        OrderStatus = "REJECTED"
)

// TimeInForce controls how long an order stays active.
type TimeInForce string

// TimeInForce values.
const (
	TimeInForceGTC      TimeInForce = "GTC"
	TimeInForceIOC      TimeInForce = "IOC"
	TimeInForceFOK      TimeInForce = "FOK"
	TimeInForcePostOnly TimeInForce = "POST_ONLY"
)

// Order is one paper-trading order, carrying its user, exchange, symbol, side, type, lifecycle status, price, quantity, filled quantity and average fill price, fee, time in force, and the reduce-only flag.
type Order struct {
	ID            string
	ClientOrderID string
	UserID        string
	Exchange      string
	Symbol        string
	Side          Side
	Type          OrderType
	Status        OrderStatus
	Price         float64
	Quantity      float64
	FilledQty     float64
	AvgFillPrice  float64
	Fee           float64
	TimeInForce   TimeInForce
	PositionID    string
	CreatedAt     time.Time
	UpdatedAt     time.Time
	ReduceOnly    bool
	ExternalID    string
	Notional      float64
}

// OrderEvent describes a lifecycle transition of an order.
type OrderEvent struct {
	Order *Order
	Type  string
}

// Order event type values.
const (
	OrderEventTypePlaced    = "PLACED"
	OrderEventTypeFilled    = "FILLED"
	OrderEventTypeCancelled = "CANCELLED"
	OrderEventTypeRejected  = "REJECTED"
)

// PositionEvent pairs a position with the lifecycle transition it just underwent, OPENED, CLOSED, or UPDATED, for subscribers of position events.
type PositionEvent struct {
	Pos  *Position
	Type string
}

// Position event type values.
const (
	EventTypeOpened  = "OPENED"
	EventTypeClosed  = "CLOSED"
	EventTypeUpdated = "UPDATED"
)

// TradingModePaper is the only trading mode this library supports.
const TradingModePaper = "paper"

// DefaultInitialFunds is the starting paper balance (USDT) when no
// settings are available.
const DefaultInitialFunds = 10000.0

// DefaultMakerFeeRate and DefaultTakerFeeRate are the single fee table
// used by the engine, the enforcer and the default settings: maker
// 0.02%, taker 0.05%.
const (
	DefaultMakerFeeRate = 0.0002
	DefaultTakerFeeRate = 0.0005
)

// FeeRates carries the maker and taker fee rates for one user on one exchange and symbol, as returned by FeeProvider.GetFeeRates.
type FeeRates struct {
	Maker float64
	Taker float64
}

var (
	// ErrOrderNotFound is returned when an order ID is not found in the store.
	ErrOrderNotFound = errors.New("order not found")

	// ErrOrderNil is returned when a nil order is passed to PlaceOrder
	// or Execute.
	ErrOrderNil = errors.New("order cannot be nil")

	// ErrInsufficientFunds is returned by PlaceOrder when the order would exceed the user's initial paper-trading funds.
	ErrInsufficientFunds = errors.New("insufficient paper funds: order notional exceeds available funds; reduce the order quantity or raise Settings.InitialFunds")

	// ErrNoReferencePrice is returned by PlaceOrder when the funds check cannot price the order: no order price is set and the book holds no price for the symbol. Feed market data first, or set the order price.
	ErrNoReferencePrice = errors.New("no reference price available for the funds check: feed market data or set the order price")
)

// Errors returned when opening, closing or updating positions.
var (
	// ErrUserIDMismatch is returned when a position or order is saved under a userID that does not match the userID recorded on the record itself.
	ErrUserIDMismatch = errors.New("userID does not match the userID on the record")

	// ErrInvalidPositionSide is returned when a position side is neither LONG nor SHORT.
	ErrInvalidPositionSide = errors.New("invalid side: must be LONG or SHORT")

	ErrPositionNil          = errors.New("position cannot be nil")
	ErrPositionClosed       = errors.New("position is already closed")
	ErrUserIDRequired       = errors.New("userID is required for reset")
	ErrInvalidStopLoss      = errors.New("new stop loss must be strictly more favorable than current stop loss")
	ErrInvalidQuantity      = errors.New("close quantity must be greater than zero")
	ErrMinNotionalUnmet     = errors.New("minimum notional requirement not met; increase quantity or price so quantity x price meets the symbol minimum notional")
	ErrPriceDeviation       = errors.New("entry price deviates excessively from market reference price")
	ErrInvalidBracketPrices = errors.New("bracket order prices violate directional bounds")
)
