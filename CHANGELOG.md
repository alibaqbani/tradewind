# Changelog

All notable changes to this project are documented here, following
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

## [0.2.0] - 2026-12-08

The API is unstable and may change. Paper only: the library never
places a real order on any exchange. No live order code, no exchange
API keys, no strategy or signal code. Stop orders are `STOP` only:
there is no `STOP_LIMIT` type and no separate `StopPrice` field;
`Price` carries the stop price. State is in memory by default; a
restart loses the live order book and open orders, and positions
survive only if the caller persists them through the `PositionStore`
interface.

### Added

- Stop orders (`OrderTypeStop`): a stop order rests unfilled until a
  depth update crosses its stop price — the ask at or above it for a
  buy, the bid at or below it for a sell — then executes as a market
  order at the book VWAP, keeping its `STOP` type. A stop whose price
  the current book already crossed executes at once; a stop with no
  stop price is rejected with `ErrStopPriceRequired`. Trade prints do
  not trigger stops, and a triggered stop executes without the
  configured latency delay.
- `WithAllowStopWidening` option on `NewPositions`: widening a stop
  loss is rejected by default, and accepted when the option is set;
  the stop must still sit on the correct side of entry.
- `WithPriceSanityBand` option on `NewPositions`: the entry-price
  sanity band OpenPosition applies, as a fraction of the context
  market price; the default is `DefaultPriceSanityBand` (10%). A
  negative band is ignored.
- Per-instance loggers: each logging component takes its own logger —
  `WithPositionsLogger`, `WithRiskLogger` (propagated to the kill
  switch, circuit breaker, throttler and shadow engine it owns),
  `WithEnforcerLogger`, `WithKillSwitchLogger`,
  `WithCircuitBreakerLogger`, `WithShadowLogger`,
  `Throttler.SetLogger`, and `Logger` in `feed.Config`. Without one
  the component falls back to the process-global logger installed
  with `SetLogger`.

## [0.1.0] - 2026-12-08

The first tagged release is `v0.1.0`. The API is unstable and may
change. Paper only: the library never places a real order on any
exchange. No live order code, no exchange API keys, no strategy or
signal code. No stop orders in v1: `STOP_MARKET` / `STOP_LIMIT` types
and the `StopPrice` field are not in the library; use take-profit and
stop-loss fields on positions instead. State is in memory by default;
a restart loses the live order book and open orders, and positions
survive only if the caller persists them through the `PositionStore`
interface.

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
  breakeven and trailing stops via `RiskEnforcer`, PnL and drawdown tracking.
- Risk: circuit breaker, kill switch, loss-streak throttling,
  shadow-recovery mode, volatility-scaled sizing via
  the `Sizer` interface (`DefaultSizer` ships with the library).
- `WithSizer` option on `NewRisk`: a custom `Sizer` can now be plugged
  into the risk manager. Without one, the risk manager uses
  `DefaultSizer`.
- Settings: per-user risk limits, fees, slippage and protection
  parameters, validated against `Limits`.
- Simulated adapter: the `ExecutionAdapter` implementation that wires
  the engine, positions and risk together. The `RiskEnforcer` is
  wired in by the host: construct it with `NewRiskEnforcer`, feed it
  prices with `OnPriceUpdate`, and run `Start`.
