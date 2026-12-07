// Package tradewind is a paper-trading library extracted from a
// production trading platform.
//
// PAPER ONLY: this library never places a real order on any exchange. It
// simulates order matching against a local order book, applies latency,
// market impact, fees and margin rules, and tracks positions in memory.
// There is no live order code in this library: no exchange API keys, no
// order execution against Binance or any other venue, and no
// strategy or signal code. Strategies and signals stay in the host
// application; this library is order-based only.
//
// Layout: one flat package, one import path. Files are named by concern:
//
//   - engine, orderbook, queue_tracker, latency, impact, margin,
//     precision: the paper-trading engine (order matching, order book,
//     queue tracking, latency, market impact, margin, precision rules).
//   - positions: position management (open/close/partial close,
//     stop-loss and take-profit, PnL tracking).
//   - risk, circuit_breaker, kill_switch, shadow, throttles,
//     default_sizer: risk controls (circuit breaker, kill switch,
//     throttling, shadow recovery) and the DefaultSizer.
//   - adapter: the simulated adapter wires the engine, positions
//     and risk together.
//   - enforcer: the risk enforcer, wired in by the host: construct
//     it with NewRiskEnforcer, feed it prices with OnPriceUpdate,
//     and run Start.
//   - exchange: the Exchange interface, the live-trading port a host
//     implements with its own venue client; the simulated adapter
//     implements it against the paper engine, so one code path serves
//     paper and live.
//   - market, position, settings, setup, sizer, types, limits,
//     interfaces, stores: shared types, interfaces, in-memory stores,
//     settings, limits, the Sizer interface, market data types, errors
//     (including the Err* sentinels) and the Logger interface.
//
// The backtest subpackage (github.com/alibaqbani/tradewind/backtest)
// replays historical candles through a host strategy against the same
// engine; see its package documentation.
//
// The feed subpackage (github.com/alibaqbani/tradewind/feed) streams
// live Trade and Depth events from the public Binance WebSocket
// streams; see its package documentation.
//
// Errors are Err* sentinel values: match them with errors.Is, never by
// comparing the message text, because messages may change. Each message
// states what went wrong and what to do about it. The common ones a new
// user meets are ErrInsufficientFunds (reduce the order quantity or
// raise Settings.InitialFunds), ErrPositionNotFound and ErrOrderNotFound
// (check the ID, or list what is open), and the feed's ErrNotConnected
// (call Connect first). The README's Troubleshooting section lists the
// rest of the frequent failures and their fixes.
//
// State is in memory by default. A restart loses the live order book and
// open orders; positions survive only if the caller persists them through
// the PositionStore interface.
package tradewind
