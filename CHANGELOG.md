# Changelog

All notable changes to this project are documented here, following
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added

- Paper matching engine: limit and market orders, VWAP fills, queue
  position tracking, latency simulation, market impact, tiered margin,
  funding payments, precision rules (tick size, step size, min
  notional).
- Positions: open/close/partial close, stop-loss and take-profit,
  breakeven stops, trailing stops, PnL and drawdown tracking.
- Risk: circuit breaker, kill switch, loss-streak throttling,
  correlation caps, shadow-recovery mode, volatility-scaled sizing via
  the `Sizer` interface (`DefaultSizer` ships with the library).
- Settings: per-user risk limits, fees, slippage and protection
  parameters, validated against `Limits`.
- Simulated adapter: the `ExecutionAdapter` implementation that wires
  the engine, positions and risk together, plus the `RiskEnforcer`.
- Executable documentation: `Example` functions for the main API paths
  and benchmarks for the order book and matching hot paths.
- CI: GitHub Actions workflow (gofmt, vet, tidy check, race tests,
  golangci-lint, govulncheck) and a golangci-lint v2 configuration.

### Changed

- One fee table everywhere: maker 0.02%, taker 0.05% (engine,
  enforcer and default settings). The source platform had two
  different taker rates (0.05% engine vs 0.06% enforcer); v1
  reconciles them to the engine's 0.05%.

### Notes

- Paper only: the library never places a real order on any exchange.
  No live order code, no exchange API keys, no strategy or signal
  code.
- No stop orders in v1: `STOP_MARKET` / `STOP_LIMIT` types and the
  `StopPrice` field are not in the library. Use take-profit and
  stop-loss fields on positions instead.
- State is in memory by default. A restart loses the live order book
  and open orders; positions survive only if the caller persists them
  through the `PositionStore` interface.
- This release is unreleased: no `v0.1.0` tag exists yet. The first
  tagged release will be `v0.1.0`.
