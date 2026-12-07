package tradewind

import (
	"context"
	"sync"
)

// cachedSettingsStore implements SettingsStore with an in-memory cache.
// The zero value is not usable; use newCachedSettingsStore.
//
// Staleness contract (v0.1.0): there is no TTL and no invalidation. A
// GetSettings hit returns the cached copy; direct updates to the
// underlying store are never seen until the cache is refreshed by
// SaveSettings or Update for that user. ListAll bypasses the cache and
// always reads the underlying store.
type cachedSettingsStore struct {
	mu         sync.RWMutex
	cache      map[string]*Settings
	underlying SettingsStore
}

var _ SettingsStore = (*cachedSettingsStore)(nil)

func newCachedSettingsStore(underlying SettingsStore) *cachedSettingsStore {
	return &cachedSettingsStore{
		cache:      make(map[string]*Settings),
		underlying: underlying,
	}
}

// GetSettings retrieves settings from cache if available, otherwise from the underlying store; the returned value is a copy, so the cache stays isolated from callers.
func (s *cachedSettingsStore) GetSettings(ctx context.Context, userID string) (*Settings, error) {
	s.mu.RLock()
	set, ok := s.cache[userID]
	s.mu.RUnlock()

	if ok {
		return copySettings(set), nil
	}

	// Double-checked locking to ensure only one goroutine fetches from underlying store
	s.mu.Lock()
	defer s.mu.Unlock()

	// Check cache again after acquiring write lock
	set, ok = s.cache[userID]
	if ok {
		return copySettings(set), nil
	}

	if s.underlying == nil {
		return nil, ErrNotFound
	}

	set, err := s.underlying.GetSettings(ctx, userID)
	if err != nil {
		return nil, err
	}

	s.cache[userID] = copySettings(set)

	return copySettings(set), nil
}

// SaveSettings saves settings to the underlying store and updates the cache.
func (s *cachedSettingsStore) SaveSettings(ctx context.Context, set *Settings) error {
	if s.underlying != nil {
		if err := s.underlying.SaveSettings(ctx, set); err != nil {
			return err
		}
	}

	s.Update(set)

	return nil
}

// Update manually updates the cache for a user, storing a copy so later mutations of the caller's value never leak into the cache.
func (s *cachedSettingsStore) Update(set *Settings) {
	if set == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cache[set.UserID] = copySettings(set)
}

// ListAll returns every user's settings from the underlying store, bypassing the cache; a nil underlying store yields nil, nil.
func (s *cachedSettingsStore) ListAll(ctx context.Context) ([]*Settings, error) {
	if s.underlying == nil {
		return nil, nil
	}

	return s.underlying.ListAll(ctx)
}
