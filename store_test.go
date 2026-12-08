package tradewind_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemStore_CRUD(t *testing.T) {
	ctx := context.Background()
	store := tradewind.NewMemPositionStore()
	userID := "user1"

	p := &tradewind.Position{
		ID:         "pos1",
		UserID:     userID,
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		Status:     tradewind.PositionStatusOpen,
		Size:       1.0,
		EntryPrice: 50000,
	}

	err := store.Save(ctx, userID, p)
	assert.NoError(t, err)

	retrieved, err := store.Get(ctx, userID, "pos1")
	assert.NoError(t, err)
	assert.Equal(t, p.ID, retrieved.ID)
	assert.Equal(t, p.Symbol, retrieved.Symbol)
	assert.Equal(t, p.Side, retrieved.Side)

	list, err := store.List(ctx, userID)
	assert.NoError(t, err)
	assert.Len(t, list, 1)
	assert.Equal(t, p.ID, list[0].ID)

	err = store.Delete(ctx, userID, "pos1")
	assert.NoError(t, err)

	_, err = store.Get(ctx, userID, "pos1")
	assert.Error(t, err)
}

func TestMemStore_UserIDEnforcement(t *testing.T) {
	ctx := context.Background()
	store := tradewind.NewMemPositionStore()

	p := &tradewind.Position{
		ID:         "pos1",
		UserID:     "user1",
		Symbol:     "BTCUSDT",
		Side:       tradewind.PositionSideLong,
		Status:     tradewind.PositionStatusOpen,
		Size:       1.0,
		EntryPrice: 50000,
	}
	require.NoError(t, store.Save(ctx, "user1", p))

	// Get under another user looks like absence: it must not leak
	// that the position exists.
	_, err := store.Get(ctx, "user2", "pos1")
	assert.ErrorIs(t, err, tradewind.ErrPositionNotFound)

	// Saving the same record under another user is rejected outright.
	assert.ErrorIs(t, store.Save(ctx, "user2", p), tradewind.ErrUserIDMismatch)

	// Delete under another user is rejected and leaves the position
	// in place: it must never report success without deleting.
	assert.ErrorIs(t, store.Delete(ctx, "user2", "pos1"), tradewind.ErrPositionNotFound)
	_, err = store.Get(ctx, "user1", "pos1")
	assert.NoError(t, err)

	// An empty userID still matches any user, as before.
	_, err = store.Get(ctx, "", "pos1")
	assert.NoError(t, err)
	assert.NoError(t, store.Save(ctx, "", p))
	assert.NoError(t, store.Delete(ctx, "", "pos1"))
	_, err = store.Get(ctx, "user1", "pos1")
	assert.ErrorIs(t, err, tradewind.ErrPositionNotFound)
}

func TestMemStore_ThreadSafety_And_Immutability(t *testing.T) {
	ctx := context.Background()
	store := tradewind.NewMemPositionStore()
	var wg sync.WaitGroup

	numGoroutines := 50
	numOperations := 50

	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				posID := fmt.Sprintf("pos-%d-%d", id, j)
				userID := fmt.Sprintf("user-%d", id)
				p := &tradewind.Position{ID: posID, UserID: userID, Symbol: "BTCUSDT", Side: tradewind.PositionSideLong, Status: tradewind.PositionStatusOpen}

				err := store.Save(ctx, userID, p)
				assert.NoError(t, err)

				ret, err := store.Get(ctx, userID, posID)
				assert.NoError(t, err)
				assert.NotNil(t, ret)

				_, err = store.List(ctx, userID)
				assert.NoError(t, err)

				err = store.Delete(ctx, userID, posID)
				assert.NoError(t, err)
			}
		}(i)
	}
	wg.Wait()

	// Test Immutability (Returning copies)
	p := &tradewind.Position{ID: "immutable", UserID: "user1", Symbol: "ETHUSDT", Size: 10}
	_ = store.Save(ctx, "user1", p)

	ret, _ := store.Get(ctx, "user1", "immutable")
	ret.Size = 20

	retAgain, _ := store.Get(ctx, "user1", "immutable")
	assert.Equal(t, float64(10), retAgain.Size, "Store state should not be affected by modifying returned pointer")
}

func TestMemStore_Filtering(t *testing.T) {
	ctx := context.Background()
	store := tradewind.NewMemPositionStore()
	userID := "user1"

	p1 := &tradewind.Position{ID: "p1", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusOpen}
	p2 := &tradewind.Position{ID: "p2", UserID: userID, Symbol: "ETHUSDT", Status: tradewind.PositionStatusOpen}
	p3 := &tradewind.Position{ID: "p3", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed}

	_ = store.Save(ctx, userID, p1)
	_ = store.Save(ctx, userID, p2)
	_ = store.Save(ctx, userID, p3)

	t.Run("ListOpen", func(t *testing.T) {
		list, _ := store.ListOpen(ctx, userID)
		assert.Len(t, list, 2)
	})

	t.Run("ListOpenBySymbol", func(t *testing.T) {
		list, _ := store.ListOpenBySymbol(ctx, userID, "BTCUSDT")
		assert.Len(t, list, 1)
		assert.Equal(t, "p1", list[0].ID)
	})

	t.Run("ResetPaperWallet", func(t *testing.T) {
		err := store.ResetPaperWallet(ctx, userID)
		assert.NoError(t, err)

		list, _ := store.List(ctx, userID)
		assert.Empty(t, list)
	})
}
