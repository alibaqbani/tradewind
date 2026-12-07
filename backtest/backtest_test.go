package backtest

import (
	"context"
	"errors"
	"math"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

type funcStrategy func(ctx context.Context, state State) (Action, error)

func (f funcStrategy) OnCandle(ctx context.Context, state State) (Action, error) {
	return f(ctx, state)
}

// candles builds a candle series from closes: each candle opens at its
// close, ranges 0.5 each side, volume 1000, one day apart.
func candles(t0 time.Time, closes ...float64) []Candle {
	out := make([]Candle, 0, len(closes))
	for i, close := range closes {
		out = append(out, Candle{
			Time:   t0.Add(time.Duration(i) * 24 * time.Hour),
			Open:   close,
			High:   close + 0.5,
			Low:    close - 0.5,
			Close:  close,
			Volume: 1000,
		})
	}
	return out
}

func storeWith(t *testing.T, exchange, symbol string, cs []Candle) *MemHistoryStore {
	t.Helper()
	s := NewMemHistoryStore()
	s.Add(exchange, symbol, cs...)
	return s
}

func replayReq(strategy Strategy) Request {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return Request{
		Exchange: "binance",
		Symbol:   "BTCUSDT",
		Start:    t0,
		End:      t0.Add(30 * 24 * time.Hour),
		Strategy: strategy,
	}
}

// TestReplayBuyAndHoldRising asserts prices and P&L to 1e-4: entries fill at the book price plus the engine's deterministic ~1.3e-5 market impact, so tighter tolerances would pin the impact model rather than the harness.
func TestReplayBuyAndHoldRising(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 101, 102, 103, 104)
	engine := NewEngine(storeWith(t, "binance", "BTCUSDT", cs))

	strategy := funcStrategy(func(_ context.Context, state State) (Action, error) {
		if len(state.Candles) == 1 {
			return Action{Kind: ActionOpenLong, Quantity: 1}, nil
		}
		return Action{Kind: ActionNone}, nil
	})

	res, err := engine.Replay(context.Background(), replayReq(strategy))
	require.NoError(t, err)
	require.NotNil(t, res)

	// Entry fills at the ask, 100 * (1 + 0.00025) = 100.025, plus the
	// engine's market impact (~1.3e-5 at the default book depth).
	// Entry fee: 100.025 * 0.0005 = 0.0500125.
	// Exit at the last close with adverse slippage: 104 * 0.999 = 103.896.
	// Exit fee: 103.896 * 0.0005 = 0.051948.
	// Gross P&L: 103.896 - 100.025 = 3.871.
	// Net P&L: 3.871 - (0.0500125 + 0.051948) = 3.7690395.
	require.Len(t, res.Trades, 1)
	trade := res.Trades[0]
	require.Equal(t, "LONG", trade.Side)
	require.InDelta(t, 100.025, trade.EntryPrice, 1e-4)
	require.GreaterOrEqual(t, trade.EntryPrice, 100.025)
	require.InDelta(t, 103.896, trade.ExitPrice, 1e-4)
	require.InDelta(t, 1.0, trade.Quantity, 1e-9)
	require.InDelta(t, 3.7690395, trade.PnL, 1e-4)
	require.Equal(t, "END_OF_DATA", trade.Reason)
	require.Equal(t, cs[0].Time, trade.EntryTime)
	require.Equal(t, cs[4].Time, trade.ExitTime)
	require.InDelta(t, 4*24*60*60.0, trade.DurationSeconds, 1e-9)

	require.Equal(t, 1, res.TotalTrades)
	require.Equal(t, 1, res.Wins)
	require.Equal(t, 0, res.Losses)
	require.InDelta(t, 1.0, res.WinRate, 1e-9)
	require.InDelta(t, 99.99, res.ProfitFactor, 1e-9)
	require.InDelta(t, 3.7690395, res.NetProfit, 1e-4)
	require.InDelta(t, 10003.7690395, res.FinalEquity, 1e-4)
	require.InDelta(t, 0.1019605, res.TotalFees, 1e-4)
	// The equity dips once, on the first candle, then rises.
	require.InDelta(t, 0.001250125, res.MaxDrawdown, 1e-4)
	require.Greater(t, res.SharpeRatio, 0.0)
	require.False(t, math.IsNaN(res.SharpeRatio) || math.IsInf(res.SharpeRatio, 0))

	// One equity point per candle; the last point is the post-close equity.
	require.Len(t, res.EquityCurve, 5)
	require.InDelta(t, 9999.8749875, res.EquityCurve[0].Equity, 1e-4)
	require.InDelta(t, 10000.8744875, res.EquityCurve[1].Equity, 1e-4)
	require.InDelta(t, 10001.8739875, res.EquityCurve[2].Equity, 1e-4)
	require.InDelta(t, 10002.8734875, res.EquityCurve[3].Equity, 1e-4)
	require.InDelta(t, 10003.7690395, res.EquityCurve[4].Equity, 1e-4)
}

