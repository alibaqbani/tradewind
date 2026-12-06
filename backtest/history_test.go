package backtest

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestMemHistoryStore(t *testing.T) {
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	s := NewMemHistoryStore()

	// Added out of order, returned in time order.
	s.Add("binance", "BTCUSDT",
		Candle{Time: t0.Add(48 * time.Hour), Close: 102},
		Candle{Time: t0, Close: 100},
		Candle{Time: t0.Add(24 * time.Hour), Close: 101},
	)
	s.Add("binance", "ETHUSDT", Candle{Time: t0, Close: 50})

	ctx := context.Background()
	got, err := s.Candles(ctx, "binance", "BTCUSDT", t0, t0.Add(48*time.Hour))
	require.NoError(t, err)
	require.Len(t, got, 3)
	require.InDelta(t, 100.0, got[0].Close, 1e-9)
	require.InDelta(t, 101.0, got[1].Close, 1e-9)
	require.InDelta(t, 102.0, got[2].Close, 1e-9)

	// Range is inclusive on both ends.
	got, err = s.Candles(ctx, "binance", "BTCUSDT", t0.Add(24*time.Hour), t0.Add(24*time.Hour))
	require.NoError(t, err)
	require.Len(t, got, 1)
	require.InDelta(t, 101.0, got[0].Close, 1e-9)

	// Other symbols and exchanges are separate.
	got, err = s.Candles(ctx, "binance", "ETHUSDT", t0, t0.Add(48*time.Hour))
	require.NoError(t, err)
	require.Len(t, got, 1)
	got, err = s.Candles(ctx, "exchange-a", "BTCUSDT", t0, t0.Add(48*time.Hour))
	require.NoError(t, err)
	require.Empty(t, got)

	// Empty range returns empty, not nil.
	got, err = s.Candles(ctx, "binance", "BTCUSDT", t0.Add(72*time.Hour), t0.Add(96*time.Hour))
	require.NoError(t, err)
	require.Empty(t, got)
}
