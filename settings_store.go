package tradewind

import (
	"context"
	"sync"
)

// MemSettingsStore is an in-memory SettingsStore. State is lost on
// restart; hosts that need durability implement SettingsStore
// themselves. The zero value is not usable; use NewMemSettingsStore.
type MemSettingsStore struct {
	mu       sync.RWMutex
	settings map[string]*Settings
}

// NewMemSettingsStore returns an empty in-memory settings store whose state is lost on restart; the zero value is not usable.
func NewMemSettingsStore() *MemSettingsStore {
	return &MemSettingsStore{
		settings: make(map[string]*Settings),
	}
}

// copySettings returns a copy of the Settings struct plus its Symbols slice, so mutating a returned value never touches stored state.
func copySettings(st *Settings) *Settings {
	if st == nil {
		return nil
	}
	cp := *st
	if st.Symbols != nil {
		cp.Symbols = append([]string(nil), st.Symbols...)
	}

	return &cp
}

// GetSettings retrieves the settings for a user, or ErrNotFound when
// the user has no saved settings; the returned value is a copy.
func (s *MemSettingsStore) GetSettings(ctx context.Context, userID string) (*Settings, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if st, ok := s.settings[userID]; ok {
		return copySettings(st), nil
	}

	return nil, ErrNotFound
}

// SaveSettings upserts a copy of the settings for a user, keyed by UserID; a nil Settings returns ErrSettingsNil.
func (s *MemSettingsStore) SaveSettings(ctx context.Context, st *Settings) error {
	if st == nil {
		return ErrSettingsNil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings[st.UserID] = copySettings(st)

	return nil
}

// ListAll returns copies of every saved Settings value, in no particular order.
func (s *MemSettingsStore) ListAll(ctx context.Context) ([]*Settings, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	results := make([]*Settings, 0, len(s.settings))
	for _, st := range s.settings {
		results = append(results, copySettings(st))
	}

	return results, nil
}
