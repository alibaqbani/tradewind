package papertrade_test

import (
	"testing"

	"github.com/alibaqbani/papertrade"
	"github.com/stretchr/testify/assert"
)

type mockAdapter struct {
	papertrade.ExecutionAdapter
}

func TestExecutionRegistry(t *testing.T) {
	registry := papertrade.NewExecutionRegistry()
	adapter := &mockAdapter{}

	t.Run("Register and GetAdapter", func(t *testing.T) {
		registry.Register("paper", adapter)
		res, err := registry.GetAdapter("paper")
		assert.NoError(t, err)
		assert.Equal(t, adapter, res)
	})

	t.Run("GetAdapter Not Found", func(t *testing.T) {
		res, err := registry.GetAdapter("live")
		assert.ErrorIs(t, err, papertrade.ErrAdapterNotFound)
		assert.Nil(t, res)
	})

	t.Run("ListModes", func(t *testing.T) {
		modes := registry.ListModes()
		assert.Contains(t, modes, "paper")
		assert.Len(t, modes, 1)
	})
}
