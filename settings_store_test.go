package papertrade_test

import (
	"context"
	"testing"

	"github.com/alibaqbani/papertrade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemSettingsStoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := papertrade.NewMemSettingsStore()

	_, err := store.GetSettings(ctx, "user-1")
	assert.ErrorIs(t, err, papertrade.ErrNotFound)

	s := papertrade.NewDefaultSettings("user-1")
	s.ExchangeName = "binance"
	s.Symbols = []string{"BTCUSDT", "ETHUSDT"}
	require.NoError(t, store.SaveSettings(ctx, s))

	got, err := store.GetSettings(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, "binance", got.ExchangeName)
	assert.Equal(t, []string{"BTCUSDT", "ETHUSDT"}, got.Symbols)

	all, err := store.ListAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)

	bySymbol, err := store.GetSettingsBySymbol(ctx, "binance", "BTCUSDT")
	require.NoError(t, err)
	assert.Len(t, bySymbol, 1)

	none, err := store.GetSettingsBySymbol(ctx, "binance", "SOLUSDT")
	require.NoError(t, err)
	assert.Empty(t, none)

	otherExchange, err := store.GetSettingsBySymbol(ctx, "coinex", "BTCUSDT")
	require.NoError(t, err)
	assert.Empty(t, otherExchange)
}

func TestMemSettingsStoreUpsert(t *testing.T) {
	ctx := context.Background()
	store := papertrade.NewMemSettingsStore()

	s := papertrade.NewDefaultSettings("user-1")
	s.MaxOpenPositions = 3
	require.NoError(t, store.SaveSettings(ctx, s))

	s.MaxOpenPositions = 7
	require.NoError(t, store.SaveSettings(ctx, s))

	got, err := store.GetSettings(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, 7, got.MaxOpenPositions)

	all, err := store.ListAll(ctx)
	require.NoError(t, err)
	assert.Len(t, all, 1)
}
