// Package backtest replays historical candles through a host strategy
// against tradewind's paper-trading engine.
//
// The host implements two interfaces and the harness does the rest:
//
//   - Strategy: the decision logic. It sees one candle at a time, in
//     order, with the candles so far, the open position (if any) and the
//     current equity, and returns an action: open long, open short,
//     close, or nothing. The library ships no real strategy; the example
//     in examples/backtest is a trivial moving-average demo, not a
//     trading strategy. The host's strategies stay private behind this
//     interface.
//   - HistoryStore: the historical candles. The in-memory
//     MemHistoryStore is provided; bring your own store by implementing
//     the one-method interface.
//
// The harness is single-position: at most one open position at a time.
// Entries are market orders placed through the simulated adapter, so
// they fill against a synthetic book built from the candle close and
// pay the library's taker fee. The fill price is the book price
// adjusted by the engine's market impact, which shrinks as the book
// deepens; Config.BookDepth controls the book's depth. The strategy
// never touches orders directly; the harness owns execution. A fill
// does not open a position by itself: the harness opens the position
// from the fill, as the library requires.
//
// Stops are evaluated against the candle's high and low before the
// strategy sees the candle: a long stop triggers when the low reaches
// the stop, a long take-profit when the high reaches it (and the mirror
// for shorts), and the exit happens at the stop or take-profit price.
// When both trigger in the same candle the stop wins. A stop on the
// entry candle itself is not checked until the next candle: a position
// opened on a candle is first stop-checked on the following candle's
// range. This uses only that candle's data, so there is no lookahead: the strategy never sees
// a candle the harness has not processed, and never sees future
// candles.
//
// Fees are accounted once, through positions. The engine also records a
// fee on each filled order, but it is the same fee the position
// records, so the harness does not add it again. Realised P&L is net
// of fees; unrealised P&L is net of the entry fee and the estimated
// exit fee, as the position reports it.
//
// The replay is deterministic: same candles, same strategy, same
// result. It makes no network calls and reads no clock except for
// timestamps the library itself sets on positions and orders; trade
// entry and exit times come from the candles, not the wall clock.
package backtest

import (
	"context"
	"sort"
	"sync"
	"time"
)

// Candle is the harness's own input type: the root package has no candle type.
type Candle struct {
	Time   time.Time
	Open   float64
	High   float64
	Low    float64
	Close  float64
	Volume float64
}

// HistoryStore is read-only: the harness reads candles, it never writes them.
type HistoryStore interface {
	// Candles returns the candles for the symbol in [start, end], in
	// time order.
	Candles(ctx context.Context, exchange, symbol string, start, end time.Time) ([]Candle, error)
}

// MemHistoryStore is safe for concurrent use. Add candles with Add; Candles returns the stored range in time order.
type MemHistoryStore struct {
	mu      sync.RWMutex
	candles map[string][]Candle
}

// NewMemHistoryStore returns an empty history store that keeps candles sorted by time and is safe for concurrent use; candles are added with Add.
func NewMemHistoryStore() *MemHistoryStore {
	return &MemHistoryStore{candles: make(map[string][]Candle)}
}

func historyKey(exchange, symbol string) string {
	return exchange + "\x00" + symbol
}

// Add appends candles and keeps them sorted by time.
func (s *MemHistoryStore) Add(exchange, symbol string, candles ...Candle) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.candles == nil {
		s.candles = make(map[string][]Candle)
	}
	key := historyKey(exchange, symbol)
	s.candles[key] = append(s.candles[key], candles...)
	sort.Slice(s.candles[key], func(i, j int) bool {
		return s.candles[key][i].Time.Before(s.candles[key][j].Time)
	})
}

// Candles returns the stored candles for exchange and symbol whose times fall in the inclusive range [start, end], in time order; an unknown symbol yields an empty slice and the error is always nil.
func (s *MemHistoryStore) Candles(_ context.Context, exchange, symbol string, start, end time.Time) ([]Candle, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	stored := s.candles[historyKey(exchange, symbol)]
	out := make([]Candle, 0, len(stored))
	for _, c := range stored {
		if (c.Time.Equal(start) || c.Time.After(start)) && (c.Time.Equal(end) || c.Time.Before(end)) {
			out = append(out, c)
		}
	}
	return out, nil
}
