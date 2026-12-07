package tradewind

import (
	"context"
	"math"
)

// Exchange is the live-trading port: the interface a host implements to
// run real orders against a venue. The library ships no live adapter and
// never calls a network: the host implements Exchange with its own venue
// client and its own API keys, and decides when a live order goes out.
// The simulated adapter implements Exchange against the paper engine,
// so one code path serves paper and live: write logic against Exchange
// and swap the implementation.
//
// What is not in this interface, and why:
//
//   - Market data. The host streams Trade and Depth events through the
//     feed subpackage and applies them to the engine with
//     SimulatedAdapter.ApplyDepth, or watches prices through
//     PriceWatcher.
//   - Connection lifecycle. The host connects, disconnects and
//     health-checks its own adapter; the library never does.
//   - Positions. Paper positions live in the PositionService; a live
//     host reads its own adapter's positions and syncs them there.
//   - Symbol rules. Precision and limits come from the host through
//     Settings and PrecisionValidator, not from the venue.
//
// CancelOrder and GetOrderStatus take only the order ID: a live adapter
// resolves the symbol from its own order records, because venues key
// cancels and status lookups by symbol and order ID. Balances takes a
// userID because the library is multi-user; a live adapter ignores it,
// its API keys belong to one account.
type Exchange interface {
	// Name identifies the venue, for example "binance".
	Name() string

	// PlaceOrder places an order on the venue and returns it with the
	// venue's state: ID, status, filled quantity and average fill price.
	PlaceOrder(ctx context.Context, order *Order) (*Order, error)

	CancelOrder(ctx context.Context, orderID string) (*Order, error)

	GetOrderStatus(ctx context.Context, orderID string) (*Order, error)

	// Balances returns one entry per asset the account holds.
	Balances(ctx context.Context, userID string) ([]Balance, error)
}

// Balance records one asset held on an exchange account, split into the amount free to trade (Available) and the amount held by the venue (Frozen), with Total equal to their sum.
type Balance struct {
	Asset     string
	Available float64
	// Frozen is the balance held by the venue and not free to trade.
	Frozen float64
	// Total is Available plus Frozen.
	Total float64
}

var _ Exchange = (*SimulatedAdapter)(nil)

// Name returns "paper", the TradingModePaper constant, so the adapter identifies itself as the paper venue wherever an Exchange is listed by name.
func (g *SimulatedAdapter) Name() string {
	return TradingModePaper
}

// Balances returns the paper wallet for a user: a single USDT balance.
// Available is the initial funds minus the notional committed to open
// positions and open orders, floored at zero, so it never goes negative
// when committed exceeds initial funds (for example after InitialFunds
// is lowered with positions still open); Frozen is that committed
// notional; Total is the initial funds, so when the floor applies Total
// is less than Available plus Frozen. The wallet is USDT-only because
// the traded pairs are USDT pairs; a configurable quote asset is a
// later feature. A store error is returned instead of a balance
// computed from incomplete data.
func (g *SimulatedAdapter) Balances(ctx context.Context, userID string) ([]Balance, error) {
	initial, err := g.initialFunds(ctx, userID)
	if err != nil {
		return nil, err
	}
	committed, err := g.committedFunds(ctx, userID, g.bookPrice)
	if err != nil {
		return nil, err
	}
	return []Balance{{
		Asset:     "USDT",
		Available: math.Max(0, initial-committed),
		Frozen:    committed,
		Total:     initial,
	}}, nil
}

// bookPrice returns the reference price for an open order with no price
// set: the best ask for a buy, the best bid for a sell, 0 when the book
// has no price.
func (g *SimulatedAdapter) bookPrice(o *Order) float64 {
	if g.paperEngine == nil {
		return 0
	}
	bid, ask := g.paperEngine.BestBidAsk(o.Symbol)
	if o.Side == SideBuy {
		return ask
	}
	return bid
}
