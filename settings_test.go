package tradewind_test

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
)

func TestSettings_Validate(t *testing.T) {
	limits := tradewind.NewDefaultLimits()

	supportedSymbols := []string{"BTCUSDT", "ETHUSDT", "SOLUSDT"}

	tests := []struct {
		name        string
		settings    *tradewind.Settings
		support     []string
		expectedErr bool
		errCount    int
	}{
		{
			name: "valid settings",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				Symbols:                   []string{"BTCUSDT"},
				InitialFunds:              10000,
			},
			support:     supportedSymbols,
			expectedErr: false,
		},
		{
			name: "non-binance exchange name is accepted",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "kraken",
				Symbols:                   []string{"BTCUSDT"},
				InitialFunds:              10000,
			},
			support:     supportedSymbols,
			expectedErr: false,
		},
		{
			name: "symbols without a market list are rejected",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				Symbols:                   []string{"BTCUSDT"},
				InitialFunds:              10000,
			},
			support:     nil,
			expectedErr: true,
		},
		{
			name: "invalid position protection - trigger pct out of bounds",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.06,    // > 0.05
				TrailingStopTriggerPct:    0.00001, // < 0.0001
				TrailingStopATRMultiplier: 15.0,    // > 10.0
				ExchangeName:              "binance",
				InitialFunds:              10000,
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    3,
		},
		{
			name: "invalid risk limit pct",
			settings: &tradewind.Settings{
				RiskLimitPct:              6.0, // too high
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				InitialFunds:              10000,
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    1,
		},
		{
			name: "invalid min risk reward ratio high",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				InitialFunds:              10000,
				MinRiskRewardRatio:        12.0,
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    1,
		},
		{
			name: "valid custom risk reward ratio",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				Symbols:                   []string{"BTCUSDT"},
				InitialFunds:              10000,
				MinRiskRewardRatio:        2.5,
			},
			support:     supportedSymbols,
			expectedErr: false,
		},
		{
			name: "invalid daily loss limit",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         0.1, // too low
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				InitialFunds:              10000,
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    1,
		},
		{
			name: "max drawdown exceeds max exposure",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               1000,
				MaxDrawdown:               1500, // too high
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				InitialFunds:              10000,
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    1,
		},
		{
			name: "too many symbols",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				Symbols:                   []string{"BTCUSDT", "ETHUSDT", "SOLUSDT", "4", "5", "6"},
				InitialFunds:              10000,
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    4, // too many symbols (6 > 5) + 3 unsupported symbols ("4", "5", "6")
		},
		{
			name: "invalid initial funds",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				InitialFunds:              0, // invalid
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    1,
		},
		{
			name: "unsupported symbol",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				Symbols:                   []string{"FAKEUSDT"},
				InitialFunds:              10000,
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    1,
		},
		{
			name: "symbols with an empty market list are rejected",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				Symbols:                   []string{"BTCUSDT"},
				InitialFunds:              10000,
			},
			support:     []string{}, // Empty support list
			expectedErr: true,
		},
		{
			name: "valid custom fee rates",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				Symbols:                   []string{"BTCUSDT"},
				InitialFunds:              10000,
				MakerFeeRate:              0.001,
				TakerFeeRate:              0.002,
			},
			support:     supportedSymbols,
			expectedErr: false,
		},
		{
			name: "valid auto-sync fee rates (0.0)",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				Symbols:                   []string{"BTCUSDT"},
				InitialFunds:              10000,
				MakerFeeRate:              0.0,
				TakerFeeRate:              0.0,
			},
			support:     supportedSymbols,
			expectedErr: false,
		},
		{
			name: "out of bounds fee rates - negative maker fee",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				InitialFunds:              10000,
				MakerFeeRate:              -0.01,
				TakerFeeRate:              0.001,
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    1,
		},
		{
			name: "out of bounds fee rates - taker fee above max (0.05)",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "binance",
				InitialFunds:              10000,
				MakerFeeRate:              0.01,
				TakerFeeRate:              0.06,
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    1,
		},
		{
			name: "non-binance exchange name without symbols is accepted",
			settings: &tradewind.Settings{
				RiskLimitPct:              1.0,
				DailyLossLimitPct:         3.0,
				MaxOpenPositions:          3,
				MaxExposure:               10000,
				MaxDrawdown:               500,
				ConsecutiveLossLimit:      3,
				Slippage:                  0.001,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
				ExchangeName:              "kraken",
				InitialFunds:              10000,
			},
			support:     supportedSymbols,
			expectedErr: false,
		},
		{
			name: "multiple errors",
			settings: &tradewind.Settings{
				RiskLimitPct:              -1.0,
				DailyLossLimitPct:         20.0,
				MaxOpenPositions:          0,
				MaxExposure:               0,
				MaxDrawdown:               0,
				ConsecutiveLossLimit:      0,
				ExchangeName:              "",
				InitialFunds:              -100,
				AutoBreakevenTriggerPct:   0.0030,
				TrailingStopTriggerPct:    0.0060,
				TrailingStopATRMultiplier: 1.5,
			},
			support:     supportedSymbols,
			expectedErr: true,
			errCount:    8,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := tt.settings.Validate(limits, tt.support)
			if tt.expectedErr {
				assert.Error(t, err)
				if tt.errCount > 0 {
					var ve *tradewind.ValidationError
					ok := errors.As(err, &ve)
					assert.True(t, ok, "Error should be of type *ValidationError")
					assert.Equal(
						t,
						tt.errCount,
						len(ve.Details),
						"Should have %d error details in test %s, got %v",
						tt.errCount,
						tt.name,
						ve.Details,
					)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestNewDefaultSettings(t *testing.T) {
	s := tradewind.NewDefaultSettings("user-123")
	assert.Equal(t, "user-123", s.UserID)
	assert.Equal(t, "binance", s.ExchangeName)
	assert.Equal(t, 10000.0, s.InitialFunds)
	assert.Equal(t, tradewind.RiskProfilePresetModerate, s.RiskProfilePreset)
	assert.Equal(t, 0.0005, s.TakerFeeRate)
	assert.Equal(t, 1.50, s.MinRiskRewardRatio)
	assert.Equal(t, 1, s.MaxPositionsPerSymbol)
	assert.Equal(t, 25.0, s.MaxSymbolExposurePct)
	assert.False(t, s.PyramidingAllowed)
	assert.Equal(t, 1.0, s.PyramidingMinRMultiple)
	assert.Equal(t, 70.0, s.MaxDirectionalClusterPct)
	assert.Equal(t, 0.70, s.ConfidenceThreshold)
	assert.Equal(t, 0.35, s.SizingRiskMultiplier)
}

func TestApplyPreset(t *testing.T) {
	s := tradewind.NewDefaultSettings("user-1")

	s.ApplyPreset(tradewind.RiskProfilePresetConservative)
	assert.Equal(t, tradewind.RiskProfilePresetConservative, s.RiskProfilePreset)
	assert.Equal(t, 0.5, s.RiskLimitPct)
	assert.Equal(t, 2.0, s.DailyLossLimitPct)
	assert.Equal(t, 2.0, s.MinRiskRewardRatio)
	assert.Equal(t, 2, s.MaxOpenPositions)
	assert.Equal(t, 15.0, s.MaxSymbolExposurePct)

	s.ApplyPreset(tradewind.RiskProfilePresetAggressive)
	assert.Equal(t, tradewind.RiskProfilePresetAggressive, s.RiskProfilePreset)
	assert.Equal(t, 2.0, s.RiskLimitPct)
	assert.Equal(t, 5.0, s.DailyLossLimitPct)
	assert.Equal(t, 1.2, s.MinRiskRewardRatio)
	assert.Equal(t, 5, s.MaxOpenPositions)
	assert.Equal(t, 35.0, s.MaxSymbolExposurePct)
}

func TestSettings_Serialization(t *testing.T) {
	original := &tradewind.Settings{
		ID:                        "set-123",
		UserID:                    "user-456",
		MakerFeeRate:              0.001,
		TakerFeeRate:              0.002,
		AutoBreakevenEnabled:      true,
		AutoBreakevenTriggerPct:   0.003,
		TrailingStopEnabled:       true,
		TrailingStopTriggerPct:    0.006,
		TrailingStopATRMultiplier: 1.5,
		OFIGuardEnabled:           true,
		RiskProfilePreset:         tradewind.RiskProfilePresetAggressive,
		MinRiskRewardRatio:        2.0,
		MaxPositionsPerSymbol:     2,
		MaxSymbolExposurePct:      30.0,
		PyramidingAllowed:         true,
		PyramidingMinRMultiple:    1.5,
		MaxDirectionalClusterPct:  60.0,
		ConfidenceThreshold:       0.80,
		SizingRiskMultiplier:      0.40,
	}

	data, err := json.Marshal(original)
	assert.NoError(t, err)

	var result tradewind.Settings
	err = json.Unmarshal(data, &result)
	assert.NoError(t, err)

	assert.Equal(t, original.ID, result.ID)
	assert.Equal(t, original.UserID, result.UserID)
	assert.Equal(t, original.MakerFeeRate, result.MakerFeeRate)
	assert.Equal(t, original.TakerFeeRate, result.TakerFeeRate)
	assert.Equal(t, original.AutoBreakevenEnabled, result.AutoBreakevenEnabled)
	assert.Equal(t, original.AutoBreakevenTriggerPct, result.AutoBreakevenTriggerPct)
	assert.Equal(t, original.TrailingStopEnabled, result.TrailingStopEnabled)
	assert.Equal(t, original.TrailingStopTriggerPct, result.TrailingStopTriggerPct)
	assert.Equal(t, original.TrailingStopATRMultiplier, result.TrailingStopATRMultiplier)
	assert.Equal(t, original.OFIGuardEnabled, result.OFIGuardEnabled)
	assert.Equal(t, original.RiskProfilePreset, result.RiskProfilePreset)
	assert.Equal(t, original.MinRiskRewardRatio, result.MinRiskRewardRatio)
	assert.Equal(t, original.MaxPositionsPerSymbol, result.MaxPositionsPerSymbol)
	assert.Equal(t, original.MaxSymbolExposurePct, result.MaxSymbolExposurePct)
	assert.Equal(t, original.PyramidingAllowed, result.PyramidingAllowed)
	assert.Equal(t, original.PyramidingMinRMultiple, result.PyramidingMinRMultiple)
	assert.Equal(t, original.MaxDirectionalClusterPct, result.MaxDirectionalClusterPct)
	assert.Equal(t, original.ConfidenceThreshold, result.ConfidenceThreshold)
	assert.Equal(t, original.SizingRiskMultiplier, result.SizingRiskMultiplier)
}