- Exchange interface (`exchange.go`): the live-trading port a host
  implements to run real orders against a venue — `Name`, `PlaceOrder`,
  `CancelOrder`, `GetOrderStatus`, `Balances` — plus the `Balance` type
  (one asset: `Asset`, `Available`, `Frozen`, `Total`). The library
  ships no live adapter; the root package never calls a network (the
  `feed` subpackage dials the public Binance streams). The simulated adapter
  implements `Exchange` against the paper engine, so one code path
  serves paper and live; its `Balances` reports the paper wallet as a
  single USDT balance (total = initial funds plus realised P&L net of
  fees, available = that total minus the notional committed to open
  positions and open orders, floored at zero, frozen = that committed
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
- Kill-switch options: `WithLatencyThreshold` and `WithErrorThreshold`
  on `NewKillSwitch` (defaults 500ms and 3; non-positive keeps the
  default).
- Enforcer options: `WithTickInterval` and `WithLiquidationTimeout`
  on `NewRiskEnforcer` (defaults 1s and 10s; non-positive keeps the
  default).
- New error sentinels: `ErrUserIDMismatch` (save under the wrong
  user), `ErrSettingsNil`, `ErrNoPaperEngine`, `ErrRuleCollision`,
  `ErrPriceMisaligned`, `ErrQuantityMisaligned`,
  `ErrReduceOnlyWrongSide`.
- `HaltTypeCircuitBreaker` constant for the circuit breaker's halt type.
### Changed

- Flat single package: the `types`, `engine`, `positions`, `risk` and
  `execution` subpackages and the root facade are gone. The 215
  exported names are now real declarations in the root package, one
  import path. `CachedSettingsStore` is now unexported: it had no
  callers, so it is not frozen as public API. The correlation tracker
  was deleted outright (see Removed). The
  `LogError`/`LogWarn`/`LogInfo`/`LogActivity` helpers are now
  reachable from the root package.
- One fee table everywhere: maker 0.02%, taker 0.05% (engine,
  enforcer and default settings). The source platform had two
  different taker rates (0.05% engine vs 0.06% enforcer); v1
  reconciles them to the engine's 0.05%.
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
- Shadow recovery now unlocks on its own: the throttler reports the
  trailing paper wins from the closed positions in the position store
  to the shadow engine, so two consecutive paper wins after a loss
  streak resume trading without the host calling
  `RecordShadowOutcome` by hand. The manual call still works, for
  paper outcomes that do not flow through the store. Previously the
  pause at 0.0 had no in-library exit: `RecordShadowOutcome` was never
  called by the library, so trading stayed paused until the host
  drove it, which nothing documented.
- `Settings` validation accepts any venue name: the
  `exchange_name must be 'binance'` gate is gone, and the Binance
  latency profile is now the documented default
  (`DefaultLatencyProfile`) for venues without a pre-defined profile
  instead of a silent fallback. `NewDefaultSettings` still defaults
  to Binance. Symbol validation stays fail-closed: setting symbols
  without a market list is still rejected with "cannot validate
  symbols" (the host application's settings handler depends on that rejection).
- `Risk.SizeFor` now sizes from its conviction argument: it overrides
  the setup's `Confidence` for the call (the caller's setup is not
  modified). Previously the argument was validated and then ignored,
  so sizing always used `Confidence`. When the setup carries an alpha
  composite in `Analytics` (`alpha_composite`, fallback
  `alpha_total`), that still overrides the conviction; the host
  contract is now documented on `DefaultSizer` and `SetupContext`.
  Breaking before v0.1.0, as expected; the API is still unstable.
- Comments follow one standard now: doc comments start with the
  documented name, state the contract in one or two sentences, and
  never restate the identifier or the signature; inline comments
  state the why, not the what. 232 redundant comments are gone and
  176 rewritten shorter. No API change.
- `Settings.LossStreakSniperThreshold` is now
  `LossStreakConfidenceCeiling`, and the settings JSON key
  `loss_streak_sniper_threshold` is now
  `loss_streak_confidence_ceiling`. The new name says what the field
  does: the confidence ceiling the throttler raises to after a loss
  streak (default 0.85, validated 0.50–1.0). Stored settings JSON
  using the old key no longer loads the value. Breaking before
  v0.1.0, as expected; the API is still unstable.
- `Risk.CanTrade` no longer takes a `price` argument:
  `CanTrade(ctx, userID, size)`. The price was accepted but never
  read, and the doc already said so; the dead parameter is gone.
  Breaking before v0.1.0, as expected; the API is still unstable.
- `Position.Quantity` is now documented as the authoritative size:
  `Size` mirrors it, positions loaded through `Positions` take
  Quantity when the two disagree (a lone `Size` backfills
  Quantity), and `Size` is marked Deprecated, removable in v1.0.0.
  Readers that fell back to `Size` when `Quantity` was 0 keep doing
  so for host-constructed positions that never pass through a load.
- Funding docs now state the schedule is Binance's: an 8-hour
  interval with 00:00, 08:00 and 16:00 UTC boundaries, and
  `ProcessFunding` settles at most one boundary per call. The
  interval is not configurable; making it so is a later feature.
  No API change.
- Precision rounding now derives its scale from the actual tick/step
  instead of capping at 8 decimals, so sub-1e-8 ticks round exactly;
  `ValidatePrice`/`ValidateQuantity` judge alignment in step space.
- `PrecisionValidator.SetRule` now returns an error: registering a
  rule for a different spelling of a held symbol returns
  `ErrRuleCollision` instead of silently overwriting.
