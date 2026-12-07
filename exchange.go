package tradewind

import (
	"context"
	"fmt"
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
// Total is the initial funds plus realised P&L net of fees; Available
// is that total minus the notional committed to open positions and open
// orders, floored at zero, so it never goes negative when committed
// exceeds the total (for example after InitialFunds is lowered with
// positions still open); Frozen is that committed notional. When the
// floor applies Total is less than Available plus Frozen. The wallet is
// USDT-only because the traded pairs are USDT pairs; a configurable
// quote asset is a later feature. A store error is returned instead of
// a balance computed from incomplete data.
func (g *SimulatedAdapter) Balances(ctx context.Context, userID string) ([]Balance, error) {
	initial, err := g.initialFunds(ctx, userID)
	if err != nil {
		return nil, err
	}
	committed, err := g.committedFunds(ctx, userID, g.bookPrice)
	if err != nil {
		return nil, err
	}
	realised, err := g.realisedPnL(ctx, userID)
	if err != nil {
		return nil, err
	}
	total := initial + realised
	return []Balance{{
		Asset:     "USDT",
		Available: math.Max(0, total-committed),
		Frozen:    committed,
		Total:     total,
	}}, nil
}

// realisedPnL returns the user's realised P&L net of fees, summed over
// every closed position. Each closed record carries only its own
// fraction's net P&L (GrossPnL minus TotalFees), so the sum is the
// trade totals without double-counting partial legs; it also equals
// gross realised P&L minus total fees. Unrealised P&L on open positions
// is not included. A store error is returned instead of a total computed
// from incomplete data.
func (g *SimulatedAdapter) realisedPnL(ctx context.Context, userID string) (float64, error) {
	all, err := g.posService.List(ctx, userID)
	if err != nil {
		return 0, fmt.Errorf("failed to list positions for realised P&L: %w", err)
	}
	total := 0.0
	for _, p := range all {
		if p.Status == PositionStatusClosed {
			total += p.RealizedPnL
		}
	}
	return total, nil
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
