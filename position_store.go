package tradewind

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// MemPositionStore implements an in-memory, thread-safe store for positions.
// It returns copies of positions to prevent external modifications from affecting the store state.
// The zero value is not usable; use NewMemPositionStore.
type MemPositionStore struct {
	mu        sync.RWMutex
	positions map[string]Position
}

// Errors returned by MemPositionStore lookups.
var (
	ErrPositionIDEmpty  = errors.New("position ID cannot be empty")
	ErrPositionNotFound = errors.New("position not found")
)

// NewMemPositionStore creates a new MemPositionStore instance.
func NewMemPositionStore() *MemPositionStore {
	return &MemPositionStore{
		positions: make(map[string]Position),
	}
}

// Save stores a copy of the position in memory.
func (s *MemPositionStore) Save(_ context.Context, userID string, p *Position) error {
	if p == nil {
		return ErrPositionNil
	}

	if p.ID == "" {
		return ErrPositionIDEmpty
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	// Store a copy
	s.positions[p.ID] = *p

	return nil
}

// Get retrieves a copy of a position by ID.
func (s *MemPositionStore) Get(_ context.Context, userID, id string) (*Position, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.positions[id]
	if !ok {
		return nil, fmt.Errorf("%w: %s", ErrPositionNotFound, id)
	}

	// Return a copy
	pos := p

	return &pos, nil
}

// List returns copies of all positions in the store for a specific user.
// If userID is empty, it returns all positions for all users.
func (s *MemPositionStore) List(_ context.Context, userID string) ([]*Position, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	list := make([]*Position, 0)
	for id := range s.positions {
		if userID == "" || s.positions[id].UserID == userID {
			pos := s.positions[id]
			list = append(list, &pos)
		}
	}

	return list, nil
}

// ListPositionsClosedSince returns copies of all positions closed since the given time for a specific user.
// If userID is empty, it returns positions for all users.
func (s *MemPositionStore) ListPositionsClosedSince(_ context.Context, userID string, since time.Time) ([]*Position, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var list []*Position
	for id := range s.positions {
		if (userID == "" || s.positions[id].UserID == userID) && s.positions[id].Status == PositionStatusClosed &&
			(s.positions[id].UpdatedAt.After(since) || s.positions[id].UpdatedAt.Equal(since)) {
			pos := s.positions[id]
			list = append(list, &pos)
		}
	}

	return list, nil
}

// ListOpen returns copies of all open positions for a specific user.
// If userID is empty, it returns all open positions for all users.
func (s *MemPositionStore) ListOpen(_ context.Context, userID string) ([]*Position, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var list []*Position
	for id := range s.positions {
		if (userID == "" || s.positions[id].UserID == userID) && s.positions[id].Status == PositionStatusOpen {
			pos := s.positions[id]
			list = append(list, &pos)
		}
	}

	return list, nil
}

// ListOpenBySymbol returns copies of all open positions for a specific symbol and user.
// If userID is empty, it returns all open positions for the symbol across all users.
func (s *MemPositionStore) ListOpenBySymbol(_ context.Context, userID, symbol string) ([]*Position, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var list []*Position
	for id := range s.positions {
		if (userID == "" || s.positions[id].UserID == userID) && s.positions[id].Symbol == symbol && s.positions[id].Status == PositionStatusOpen {
			pos := s.positions[id]
			list = append(list, &pos)
		}
	}

	return list, nil
}

// Delete removes a position from memory.
// If userID is empty, it deletes the position regardless of user.
func (s *MemPositionStore) Delete(_ context.Context, userID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if userID != "" {
		if p, ok := s.positions[id]; ok && p.UserID != userID {
			return nil // Or return error? Current implementation just deletes.
		}
	}

	delete(s.positions, id)

	return nil
}

// ResetPaperWallet clears all positions for a user in memory.
func (s *MemPositionStore) ResetPaperWallet(_ context.Context, userID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	for id := range s.positions {
		if s.positions[id].UserID == userID {
			delete(s.positions, id)
		}
	}

	return nil
}

// WithTx for MemPositionStore is a no-op that just calls the function.
func (s *MemPositionStore) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}