- Symbol normalisation is one shared helper (`normalizeSymbol`):
  uppercase with `/`, `-`, `_` and whitespace stripped, used by the
  engine, precision validator, positions rules, queue tracker and
  funding.
- The fee order-type constants `OrderTypeLimitPassive` and
  `OrderTypeMarketableLimit` are typed `OrderType`, like
  `OrderTypeMarket`/`OrderTypeLimit`.
- `KillSwitch.RecordLatency`, `RecordError` and `RecordSuccess` drop
  their ignored arguments (`RecordLatency(d)`, `RecordError(err)`,
  `RecordSuccess()`); the never-read last-10 latency window is gone.
- `MarginEngine.SetTiers` validates the table (sorted, contiguous,
  positive rates); `WithMarginTiers` keeps the current tiers on an
  invalid table.
- A `Settings.Slippage` of 0 now means the 0.001 default, matching
  the enforcer: there is no way to express zero slippage through
  settings any more. The end-to-end test's pinned total moves from
  about $14.00 to about $13.48.
- `Order.Fee` and `Order.Notional` are now populated from fills
  (filled notional), in the engine and in the adapter's stored order.
- The queue tracker only fills orders on the opposite side of a
  trade, and `ApplyDepth` now reports depth drops to it, so quote
  pulling eats volume ahead.
- The enforcer's trailing-stop and liquidation state is keyed by
  `userID:posID` and its prices by `exchange:symbol`; `Start`
  unsubscribes from position events on exit.
- `MemSettingsStore` and the cached settings wrapper now copy on
  save/get, and `SaveSettings(nil)` returns `ErrSettingsNil`.
- Docs: `Settings.Validate` states the fail-closed symbol-list
  requirement and the 0–5% fee/slippage validation bands;
  `CircuitBreaker.Check` states its zero-value semantics and the
  $0.0001 USD loss epsilon; the settings cache states its
  no-invalidation contract for v0.1.0.
- Documentation now states the behaviour it previously left
  implicit, with no code change: `DefaultMarginTiers` is Binance's
  USD-M BTCUSDT tier table verbatim (override with
  `WithMarginTiers` for any other venue or asset); a depth snapshot
  silently drops levels with price or quantity at or below zero and
  `WalkMarketOrder` permanently consumes the levels it walks;
  `PlaceOrder` returning nil means accepted into the latency buffer,
  not matched (matching is asynchronous in `processOutboundOrders`);
  `UpdatePrice` mutates in-memory copies only and never persists
  per-tick P&L; `CalculateBreakevenStop` assumes a maker entry and a
  taker exit, and `UpdatePnL` estimates the exit fee with the entry
  rate while closes resolve it with `resolveExitFeeRate`;
  `Depth.BestBidAsk` assumes best-first levels and `Spread` /
  `MidPrice` return 0 for an empty book, conflating "no book" with
  "zero spread"; store `List*` results are in no particular order;
  `CalculateMarkPriceWithRatio` and impact pricing floor a
  non-positive price at 1e-8. The precision-test lot fixtures are
  noted as Binance's lot table. The garbled "Gateway purification"
  comment in `positions.go` is replaced with a one-line why-comment
  (the "avoid N+1 DB writes" comment was already gone).

- Naming sweep: three renames to precise domain terms, all
  breaking before v0.1.0, as expected; the API is still unstable.
  `Settings.SmartDrawdownDefenseEnabled` is now
  `DrawdownDefenseEnabled`, and the settings JSON key
  `smart_drawdown_defense_enabled` is now
  `drawdown_defense_enabled`: "Smart" said nothing, and the feature
  is the drawdown-defense path (size decay, confidence escalation,
  per-symbol quarantine, shadow recovery). `Settings.BehavioralPauseDurationMin`
  is now `LossStreakPauseDurationMin`, and the settings JSON key
  `behavioral_pause_duration_min` is now
  `loss_streak_pause_duration_min`: the pause follows consecutive
  losses, it is not a behavioural-finance construct; the sibling
  setting is already `LossStreakPauseThreshold`.
  `LiquidationStatus.ClearancePenalty` is now `LiquidationFee`,
  `DefaultClearancePenaltyRate` is now
  `DefaultLiquidationFeeRate`, `WithClearancePenaltyRate` is now
  `WithLiquidationFeeRate`, and the JSON key `clearance_penalty`
  is now `liquidation_fee`: the amount deducted on liquidation is a
  fee paid to the insurance fund (Binance's Insurance Clearance
  Fee), not a penalty. Stored settings JSON using the old keys no
  longer loads those values.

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
  private product's name in the package docs are gone too.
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
  `DefaultImpactConfig` is now the unexported package-level var
  `defaultImpactConfig`; `ProfileBinance` was deleted with the second
  exchange latency profile (see above);
  the `ExecutionService` interface is deleted outright — it had
  no production callers, only a test assertion.
