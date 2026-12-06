package tradewind

import (
	"errors"
	"fmt"
	"sync"
)

// ErrAdapterNotFound is returned when no execution adapter is registered for a trading mode.
var ErrAdapterNotFound = errors.New("no execution adapter registered")

// executionRegistry manages multiple ExecutionAdapter instances keyed by trading mode.
// The zero value is not usable; use newExecutionRegistry.
type executionRegistry struct {
	mu       sync.RWMutex
	adapters map[string]ExecutionAdapter
}

// newExecutionRegistry creates a new executionRegistry.
func newExecutionRegistry() *executionRegistry {
	return &executionRegistry{
		adapters: make(map[string]ExecutionAdapter),
	}
}

// Register adds an adapter to the registry for a specific mode.
func (r *executionRegistry) Register(mode string, adapter ExecutionAdapter) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.adapters[mode] = adapter
}

// GetAdapter retrieves an adapter for a specific mode.
func (r *executionRegistry) GetAdapter(mode string) (ExecutionAdapter, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	adapter, ok := r.adapters[mode]
	if !ok {
		return nil, fmt.Errorf("%w for mode: %s", ErrAdapterNotFound, mode)
	}

	return adapter, nil
}

// ListModes returns all registered modes.
func (r *executionRegistry) ListModes() []string {
	r.mu.RLock()
	defer r.mu.RUnlock()

	modes := make([]string, 0, len(r.adapters))
	for mode := range r.adapters {
		modes = append(modes, mode)
	}

	return modes
}
