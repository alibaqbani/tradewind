package backtest

import (
	"math"
	"sort"
	"time"
)

// Trade is one completed round trip. PnL is net of fees; PnLPct is net
// P&L as a percentage of the entry notional. EntryTime and ExitTime come
// from the candles, not the wall clock. Reason is the library's close
// reason: STOP_LOSS, TAKE_PROFIT, STRATEGY_EXIT or END_OF_DATA.
type Trade struct {
	Symbol          string
	Side            string
	EntryPrice      float64
	ExitPrice       float64
	Quantity        float64
	PnL             float64
	PnLPct          float64
	EntryTime       time.Time
	ExitTime        time.Time
	DurationSeconds float64
	Reason          string
}

// EquityPoint is the equity after one candle.
type EquityPoint struct {
	Time   time.Time
	Equity float64
}

// Result is the outcome of a replay. MaxDrawdown is the largest peak to
// trough fall in the equity curve, as a percentage of the peak.
// SharpeRatio is annualised from the equity curve; the periods per year
// come from the median time between candles, so it works for any
// timeframe. It assumes a zero risk-free rate, uses the population
// standard deviation of per-period returns, and annualises over a
// 365-day year. ProfitFactor is gross profit over gross loss: 99.99 when
// there is profit and no loss, 0 when there is neither. WinRate is wins
// over wins plus losses: a breakeven trade counts in TotalTrades but is
// neither a win nor a loss. TotalFees is
// every fee paid: entry fees on all positions plus exit fees on closed ones.
type Result struct {
	Exchange     string
	Symbol       string
	Start        time.Time
	End          time.Time
	InitialFunds float64
	FinalEquity  float64
	NetProfit    float64
	TotalTrades  int
	Wins         int
	Losses       int
	WinRate      float64
	ProfitFactor float64
	MaxDrawdown  float64
	SharpeRatio  float64
	TotalFees    float64
	Trades       []Trade
	EquityCurve  []EquityPoint
}

// profitFactor is gross profit over gross loss. It is 99.99 when there
// is profit and no loss, and 0 when there is neither.
func profitFactor(grossProfit, grossLoss float64) float64 {
	switch {
	case grossLoss > 0:
		return grossProfit / grossLoss
	case grossProfit > 0:
		return 99.99
	default:
		return 0.0
	}
}

// maxDrawdown is the largest peak to trough fall in the equity curve,
// as a percentage of the peak. The peak starts at the initial funds.
func maxDrawdown(equityCurve []EquityPoint, initialFunds float64) float64 {
	peak := initialFunds
	maxDD := 0.0
	for _, point := range equityCurve {
		if point.Equity > peak {
			peak = point.Equity
		}
		if peak > 0 {
			if dd := (peak - point.Equity) / peak * 100.0; dd > maxDD {
				maxDD = dd
			}
		}
	}
	return maxDD
}

// sharpeRatio annualises the per-point returns of the equity curve.
// periodsPerYear is derived from the median time between candles. It is
// 0 when there are fewer than two points or the returns do not vary.
func sharpeRatio(equityCurve []EquityPoint, periodsPerYear float64) float64 {
	if len(equityCurve) < 2 || periodsPerYear <= 0 {
		return 0.0
	}
	returns := make([]float64, 0, len(equityCurve)-1)
	for i := 1; i < len(equityCurve); i++ {
		prev := equityCurve[i-1].Equity
		curr := equityCurve[i].Equity
		if prev > 0 {
			returns = append(returns, (curr-prev)/prev)
		}
	}
	if len(returns) == 0 {
		return 0.0
	}
	mean := 0.0
	for _, r := range returns {
		mean += r
	}
	mean /= float64(len(returns))
	variance := 0.0
	for _, r := range returns {
		diff := r - mean
		variance += diff * diff
	}
	variance /= float64(len(returns))
	stdDev := math.Sqrt(variance)
	if stdDev == 0 {
		return 0.0
	}
	return (mean / stdDev) * math.Sqrt(periodsPerYear)
}

// periodsPerYear derives the annualisation factor from the median time
// between candles.
func periodsPerYear(candles []Candle) float64 {
	if len(candles) < 2 {
		return 0.0
	}
	gaps := make([]float64, 0, len(candles)-1)
	for i := 1; i < len(candles); i++ {
		if gap := candles[i].Time.Sub(candles[i-1].Time).Seconds(); gap > 0 {
			gaps = append(gaps, gap)
		}
	}
	if len(gaps) == 0 {
		return 0.0
	}
	sorted := append([]float64(nil), gaps...)
	sort.Float64s(sorted)
	median := sorted[len(sorted)/2]
	if len(sorted)%2 == 0 {
		median = (sorted[len(sorted)/2-1] + sorted[len(sorted)/2]) / 2
	}
	if median <= 0 {
		return 0.0
	}
	return (365.0 * 24.0 * 60.0 * 60.0) / median
}
