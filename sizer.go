package papertrade

import (
	"context"
)

// Sizer computes a position size in USD for a setup. The library ships
// one implementation, DefaultSizer (volatility-scaled sizing); hosts can
// plug in their own formula, for example a Kelly-style sizer, without
// changing the risk manager.
type Sizer interface {
	CalculateSize(ctx context.Context, setup *Setup, accountEquity float64) (float64, error)
}

// DefaultSizer sizes positions from realised volatility: it targets a
// fixed fractional risk per trade, scales the size down when volatility
// is high relative to its baseline, and caps total exposure. It uses
// only the setup's market context (Sigma, RealizedVol, BaselineSigma,
// RiskReward) and the caller's risk settings; it reads no signal and
// makes no trade decision.
type DefaultSizer struct {
	settingsStore SettingsStore
}

// NewDefaultSizer returns the library's default sizer. The settings
// store may be nil, in which case NewDefaultSettings is used.
func NewDefaultSizer(settingsStore SettingsStore) *DefaultSizer {
	return &DefaultSizer{settingsStore: settingsStore}
}

// CalculateSize implements Sizer for DefaultSizer. The concrete
// calculation lives in risk.go (calculateVolatilityScaledSize) so the
// risk manager and the sizer share one implementation.
func (s *DefaultSizer) CalculateSize(ctx context.Context, setup *Setup, accountEquity float64) (float64, error) {
	userSettings := NewDefaultSettings("")
	if s.settingsStore != nil {
		if st, err := s.settingsStore.GetSettings(ctx, setup.UserID); err == nil && st != nil {
			userSettings = st
		}
	}
	return calculateVolatilityScaledSize(ctx, setup, accountEquity, userSettings)
}
