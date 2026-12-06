package papertrade

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestCalculateStreakRiskMultiplier(t *testing.T) {
	tests := []struct {
		losses   int
		expected float64
	}{
		{losses: -1, expected: 1.0},
		{losses: 0, expected: 1.0},
		{losses: 1, expected: 0.50},
		{losses: 2, expected: 0.25},
		{losses: 3, expected: 0.125},
		{losses: 5, expected: 0.125},
	}

	for _, tt := range tests {
		actual := CalculateStreakRiskMultiplier(tt.losses)
		assert.Equal(t, tt.expected, actual)
	}
}

func TestShadowRecoveryEngine_StateTransitions(t *testing.T) {
	ctx := context.Background()
	engine := NewShadowRecoveryEngine()

	// Initial status check
	status, err := engine.GetRiskStatus(ctx)
	require.NoError(t, err)
	assert.Equal(t, RiskStatusNormal, status)

	ratio, err := engine.GetRiskThrottlingScaleRatio(ctx)
	require.NoError(t, err)
	assert.Equal(t, 1.0, ratio)

	// Update loss streak to 1 loss
	status, err = engine.UpdateLossStreak(ctx, 1)
	require.NoError(t, err)
	assert.Equal(t, RiskStatusNormal, status)
	ratio, _ = engine.GetRiskThrottlingScaleRatio(ctx)
	assert.Equal(t, 0.50, ratio)

	// Update loss streak to 2 losses
	status, err = engine.UpdateLossStreak(ctx, 2)
	require.NoError(t, err)
	assert.Equal(t, RiskStatusNormal, status)
	ratio, _ = engine.GetRiskThrottlingScaleRatio(ctx)
	assert.Equal(t, 0.25, ratio)

	// Update loss streak to 3 losses -> transitions to SHADOW_VERIFICATION
	status, err = engine.UpdateLossStreak(ctx, 3)
	require.NoError(t, err)
	assert.Equal(t, RiskStatusShadowVerification, status)
	ratio, _ = engine.GetRiskThrottlingScaleRatio(ctx)
	assert.Equal(t, 0.125, ratio)

	verified, err := engine.IsShadowRecoveryVerified(ctx)
	require.NoError(t, err)
	assert.False(t, verified)

	count, err := engine.GetLossStreakConsecutiveCount(ctx)
	require.NoError(t, err)
	assert.Equal(t, 3, count)
}

func TestShadowRecoveryEngine_RecordShadowOutcome(t *testing.T) {
	ctx := context.Background()
	engine := NewShadowRecoveryEngine()

	// Update loss streak to 3 to trigger shadow mode
	_, err := engine.UpdateLossStreak(ctx, 3)
	require.NoError(t, err)

	// 1st shadow setup: loss (P&L <= 0) resets shadow win streak
	verified, err := engine.RecordShadowOutcome(ctx, -50.0)
	require.NoError(t, err)
	assert.False(t, verified)

	status, _ := engine.GetRiskStatus(ctx)
	assert.Equal(t, RiskStatusShadowVerification, status)

	// 1st winning shadow setup (P&L > 0)
	verified, err = engine.RecordShadowOutcome(ctx, 100.0)
	require.NoError(t, err)
	assert.False(t, verified)

	// 2nd consecutive winning shadow setup -> verifies recovery
	verified, err = engine.RecordShadowOutcome(ctx, 150.0)
	require.NoError(t, err)
	assert.True(t, verified)

	// Status should transition back to NORMAL
	status, _ = engine.GetRiskStatus(ctx)
	assert.Equal(t, RiskStatusNormal, status)

	verifiedFlag, _ := engine.IsShadowRecoveryVerified(ctx)
	assert.True(t, verifiedFlag)

	// Further shadow outcomes in NORMAL mode return current verified status
	verified, err = engine.RecordShadowOutcome(ctx, 50.0)
	require.NoError(t, err)
	assert.True(t, verified)
}

func TestShadowRecoveryEngine_Validation(t *testing.T) {
	engine := NewShadowRecoveryEngine()

	_, err := engine.UpdateLossStreak(nil, 1)
	assert.ErrorIs(t, err, ErrNilContext)

	_, err = engine.UpdateLossStreak(context.Background(), -1)
	assert.ErrorIs(t, err, ErrInvalidLossCount)

	_, err = engine.RecordShadowOutcome(nil, 10.0)
	assert.ErrorIs(t, err, ErrNilContext)

	_, err = engine.GetRiskStatus(nil)
	assert.ErrorIs(t, err, ErrNilContext)

	_, err = engine.IsShadowRecoveryVerified(nil)
	assert.ErrorIs(t, err, ErrNilContext)

	_, err = engine.GetRiskThrottlingScaleRatio(nil)
	assert.ErrorIs(t, err, ErrNilContext)

	_, err = engine.GetLossStreakConsecutiveCount(nil)
	assert.ErrorIs(t, err, ErrNilContext)
}
