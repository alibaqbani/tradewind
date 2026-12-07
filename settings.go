package tradewind

import (
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNotFound is returned when no settings exist for a user.
var ErrNotFound = errors.New("settings not found")

// ErrSettingsNil is returned when a nil Settings is saved, like ErrOrderNil and ErrPositionNil for the sibling stores.
var ErrSettingsNil = errors.New("settings cannot be nil")

// RiskProfilePreset names a preset bundle of risk parameters applied by Settings.ApplyPreset.
type RiskProfilePreset string

// Risk profile preset values.
const (
	RiskProfilePresetConservative RiskProfilePreset = "conservative"
	RiskProfilePresetModerate     RiskProfilePreset = "moderate"
	RiskProfilePresetAggressive   RiskProfilePreset = "aggressive"
	RiskProfilePresetCustom       RiskProfilePreset = "custom"
)

// Settings represents the user-specific preferences and risk limits.
// Start from NewDefaultSettings; the zero value is not valid (it fails
// validation, for example with no initial funds).
type Settings struct {
	ID                          string            `json:"id"`
	UserID                      string            `json:"user_id"`
	RiskLimitPct                float64           `json:"risk_limit_pct"`
	DailyLossLimitPct           float64           `json:"daily_loss_limit_pct"`
	MaxOpenPositions            int               `json:"max_open_positions"`
	MaxExposure                 float64           `json:"max_exposure"`
	MaxDrawdown                 float64           `json:"max_drawdown"`
	ConsecutiveLossLimit        int               `json:"consecutive_loss_limit"`
	Slippage                    float64           `json:"slippage"`
	MakerFeeRate                float64           `json:"maker_fee_rate"`
	TakerFeeRate                float64           `json:"taker_fee_rate"`
	AutoBreakevenEnabled        bool              `json:"auto_breakeven_enabled"`
	AutoBreakevenTriggerPct     float64           `json:"auto_breakeven_trigger_pct"`
	TrailingStopEnabled         bool              `json:"trailing_stop_enabled"`
	TrailingStopTriggerPct      float64           `json:"trailing_stop_trigger_pct"`
	TrailingStopATRMultiplier   float64           `json:"trailing_stop_atr_multiplier"`
	OFIGuardEnabled             bool              `json:"ofi_guard_enabled"`
	ExchangeName                string            `json:"exchange_name"`
	Symbols                     []string          `json:"symbols"`
	InitialFunds                float64           `json:"initial_funds"`
	RiskProfilePreset           RiskProfilePreset `json:"risk_profile_preset"`
	MinRiskRewardRatio          float64           `json:"min_risk_reward_ratio"`
	WinStreakSizeThreshold      int               `json:"win_streak_size_threshold"`
	LossStreakSizeThreshold     int               `json:"loss_streak_size_threshold"`
	LossStreakPauseThreshold    int               `json:"loss_streak_pause_threshold"`
	WinStreakReductionPct       float64           `json:"win_streak_reduction_pct"`
	LossStreakReductionPct      float64           `json:"loss_streak_reduction_pct"`
	BehavioralPauseDurationMin  int               `json:"behavioral_pause_duration_min"`
	MaxPositionsPerSymbol       int               `json:"max_positions_per_symbol"`
	MaxSymbolExposurePct        float64           `json:"max_symbol_exposure_pct"`
	PyramidingAllowed           bool              `json:"pyramiding_allowed"`
	PyramidingMinRMultiple      float64           `json:"pyramiding_min_r_multiple"`
	MaxDirectionalClusterPct    float64           `json:"max_directional_cluster_pct"`
	SmartDrawdownDefenseEnabled bool              `json:"smart_drawdown_defense_enabled"`
	LossStreakConfidenceCeiling float64           `json:"loss_streak_confidence_ceiling"`
	LossStreakDecayRate         float64           `json:"loss_streak_decay_rate"`
	PerSymbolQuarantineEnabled  bool              `json:"per_symbol_quarantine_enabled"`
	ShadowRecoveryEnabled       bool              `json:"shadow_recovery_enabled"`
	ConfidenceThreshold         float64           `json:"confidence_threshold"`
	SizingRiskMultiplier        float64           `json:"sizing_risk_multiplier"`
	UpdatedAt                   time.Time         `json:"updated_at"`
}

// ValidationError is the error Settings.Validate returns when settings fail validation, carrying every violation as a string in Details; its Error string is only the generic "validation failed", so callers must read Details for the reasons.
type ValidationError struct {
	Details []string `json:"details"`
}

// Error returns the validation violations as a single message.
func (v *ValidationError) Error() string {
	if len(v.Details) == 0 {
		return "validation failed"
	}
	return "validation failed: " + strings.Join(v.Details, "; ")
}

// Validate enforces financial best-practice guardrails and platform quotas.
// Symbol existence is checked against supportedSymbols when a market list
// is supplied. Without a market list, symbols cannot be validated: setting
// symbols without one is rejected (fail-closed), so a caller that cannot
// fetch the market list fails the save instead of saving unvalidated symbols.
// Callers validating settings that carry symbols must therefore supply
// supportedSymbols; passing nil or an empty list with symbols set is an error.
// The 0–5% bands on maker/taker fee rates and slippage (and the 0.0001–0.05
// bands on breakeven/trailing-stop trigger percentages) are the library's
// validation bands: values outside them are rejected, not clamped.
func (s *Settings) Validate(limits Limits, supportedSymbols []string) error {
	var details []string

	details = append(details, s.validateFinancialLimits(limits)...)
	details = append(details, s.validateOperationalLimits(limits)...)
	details = append(details, s.validateSymbolSupport(limits, supportedSymbols)...)

	if len(details) > 0 {
		return &ValidationError{Details: details}
	}

	return nil
}

func (s *Settings) validateFinancialLimits(limits Limits) []string {
	var details []string

	// Risk Per Trade
	if s.RiskLimitPct < 0.1 || s.RiskLimitPct > limits.MaxRiskLimitPct {
		details = append(details, fmt.Sprintf("risk_limit_pct must be between 0.1 and %.1f", limits.MaxRiskLimitPct))
	}

	// Daily Loss Limit
	if s.DailyLossLimitPct < 0.5 || s.DailyLossLimitPct > limits.MaxDailyLossPct {
		details = append(
			details,
			fmt.Sprintf("daily_loss_limit_pct must be between 0.5 and %.1f", limits.MaxDailyLossPct),
		)
	}

	// Max Exposure
	if s.MaxExposure <= 0 {
		details = append(details, "max_exposure must be greater than 0")
	}

	// Max Drawdown
	if s.MaxDrawdown <= 0 {
		details = append(details, "max_drawdown must be greater than 0")
	}
	if s.MaxDrawdown > s.MaxExposure {
		details = append(details, "max_drawdown cannot exceed max_exposure")
	}

	if s.MakerFeeRate < 0 || s.MakerFeeRate > 0.05 {
		details = append(details, "maker_fee_rate must be between 0 and 0.05")
	}

	if s.TakerFeeRate < 0 || s.TakerFeeRate > 0.05 {
		details = append(details, "taker_fee_rate must be between 0 and 0.05")
	}

	details = append(details, s.validatePositionProtection()...)

	return details
}

func (s *Settings) validatePositionProtection() []string {
	var details []string

	if s.AutoBreakevenTriggerPct < 0.0001 || s.AutoBreakevenTriggerPct > 0.05 {
		details = append(details, "auto_breakeven_trigger_pct must be between 0.0001 and 0.05")
	}

	if s.TrailingStopTriggerPct < 0.0001 || s.TrailingStopTriggerPct > 0.05 {
		details = append(details, "trailing_stop_trigger_pct must be between 0.0001 and 0.05")
	}

	if s.TrailingStopATRMultiplier < 0.1 || s.TrailingStopATRMultiplier > 10.0 {
		details = append(details, "trailing_stop_atr_multiplier must be between 0.1 and 10.0")
	}

	return details
}

func (s *Settings) validateOperationalLimits(limits Limits) []string {
	var details []string

	details = append(details, s.validateBasicOperationalLimits(limits)...)
	details = append(details, s.validateExchangeSettings()...)
	details = append(details, s.validateBehavioralThrottles()...)

	if s.MinRiskRewardRatio != 0 && (s.MinRiskRewardRatio < 1.0 || s.MinRiskRewardRatio > 10.0) {
		details = append(details, "min_risk_reward_ratio must be between 1.0 and 10.0")
	}

	return details
}

// ApplyPreset records preset and overwrites RiskLimitPct, DailyLossLimitPct, MinRiskRewardRatio, MaxOpenPositions, and MaxSymbolExposurePct with that profile's fixed values;
// Custom only records the preset and preserves the current values.
func (s *Settings) ApplyPreset(preset RiskProfilePreset) {
	s.RiskProfilePreset = preset
	switch preset {
	case RiskProfilePresetConservative:
		s.RiskLimitPct = 0.5
		s.DailyLossLimitPct = 2.0
		s.MinRiskRewardRatio = 2.0
		s.MaxOpenPositions = 2
		s.MaxSymbolExposurePct = 15.0
	case RiskProfilePresetAggressive:
		s.RiskLimitPct = 2.0
		s.DailyLossLimitPct = 5.0
		s.MinRiskRewardRatio = 1.2
		s.MaxOpenPositions = 5
		s.MaxSymbolExposurePct = 35.0
	case RiskProfilePresetModerate:
		s.RiskLimitPct = 1.0
		s.DailyLossLimitPct = 3.0
		s.MinRiskRewardRatio = 1.50
		s.MaxOpenPositions = 3
		s.MaxSymbolExposurePct = 25.0
	case RiskProfilePresetCustom:
		// Custom settings preserved as specified by user
	}
}

func (s *Settings) validateBasicOperationalLimits(limits Limits) []string {
	var details []string

	if s.MaxOpenPositions < 1 || s.MaxOpenPositions > limits.MaxOpenPositions {
		details = append(details, fmt.Sprintf("max_open_positions must be between 1 and %d", limits.MaxOpenPositions))
	}

	if s.ConsecutiveLossLimit < 1 || s.ConsecutiveLossLimit > limits.MaxConsecutiveLosses {
		details = append(details, fmt.Sprintf("consecutive_loss_limit must be between 1 and %d", limits.MaxConsecutiveLosses))
	}

	if s.Slippage < 0 || s.Slippage > 0.05 {
		details = append(details, "slippage must be between 0 and 0.05")
	}

	if s.InitialFunds <= 0 {
		details = append(details, "initial_funds must be greater than 0")
	}

	return details
}

func (s *Settings) validateExchangeSettings() []string {
	var details []string

	exchangeName := strings.ToLower(strings.TrimSpace(s.ExchangeName))
	if exchangeName == "" {
		details = append(details, "exchange_name is required")
	}

	return details
}

func (s *Settings) validateBehavioralThrottles() []string {
	var details []string

	if s.WinStreakSizeThreshold < 0 {
		details = append(details, "win_streak_size_threshold must be non-negative")
	}

	if s.LossStreakSizeThreshold < 0 {
		details = append(details, "loss_streak_size_threshold must be non-negative")
	}

	if s.LossStreakPauseThreshold < 0 {
		details = append(details, "loss_streak_pause_threshold must be non-negative")
	}

	if s.WinStreakReductionPct < 0 || s.WinStreakReductionPct > 100 {
		details = append(details, "win_streak_reduction_pct must be between 0 and 100")
	}

	if s.LossStreakReductionPct < 0 || s.LossStreakReductionPct > 100 {
		details = append(details, "loss_streak_reduction_pct must be between 0 and 100")
	}

	if s.BehavioralPauseDurationMin < 0 {
		details = append(details, "behavioral_pause_duration_min must be non-negative")
	}

	if s.LossStreakConfidenceCeiling != 0 && (s.LossStreakConfidenceCeiling < 0.50 || s.LossStreakConfidenceCeiling > 1.0) {
		details = append(details, "loss_streak_confidence_ceiling must be between 0.50 and 1.0")
	}

	if s.LossStreakDecayRate != 0 && (s.LossStreakDecayRate < 0.01 || s.LossStreakDecayRate > 1.0) {
		details = append(details, "loss_streak_decay_rate must be between 0.01 and 1.0")
	}

	return details
}

func (s *Settings) validateSymbolSupport(limits Limits, supportedSymbols []string) []string {
	var details []string

	// Symbols Count
	if len(s.Symbols) > limits.MaxActiveSymbols {
		details = append(details, fmt.Sprintf("too many symbols: maximum is %d", limits.MaxActiveSymbols))
	}

	// Without a market list, symbols cannot be validated, so setting
	// symbols is rejected: the caller must supply a market list.
	if len(supportedSymbols) > 0 {
		supportedMap := make(map[string]bool)
		for _, sym := range supportedSymbols {
			supportedMap[sym] = true
		}
		for _, sym := range s.Symbols {
			if !supportedMap[sym] {
				details = append(details, fmt.Sprintf("symbol %s is not supported on exchange %s", sym, s.ExchangeName))
			}
		}
	} else if len(s.Symbols) > 0 && s.ExchangeName != "" {
		details = append(details, fmt.Sprintf("cannot validate symbols: market list for exchange %s is unavailable", s.ExchangeName))
	}

	return details
}

// NewDefaultSettings returns Settings with default values; the user ID is optional (variadic), so both NewDefaultSettings() and NewDefaultSettings(userID) compile.
func NewDefaultSettings(userID ...string) *Settings {
	var id string
	if len(userID) > 0 {
		id = userID[0]
	}

	return &Settings{
		UserID:                    id,
		RiskLimitPct:              1.0,
		DailyLossLimitPct:         3.0,
		MaxOpenPositions:          3,
		MaxExposure:               10000,
		MaxDrawdown:               500,
		ConsecutiveLossLimit:      3,
		Slippage:                  0.001,
		MakerFeeRate:              DefaultMakerFeeRate,
		TakerFeeRate:              DefaultTakerFeeRate,
		AutoBreakevenEnabled:      true,
		AutoBreakevenTriggerPct:   0.0030,
		TrailingStopEnabled:       false,
		TrailingStopTriggerPct:    0.0060,
		TrailingStopATRMultiplier: 1.50,
		OFIGuardEnabled:           false,
		ExchangeName:              "binance",
		Symbols:                   []string{},
		InitialFunds:              10000.0,
		// Risk Profile & Operational Parameters
		RiskProfilePreset:  RiskProfilePresetModerate,
		MinRiskRewardRatio: 1.50,
		// Behavioral Throttles
		WinStreakSizeThreshold:     5,
		LossStreakSizeThreshold:    2,
		LossStreakPauseThreshold:   3,
		WinStreakReductionPct:      25.0,
		LossStreakReductionPct:     50.0,
		BehavioralPauseDurationMin: 30,
		MaxPositionsPerSymbol:      1,
		MaxSymbolExposurePct:       25.0,
		PyramidingAllowed:          false,
		PyramidingMinRMultiple:     1.0,
		MaxDirectionalClusterPct:   70.0,
		// Confidence & Sizing Control
		ConfidenceThreshold:  0.70,
		SizingRiskMultiplier: 0.35,
		// Smart Drawdown Defense
		SmartDrawdownDefenseEnabled: true,
		LossStreakConfidenceCeiling: 0.85,
		LossStreakDecayRate:         0.65,
		PerSymbolQuarantineEnabled:  true,
		ShadowRecoveryEnabled:       true,
	}
}
