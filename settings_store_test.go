package tradewind_test

import (
	"context"
	"testing"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemSettingsStoreRoundTrip(t *testing.T) {
	ctx := context.Background()
	store := tradewind.NewMemSettingsStore()

	_, err := store.GetSettings(ctx, "user-1")
	assert.ErrorIs(t, err, tradewind.ErrNotFound)

	s := tradewind.NewDefaultSettings("user-1")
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
}

func TestMemSettingsStoreUpsert(t *testing.T) {
	ctx := context.Background()
	store := tradewind.NewMemSettingsStore()

	s := tradewind.NewDefaultSettings("user-1")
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

func TestMemSettingsStore_CopiesAndNilRejection(t *testing.T) {
	ctx := context.Background()
	store := tradewind.NewMemSettingsStore()

	// Saving nil is rejected like the sibling stores.
	assert.ErrorIs(t, store.SaveSettings(ctx, nil), tradewind.ErrSettingsNil)

	s := tradewind.NewDefaultSettings("user-1")
	s.MaxOpenPositions = 3
	s.Symbols = []string{"BTCUSDT"}
	require.NoError(t, store.SaveSettings(ctx, s))

	// Mutating the saved value afterwards does not touch the store.
	s.MaxOpenPositions = 99
	s.Symbols[0] = "ETHUSDT"
	got, err := store.GetSettings(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, 3, got.MaxOpenPositions)
	assert.Equal(t, []string{"BTCUSDT"}, got.Symbols)

	// Mutating a returned value does not touch the store either.
	got.MaxOpenPositions = 42
	got.Symbols[0] = "SOLUSDT"
	again, err := store.GetSettings(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, 3, again.MaxOpenPositions)
	assert.Equal(t, []string{"BTCUSDT"}, again.Symbols)

	// ListAll returns copies too.
	all, err := store.ListAll(ctx)
	require.NoError(t, err)
	all[0].MaxOpenPositions = 77
	again, err = store.GetSettings(ctx, "user-1")
	require.NoError(t, err)
	assert.Equal(t, 3, again.MaxOpenPositions)
}
