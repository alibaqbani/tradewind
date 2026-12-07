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

// GetSettings retrieves the settings for a user, or ErrNotFound when
// the user has no saved settings.
func (s *MemSettingsStore) GetSettings(ctx context.Context, userID string) (*Settings, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	if st, ok := s.settings[userID]; ok {
		return st, nil
	}

	return nil, ErrNotFound
}

// SaveSettings upserts the settings for a user, keyed by UserID.
func (s *MemSettingsStore) SaveSettings(ctx context.Context, st *Settings) error {
	if st == nil {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.settings[st.UserID] = st

	return nil
}

// ListAll returns pointers to every saved Settings value, in no particular order; mutating a returned pointer mutates the stored settings.
func (s *MemSettingsStore) ListAll(ctx context.Context) ([]*Settings, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	results := make([]*Settings, 0, len(s.settings))
	for _, st := range s.settings {
		results = append(results, st)
	}

	return results, nil
}

// GetSettingsBySymbol retrieves the settings of every user who has the
// given symbol listed for the given exchange.
func (s *MemSettingsStore) GetSettingsBySymbol(ctx context.Context, exchange, symbol string) ([]*Settings, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	var results []*Settings
	for _, st := range s.settings {
		if st.ExchangeName != exchange {
			continue
		}
		for _, sym := range st.Symbols {
			if sym == symbol {
				results = append(results, st)

				break
			}
		}
	}

	return results, nil
}