- The dead `LatencyConfig.Jitter` field: declared, never read, never
  assigned.
- `SettingsStore.GetSettingsBySymbol` is gone from the interface and
  from its implementations (`MemSettingsStore`, the cached wrapper):
  it forced every host store to maintain a symbol index, and no
  production caller existed. Hosts that need the lookup filter
  `ListAll` themselves. Breaking before v0.1.0, as expected; the API
  is still unstable.
- `Bus` and `Publisher` are one interface now: `Publisher` is gone
  and `Positions` takes a `Bus`, which carries both
  `PublishOrderEvent` and `PublishPositionEvent`. The two interfaces
  defined `PublishPositionEvent` identically with no reason for two.
- `PositionStore.ResetPaperWallet` moved to the optional
  `PaperWalletResetter` capability interface, implemented only by
  the paper store (`MemPositionStore`). A live host's store is no
  longer forced to implement a paper-wallet reset;
  `Positions.ResetPaperWallet` returns
  `ErrPaperWalletResetUnsupported` when the configured store does
  not implement it. Breaking before v0.1.0, as expected; the API is
  still unstable.
- `MockExecutionGateway.HandleSettingsUpdate` (test-only): the
  interface has no such method.

### Fixed

- Market orders now go through the latency buffer like limit orders:
  `PlaceOrder` returns `NEW` on acceptance and the fill arrives
  asynchronously, so callers must wait for it via `GetOrderStatus`
  (the quick start, tutorial 4, and the backtest harness do). A market
  order with no depth stays `NEW` and never fills instead of failing
  synchronously with `ErrInsufficientLiquidity`; with partial depth it
  fills what the book has and the remainder is cancelled. The funds
  check, the halt check, and the synchronous reduce-only rejection are
  unchanged.
- An IOC/FOK limit order that only partially fills now shows as
  cancelled in the store, not partially filled: the engine already
  cancelled the remainder, and the store now agrees, the same way the
  market-order case was fixed in PR #5.
- Inverted stop-loss / take-profit brackets are now rejected everywhere
  they can be set, instead of silently ignored: `UpdatePosition` and
  `UpdateStopLoss` return `ErrInvalidBracketPrices` for a long whose
  stop is above entry or take-profit below entry (and the mirror for a
  short); `OpenPosition` already did. The enforcer's breakeven and
  trailing stops sit on the far side of entry by design and stay
  allowed, as does saving a breakeven-protected position. The
  enforcer keeps its guard for positions loaded from a store with an
  inverted bracket: it never liquidates on one.
- The market-impact calculator no longer defaults an unknown side to
  buy, and never prices off the opposite side's depth: `ApplyImpact`
  returns `ErrInvalidSide` for any side other than BUY or SELL, and a
  buy with no asks (or a sell with no bids) has zero impact. A market
  order with an unknown side is rejected instead of filling.
- A breakeven trade in a backtest (PnL exactly 0) no longer counts as
  a loss: it is neither a win nor a loss, and `WinRate` is wins over
  wins plus losses. A scratch trade used to drag the win rate down.
- `Balances` now folds realised P&L and fees into the paper wallet:
  Total is the initial funds plus realised P&L net of fees (each closed
  record's `RealizedPnL`, already gross P&L minus fees), and Available
  is that total minus committed notional, floored at zero. The total
  used to stay at the initial funds after any close, so closed trades
  never showed up. The wallet stays USDT-only; a configurable quote
  asset is a later feature.
- The final close of a multi-part trade no longer carries the trade's
  total realised P&L in its stored record: the record now carries only
  the final fraction, so listings of closed positions sum without
  double-counting the partial legs (the daily-loss sum and the
  consecutive-loss counter used to count one losing trade several
  times). The position returned by `ClosePosition` still accumulates
  to the trade total.
- A take-profit exit now pays the maker fee for every spelling of
  the reason, not just the exact `TAKE_PROFIT` constant: `isTakeProfitReason`
  matches `take-profit`, `take_profit` and `TAKE_PROFIT`
  case-insensitively. The README tutorial closed with `"take-profit"`
  and used to pay taker; its realised P&L is now 9.14, not 8.99.
- The matching engine now resolves fill fee rates per order from the
  user's settings (via `PaperEngineConfig.SettingsStore` or
  `PaperMatchingEngine.SetSettingsStore`; the simulated adapter wires
  its settings store into the engine at construction), falling back to
  the engine's configured rates when the store has no settings for the
  user or the lookup fails. A host that customised `Settings` fee
  rates used to get `Order.Fee != Position.EntryFee`: the engine
  charged its own rates while positions charged the settings rates.
  Only passive limit orders earn the maker rate; every other order
  type pays the taker rate.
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
- `SimulatedAdapter.GetOrderStatus` no longer reports an unknown order
  as `FILLED`: it returns `ErrOrderNotFound`. The README
  Troubleshooting entry said the opposite; it now states the new
  behavior.
