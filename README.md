# papertrade

[![Go Reference](https://pkg.go.dev/badge/github.com/alibaqbani/papertrade.svg)](https://pkg.go.dev/github.com/alibaqbani/papertrade)
[![CI](https://github.com/alibaqbani/papertrade/actions/workflows/ci.yml/badge.svg)](https://github.com/alibaqbani/papertrade/actions/workflows/ci.yml)

Paper (simulated) trading for Go. Five focused packages under one import
path, no exchange connections. The root package re-exports the full v1 API,
so `papertrade.NewSimulatedAdapter` and friends keep working unchanged;
import a subpackage directly (`papertrade/types`, `papertrade/engine`,
`papertrade/positions`, `papertrade/risk`, `papertrade/execution`) when you
want only that part.

**Paper only.** This library never places a real order on any exchange. It
simulates order matching against a local order book, applies latency,
market impact, fees and margin rules, and tracks positions in memory.
There is no live order code here: no exchange API keys, no order execution
against any venue, and no strategy or signal code. Strategies and signals
stay in the host application; this library is order-based only.

## Install

```sh
go get github.com/alibaqbani/papertrade
```

API reference: [pkg.go.dev/github.com/alibaqbani/papertrade](https://pkg.go.dev/github.com/alibaqbani/papertrade)
(the docs render once the first version is tagged; see
[CHANGELOG.md](CHANGELOG.md)). The quick start below is also runnable
as [examples/quickstart](examples/quickstart).

Requires Go 1.26+. Runtime dependencies: standard library plus
`github.com/google/uuid`. (`github.com/stretchr/testify` is a test-only
dependency and is not needed by consumers.)

## Quick start

```go
package main

import (
	"context"

	"github.com/alibaqbani/papertrade"
)

func main() {
	ctx := context.Background()

	// In-memory stores. A restart loses the live order book and open
	// orders; persist positions through your own PositionStore if you
	// need them to survive.
	posStore := papertrade.NewMemPositionStore()
	orderStore := papertrade.NewMemOrderStore()
	settingsStore := papertrade.NewMemSettingsStore()

	positions := papertrade.NewPositions(posStore, nil, nil)
	risk := papertrade.NewRisk(posStore, settingsStore, nil)

	adapter, err := papertrade.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	if err != nil {
		panic(err)
	}
	adapter.SetOrderStore(orderStore)

	order, err := adapter.PlaceOrder(ctx, &papertrade.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        papertrade.SideBuy,
		Type:        papertrade.OrderTypeMarket,
		Quantity:    0.01,
		Price:       50000,
		TimeInForce: papertrade.TimeInForceGTC,
	})
	if err != nil {
		panic(err)
	}
	_ = order
}
```

Feed market data with `ApplyDepth` on the engine (via the adapter's
`Execute` path or directly on a `PaperMatchingEngine`), and close
positions through `Positions.ClosePosition` / `ClosePartialPosition`.

## Layout

```
papertrade            root package: the full v1 API, re-exported
├── types             shared types, interfaces, in-memory stores,
│                     settings, limits, market data types, errors,
│                     Logger
├── engine            paper matching engine: order book, queue tracking,
│                     latency, market impact, margin, precision
├── positions         position management: open/close/partial close,
│                     stop-loss and take-profit, PnL tracking
├── risk              circuit breaker, kill switch, throttling,
│                     correlation caps, shadow recovery, DefaultSizer
└── execution         simulated adapter and risk enforcer
```

The dependency direction is one-way: `types` is the leaf every other
package builds on; `engine` and `positions` build on `types`; `risk`
builds on `types` and `positions`; `execution` builds on all four. There
are no import cycles. Two helpers are intentionally duplicated rather
than shared across packages: `isNilStore` (in `positions` and `risk`,
unexported in both) and the logging helpers, which live in `types` as
`LogError`/`LogWarn`/`LogInfo`/`LogActivity` so all subpackages share the
one logger installed with `SetLogger`.

## What is in v1

- **Paper matching engine** — limit/market orders, VWAP fills, queue
  position tracking, latency simulation, market impact, tiered margin,
  funding payments, precision rules (tick size, step size, min notional).
- **Positions** — open/close/partial close, stop-loss and take-profit,
  breakeven stops, trailing stops, PnL and drawdown tracking.
- **Risk** — circuit breaker, kill switch, loss-streak throttling,
  correlation caps, shadow-recovery mode, volatility-scaled sizing via
  the `Sizer` interface (`DefaultSizer` ships with the library; plug in
  your own formula, e.g. Kelly-style, without changing the risk manager).
- **Settings** — per-user risk limits, fees, slippage and protection
  parameters, with validation against `Limits`.
- **Simulated adapter** — the `ExecutionAdapter` implementation that
  wires the engine, positions and risk together.

## Rules that shape v1

- **One fee table.** Maker 0.02%, taker 0.05% everywhere (engine,
  enforcer, default settings). The source platform had two different
  taker rates (0.05% engine vs 0.06% enforcer); v1 reconciles them to
  the engine's 0.05%.
- **Funds check.** `PlaceOrder` rejects an order with
  `ErrInsufficientFunds` when its notional, added to the notional already
  committed to open positions and open orders, would exceed the user's
  initial paper funds (default $10,000, from `Settings.InitialFunds`).
  It is a check only: no ledger is kept and no funds are reserved.
  Reduce-only orders are exempt; orders with no reference price skip
  the check.
- **No stop orders in v1.** `STOP_MARKET` / `STOP_LIMIT` types and the
  `StopPrice` field are not in the library. Use take-profit and
  stop-loss fields on positions instead.
- **No setups executed.** The library sizes a minimal `Setup` for risk
  checks but never executes one; `ExecuteSetup` stays in the host
  application.
- **In-memory by default.** `MemPositionStore`, `MemOrderStore` and
  `MemSettingsStore` are provided. Bring your own store by implementing
  `PositionStore`, `OrderStore` or `SettingsStore`.
- **Logging is host-provided.** Call `SetLogger` with your `Logger`
  implementation; with none set the library is silent.

## What is NOT in this repo

Live order code (Binance/CoinEx production adapters), exchange API keys
or secrets, strategies, signals, analysts, backtesters, arbitrage
detection, NATS, Postgres, Supabase auth, or any order-execution
endpoint. If you find any of those here, that is a bug — please report it.
