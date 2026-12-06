package tradewind_test

import (
	"testing"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
)

type mockAdapter struct {
	tradewind.ExecutionAdapter
}

func TestExecutionRegistry(t *testing.T) {
	registry := tradewind.NewExecutionRegistry()
	adapter := &mockAdapter{}

	t.Run("Register and GetAdapter", func(t *testing.T) {
		registry.Register("paper", adapter)
		res, err := registry.GetAdapter("paper")
		assert.NoError(t, err)
		assert.Equal(t, adapter, res)
	})

	t.Run("GetAdapter Not Found", func(t *testing.T) {
		res, err := registry.GetAdapter("live")
		assert.ErrorIs(t, err, tradewind.ErrAdapterNotFound)
		assert.Nil(t, res)
	})

	t.Run("ListModes", func(t *testing.T) {
		modes := registry.ListModes()
		assert.Contains(t, modes, "paper")
		assert.Len(t, modes, 1)
	})
}
