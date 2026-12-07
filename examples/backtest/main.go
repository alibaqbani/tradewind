// Command backtest is the runnable backtest example: a moving-average
// crossover demo strategy over hard-coded candles.
//
// DEMO ONLY: the strategy is a trivial teaching example, not a trading
// strategy. It buys when the 3-candle average crosses above the
// 5-candle average and sells when it crosses back below. Do not trade
// with it.
//
// Run it with: go run ./examples/backtest
package main

import (
	"context"
	"fmt"
	"log"
	"time"

	"github.com/alibaqbani/tradewind/backtest"
)

// smaCrossover buys when the fast average crosses above the slow
// average and sells when it crosses back below.
type smaCrossover struct {
	fast int
	slow int
}

// OnCandle implements backtest.Strategy: it returns ActionOpenLong when
// the fast average crosses above the slow average, ActionClose when it
// crosses back below, and ActionNone otherwise.
func (s smaCrossover) OnCandle(_ context.Context, state backtest.State) (backtest.Action, error) {
	closes := state.Candles
	if len(closes) < s.slow+1 {
		return backtest.Action{Kind: backtest.ActionNone}, nil
	}
	fast, slow := average(closes, s.fast), average(closes, s.slow)
	prevFast, prevSlow := average(closes[:len(closes)-1], s.fast), average(closes[:len(closes)-1], s.slow)

	if prevFast <= prevSlow && fast > slow && state.Position == nil {
		// A bracketed trade would add StopLoss/TakeProfit here; stops
		// are checked against each candle's high and low.
		return backtest.Action{Kind: backtest.ActionOpenLong, Quantity: 1}, nil
	}
	if prevFast >= prevSlow && fast < slow && state.Position != nil {
		return backtest.Action{Kind: backtest.ActionClose}, nil
	}
	return backtest.Action{Kind: backtest.ActionNone}, nil
}

func average(candles []backtest.Candle, period int) float64 {
	if len(candles) < period {
		return 0
	}
	sum := 0.0
	for _, c := range candles[len(candles)-period:] {
		sum += c.Close
	}
	return sum / float64(period)
}

func main() {
	ctx := context.Background()
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	closes := []float64{100, 99, 98, 97, 98, 99, 100, 101, 102, 103, 104, 105, 106, 105, 104, 103, 102, 101}

	store := backtest.NewMemHistoryStore()
	candles := make([]backtest.Candle, 0, len(closes))
	for i, close := range closes {
		candles = append(candles, backtest.Candle{
			Time:   t0.Add(time.Duration(i) * 24 * time.Hour),
			Open:   close,
			High:   close + 0.5,
			Low:    close - 0.5,
			Close:  close,
			Volume: 1000,
		})
	}
	store.Add("binance", "BTCUSDT", candles...)

	engine := backtest.NewEngine(store)
	res, err := engine.Replay(ctx, backtest.Request{
		Exchange: "binance",
		Symbol:   "BTCUSDT",
		Start:    t0,
		End:      t0.Add(time.Duration(len(closes)-1) * 24 * time.Hour),
		Strategy: smaCrossover{fast: 3, slow: 5},
	})
	if err != nil {
		log.Fatal(err)
	}

	tradeWord := "trades"
	if res.TotalTrades == 1 {
		tradeWord = "trade"
	}
	fmt.Printf("backtest BTCUSDT: %d %s, win rate %.0f%%, net P&L %.2f, max drawdown %.2f%%, final equity %.2f\n",
		res.TotalTrades, tradeWord, res.WinRate*100, res.NetProfit, res.MaxDrawdown, res.FinalEquity)
	for _, trade := range res.Trades {
		fmt.Printf("trade %s %.4f @ %.2f -> %.2f, P&L %.2f (%s)\n",
			trade.Side, trade.Quantity, trade.EntryPrice, trade.ExitPrice, trade.PnL, trade.Reason)
	}
}
