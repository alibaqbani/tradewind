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

var (
	_ PositionStore       = (*MemPositionStore)(nil)
	_ PaperWalletResetter = (*MemPositionStore)(nil)
)

// NewMemPositionStore returns an empty, thread-safe in-memory position store; the zero value is not usable.
func NewMemPositionStore() *MemPositionStore {
	return &MemPositionStore{
		positions: make(map[string]Position),
	}
}

// Save stores a copy of p keyed by p.ID, overwriting any position with the same ID; a nil position returns ErrPositionNil, an empty ID returns ErrPositionIDEmpty, and saving under a userID other than p.UserID returns ErrUserIDMismatch; an empty userID matches any position.
func (s *MemPositionStore) Save(_ context.Context, userID string, p *Position) error {
	if p == nil {
		return ErrPositionNil
	}

	if p.ID == "" {
		return ErrPositionIDEmpty
	}

	if userID != "" && p.UserID != userID {
		return ErrUserIDMismatch
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	s.positions[p.ID] = *p

	return nil
}

// Get returns a copy of the position with the given ID, or ErrPositionNotFound when it is absent or belongs to another user; an empty userID matches a position of any user, so a mismatch is indistinguishable from absence.
func (s *MemPositionStore) Get(_ context.Context, userID, id string) (*Position, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	p, ok := s.positions[id]
	if !ok || (userID != "" && p.UserID != userID) {
		return nil, fmt.Errorf("%w: %s", ErrPositionNotFound, id)
	}

	pos := p

	return &pos, nil
}

// List returns copies of all positions in the store for a specific user, in no particular order: the store ranges over a map.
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

// ListPositionsClosedSince returns copies of all positions closed since the given time for a specific user, in no particular order: the store ranges over a map.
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

// ListOpen returns copies of all open positions for a specific user, in no particular order: the store ranges over a map.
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

// ListOpenBySymbol returns copies of all open positions for a specific symbol and user, matching either spelling of the symbol, in no particular order: the store ranges over a map.
// If userID is empty, it returns all open positions for the symbol across all users.
func (s *MemPositionStore) ListOpenBySymbol(_ context.Context, userID, symbol string) ([]*Position, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var list []*Position
	for id := range s.positions {
		if (userID == "" || s.positions[id].UserID == userID) && normalizeSymbol(s.positions[id].Symbol) == normalizeSymbol(symbol) && s.positions[id].Status == PositionStatusOpen {
			pos := s.positions[id]
			list = append(list, &pos)
		}
	}

	return list, nil
}

// Delete removes a position from memory, returning ErrPositionNotFound when the ID is unknown or belongs to another user; an empty userID deletes the position regardless of user.
func (s *MemPositionStore) Delete(_ context.Context, userID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	p, ok := s.positions[id]
	if !ok || (userID != "" && p.UserID != userID) {
		return fmt.Errorf("%w: %s", ErrPositionNotFound, id)
	}

	delete(s.positions, id)

	return nil
}

// ResetPaperWallet deletes every stored position whose UserID matches userID and always returns nil, even for an empty userID, which matches nothing.
// MemPositionStore implements PaperWalletResetter: it is the paper store, so it can clear a user's simulated data.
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
