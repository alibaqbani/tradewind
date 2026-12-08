# tradewind

[![Go Version](https://img.shields.io/github/go-mod/go-version/alibaqbani/tradewind)](https://go.dev/)
[![License](https://img.shields.io/github/license/alibaqbani/tradewind)](./LICENSE)
[![CI](https://github.com/alibaqbani/tradewind/actions/workflows/ci.yml/badge.svg)](https://github.com/alibaqbani/tradewind/actions/workflows/ci.yml)
[![Go Reference](https://pkg.go.dev/badge/github.com/alibaqbani/tradewind.svg)](https://pkg.go.dev/github.com/alibaqbani/tradewind)

tradewind is a paper-trading library for Go. It simulates orders,
positions, and risk against a local order book. You use it when your
application needs simulated trading: a paper-trading app, a demo, or a
test harness for trading logic.

**Paper only.** tradewind never places a real order on any exchange.
It matches orders against a local order book, applies latency, market
impact, fees, and margin rules, and tracks positions in memory. It
holds no exchange API keys and no strategy or signal code. Strategies
and signals stay in your application; this library is order-based
only. **No real money moves, ever.**

**Stability.** v0.1.0 is a pre-1.0 release: the API is unstable and
may change in minor releases before v1.0.0. Paper-trading behaviour
is stable; any breaking change will be noted in the
[CHANGELOG](CHANGELOG.md).

## Contents

- [Features](#features)
- [What it is not](#what-it-is-not)
- [Install](#install)
- [Quick start](#quick-start)
- [Tutorials](#tutorials)
  - [1. First paper-trading account](#1-first-paper-trading-account)
  - [2. Positions and risk](#2-positions-and-risk)
  - [3. Custom sizing with the Sizer interface](#3-custom-sizing-with-the-sizer-interface)
  - [4. Bringing your own stores](#4-bringing-your-own-stores)
- [Usage](#usage)
- [Backtesting](#backtesting)
- [Market data feed](#market-data-feed)
- [Live trading](#live-trading)
- [Layout](#layout)
- [Rules that shape v1](#rules-that-shape-v1)
- [Documentation](#documentation)
- [Supported Go versions](#supported-go-versions)
- [Troubleshooting](#troubleshooting)
- [Contributing](#contributing)
- [License](#license)

## Features

- **Paper-trading engine** — limit and market orders, VWAP fills, queue
  position tracking, latency simulation, market impact, tiered margin,
  funding payments, precision rules (tick size, step size, min notional).
- **Positions** — open/close/partial close, stop-loss and take-profit,
  breakeven and trailing stops via `RiskEnforcer`, PnL and drawdown tracking.
- **Risk** — circuit breaker, kill switch, loss-streak throttling,
  shadow-recovery mode, and volatility-scaled sizing
  through the `Sizer` interface. `DefaultSizer` ships with the library.
  Implement `Sizer` with your own formula and plug it into the risk
  manager with `WithSizer`, or call it directly.
- **Settings** — per-user risk limits, fees, slippage, and protection
  parameters, validated against `Limits`.
- **Simulated adapter** — the `ExecutionAdapter` implementation that
  wires the engine, positions, and risk together. The `RiskEnforcer`
  is wired in by the host: construct it with `NewRiskEnforcer`, feed
  it prices with `OnPriceUpdate`, and run `Start`.
- **Live-trading port (`Exchange`)** — the interface a host implements
  to run real orders against a venue: place and cancel orders, order
  status, balances. The simulated adapter implements it against the
  paper engine, so one code path serves paper and live. The library
  ships no live adapter; the root package never calls a network (the
  `feed` subpackage dials the public Binance streams).
- **Backtesting** — replay historical candles through your strategy
  with the `backtest` subpackage: one open position at a time, market
  orders through the simulated adapter, stop-loss and take-profit
  evaluated on each candle's high and low, and win rate, profit factor,
  max drawdown, Sharpe ratio, and an equity curve in the result. The
  library ships no real strategy; the example is a trivial
  moving-average demo.
- **Market-data feed** — live Trade and Depth events from the public
  Binance WebSocket streams with the `feed` subpackage: connect,
  subscribe, automatic reconnect with backoff and resubscribe. Public
  streams only, no API keys, no auth, no order placement, no backfill.
- **One fee table** — maker 0.02%, taker 0.05% everywhere (engine,
  enforcer, default settings).
- **Funds check** — `PlaceOrder` rejects an order with
  `ErrInsufficientFunds` when its notional, added to the notional
  already committed to open positions and open orders, would exceed the
  user's initial paper-trading funds (default $10,000, from
  `Settings.InitialFunds`). It is a check only: no ledger is kept and no
  funds are reserved. Reduce-only orders are exempt. When the order
  cannot be priced (no order price and no book price) the check fails
  with `ErrNoReferencePrice` instead of passing silently; a store error
  fails the check too.
- **In-memory by default** — `MemPositionStore`, `MemOrderStore`, and
  `MemSettingsStore` are provided. Bring your own store by implementing
  `PositionStore`, `OrderStore`, or `SettingsStore`.
- **Minimal dependencies** — standard library plus `github.com/google/uuid`
  and `github.com/gorilla/websocket` at runtime (`golang.org/x/net`
  comes in through gorilla's proxy support). (`github.com/stretchr/testify` is test-only.)

## What it is not

tradewind does not place live orders, hold exchange API keys or secrets,
or run strategies, signals, analysts, or arbitrage detection. It ships
a backtesting harness (`backtest` subpackage) and a trivial
moving-average demo, not a trading strategy. It has no NATS bus, no
Postgres store, no Supabase auth, and no order-execution endpoint. If
you find any of those here, that is a bug — please report it.

## Install

```sh
go get github.com/alibaqbani/tradewind
```

Requires Go 1.27.4+. See
[Supported Go versions](#supported-go-versions) below.

## Quick start

A complete, runnable program: open a paper-trading account, place a
market order, open the position from the fill, print the open positions
and their unrealized P&L. Also runnable as
[`examples/quickstart`](examples/quickstart) (`go run ./examples/quickstart`).

```go
// Command quickstart is the runnable version of the README quick start:
// one paper market order through the simulated adapter, then the open
// positions and their unrealized P&L.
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

	"github.com/alibaqbani/tradewind"
)

func main() {
	ctx := context.Background()

	// In-memory stores. A restart loses the live order book and open
	// orders; persist positions through your own PositionStore if you
	// need them to survive.
	posStore := tradewind.NewMemPositionStore()
	orderStore := tradewind.NewMemOrderStore()
	settingsStore := tradewind.NewMemSettingsStore()

	// The nils mean "no publishing, no journaling": positions are
	// tracked in memory either way, and no events leave the library.
	positions := tradewind.NewPositions(posStore, nil, nil)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	// The nil is the event bus: with no bus the adapter publishes nothing.
	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore,
		tradewind.WithOrderStore(orderStore))
	if err != nil {
		panic(err)
	}
	defer func() { _ = adapter.Close() }()

	// Feed the book first: the fill price comes from the book. Without
	// depth a market order cannot fill: it stays NEW and never fills.
	_ = adapter.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
		Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}},
		Timestamp: time.Now(),
	})

	order, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeMarket,
		Quantity:    0.01,
		Price:       50000,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	if err != nil {
		panic(err)
	}

	// Market orders fill asynchronously through the latency buffer:
	// wait for the fill before opening the position from it.
	deadline := time.Now().Add(5 * time.Second)
	for order.Status != tradewind.OrderStatusFilled {
		if time.Now().After(deadline) {
			panic("quickstart: market order did not fill in time")
		}
		time.Sleep(10 * time.Millisecond)
		stored, err := adapter.GetOrderStatus(ctx, order.ID)
		if err != nil {
			panic(err)
		}
		order = stored
	}
	fmt.Printf("order %s: %s, filled %.4f @ %.2f\n", order.ID, order.Status, order.FilledQty, order.AvgFillPrice)

	_, err = positions.OpenPosition(ctx, tradewind.OpenPositionParams{
		UserID:     order.UserID,
		Exchange:   order.Exchange,
		Symbol:     order.Symbol,
		Side:       tradewind.PositionSideLong,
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
		fmt.Printf("open %s %s %.4f @ %.2f, unrealized PnL %.2f\n",
			p.Side, p.Symbol, p.Quantity, p.EntryPrice, p.UnrealizedPnL)
	}
}
```

Output:

```
order paper-...: FILLED, filled 0.0100 @ 50100.00
open LONG BTCUSDT 0.0100 @ 50100.00, unrealized PnL 0.00
```

## Tutorials

### 1. First paper-trading account

Follow the quick start above. It walks through the five steps every
paper-trading account needs:

1. Create the in-memory stores (`NewMemPositionStore`,
   `NewMemOrderStore`, `NewMemSettingsStore`). A restart loses the live
   order book and open orders; persist positions through your own
   `PositionStore` if you need them to survive.
2. Create the positions manager and the risk manager from the stores.
3. Create the simulated adapter from the positions manager and the risk
   manager. The adapter returns an error when the positions manager or
   the risk manager is nil. The nil in the call is the event bus (no
   publishing without one); the order store goes in with
   `WithOrderStore`.
4. Feed the book with `ApplyDepth`. Without market data a market order
   has nothing to fill against.
5. Place the order with `PlaceOrder`, then open the position from the
   fill with `OpenPosition`. A fill does not open a position by itself:
   the adapter fills orders and publishes fill events, and you open
   positions from fills.

Run it with `go run ./examples/quickstart`.

### 2. Positions and risk

This program opens a long position with a stop-loss and a take-profit,
checks the unrealized PnL at a new price, asks risk before the next
trade, and closes at the take-profit.

```go
package main

import (
	"context"
	"fmt"

	"github.com/alibaqbani/tradewind"
)

func main() {
	ctx := context.Background()
	posStore := tradewind.NewMemPositionStore()
	settingsStore := tradewind.NewMemSettingsStore()
	positions := tradewind.NewPositions(posStore, nil, nil)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	pos, err := positions.OpenPosition(ctx, tradewind.OpenPositionParams{
		UserID:     "user-1",
		Exchange:   "binance",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		EntryPrice: 50000,
		Quantity:   0.01,
		StopLoss:   49000,
		TakeProfit: 51000,
	})
	if err != nil {
		panic(err)
	}
	fmt.Println("opened:", pos.Status)

	// The position object you hold is yours to update: UpdatePnL
	// recomputes its unrealized PnL at the new price.
	pos.UpdatePnL(50500)
	fmt.Printf("unrealized PnL at 50500: %.2f\n", pos.UnrealizedPnL)

	// Record the latest price for subscribers and future closes.
	// UpdatePrice does not rewrite the stored position.
	if err := positions.UpdatePrice(ctx, "BTCUSDT", 50500); err != nil {
		panic(err)
	}

	allowed, reason, err := risk.CanTrade(ctx, "user-1", 1000)
	if err != nil {
		panic(err)
	}
	fmt.Printf("can trade 1000: allowed=%v reason=%q\n", allowed, reason)

	closed, err := positions.ClosePosition(ctx, "user-1", pos.ID, 51000, "take-profit")
	if err != nil {
		panic(err)
	}
	fmt.Printf("closed: %s, realized PnL %.2f\n", closed.Status, closed.RealizedPnL)
}
```

Output:

```
opened: OPEN
unrealized PnL at 50500: 4.50
can trade 1000: allowed=false reason="Position size 1000.00 exceeds maximum allowed (100.00, 1% of portfolio)"
closed: CLOSED, realized PnL 9.14
```

Two details matter here. First, the position object you hold is yours
to update: `UpdatePnL` recomputes its unrealized PnL at the new price.
`UpdatePrice` records the latest price for subscribers and future
closes; it does not rewrite the stored position. Second, `CanTrade`
answers before you trade: it returns whether the trade is allowed and
the reason when it is not.

### 3. Custom sizing with the Sizer interface

`Sizer` has one method: `CalculateSize(ctx, setup, accountEquity)`.
Implement it with your own formula and call it directly, or plug it
into the risk manager with `WithSizer`. Without one, the risk manager
uses `DefaultSizer`.

This program sizes the same setup three times: once with a
fixed-fraction sizer (2% of equity on every trade), once with
`DefaultSizer` (volatility-scaled sizing), and once through the risk
manager with the fixed-fraction sizer plugged in.

```go
package main

import (
	"context"
	"errors"
	"fmt"

	"github.com/alibaqbani/tradewind"
)

// fixedFractionSizer sizes every trade as a fixed fraction of equity.
// It ignores the setup's market context on purpose: it shows the
// interface, it does not recommend this formula.
type fixedFractionSizer struct{ fraction float64 }

func (s fixedFractionSizer) CalculateSize(_ context.Context, setup *tradewind.Setup, accountEquity float64) (float64, error) {
	if setup == nil {
		return 0, errors.New("fixed fraction sizer: setup is nil")
	}
	if accountEquity <= 0 {
		return 0, errors.New("fixed fraction sizer: account equity must be positive")
	}
	return accountEquity * s.fraction, nil
}

func main() {
	ctx := context.Background()
	setup := &tradewind.Setup{
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Exchange:   "binance",
		Direction:  tradewind.DirectionLong,
		EntryZone:  [2]float64{50000, 50100},
		StopLoss:   49000,
		Confidence: 0.8,
		Context: tradewind.SetupContext{
			Price:         50000,
			Sigma:         0.02,
			RealizedVol:   0.02,
			BaselineSigma: 0.02,
		},
	}

	mine := fixedFractionSizer{fraction: 0.02}
	size, err := mine.CalculateSize(ctx, setup, 10000)
	fmt.Printf("fixed fraction: %.2f %v\n", size, err)

	def := tradewind.NewDefaultSizer(nil)
	size, err = def.CalculateSize(ctx, setup, 10000)
	fmt.Printf("default sizer: %.2f %v\n", size, err)

	// Plug the custom sizer into the risk manager: it sizes through
	// the fixed-fraction sizer instead of DefaultSizer.
	risk := tradewind.NewRisk(nil, nil, nil, tradewind.WithSizer(mine))
	size, err = risk.SizeFor(ctx, setup, 0.8)
	fmt.Printf("risk manager with custom sizer: %.2f %v\n", size, err)
}
```

Output:

```
fixed fraction: 200.00 <nil>
default sizer: 2500.00 <nil>
risk manager with custom sizer: 200.00 <nil>
```

The fixed-fraction sizer shows the interface; it does not recommend
that formula. For the sizing the risk manager applies, see
[`ExampleDefaultSizer`](example_test.go).

Watch the third call: it passes 0.8, a conviction, where the first
two pass 10000, account equity. `Risk.SizeFor` takes conviction
and reads MaxExposure (the exposure cap) from the user's settings;
`Sizer.CalculateSize` takes equity directly. Passing equity to the risk
manager sizes the trade wrong.

### 4. Bringing your own stores

The library persists through three interfaces: `PositionStore`,
`OrderStore`, and `SettingsStore`. Implement one to replace the
in-memory default. This program implements `SettingsStore` on a
`sync.Map` and wires it into the risk manager and the adapter.

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/alibaqbani/tradewind"
)

// mapSettingsStore is a SettingsStore backed by a sync.Map. It keeps
// settings in memory, exactly like MemSettingsStore, but it shows the
// three methods you implement to bring your own store. An empty Symbols
// list means the settings apply to every symbol.
type mapSettingsStore struct {
	m sync.Map // string -> *tradewind.Settings
}

func (s *mapSettingsStore) GetSettings(_ context.Context, userID string) (*tradewind.Settings, error) {
	v, ok := s.m.Load(userID)
	if !ok {
		return nil, errors.New("map settings store: no settings for user")
	}
	return v.(*tradewind.Settings), nil
}

func (s *mapSettingsStore) SaveSettings(_ context.Context, st *tradewind.Settings) error {
	s.m.Store(st.UserID, st)
	return nil
}

func (s *mapSettingsStore) ListAll(_ context.Context) ([]*tradewind.Settings, error) {
	var out []*tradewind.Settings
	s.m.Range(func(_, v any) bool {
		out = append(out, v.(*tradewind.Settings))
		return true
	})
	return out, nil
}

func main() {
	ctx := context.Background()
	store := &mapSettingsStore{}
	settings := tradewind.NewDefaultSettings("user-1")
	settings.InitialFunds = 100000
	if err := store.SaveSettings(ctx, settings); err != nil {
		panic(err)
	}

	posStore := tradewind.NewMemPositionStore()
	orderStore := tradewind.NewMemOrderStore()
	positions := tradewind.NewPositions(posStore, nil, nil)
	risk := tradewind.NewRisk(posStore, store, nil)
	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, store,
		tradewind.WithOrderStore(orderStore))
	if err != nil {
		panic(err)
	}
	defer func() { _ = adapter.Close() }()

	_ = adapter.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
		Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}},
		Timestamp: time.Now(),
	})

	// A 1 BTC order is about $50,000 notional, above the $10,000 default
	// funds. It fills here only because this store sets InitialFunds
	// to $100,000, which proves the adapter reads settings from it.
	order, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:      "user-1",
		Exchange:    "binance",
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeMarket,
		Quantity:    1,
		Price:       50000,
		TimeInForce: tradewind.TimeInForceGTC,
	})
	if err != nil {
		panic(err)
	}

	// Market orders fill asynchronously through the latency buffer:
	// wait for the fill before reading the filled quantity.
	deadline := time.Now().Add(5 * time.Second)
	for order.Status != tradewind.OrderStatusFilled {
		if time.Now().After(deadline) {
			panic("tutorial 4: market order did not fill in time")
		}
		time.Sleep(10 * time.Millisecond)
		stored, err := adapter.GetOrderStatus(ctx, order.ID)
		if err != nil {
			panic(err)
		}
		order = stored
	}
	fmt.Printf("order: %s, filled %.4f @ %.2f\n", order.Status, order.FilledQty, order.AvgFillPrice)
}
```

Output:

```
order: FILLED, filled 1.0000 @ 50100.02
```

The order proves the adapter reads settings from your store: a 1 BTC
order is about $50,000 notional, above the $10,000 default funds, so it
fills only because this store sets `InitialFunds` to $100,000. The fill
lands a little above the ask: market impact moves the price.

## Usage

One package, one import path. Everything below uses `tradewind`
directly: `tradewind.NewSimulatedAdapter`, `tradewind.NewPositions`,
`tradewind.NewRisk`, and so on. For the full API, see the
[package documentation](https://pkg.go.dev/github.com/alibaqbani/tradewind).

The snippets assume the imports and `ctx` from the quick start. Each
one creates what it needs.

### engine — match orders against a local book

```go
engine := tradewind.NewPaperMatchingEngine(ctx, &tradewind.PaperEngineConfig{
	MakerFeeRate: 0.0002,
	TakerFeeRate: 0.0005,
	LatencyConfig: tradewind.LatencyConfig{
		LatencyFunc: func() time.Duration { return 0 },
	},
})
defer func() { _ = engine.Close() }()

_ = engine.ApplyDepth(&tradewind.Depth{
	Symbol:    "BTCUSDT",
	Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
	Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}},
	Timestamp: time.Now(),
})

order, err := engine.ExecuteOrderDirect(ctx, &tradewind.Order{
	ID:        "mkt-1",
	UserID:    "user-1",
	Symbol:    "BTCUSDT",
	Side:      tradewind.SideBuy,
	Type:      tradewind.OrderTypeMarket,
	Quantity:  2,
	Status:    tradewind.OrderStatusNew,
	CreatedAt: time.Now(),
})
// order.Status == FILLED, order.FilledQty == 2
```

A stop order (`OrderTypeStop`, with `Price` as the stop price) rests
unfilled until a depth update crosses the stop price — the ask at or
above it for a buy, the bid at or below it for a sell — and then
executes as a market order. A stop whose price the current book
already crossed executes at once. Trade prints do not trigger stops.

### positions — open, close, track PnL

```go
positions := tradewind.NewPositions(tradewind.NewMemPositionStore(), nil, nil)

pos, err := positions.OpenPosition(ctx, tradewind.OpenPositionParams{
	UserID:     "user-1",
	Exchange:   "binance",
	Symbol:     "BTCUSDT",
	Side:       tradewind.PositionSideLong,
	EntryPrice: 50000,
	Quantity:   0.01,
})

closed, err := positions.ClosePosition(ctx, "user-1", pos.ID, 51000, "take-profit")
// closed.Status == CLOSED, closed.RealizedPnL holds the result
```

Opening a position rejects an entry price more than 10% from the
context market price; pass `WithPriceSanityBand` to `NewPositions`
to change the band. Moving a stop loss further from entry (widening
it) is rejected by default; pass `WithAllowStopWidening(true)` to
allow it — the stop must still sit on the correct side of entry.

### risk — ask before you trade

```go
posStore := tradewind.NewMemPositionStore()
settingsStore := tradewind.NewMemSettingsStore()
risk := tradewind.NewRisk(posStore, settingsStore, nil)

allowed, reason, err := risk.CanTrade(ctx, "user-1", 1000)
// allowed == false: "Position size 1000.00 exceeds maximum allowed
// (100.00, 1% of portfolio)"
```

The risk manager also holds the circuit breaker, kill switch,
loss-streak throttling and shadow recovery, and sizes
positions through the `Sizer` interface (see settings, stores, sizing
below).

### execution — the simulated adapter

```go
posStore := tradewind.NewMemPositionStore()
settingsStore := tradewind.NewMemSettingsStore()
positions := tradewind.NewPositions(posStore, nil, nil)
risk := tradewind.NewRisk(posStore, settingsStore, nil)
adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
defer func() { _ = adapter.Close() }()

order, err := adapter.PlaceOrder(ctx, &tradewind.Order{
	UserID:      "user-1",
	Exchange:   "binance",
	Symbol:     "BTCUSDT",
	Side:       tradewind.SideBuy,
	Type:       tradewind.OrderTypeLimit,
	Quantity:   0.01,
	Price:      49000,
	TimeInForce: tradewind.TimeInForceGTC,
})

cancelled, err := adapter.CancelOrder(ctx, order.ID)
// cancelled.Status == CANCELLED
```

The adapter implements the `Exchange` interface (see
[Live trading](#live-trading)): the same calls work against a host's
live venue.

### types — settings, stores, sizing

```go
settings := tradewind.NewDefaultSettings("user-1")
// $10,000 paper-trading funds, moderate risk profile

sizer := tradewind.NewDefaultSizer(nil)
size, err := sizer.CalculateSize(ctx, &tradewind.Setup{
	UserID:     "user-1",
	Symbol:     "BTCUSDT",
	Exchange:   "binance",
	Direction:  tradewind.DirectionLong,
	EntryZone:  [2]float64{50000, 50100},
	StopLoss:   49000,
	Confidence: 0.8,
	Context: tradewind.SetupContext{
		Price:         50000,
		Sigma:         0.02,
		RealizedVol:   0.02,
		BaselineSigma: 0.02,
	},
}, 10000)
// size == 2500.00
```

## Backtesting

Replay historical candles through your strategy with the `backtest`
subpackage. You implement two things: a `Strategy` that returns an
action per candle (open long, open short, close, or nothing) and a
`HistoryStore` that supplies the candles (`MemHistoryStore` is
provided). The harness executes through the simulated adapter, tracks
the one open position, evaluates stop-loss and take-profit on each
candle's high and low, and returns trades, P&L, win rate, profit
factor, max drawdown, Sharpe ratio, and an equity curve. A runnable
demo is in [`examples/backtest`](examples/backtest)
(`go run ./examples/backtest`).

```go
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/alibaqbani/tradewind/backtest"
)

// A strategy that buys on the first candle and holds.
type buyFirst struct{}

func (buyFirst) OnCandle(_ context.Context, state backtest.State) (backtest.Action, error) {
	if len(state.Candles) == 1 {
		return backtest.Action{Kind: backtest.ActionOpenLong, Quantity: 0.1}, nil
	}
	return backtest.Action{Kind: backtest.ActionNone}, nil
}

func main() {
	ctx := context.Background()
	day := 24 * time.Hour
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	candles := []backtest.Candle{
		{Time: start, Open: 50000, High: 50100, Low: 49900, Close: 50000, Volume: 100},
		{Time: start.Add(day), Open: 50000, High: 51100, Low: 49900, Close: 51000, Volume: 100},
		{Time: start.Add(2 * day), Open: 51000, High: 52100, Low: 50900, Close: 52000, Volume: 100},
	}

	store := backtest.NewMemHistoryStore()
	store.Add("binance", "BTCUSDT", candles...)

	engine := backtest.NewEngine(store)
	res, err := engine.Replay(ctx, backtest.Request{
		Exchange: "binance",
		Symbol:   "BTCUSDT",
		Start:    candles[0].Time,
		End:      candles[len(candles)-1].Time,
		Strategy: buyFirst{},
	})
	if err != nil {
		panic(err)
	}
	fmt.Printf("trades %d net %.2f win %.0f%%\n", res.TotalTrades, res.NetProfit, res.WinRate*100)
}
```

Output:

```
trades 1 net 188.45 win 100%
```

The net is below the naive $200 (0.1 BTC from 50000 to 52000):
spread, exit slippage and fees take the rest. `res` also carries `WinRate`,
`MaxDrawdown`, `Trades`, and `EquityCurve`.

The harness is single-position and deterministic: same candles, same
strategy, same result. It makes no network calls. Stops are checked
before the strategy sees the candle, so the strategy never acts on a
position that already stopped out, and the strategy never sees future
candles.

## Market data feed

Stream live trades and top-of-book depth from the public Binance
WebSocket streams with the `feed` subpackage. One connection carries
every subscription; the client reconnects with backoff and
resubscribes automatically when the server drops the connection
(Binance closes a connection after 24 hours). A runnable demo is in
[`examples/feed`](examples/feed) (`go run ./examples/feed`); it needs
network and is run by hand, so CI does not run it.

```go
package main

import (
	"context"
	"fmt"
	"time"

	"github.com/alibaqbani/tradewind/feed"
)

func main() {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	client := feed.NewClient(feed.Config{})
	if err := client.Connect(ctx); err != nil {
		panic(err)
	}
	defer func() { _ = client.Close() }()

	if err := client.SubscribeTrade(ctx, "BTCUSDT"); err != nil {
		panic(err)
	}
	if err := client.SubscribeDepth(ctx, "BTCUSDT", 20); err != nil {
		panic(err)
	}

	// Read three events, then stop. The full demo in examples/feed
	// runs until interrupted instead.
	for i := 0; i < 3; i++ {
		select {
		case ev := <-client.Events():
			switch ev.Kind {
			case feed.KindTrade:
				fmt.Printf("trade %s %.2f x %.4f (%s)\n",
					ev.Trade.Symbol, ev.Trade.Price, ev.Trade.Quantity, ev.Trade.Side)
			case feed.KindDepth:
				bid, ask := ev.Depth.BestBidAsk()
				fmt.Printf("depth %s bid %.2f ask %.2f spread %.2f\n",
						ev.Depth.Symbol, bid, ask, ev.Depth.Spread())
			}
		case <-ctx.Done():
			fmt.Println("timed out waiting for events")
			return
		}
	}
	fmt.Printf("stopped, %d events dropped\n", client.Dropped())
}
```

Trades arrive as `tradewind.Trade` (price, quantity, side, time) and
depth as `tradewind.Depth` (top 5, 10 or 20 levels; 0 means 20). The
feed is market data only: it never places an order, holds no API keys,
and reads no account data. If the host reads slowly and the events
channel fills, the newest event is dropped and counted (see
`Dropped`); a slow host never blocks the read loop.

## Live trading

tradewind never places a live order itself, but the `Exchange`
interface is the port a host implements to run real orders against a
venue:

```go
type Exchange interface {
	Name() string
	PlaceOrder(ctx context.Context, order *tradewind.Order) (*tradewind.Order, error)
	CancelOrder(ctx context.Context, orderID string) (*tradewind.Order, error)
	GetOrderStatus(ctx context.Context, orderID string) (*tradewind.Order, error)
	Balances(ctx context.Context, userID string) ([]tradewind.Balance, error)
}
```

Implement it with your own venue client and your own API keys; the
root package never calls a network and never sees a key (the `feed`
subpackage is the only part that dials a network, and it needs no key).
The simulated adapter implements `Exchange` against the paper engine, so logic
written against the interface runs unchanged on paper and live — the
same `PlaceOrder`, the same `Balances`. `Balance` is one asset on the
account: `Asset`, `Available`, `Frozen`, `Total`.

What the interface deliberately leaves out: market data (stream Trade
and Depth with the `feed` subpackage and apply them with
`SimulatedAdapter.ApplyDepth`), connection lifecycle (your adapter
connects and health-checks itself), positions (paper positions live in
the `PositionStore`; a live host syncs its own positions there), and
symbol rules (precision and limits come from `Settings` and
`PrecisionValidator`). `CancelOrder` and `GetOrderStatus` take only the
order ID: a live adapter resolves the symbol from its own order
records, because venues key cancels and status lookups by symbol and
order ID. The paper engine's built-in defaults use Binance values
(latency profile, default settings); `Exchange` itself is
venue-agnostic — a host names its venue in `Name()`, sets
`Settings.ExchangeName` to it, and supplies its own latency profile
with `LatencyConfig.Profile` when the default does not fit.

## Layout

One flat package, files named by concern:

- Engine: `engine.go`, `orderbook.go`, `queue_tracker.go`,
  `latency.go`, `impact.go`, `margin.go`, `precision.go` — order
  matching, order book, queue tracking, latency, market impact,
  margin, precision rules.
- Positions: `positions.go` — open/close/partial close, stop-loss
  and take-profit, PnL tracking.
- Risk: `risk.go`, `circuit_breaker.go`, `kill_switch.go`,
  `shadow.go`, `throttles.go`, `default_sizer.go` —
  circuit breaker, kill switch, throttling, shadow recovery,
  DefaultSizer.
- Execution: `adapter.go` — the simulated adapter wires the engine,
  positions and risk together. `enforcer.go` — the risk enforcer,
  wired in by the host (construct it, feed it prices, run `Start`).
- Shared types and interfaces: `market.go`, `position.go`,
  `settings.go`, `setup.go`, `limits.go`, `interfaces.go`, `exchange.go`,
  `types.go`, `logger.go`, `sizer.go`.
- In-memory stores: `position_store.go`, `settings_store.go`,
  `risk_store.go`, `execution_store.go`.
- Backtesting: `backtest/` — replay engine, `Strategy` and
  `HistoryStore` interfaces, results and metrics;
  `examples/backtest/` — the moving-average demo.
- Market-data feed: `feed/` — Binance public WebSocket client:
  connect, reconnect, subscribe, event delivery;
  `examples/feed/` — the live stream demo (needs network, run by hand).

The logging helpers `LogError`, `LogWarn`, `LogInfo` and `LogActivity`
share the one logger installed with `SetLogger`.

## Rules that shape v1

- **Stop orders trigger on depth.** A `STOP` order rests until a
  depth update crosses its stop price, then executes as a market
  order. There is no `STOP_LIMIT` type and no separate `StopPrice`
  field: `Price` carries the stop price.
- **No setups executed.** The library sizes a minimal `Setup` for risk
  checks but never executes one; `ExecuteSetup` stays in the host
  application.
- **In-memory by default.** `MemPositionStore`, `MemOrderStore` and
  `MemSettingsStore` are provided. Bring your own store by implementing
  `PositionStore`, `OrderStore` or `SettingsStore`.
- **Logging is host-provided.** Call `SetLogger` with your `Logger`
  implementation for the process-global default; with none set the
  library is silent. A component also takes its own logger through its
  `With*Logger` option (`WithPositionsLogger`, `WithRiskLogger`,
  `WithEnforcerLogger`, `WithKillSwitchLogger`,
  `WithCircuitBreakerLogger`, `WithShadowLogger`, `Throttler.SetLogger`,
  `feed.Config.Logger`), so a host running two adapters can separate
  their logs; without one the component falls back to the global
  logger.
- **A fill does not open a position.** The adapter fills orders and
  publishes fill events; the host opens positions from fills (see the
  quick start).
- **Backtesting is single-position.** The harness holds at most one
  open position, enters with market orders, and evaluates stops on
  each candle's high and low. The strategy decides; the harness
  executes.

## Documentation

Full API reference:
[pkg.go.dev/github.com/alibaqbani/tradewind](https://pkg.go.dev/github.com/alibaqbani/tradewind)
(the docs render once the first version is tagged; see
[CHANGELOG.md](CHANGELOG.md)). The
[`Example` functions](example_test.go) in the test files are executable
documentation for the main API paths.

## Supported Go versions

Go 1.27.4+ — the only version CI tests (see
[.github/workflows/ci.yml](.github/workflows/ci.yml)). The module
declares `go 1.27`.

## Troubleshooting

**`go get` fails with "repository not found" or "module not found".**
The repository is private until flip day; the Go proxy cannot see it
yet. After the repository goes public, `go get
github.com/alibaqbani/tradewind` works as documented in
[Install](#install).

**`go` complains the module requires Go 1.27.** Install Go 1.27.4+.
The module declares `go 1.27` and CI tests only that version.

**A market order stays `NEW`.** Market orders return `NEW` right away
and are matched after the simulated latency delay, like limit orders.
With no depth in the book a market order has nothing to fill against,
so it stays `NEW` and never fills instead of failing: feed the book
with `ApplyDepth` first. With only partial depth it fills what the
book has and the unfilled remainder is cancelled.

**A market order ends `CANCELLED` after a partial fill.** A market
order does not rest on the book: it fills what the book has and the
unfilled remainder is cancelled, so the order reaches a terminal state
instead of staying `PARTIALLY_FILLED`. The fill event carries
`IsFull=false` and the filled quantity.

**A fill does not open a position.** The adapter fills orders and
publishes fill events; you open positions from fills with
`OpenPosition` (see the quick start). If you never call it, `ListOpen`
stays empty even though the order is `FILLED`.

**`GetOrderStatus` returns `ErrOrderNotFound` for an unknown order.**
Without an order store the adapter keeps no orders, so every lookup
fails. Pass the store with `WithOrderStore` so statuses come from real
orders.

**`UpdatePrice` does not change the position you hold.** It records
the latest price for subscribers and future closes; it does not
rewrite the stored position. Call `UpdatePnL` on the position object
you hold to recompute its unrealized P&L, or fetch the position again.

**`ErrInsufficientFunds` on `PlaceOrder`.** The order notional, added
to the notional already committed to open positions and open orders,
exceeds the user's paper funds (default $10,000). Reduce the order
quantity or raise `Settings.InitialFunds`.

**`ErrNoReferencePrice` on `PlaceOrder`.** The funds check cannot price
the order: no order price is set and the book holds no price for the
symbol. Feed market data with `ApplyDepth` first, or set the order
price.

**A limit order stays `NEW`.** Limit orders return `NEW` right away and
are matched after the simulated latency delay. If it still has not
filled, it rests in the book until the market reaches its price:
check the price against the book. A post-only limit that would cross
the book is rejected immediately with `ErrPostOnlyWouldCross`.

**`Risk.SizeFor` sizes the trade wrong.** It takes conviction
(0 to 1.1), not account equity: `Sizer.CalculateSize` takes equity,
`Risk.SizeFor` reads MaxExposure (the exposure cap) from the user's
settings and takes conviction instead. Passing equity here sizes the trade wrong.

**Backtest fails with `ErrNoCandles`.** No candles are in the store
for the requested range. Add candles with `MemHistoryStore.Add` or
widen `Request.Start` / `Request.End`.

**Backtest entry fails with `ErrInsufficientFunds`.** The order
notional (quantity × price) exceeds the replay's `InitialFunds`
(default $10,000). Lower the action's quantity or raise
`Config.InitialFunds`. An open action with no quantity is skipped
unless `Config.DefaultQuantity` is set.

**The feed example fails to connect.** It needs network: the public
Binance streams must be reachable from your machine. Check the
network and any proxy. It is not run in CI for exactly this reason.
Once connected, Binance closes a connection after 24 hours; the
client reconnects with backoff and resubscribes automatically.

## Contributing

See [CONTRIBUTING.md](CONTRIBUTING.md). Bug reports and feature requests
use the issue templates; pull requests go against `main` and must keep
`gofmt -l .`, `go vet ./...`, `go mod tidy`, `go test -race -count=1 ./...`,
the example programs, `govulncheck` and `golangci-lint run ./...` clean.

## License

MIT — see [LICENSE](LICENSE).
