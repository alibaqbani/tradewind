// Package papertrade is a paper (simulated) trading library extracted from
// the Nonstop trading platform.
//
// PAPER ONLY: this library never places a real order on any exchange. It
// simulates order matching against a local order book, applies latency,
// market impact, fees and margin rules, and tracks positions in memory.
// There is no live order code in this package: no exchange API keys, no
// order execution against Binance, CoinEx or any other venue, and no
// strategy or signal code. Strategies and signals stay in the host
// application; this library is order-based only.
//
// State is in memory by default. A restart loses the live order book and
// open orders; positions survive only if the caller persists them through
// the PositionStore interface.
package papertrade