func TestReplayStopLoss(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 101, 99, 98)
	engine := NewEngine(storeWith(t, "binance", "BTCUSDT", cs))

	strategy := funcStrategy(func(_ context.Context, state State) (Action, error) {
		if len(state.Candles) == 1 {
			return Action{Kind: ActionOpenLong, Quantity: 1, StopLoss: 99.5}, nil
		}
		return Action{Kind: ActionNone}, nil
	})

	res, err := engine.Replay(context.Background(), replayReq(strategy))
	require.NoError(t, err)

	// The third candle's low (98.5) reaches the stop, so the exit
	// happens at 99.5 with adverse slippage: 99.5 * 0.999 = 99.4005.
	// Gross P&L: 99.4005 - 100.025 = -0.6245.
	// Fees: 0.0500125 + (99.4005 * 0.0005) = 0.09971275.
	// Net P&L: -0.6245 - 0.09971275 = -0.72421275.
	require.Len(t, res.Trades, 1)
	trade := res.Trades[0]
	require.InDelta(t, 100.025, trade.EntryPrice, 1e-4)
	require.InDelta(t, 99.4005, trade.ExitPrice, 1e-4)
	require.InDelta(t, -0.72421275, trade.PnL, 1e-4)
	require.Equal(t, "STOP_LOSS", trade.Reason)
	require.Equal(t, cs[0].Time, trade.EntryTime)
	require.Equal(t, cs[2].Time, trade.ExitTime)
	require.Equal(t, 0, res.Wins)
	require.Equal(t, 1, res.Losses)
	require.InDelta(t, 0.0, res.WinRate, 1e-9)
	require.InDelta(t, 0.0, res.ProfitFactor, 1e-9)
	require.InDelta(t, -0.72421275, res.NetProfit, 1e-4)
}

func TestReplayTakeProfit(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 101, 102.5)
	engine := NewEngine(storeWith(t, "binance", "BTCUSDT", cs))

	strategy := funcStrategy(func(_ context.Context, state State) (Action, error) {
		if len(state.Candles) == 1 {
			return Action{Kind: ActionOpenLong, Quantity: 1, TakeProfit: 102}, nil
		}
		return Action{Kind: ActionNone}, nil
	})

	res, err := engine.Replay(context.Background(), replayReq(strategy))
	require.NoError(t, err)

	// The third candle's high (103) reaches the take-profit, so the
	// exit happens at 102 with adverse slippage: 102 * 0.999 = 101.898.
	// A take-profit exit pays the maker fee (0.0002), not the taker fee.
	// Gross P&L: 101.898 - 100.025 = 1.873.
	// Fees: 0.0500125 + (101.898 * 0.0002) = 0.0703921.
	// Net P&L: 1.873 - 0.0703921 = 1.8026079.
	require.Len(t, res.Trades, 1)
	trade := res.Trades[0]
	require.InDelta(t, 101.898, trade.ExitPrice, 1e-4)
	require.InDelta(t, 1.8026079, trade.PnL, 1e-4)
	require.Equal(t, "TAKE_PROFIT", trade.Reason)
	require.Equal(t, 1, res.Wins)
	require.InDelta(t, 1.8026079, res.NetProfit, 1e-4)
}

func TestReplayStrategyExit(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 101, 102, 103)
	engine := NewEngine(storeWith(t, "binance", "BTCUSDT", cs))

	strategy := funcStrategy(func(_ context.Context, state State) (Action, error) {
		switch len(state.Candles) {
		case 1:
			return Action{Kind: ActionOpenLong, Quantity: 1}, nil
		case 3:
			return Action{Kind: ActionClose}, nil
		default:
			return Action{Kind: ActionNone}, nil
		}
	})

	res, err := engine.Replay(context.Background(), replayReq(strategy))
	require.NoError(t, err)

	// Exit at the third candle's close with adverse slippage:
	// 102 * 0.999 = 101.898. Gross P&L: 101.898 - 100.025 = 1.873.
	// Fees: 0.0500125 + (101.898 * 0.0005) = 0.1009615.
	// Net P&L: 1.873 - 0.1009615 = 1.7720385.
	require.Len(t, res.Trades, 1)
	trade := res.Trades[0]
	require.InDelta(t, 101.898, trade.ExitPrice, 1e-4)
	require.InDelta(t, 1.7720385, trade.PnL, 1e-4)
	require.Equal(t, "STRATEGY_EXIT", trade.Reason)
	require.Equal(t, cs[2].Time, trade.ExitTime)
	// No open position at the end: the last equity point is the final equity.
	require.InDelta(t, res.FinalEquity, res.EquityCurve[len(res.EquityCurve)-1].Equity, 1e-4)
}

