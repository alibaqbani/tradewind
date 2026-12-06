package backtest

import (
	"context"

	"github.com/alibaqbani/tradewind"
)

// ActionKind is what a strategy asks the harness to do on a candle.
type ActionKind string

// The four actions a strategy can return.
const (
	// ActionNone holds: do nothing on this candle.
	ActionNone ActionKind = "NONE"
	// ActionOpenLong opens a long position.
	ActionOpenLong ActionKind = "OPEN_LONG"
	// ActionOpenShort opens a short position.
	ActionOpenShort ActionKind = "OPEN_SHORT"
	// ActionClose closes the open position, if any.
	ActionClose ActionKind = "CLOSE"
)

// Action is one decision from a strategy. Quantity is the order size in
// base units; 0 means use Config.DefaultQuantity, and 0 there means the
// action is skipped. StopLoss and TakeProfit are the bracket prices
// for the position the action opens (0 means no bracket); they must sit
// on the correct side of the entry price or the replay fails.
type Action struct {
	Kind       ActionKind
	Quantity   float64
	StopLoss   float64
	TakeProfit float64
}

// State is what a strategy sees on each candle. Candles holds every
// candle up to and including Current, in time order; the strategy must
// not modify it. Position is the open position, or nil when flat; it is
// a snapshot, treat it as read-only. Equity is the current equity
// (initial funds plus realised and unrealised P&L, net of fees).
// InitialFunds is the paper funds the replay started with.
type State struct {
	Exchange     string
	Symbol       string
	Candles      []Candle
	Current      Candle
	Position     *tradewind.Position
	InitialFunds float64
	Equity       float64
}

// Strategy is the host's decision logic. OnCandle is called once per
// candle, in time order, and returns the action for that candle. An
// error fails the replay. The strategy decides; the harness executes.
type Strategy interface {
	OnCandle(ctx context.Context, state State) (Action, error)
}