- The funds check no longer prices other symbols' priceless open
  orders at the new order's price: committed funds resolve each open
  order at its own symbol's book price (`bookPrice`, the same resolver
  `Balances` uses). An ETH order with no price used to count at BTC's
  reference price.
- Market impact and queue depth no longer fall back to another
  symbol's depth: `getDepth` returns nil when the symbol has no depth,
  and the now-unused `currentDepth` field is gone. `ApplyImpact` and
  the queue tracker already treat nil depth as no market data.
- The risk enforcer's breakeven fallback is 0.30%, matching
  `NewDefaultSettings`, instead of 1.20%: a host without a settings
  store used to need four times the move a host with one needed.
- The enforcer's fee fallbacks use `DefaultMakerFeeRate` /
  `DefaultTakerFeeRate` instead of hardcoded literals, so the one fee
  table is one table in code as well as in the docs.
- `ValidationError.Error()` now includes the violation details
  instead of only "validation failed".
- `OrderTypePostOnly` is now a named constant instead of the
  `"POST_ONLY"` string literal in the engine.
- `DefaultInitialFunds` is documented as USDT, not USD: the paper
  wallet is USDT.
- Positions no longer silently charge zero fees when no settings store
  or fee provider is wired in: the fee resolution falls back to the
  default maker/taker rates (`DefaultMakerFeeRate` /
  `DefaultTakerFeeRate`). Settings saved for a user stay authoritative,
  including zero rates for a deliberately fee-free setup. Tutorial 2's
  printed outputs change accordingly (unrealised 4.50, realised 8.99).
- Backtest replay now rejects requests with an empty `Exchange` and
  candles with Open or Close outside [Low, High] or a negative Volume;
  previously only Close <= 0 and High < Low were checked. The `Request`
  doc now says Start must not be after End (equal start and end replays
  a single candle) instead of claiming Start must be before End. The
  demo and test fixtures now build coherent candles (Open within
  [Low, High]).
- `feed.Client.UnsubscribeDepth` now returns `ErrClosed` /
  `ErrNotConnected` on a closed or unconnected client, like the trade
  unsubscribe path; it previously returned nil when nothing was
  subscribed.
- `LatencyProfile` no longer carries a dead switch with identical
  branches; it returns `DefaultLatencyProfile` for every name, as
  documented.
- The "never calls a network" claim is now scoped to the root package
  in the README, CHANGELOG and SECURITY.md: the `feed` subpackage dials
  the public Binance streams.
- `Risk.SizeFor`'s docs now say it reads MaxExposure (the exposure
  cap) from the user's settings, not "equity".
- The README's backtest net explanation now attributes the $11.55 gap
  to spread, exit slippage and fees, not market impact.
- Stale CHANGELOG entries corrected: the flat-package entry no longer
  claims the correlation tracker was merely unexported (it was
  deleted), the pre-flatten split entry is gone, and `ProfileBinance`
  is recorded as deleted rather than unexported.
- CONTRIBUTING now lists the real CI steps (gofmt, vet, tidy check,
  race tests, both example programs, govulncheck, lint) instead of a
  five-command list that matched neither CI nor the README; its
  doc-comment and error-discard rules now match what the code does.
- The `feed` package doc no longer claims dropped events are logged
  (they are counted, not logged) and now states events always carry
  Exchange "binance".
- The backtest `Result` doc now states the Sharpe assumptions (zero
  risk-free rate, population standard deviation, 365-day year) and the
  ProfitFactor 99.99/0 cases; the stop docs now state a position opened
  on a candle is first stop-checked on the next candle;
  `Position.UpdatePnL` documents that the exit-fee estimate uses the
  entry rate.