func TestReplayShortFalling(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 99, 98)
	engine := NewEngine(storeWith(t, "binance", "BTCUSDT", cs))

	strategy := funcStrategy(func(_ context.Context, state State) (Action, error) {
		if len(state.Candles) == 1 {
			return Action{Kind: ActionOpenShort, Quantity: 1}, nil
		}
		return Action{Kind: ActionNone}, nil
	})

	res, err := engine.Replay(context.Background(), replayReq(strategy))
	require.NoError(t, err)

	// Short entry fills at the bid, 100 * (1 - 0.00025) = 99.975, less
	// the engine's market impact.
	// Entry fee: 99.975 * 0.0005 = 0.0499875.
	// Exit at the last close with adverse slippage for a short:
	// 98 * 1.001 = 98.098. Exit fee: 98.098 * 0.0005 = 0.049049.
	// Gross P&L: 99.975 - 98.098 = 1.877.
	// Net P&L: 1.877 - (0.0499875 + 0.049049) = 1.7779635.
	require.Len(t, res.Trades, 1)
	trade := res.Trades[0]
	require.Equal(t, "SHORT", trade.Side)
	require.InDelta(t, 99.975, trade.EntryPrice, 1e-4)
	require.LessOrEqual(t, trade.EntryPrice, 99.975)
	require.InDelta(t, 98.098, trade.ExitPrice, 1e-4)
	require.InDelta(t, 1.7779635, trade.PnL, 1e-4)
	require.Equal(t, 1, res.Wins)
	require.InDelta(t, 1.7779635, res.NetProfit, 1e-4)
}

func TestReplayLosingBuyAndHold(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 99, 98, 97, 96)
	engine := NewEngine(storeWith(t, "binance", "BTCUSDT", cs))

	strategy := funcStrategy(func(_ context.Context, state State) (Action, error) {
		if len(state.Candles) == 1 {
			return Action{Kind: ActionOpenLong, Quantity: 1}, nil
		}
		return Action{Kind: ActionNone}, nil
	})

	res, err := engine.Replay(context.Background(), replayReq(strategy))
	require.NoError(t, err)
	require.Len(t, res.Trades, 1)
	require.Less(t, res.Trades[0].PnL, 0.0)
	require.Equal(t, 0, res.Wins)
	require.Equal(t, 1, res.Losses)
	require.InDelta(t, 0.0, res.WinRate, 1e-9)
	require.InDelta(t, 0.0, res.ProfitFactor, 1e-9)
	require.Less(t, res.NetProfit, 0.0)
	require.Less(t, res.FinalEquity, 10000.0)
	require.Greater(t, res.MaxDrawdown, 0.0)
}

func TestReplaySinglePosition(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 101, 102, 103, 104)
	engine := NewEngine(storeWith(t, "binance", "BTCUSDT", cs))

	strategy := funcStrategy(func(_ context.Context, state State) (Action, error) {
		if len(state.Candles) == len(cs) {
			return Action{Kind: ActionClose}, nil
		}
		return Action{Kind: ActionOpenLong, Quantity: 1}, nil
	})

	res, err := engine.Replay(context.Background(), replayReq(strategy))
	require.NoError(t, err)
	// Only the first open counts; the rest are ignored while in a position.
	require.Len(t, res.Trades, 1)
	require.Equal(t, "STRATEGY_EXIT", res.Trades[0].Reason)
}

func TestReplayCloseWhenFlatIsNoop(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 101, 102)
	engine := NewEngine(storeWith(t, "binance", "BTCUSDT", cs))

	strategy := funcStrategy(func(_ context.Context, state State) (Action, error) {
		return Action{Kind: ActionClose}, nil
	})

	res, err := engine.Replay(context.Background(), replayReq(strategy))
	require.NoError(t, err)
	require.Empty(t, res.Trades)
	require.Equal(t, 0, res.TotalTrades)
	require.InDelta(t, 10000.0, res.FinalEquity, 1e-9)
	require.InDelta(t, 0.0, res.MaxDrawdown, 1e-9)
	require.Len(t, res.EquityCurve, 3)
}

