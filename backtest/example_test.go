package backtest_test

import (
	"context"
	"fmt"
	"time"

	"github.com/alibaqbani/tradewind/backtest"
)

// buyFirst buys on the first candle and holds.
type buyFirst struct{}

func (buyFirst) OnCandle(_ context.Context, state backtest.State) (backtest.Action, error) {
	if len(state.Candles) == 1 {
		return backtest.Action{Kind: backtest.ActionOpenLong, Quantity: 0.1}, nil
	}
	return backtest.Action{Kind: backtest.ActionNone}, nil
}

// ExampleEngine_Replay replays three rising candles through a
// buy-and-hold strategy.
func ExampleEngine_Replay() {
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
	// Output: trades 1 net 188.45 win 100%
}