- Residue language from the origin product ("the origin", "N+1 DB writes")
  reworded; `doc.go`'s layout list now names `sizer.go` and `types.go`;
  SECURITY.md notes no tag exists yet; the backtest demo points at the
  StopLoss/TakeProfit brackets.
- `Risk.CanTrade` no longer claims its `price` argument converts a
  base-unit size to quote notional: `size` is already the trade
  notional in quote currency, and `price` does not affect the result.
  The code was already behaving this way; only the doc was wrong.
- `OpenPosition` rejects an invalid side (`ErrInvalidPositionSide`)
  and a zero or negative quantity (after the notional fallback).
- `ExecuteOrderDirect` rejects a non-positive quantity, like
  `PlaceOrder` already did.
- `SimulatedAdapter.PlaceOrder` checks the trading halt before the
  funds check, and prepares the order (assigns its ID) before
  publishing any rejection event.
- A wrong-side reduce-only order returns the distinct
  `ErrReduceOnlyWrongSide` instead of `ErrPositionNotFound`, and the
  oversize clamp is documented.
- `ApplyFunding` normalises symbols before matching positions.
- `ClosePosition` and partial closes now write journal entries, as
  the `Journaler` doc already promised.
- SECURITY: `MemPositionStore` now enforces `userID` on `Get`
  (mismatch reads as not found), `Save` (`ErrUserIDMismatch`) and
  `Delete` (mismatch returns `ErrPositionNotFound` instead of
  silently succeeding without deleting); `MemOrderStore.SaveOrder`
  enforces it too.
- `WalkMarketOrder` on an unknown side returns `ErrInvalidSide`
  instead of `ErrInsufficientLiquidity`.
- `SimulatedAdapter.ApplyDepth` on an adapter with no engine returns
  `ErrNoPaperEngine` instead of silently dropping the snapshot.
- Misalignment errors: quantity ≤ 0 returns `ErrQuantityPositive`
  and price/quantity misalignment return the distinct
  `ErrPriceMisaligned`/`ErrQuantityMisaligned` instead of
  `ErrInvalidTickSize`/`ErrInvalidLotSize` for everything.
- `Balances` now floors `Available` at zero: when committed funds
  exceed initial funds (for example after `InitialFunds` is lowered
  with positions still open) the paper wallet reports 0 available
  instead of a negative balance. `Total` stays the initial funds,
  so in that case it is less than `Available` plus `Frozen`. The
  `Balances` doc also states the wallet is USDT-only; a configurable
  quote asset is a later feature.
- The funds check no longer passes an order it cannot price: when no
  order price is set and the book holds no price for the symbol,
  `PlaceOrder` fails with the new `ErrNoReferencePrice` instead of
  skipping the check. A settings or position/order store error fails
  the check too, instead of being silently ignored (an unknown user
  still falls back to `DefaultInitialFunds`).
- A market order that partially fills no longer stays
  `PARTIALLY_FILLED` forever: it fills what the book has and the
  unfilled remainder is cancelled, so the order reaches a terminal
  state. The fill event still reports the partial fill
  (`IsFull=false`). Limit orders are unchanged: a partial fill still
  rests as `PARTIALLY_FILLED`.
- An unknown order type no longer silently matches as a limit order:
  `PlaceOrder` and the matching engine reject it with the new
  `ErrUnsupportedOrderType`. v1 supports market, limit and post-only
  orders only.
- CHANGELOG history entries no longer name the private product this
  library was extracted from.
- README and CONTRIBUTING now state Go 1.27.4+ as the required version:
  govulncheck is clean only on Go 1.27.4 or later. The `go 1.27`
  language directive in go.mod is unchanged.
- README carries a short stability statement: v0.1.0 is pre-1.0, the
  API may change in minor releases before v1.0.0, and breaking changes
  are noted here.
- Partial close now records the closed leg as its own closed position
  with a CLOSED event: previously only the remaining open position
  was saved, so the closed fraction never appeared in
  `ListPositionsClosedSince` and the circuit breaker never saw
  partial-close losses. A trade closed in parts now appears as its
  leg plus its final close in the listing; the final close still
  holds the trade's total realised P&L.

[Unreleased]: https://github.com/alibaqbani/tradewind/compare/v0.2.0...HEAD
[0.2.0]: https://github.com/alibaqbani/tradewind/compare/v0.1.0...v0.2.0
[0.1.0]: https://github.com/alibaqbani/tradewind/releases/tag/v0.1.0