func TestReplayDefaultQuantity(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 101, 102)
	engine := NewEngine(storeWith(t, "binance", "BTCUSDT", cs))

	strategy := funcStrategy(func(_ context.Context, state State) (Action, error) {
		if len(state.Candles) == 1 {
			return Action{Kind: ActionOpenLong}, nil
		}
		return Action{Kind: ActionNone}, nil
	})

	req := replayReq(strategy)
	req.Config.DefaultQuantity = 2
	res, err := engine.Replay(context.Background(), req)
	require.NoError(t, err)
	require.Len(t, res.Trades, 1)
	require.InDelta(t, 2.0, res.Trades[0].Quantity, 1e-9)

	req.Config.DefaultQuantity = 0
	res, err = engine.Replay(context.Background(), req)
	require.NoError(t, err)
	require.Empty(t, res.Trades)
}

func TestReplayErrors(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 101)
	never := funcStrategy(func(_ context.Context, state State) (Action, error) {
		return Action{Kind: ActionNone}, nil
	})

	engine := NewEngine(NewMemHistoryStore())
	_, err := engine.Replay(context.Background(), replayReq(never))
	require.ErrorIs(t, err, ErrNoCandles)

	engine = NewEngine(storeWith(t, "binance", "BTCUSDT", cs))
	_, err = engine.Replay(context.Background(), replayReq(nil))
	require.ErrorIs(t, err, ErrNoStrategy)

	engine = NewEngine(nil)
	_, err = engine.Replay(context.Background(), replayReq(never))
	require.ErrorIs(t, err, ErrStoreNil)

	engine = NewEngine(storeWith(t, "binance", "BTCUSDT", cs))
	req := replayReq(never)
	req.Start, req.End = req.End, req.Start
	_, err = engine.Replay(context.Background(), req)
	require.Error(t, err)

	req = replayReq(never)
	req.Symbol = ""
	_, err = engine.Replay(context.Background(), req)
	require.Error(t, err)

	bogus := funcStrategy(func(_ context.Context, state State) (Action, error) {
		return Action{Kind: "BOGUS"}, nil
	})
	_, err = engine.Replay(context.Background(), replayReq(bogus))
	require.Error(t, err)

	failing := funcStrategy(func(_ context.Context, state State) (Action, error) {
		return Action{}, errors.New("strategy broke")
	})
	_, err = engine.Replay(context.Background(), replayReq(failing))
	require.ErrorContains(t, err, "strategy broke")

	big := funcStrategy(func(_ context.Context, state State) (Action, error) {
		if len(state.Candles) == 1 {
			return Action{Kind: ActionOpenLong, Quantity: 1000}, nil
		}
		return Action{Kind: ActionNone}, nil
	})
	_, err = engine.Replay(context.Background(), replayReq(big))
	require.Error(t, err)
}

func TestReplayInvalidCandle(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	good := Candle{Time: t0, Open: 100, High: 101, Low: 99, Close: 100, Volume: 1000}
	cases := map[string]Candle{
		"high below low":   {Time: t0, Open: 100, High: 99, Low: 100, Close: 100, Volume: 1000},
		"open above high":  {Time: t0, Open: 102, High: 101, Low: 99, Close: 100, Volume: 1000},
		"open below low":   {Time: t0, Open: 98, High: 101, Low: 99, Close: 100, Volume: 1000},
		"close above high": {Time: t0, Open: 100, High: 101, Low: 99, Close: 102, Volume: 1000},
		"close below low":  {Time: t0, Open: 100, High: 101, Low: 99, Close: 98, Volume: 1000},
		"negative volume":  {Time: t0, Open: 100, High: 101, Low: 99, Close: 100, Volume: -1},
		"zero close":       {Time: t0, Open: 100, High: 101, Low: 99, Close: 0, Volume: 1000},
	}
	never := funcStrategy(func(_ context.Context, state State) (Action, error) {
		return Action{Kind: ActionNone}, nil
	})
	for name, bad := range cases {
		t.Run(name, func(t *testing.T) {
			store := storeWith(t, "binance", "BTCUSDT", []Candle{bad, good})
			engine := NewEngine(store)
			_, err := engine.Replay(context.Background(), replayReq(never))
			require.Error(t, err)
		})
	}
}

