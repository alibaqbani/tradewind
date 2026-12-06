// Package papertrade is a paper (simulated) trading library extracted from
// the Nonstop trading platform.
//
// PAPER ONLY: this library never places a real order on any exchange. It
// simulates order matching against a local order book, applies latency,
// market impact, fees and margin rules, and tracks positions in memory.
// There is no live order code in this library: no exchange API keys, no
// order execution against Binance, CoinEx or any other venue, and no
// strategy or signal code. Strategies and signals stay in the host
// application; this library is order-based only.
//
// Layout: the implementation lives in five focused subpackages, and this
// root package re-exports the full v1 API so existing code keeps working
// unchanged:
//
//   - types: shared types, interfaces, in-memory stores, settings,
//     limits, market data types, errors and the Logger interface.
//   - engine: the paper matching engine (order book, queue tracking,
//     latency, market impact, margin, precision).
//   - positions: position management (open/close/partial close,
//     stop-loss and take-profit, PnL tracking).
//   - risk: risk controls (circuit breaker, kill switch, throttling,
//     correlation caps, shadow recovery) and the DefaultSizer.
//   - execution: the simulated adapter and the risk enforcer that wire
//     the engine, positions and risk together.
//
// Importing a subpackage directly is supported; the root package is a
// facade over them, not a second implementation.
//
// State is in memory by default. A restart loses the live order book and
// open orders; positions survive only if the caller persists them through
// the PositionStore interface.
package papertrade
