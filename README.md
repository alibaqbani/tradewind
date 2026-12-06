# papertrade

[![Go Version](https://img.shields.io/github/go-mod/go-version/alibaqbani/papertrade)](https://go.dev/)
[![License](https://img.shields.io/github/license/alibaqbani/papertrade)](./LICENSE)
[![CI](https://github.com/alibaqbani/papertrade/actions/workflows/ci.yml/badge.svg)](https://github.com/alibaqbani/papertrade/actions/workflows/ci.yml)

Paper-trading library for Go — simulate orders, positions and risk
against a local order book without risking real money.

**Paper only.** This library never places a real order on any exchange.
It simulates order matching against a local order book, applies latency,
market impact, fees and margin rules, and tracks positions in memory.
There is no live order code here: no exchange API keys, no order
execution against any venue, and no strategy or signal code. Strategies
and signals stay in the host application; this library is order-based
only. **No real money moves, ever.**

## Features

- **Paper matching engine** — limit/market orders, VWAP fills, queue
  position tracking, latency simulation, market impact, tiered margin,
  funding payments, precision rules (tick size, step size, min notional).
- **Positions** — open/close/partial close, stop-loss and take-profit,
  breakeven stops, trailing stops, PnL and drawdown tracking.
- **Risk** — circuit breaker, kill switch, loss-streak throttling,
  correlation caps, shadow-recovery mode, volatility-scaled sizing via
  the `Sizer` interface (`DefaultSizer` ships with the library; plug in
  your own formula without changing the risk manager).
- **Settings** — per-user risk limits, fees, slippage and protection
  parameters, validated against `Limits`.
- **Simulated adapter** — the `ExecutionAdapter` implementation that
  wires the engine, positions and risk together, plus the `RiskEnforcer`.
- **One fee table** — maker 0.02%, taker 0.05% everywhere (engine,
  enforcer, default settings).
- **Funds check** — `PlaceOrder` rejects an order with
  `ErrInsufficientFunds` when its notional, added to the notional
  already committed to open positions and open orders, would exceed the
  user's initial paper funds (default $10,000, from
  `Settings.InitialFunds`). It is a check only: no ledger is kept and no
  funds are reserved. Reduce-only orders are exempt.
- **In-memory by default** — `MemPositionStore`, `MemOrderStore` and
  `MemSettingsStore` are provided. Bring your own store by implementing
  `PositionStore`, `OrderStore` or `SettingsStore`.
- **Minimal dependencies** — standard library plus `github.com/google/uuid`
  at runtime. (`github.com/stretchr/testify` is test-only.)

## Install

```sh
go get github.com/alibaqbani/papertrade
```

Requires Go 1.26 or later. See
[Supported Go versions](#supported-go-versions) below.

## Quick start

A complete, runnable program: open a paper account, place a market
order, open the position from the fill, print the open positions and
their unrealised P&L. Also runnable as
[`examples/quickstart`](examples/quickstart) (`go run ./examples/quickstart`).

```go
// Command quickstart is the runnable version of the README quick start:
// one paper market order through the simulated adapter, then the open
// positions and their unrealised P&L.
//
// A fill does not open a position by itself: the host opens positions
// from fills, so this program opens the position explicitly from the
// filled order.
//
// Run it with: go run ./examples/quickstart
package main

import (
	"context"
	"fmt"
	"time"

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
	defer func() { _ = adapter.Close() }()
	adapter.SetOrderStore(orderStore)

	// Feed the book first: without market data a market order has
	// nothing to fill against.
	_ = adapter.ApplyDepth(&papertrade.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []papertrade.Level{{Price: 50000, Quantity: 10}},
		Asks:      []papertrade.Level{{Price: 50100, Quantity: 10}},
		Timestamp: time.Now(),
	})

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
	fmt.Printf("order %s: %s, filled %.4f @ %.2f\n", order.ID, order.Status, order.FilledQty, order.AvgFillPrice)

	// Open the position from the fill.
	_, err = positions.OpenPosition(ctx, papertrade.OpenPositionParams{
		UserID:     order.UserID,
		Exchange:   order.Exchange,
		Symbol:     order.Symbol,
		Side:       papertrade.PositionSideLong,
		EntryPrice: order.AvgFillPrice,
		Quantity:   order.FilledQty,
	})
	if err != nil {
		panic(err)
	}

	open, err := positions.ListOpen(ctx, "user-1")
	if err != nil {
		panic(err)
	}
	for _, p := range open {
		fmt.Printf("open %s %s %.4f @ %.2f, unrealised PnL %.2f\n",
			p.Side, p.Symbol, p.Quantity, p.EntryPrice, p.UnrealizedPnL)
	}
}
```

Output:

```
order paper-...: FILLED, filled 0.0100 @ 50100.00
open LONG BTCUSDT 0.0100 @ 50100.00, unrealised PnL 0.00
```

## Usage

Five focused packages under one import path. The root package
re-exports the full v1 API, so `papertrade.NewSimulatedAdapter` and
friends keep working unchanged; import a subpackage directly
(`papertrade/types`, `papertrade/engine`, `papertrade/positions`,
`papertrade/risk`, `papertrade/execution`) when you want only that part.
For the full API, see the
[package documentation](https://pkg.go.dev/github.com/alibaqbani/papertrade).

### engine — match orders against a local book

```go
engine := papertrade.NewPaperMatchingEngine(ctx, &papertrade.PaperEngineConfig{
	MakerFeeRate: 0.0002,
	TakerFeeRate: 0.0005,
	LatencyConfig: papertrade.LatencyConfig{
		LatencyFunc: func() time.Duration { return 0 },
	},
})
defer func() { _ = engine.Close() }()

_ = engine.ApplyDepth(&papertrade.Depth{
	Symbol:    "BTCUSDT",
	Bids:      []papertrade.Level{{Price: 50000, Quantity: 10}},
	Asks:      []papertrade.Level{{Price: 50100, Quantity: 10}},
	Timestamp: time.Now(),
})

order, err := engine.ExecuteOrderDirect(ctx, &papertrade.Order{
	ID:        "mkt-1",
	UserID:    "user-1",
	Symbol:    "BTCUSDT",
	Side:      papertrade.SideBuy,
	Type:      papertrade.OrderTypeMarket,
	Quantity:  2,
	Status:    papertrade.OrderStatusNew,
	CreatedAt: time.Now(),
})
// order.Status == FILLED, order.FilledQty == 2
```

### positions — open, close, track PnL

```go
positions := papertrade.NewPositions(papertrade.NewMemPositionStore(), nil, nil)

pos, err := positions.OpenPosition(ctx, papertrade.OpenPositionParams{
	UserID:     "user-1",
	Exchange:   "binance",
	Symbol:     "BTCUSDT",
	Side:       papertrade.PositionSideLong,
	EntryPrice: 50000,
	Quantity:   0.01,
})

closed, err := positions.ClosePosition(ctx, "user-1", pos.ID, 51000, "take-profit")
// closed.Status == CLOSED, closed.RealizedPnL holds the result
```

### risk — ask before you trade

```go
risk := papertrade.NewRisk(posStore, settingsStore, nil)

allowed, reason, err := risk.CanTrade(ctx, "user-1", 1000, 50000)
// allowed == false: "Position size 1000.00 exceeds maximum allowed
// (100.00, 1% of portfolio)"
```

The risk manager also holds the circuit breaker, kill switch,
loss-streak throttling, correlation caps and shadow recovery, and sizes
positions through the `Sizer` interface (see `types` below).

### execution — the simulated adapter

```go
adapter, err := papertrade.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
defer func() { _ = adapter.Close() }()

order, err := adapter.PlaceOrder(ctx, &papertrade.Order{
	UserID:      "user-1",
	Exchange:    "binance",
	Symbol:      "BTCUSDT",
	Side:        papertrade.SideBuy,
	Type:        papertrade.OrderTypeLimit,
	Quantity:    0.01,
	Price:       49000,
	TimeInForce: papertrade.TimeInForceGTC,
})

cancelled, err := adapter.CancelOrder(ctx, order.ID)
// cancelled.Status == CANCELLED
```

### types — settings, stores, sizing

```go
settings := papertrade.NewDefaultSettings("user-1")
// $10,000 paper funds, moderate risk profile

sizer := papertrade.NewDefaultSizer(nil)
size, err := sizer.CalculateSize(ctx, &papertrade.Setup{
	UserID:     "user-1",
	Symbol:     "BTCUSDT",
	Exchange:   "binance",
	Direction:  papertrade.DirectionLong,
	EntryZone:  [2]float64{50000, 50100},
	StopLoss:   49000,
	Confidence: 0.8,
	Context: papertrade.SetupContext{
		Price:         50000,
		Sigma:         0.02,
		RealizedVol:   0.02,
		BaselineSigma: 0.02,
	},
}, 10000)
// size == 2500.00
```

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

## Rules that shape v1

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
- **A fill does not open a position.** The adapter fills orders and
  publishes fill events; the host opens positions from fills (see the
  quick start).

## What is NOT in this repo

Live order code (Binance/CoinEx production adapters), exchange API keys
or secrets, strategies, signals, analysts, backtesters, arbitrage
detection, NATS, Postgres, Supabase auth, or any order-execution
endpoint. If you find any of those here, that is a bug — please report it.

## Documentation

Full API reference:
[pkg.go.dev/github.com/alibaqbani/papertrade](https://pkg.go.dev/github.com/alibaqbani/papertrade)
(the docs render once the first version is tagged; see
[CHANGELOG.md](CHANGELOG.md)). The
[`Example` functions](example_test.go) in the test files are executable
documentation for the main API paths.

## Supported Go versions

Go 1.26 and 1.27 — the two versions CI tests (see
[.github/workflows/ci.yml](.github/workflows/ci.yml)). The module
declares `go 1.26.3`.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Bug reports and feature requests
use the issue templates; pull requests go against `main` and must keep
`go test ./...`, `go vet ./...`, `gofmt -l .` and `golangci-lint run ./...`
clean.

## License

MIT — see [LICENSE](LICENSE).
