package papertrade

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

type mockAdapter struct {
	ExecutionAdapter
}

func TestExecutionRegistry(t *testing.T) {
	registry := NewExecutionRegistry()
	adapter := &mockAdapter{}

	t.Run("Register and GetAdapter", func(t *testing.T) {
		registry.Register("paper", adapter)
		res, err := registry.GetAdapter("paper")
		assert.NoError(t, err)
		assert.Equal(t, adapter, res)
	})

	t.Run("GetAdapter Not Found", func(t *testing.T) {
		res, err := registry.GetAdapter("live")
		assert.ErrorIs(t, err, ErrAdapterNotFound)
		assert.Nil(t, res)
	})

	t.Run("ListModes", func(t *testing.T) {
		modes := registry.ListModes()
		assert.Contains(t, modes, "paper")
		assert.Len(t, modes, 1)
	})
}
