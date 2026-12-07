# Changelog

All notable changes to this project are documented here, following
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

The first tagged release will be `v0.1.0`. Until then the API is
unstable and may change. Paper only: the library never places a real
order on any exchange. No live order code, no exchange API keys, no
strategy or signal code. No stop orders in v1: `STOP_MARKET` /
`STOP_LIMIT` types and the `StopPrice` field are not in the library;
use take-profit and stop-loss fields on positions instead. State is in
memory by default; a restart loses the live order book and open
orders, and positions survive only if the caller persists them through
the `PositionStore` interface.

### Added

- Paper-trading engine: limit and market orders, VWAP fills, queue
  position tracking, latency simulation, market impact, tiered margin,
  funding payments, precision rules (tick size, step size, min
  notional).
- Backtesting harness (`backtest` subpackage): replay historical
  candles through a host `Strategy` against the paper engine, with a
  `HistoryStore` interface and an in-memory store. Single-position,
  market orders through the simulated adapter, stop-loss and
  take-profit evaluated on each candle's high and low, and win rate,
  profit factor, max drawdown, Sharpe ratio, trades and an equity
  curve in the result. Runnable moving-average demo in
  `examples/backtest`. The library ships no real strategy.
- Market-data feed client (`feed` subpackage): live Trade and Depth
  events from the public Binance WebSocket streams (trade and
  partial-book depth), automatic reconnect with backoff and
  resubscribe, no API keys, no auth. New runtime dependency:
  `github.com/gorilla/websocket` v1.5.4-0.20240701034025-d67f41855da4
  (a pinned pre-release commit: it fixes the weak-PRNG WebSocket mask
  key, GO-2026-6278, and no v1.5.4 release exists yet), plus
  `golang.org/x/net` v0.62.0, which gorilla needs for proxy support.
- Positions: open/close/partial close, stop-loss and take-profit,
  breakeven stops, trailing stops, PnL and drawdown tracking.
- Risk: circuit breaker, kill switch, loss-streak throttling,
  shadow-recovery mode, volatility-scaled sizing via
  the `Sizer` interface (`DefaultSizer` ships with the library).
- `WithSizer` option on `NewRisk`: a custom `Sizer` can now be plugged
  into the risk manager. Without one, the risk manager uses
  `DefaultSizer`.
- Settings: per-user risk limits, fees, slippage and protection
  parameters, validated against `Limits`.
- Simulated adapter: the `ExecutionAdapter` implementation that wires
  the engine, positions and risk together, plus the `RiskEnforcer`.
- Exchange interface (`exchange.go`): the live-trading port a host
  implements to run real orders against a venue — `Name`, `PlaceOrder`,
  `CancelOrder`, `GetOrderStatus`, `Balances` — plus the `Balance` type
  (one asset: `Asset`, `Available`, `Frozen`, `Total`). The library
  ships no live adapter and never calls a network. The simulated adapter
  implements `Exchange` against the paper engine, so one code path
  serves paper and live; its `Balances` reports the paper wallet as a
  single USDT balance (available = initial funds minus the notional
  committed to open positions and open orders, frozen = that committed
  notional). Market data, connection lifecycle, positions and symbol
  rules stay out of the interface: market data arrives through the
  `feed` subpackage, positions live in the `PositionStore`, and
  precision comes from `Settings` and `PrecisionValidator`.
- Executable documentation: `Example` functions for the main API paths
  and benchmarks for the order book and matching hot paths.
- CI: GitHub Actions workflow (gofmt, vet, tidy check, race tests,
  golangci-lint, govulncheck) and a golangci-lint v2 configuration.
- Runnable quick-start program (`examples/quickstart`).
- Example-first README: quick start, one runnable snippet per area,
  tutorials for a first paper-trading account, positions
  and risk, custom sizing, and bringing your own stores, plus
  supported Go versions, contributing and license sections.
- Community files: `CONTRIBUTING.md`, `CODE_OF_CONDUCT.md`
  (Contributor Covenant v2.1), `SECURITY.md`.
- Issue templates (bug report, feature request) and a pull request
  template.
- Dependabot configuration for Go modules and GitHub Actions (weekly).
- Quick-start program now prints open positions and unrealized P&L,
  and the README quick start mirrors it exactly.
- `WithOrderStore` option on `NewSimulatedAdapter`: the order store
  can now go in at construction instead of a separate `SetOrderStore`
  call afterwards.
- Executable documentation for the subpackages: `ExampleEngine_Replay`
  in `backtest` and `ExampleClient` in `feed` (the feed example runs
  against a local Binance-shaped server, so it needs no network).
- Troubleshooting section in the README: the frequent first-run
  failures and their fixes.

### Changed

- Flat single package: the `types`, `engine`, `positions`, `risk` and
  `execution` subpackages and the root facade are gone. The 215
  exported names are now real declarations in the root package, one
  import path. `CorrelationTracker` and `CachedSettingsStore` are now
  unexported: the tracker was never wired into `Risk` and the store
  had no callers, so neither is frozen as public API. The
  `LogError`/`LogWarn`/`LogInfo`/`LogActivity` helpers are now
  reachable from the root package.
