package papertrade

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMemOrderStore(t *testing.T) {
	ctx := context.Background()
	store := NewMemOrderStore()

	t.Run("Save and Get round trip", func(t *testing.T) {
		order := &Order{ID: "ord-1", UserID: "user-1", Symbol: "BTCUSDT", Status: OrderStatusNew, Quantity: 0.5, Price: 50000.0}
		require.NoError(t, store.SaveOrder(ctx, "user-1", order))

		got, err := store.GetOrder(ctx, "user-1", "ord-1")
		require.NoError(t, err)
		assert.Equal(t, "ord-1", got.ID)
		assert.Equal(t, OrderStatusNew, got.Status)

		// Mutating the returned copy must not affect the store.
		got.Status = OrderStatusFilled
		again, err := store.GetOrder(ctx, "user-1", "ord-1")
		require.NoError(t, err)
		assert.Equal(t, OrderStatusNew, again.Status)
	})

	t.Run("Get missing order", func(t *testing.T) {
		_, err := store.GetOrder(ctx, "user-1", "nope")
		assert.ErrorIs(t, err, ErrOrderNotFound)
	})

	t.Run("Get with wrong user", func(t *testing.T) {
		_, err := store.GetOrder(ctx, "user-2", "ord-1")
		assert.ErrorIs(t, err, ErrOrderNotFound)
	})

	t.Run("Get with empty user matches any user", func(t *testing.T) {
		got, err := store.GetOrder(ctx, "", "ord-1")
		require.NoError(t, err)
		assert.Equal(t, "user-1", got.UserID)
	})

	t.Run("Save nil or empty ID", func(t *testing.T) {
		assert.ErrorIs(t, store.SaveOrder(ctx, "user-1", nil), ErrOrderNil)
		assert.Error(t, store.SaveOrder(ctx, "user-1", &Order{UserID: "user-1"}))
	})

	t.Run("ListOrders filters by user", func(t *testing.T) {
		require.NoError(t, store.SaveOrder(ctx, "user-2", &Order{ID: "ord-2", UserID: "user-2", Status: OrderStatusNew}))

		orders, err := store.ListOrders(ctx, "user-1")
		require.NoError(t, err)
		assert.Len(t, orders, 1)
		assert.Equal(t, "ord-1", orders[0].ID)
	})

	t.Run("ListOpenOrders only NEW or PARTIALLY_FILLED", func(t *testing.T) {
		require.NoError(t, store.SaveOrder(ctx, "user-1", &Order{ID: "ord-3", UserID: "user-1", Status: OrderStatusPartiallyFilled}))
		require.NoError(t, store.SaveOrder(ctx, "user-1", &Order{ID: "ord-4", UserID: "user-1", Status: OrderStatusFilled}))
		require.NoError(t, store.SaveOrder(ctx, "user-1", &Order{ID: "ord-5", UserID: "user-1", Status: OrderStatusCancelled}))

		open, err := store.ListOpenOrders(ctx, "user-1")
		require.NoError(t, err)
		ids := []string{open[0].ID, open[1].ID}
		assert.Contains(t, ids, "ord-1")
		assert.Contains(t, ids, "ord-3")
		assert.Len(t, open, 2)
	})

	t.Run("CancelOrder marks cancelled", func(t *testing.T) {
		require.NoError(t, store.CancelOrder(ctx, "user-1", "ord-1"))

		got, err := store.GetOrder(ctx, "user-1", "ord-1")
		require.NoError(t, err)
		assert.Equal(t, OrderStatusCancelled, got.Status)

		assert.ErrorIs(t, store.CancelOrder(ctx, "user-1", "nope"), ErrOrderNotFound)
	})

	t.Run("DeleteOrder removes", func(t *testing.T) {
		require.NoError(t, store.DeleteOrder(ctx, "user-1", "ord-5"))
		_, err := store.GetOrder(ctx, "user-1", "ord-5")
		assert.ErrorIs(t, err, ErrOrderNotFound)

		assert.ErrorIs(t, store.DeleteOrder(ctx, "user-1", "ord-5"), ErrOrderNotFound)
	})
}