func TestResultWinRateBreakeven(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cs := candles(t0, 100, 101)
	equity := []EquityPoint{
		{Time: t0, Equity: 10000},
		{Time: t0.Add(24 * time.Hour), Equity: 10005},
	}

	// One win, one loss, one breakeven: the breakeven counts in
	// TotalTrades but in neither Wins nor Losses, so the win rate is
	// 1 / (1 + 1), not 1 / 3.
	r := &replay{
		req:       Request{Exchange: "binance", Symbol: "BTCUSDT"},
		initial:   10000,
		realised:  5,
		totalFees: 1,
		trades:    []Trade{{PnL: 10}, {PnL: 0}, {PnL: -5}},
		equity:    equity,
	}
	res := r.result(cs)
	require.Equal(t, 3, res.TotalTrades)
	require.Equal(t, 1, res.Wins)
	require.Equal(t, 1, res.Losses)
	require.InDelta(t, 0.5, res.WinRate, 1e-9)
	require.InDelta(t, 5.0, res.NetProfit, 1e-9)

	// All breakeven: no decided trades, so the win rate is 0 rather
	// than a division by zero.
	r = &replay{
		req:       Request{Exchange: "binance", Symbol: "BTCUSDT"},
		initial:   10000,
		realised:  0,
		totalFees: 0,
		trades:    []Trade{{PnL: 0}},
		equity:    equity,
	}
	res = r.result(cs)
	require.Equal(t, 1, res.TotalTrades)
	require.Equal(t, 0, res.Wins)
	require.Equal(t, 0, res.Losses)
	require.InDelta(t, 0.0, res.WinRate, 1e-9)
}

func TestProfitFactor(t *testing.T) {
	require.InDelta(t, 2.0, profitFactor(100, 50), 1e-9)
	require.InDelta(t, 99.99, profitFactor(100, 0), 1e-9)
	require.InDelta(t, 0.0, profitFactor(0, 0), 1e-9)
	require.InDelta(t, 0.0, profitFactor(0, 50), 1e-9)
}

func TestMaxDrawdown(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	curve := []EquityPoint{
		{Time: t0, Equity: 10000},
		{Time: t0.Add(24 * time.Hour), Equity: 9000},
		{Time: t0.Add(48 * time.Hour), Equity: 9500},
		{Time: t0.Add(72 * time.Hour), Equity: 8000},
	}
	require.InDelta(t, 20.0, maxDrawdown(curve, 10000), 1e-9)
	require.InDelta(t, 0.0, maxDrawdown(curve[:1], 10000), 1e-9)
	require.InDelta(t, 0.0, maxDrawdown(nil, 10000), 1e-9)
}

func TestSharpeRatio(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	// Fewer than two points: no returns, Sharpe is 0.
	require.InDelta(t, 0.0, sharpeRatio([]EquityPoint{{Time: t0, Equity: 10000}}, 252), 1e-9)
	// Flat curve: returns do not vary, Sharpe is 0.
	flat := []EquityPoint{
		{Time: t0, Equity: 10000},
		{Time: t0.Add(24 * time.Hour), Equity: 10000},
		{Time: t0.Add(48 * time.Hour), Equity: 10000},
	}
	require.InDelta(t, 0.0, sharpeRatio(flat, 252), 1e-9)
	rising := []EquityPoint{
		{Time: t0, Equity: 10000},
		{Time: t0.Add(24 * time.Hour), Equity: 10100},
		{Time: t0.Add(48 * time.Hour), Equity: 10200},
		{Time: t0.Add(72 * time.Hour), Equity: 10300},
	}
	require.Greater(t, sharpeRatio(rising, 252), 0.0)
}

func TestPeriodsPerYear(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	daily := []Candle{
		{Time: t0, Close: 100},
		{Time: t0.Add(24 * time.Hour), Close: 101},
		{Time: t0.Add(48 * time.Hour), Close: 102},
	}
	require.InDelta(t, 365.0, periodsPerYear(daily), 1e-9)
	hourly := []Candle{
		{Time: t0, Close: 100},
		{Time: t0.Add(time.Hour), Close: 101},
		{Time: t0.Add(2 * time.Hour), Close: 102},
	}
	require.InDelta(t, 365.0*24.0, periodsPerYear(hourly), 1e-9)
	require.InDelta(t, 0.0, periodsPerYear(nil), 1e-9)
	require.InDelta(t, 0.0, periodsPerYear(daily[:1]), 1e-9)
}