- One fee table everywhere: maker 0.02%, taker 0.05% (engine,
  enforcer and default settings). The source platform had two
  different taker rates (0.05% engine vs 0.06% enforcer); v1
  reconciles them to the engine's 0.05%.
- Flat single package split into `types`, `engine`, `positions`,
  `risk` and `execution` subpackages behind a root facade; all 215
  exported names unchanged.
- Market orders no longer fall back to filling at their own price:
  with no depth in the book a market order fails with
  `ErrInsufficientLiquidity` instead of filling at `Price` plus
  impact. The quick start and the tutorials feed the book with
  `ApplyDepth` first, and the Troubleshooting section states the new
  behavior. Breaking before v0.1.0, as expected; the API is still
  unstable.
- `Risk.CalculateSize` is now `Risk.SizeFor` (same signature, same
  behavior): the old name collided with `Sizer.CalculateSize` while
  its third argument means conviction, not account equity.
  `Sizer.CalculateSize` is unchanged. Breaking before v0.1.0, as
  expected; the API is still unstable.
- Error messages now state the remedy as well as the failure: for
  example `ErrInsufficientFunds` tells the caller to reduce the order
  quantity or raise `Settings.InitialFunds`, and the adapter's nil
  errors tell the caller which argument to pass. Sentinel names are
  unchanged; only message text changed.
- The README backtest and feed snippets are now complete runnable
  programs (imports, context, candles, a bounded event loop) instead
  of fragments; both are verified by compiling them.
- The README quick start now names the nil arguments (no event bus,
  no publisher, no journaler) and passes the order store with
  `WithOrderStore`.
  naming conventions: `GetRequiredConfidence` →
  `RequiredConfidence` (on `Risk` and on `Throttler`),
  `GetRequiredConfidenceThreshold` →
  `RequiredConfidenceThreshold`, `GetSizeMultiplier` →
  `SizeMultiplier`, `GetRiskStatus` → `RiskStatus`, `GetTier` →
  `Tier`, `GetHaltType` → `HaltType`, `GetLatencyProfile` →
  `LatencyProfile`, `GetPrecisionRule` → `PrecisionRule`,
  `GetRule` → `Rule`, `GetOrdersByLevel` → `OrdersByLevel`,
  `GetLossStreakConsecutiveCount` →
  `LossStreakConsecutiveCount`, `GetRiskThrottlingScaleRatio` →
  `RiskThrottlingScaleRatio`, `GetOpenPositions` →
  `OpenPositions`, `GetPosition` → `Position` (on
  `PaperMatchingEngine`). Store lookups keep `Get` (`GetOrder`,
  `GetSettings`, `GetOrderStatus`, `GetAdapter`). Breaking before
  v0.1.0, as expected; the API is still unstable.

### Removed

- Dead code with no callers: the whole correlation tracker
  (`correlation.go`, including its hardcoded coin lists) and the
  adapter registry (`registry.go`, including `ErrAdapterNotFound`);
  `PaperMatchingEngine.FillEvents`; `KillSwitch.AddHealthChecker`,
  `KillSwitch.Start` and the health-check loop behind them;
  `Throttler.SetShadowEngine`; `Risk.CalculatePositionSize` (an alias
  for `SizeFor`); the `SetupContext.StrategyWinRate` and
  `HawkesIntensity` fields; the `Position.Hurst` field and the
  `hurst` parameter it fed. The `(TASK-307)` comments and the
  Nonstop name in the package docs are gone too.
- Dead error sentinels that were defined but never returned:
  `ErrInvalidOrder`, `ErrInvalidFundingRate`, `ErrConvictionTooLow`.
  `ErrInvalidConviction` stays: it is the live conviction error.
- Removed the second exchange latency profile and all references
  to it. Binance is the only pre-defined exchange profile until
  the exchange decision is made.
- Internalised names with no host use: `CorrelationGroup` and
  `DefaultCorrelationGroups` are now unexported
  (`correlationGroup`, `defaultCorrelationGroups`);
  `ExecutionRegistry` and `NewExecutionRegistry` are now
  unexported (`executionRegistry`, `newExecutionRegistry`);
  `DefaultImpactConfig` and `ProfileBinance` are now unexported
  package-level vars (`defaultImpactConfig`, `profileBinance`);
  the `ExecutionService` interface is deleted outright — it had
  no production callers, only a test assertion.

### Fixed

- Realized P&L now accumulates across closes: a full close after a
  partial close used to overwrite `RealizedPnL` with only the final
  fraction's P&L, dropping what the partial close realised. The final
  closed position now holds the trade's total realised P&L.
- `PaperMatchingEngine.ApplyFunding` now returns funding errors
  (for example an invalid mark price) instead of discarding them;
  it previously always returned nil.
- Bumped `golang.org/x/net` v0.60.0 → v0.62.0 (indirect, via
  gorilla/websocket): fixes GO-2026-6866 and GO-2026-6860; neither
  vulnerability was called by the library.
- `ErrInvalidConviction` stated the wrong bound ("must be between 0
  and 1"); the code allows conviction up to 1.1, and the message now
  says so.
