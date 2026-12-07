package tradewind

import (
	"context"
)

// DefaultSizer sizes positions from realized volatility: it targets a
// fixed fractional risk per trade, scales the size down when volatility
// is high relative to its baseline, and caps total exposure. It uses
// only the setup's market context (Sigma, RealizedVol, BaselineSigma,
// RiskReward) and the caller's risk settings, plus the setup's
// Confidence as the conviction. It makes no trade decision.
//
// The host may pass an alpha composite in the setup context's Analytics
// map, under the key "alpha_composite" (fallback "alpha_total"): when
// present it overrides Confidence for sizing. Absent keys mean
// Confidence is used. The keys are a host contract: the library reads
// them, the host decides what to put there.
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
