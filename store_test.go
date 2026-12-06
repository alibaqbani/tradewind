package papertrade_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/alibaqbani/papertrade"
	"github.com/stretchr/testify/assert"
)

func TestMemStore_CRUD(t *testing.T) {
	ctx := context.Background()
	store := papertrade.NewMemPositionStore()
	userID := "user1"

	p := &papertrade.Position{
		ID:         "pos1",
		UserID:     userID,
		Symbol:     "BTCUSDT",
		Side:       papertrade.PositionSideLong,
		Status:     papertrade.PositionStatusOpen,
		Size:       1.0,
		EntryPrice: 50000,
	}

	// Test Save
	err := store.Save(ctx, userID, p)
	assert.NoError(t, err)

	// Test Get
	retrieved, err := store.Get(ctx, userID, "pos1")
	assert.NoError(t, err)
	assert.Equal(t, p.ID, retrieved.ID)
	assert.Equal(t, p.Symbol, retrieved.Symbol)
	assert.Equal(t, p.Side, retrieved.Side)

	// Test List
	list, err := store.List(ctx, userID)
	assert.NoError(t, err)
	assert.Len(t, list, 1)
	assert.Equal(t, p.ID, list[0].ID)

	// Test Delete
	err = store.Delete(ctx, userID, "pos1")
	assert.NoError(t, err)

	// Test Get after Delete
	_, err = store.Get(ctx, userID, "pos1")
	assert.Error(t, err)
}

func TestMemStore_ThreadSafety_And_Immutability(t *testing.T) {
	ctx := context.Background()
	store := papertrade.NewMemPositionStore()
	var wg sync.WaitGroup

	numGoroutines := 50
	numOperations := 50

	// Test concurrent access
	wg.Add(numGoroutines)
	for i := 0; i < numGoroutines; i++ {
		go func(id int) {
			defer wg.Done()
			for j := 0; j < numOperations; j++ {
				posID := fmt.Sprintf("pos-%d-%d", id, j)
				userID := fmt.Sprintf("user-%d", id)
				p := &papertrade.Position{ID: posID, UserID: userID, Symbol: "BTCUSDT", Side: papertrade.PositionSideLong, Status: papertrade.PositionStatusOpen}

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
	p := &papertrade.Position{ID: "immutable", UserID: "user1", Symbol: "ETHUSDT", Size: 10}
	_ = store.Save(ctx, "user1", p)

	ret, _ := store.Get(ctx, "user1", "immutable")
	ret.Size = 20 // Modify returned object

	retAgain, _ := store.Get(ctx, "user1", "immutable")
	assert.Equal(t, float64(10), retAgain.Size, "Store state should not be affected by modifying returned pointer")
}

func TestMemStore_Filtering(t *testing.T) {
	ctx := context.Background()
	store := papertrade.NewMemPositionStore()
	userID := "user1"

	p1 := &papertrade.Position{ID: "p1", UserID: userID, Symbol: "BTCUSDT", Status: papertrade.PositionStatusOpen}
	p2 := &papertrade.Position{ID: "p2", UserID: userID, Symbol: "ETHUSDT", Status: papertrade.PositionStatusOpen}
	p3 := &papertrade.Position{ID: "p3", UserID: userID, Symbol: "BTCUSDT", Status: papertrade.PositionStatusClosed}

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
