package tradewind

import (
	"context"
	"errors"
	"sync"
)

// Constants for risk states.
const (
	RiskStatusNormal             = "NORMAL"
	RiskStatusShadowVerification = "SHADOW_VERIFICATION"
)

// Errors returned by shadow recovery.
var (
	ErrNilContext       = errors.New("context cannot be nil")
	ErrInvalidLossCount = errors.New("consecutive losses count cannot be negative")
)

// ShadowRecoveryEngine manages geometric streak throttling and shadow regime recovery.
// It is safe for concurrent use. The zero value is not usable; use NewShadowRecoveryEngine.
type ShadowRecoveryEngine struct {
	mu                         sync.RWMutex
	lossStreakConsecutiveCount int
	riskThrottlingScaleRatio   float64
	shadowRecoveryVerifiedFlag bool
	riskStatus                 string
	shadowWinStreakCount       int
	logger                     Logger
}

// NewShadowRecoveryEngine returns an engine starting in normal risk status with a throttling ratio of 1.0, meaning no size reduction.
func NewShadowRecoveryEngine(opts ...ShadowRecoveryOption) *ShadowRecoveryEngine {
	e := &ShadowRecoveryEngine{
		riskThrottlingScaleRatio: 1.0,
		riskStatus:               RiskStatusNormal,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(e)
		}
	}

	return e
}

// ShadowRecoveryOption is a functional option passed to NewShadowRecoveryEngine; a nil option is ignored.
type ShadowRecoveryOption func(*ShadowRecoveryEngine)

// WithShadowLogger supplies the logger the engine writes to; without
// one it writes to the process-global logger installed with SetLogger,
// and with neither set it is silent. A nil logger is ignored.
func WithShadowLogger(l Logger) ShadowRecoveryOption {
	return func(e *ShadowRecoveryEngine) {
		if l != nil {
			e.logger = l
		}
	}
}

// CalculateStreakRiskMultiplier halves the allowed size per consecutive loss: 1.0 at zero losses, 0.5 after one, 0.25 after two, and 0.125 for three or more.
func CalculateStreakRiskMultiplier(consecutiveLosses int) float64 {
	if consecutiveLosses <= 0 {
		return 1.0
	}

	switch consecutiveLosses {
	case 1:
		return 0.50
	case 2:
		return 0.25
	default:
		return 0.125
	}
}

// UpdateLossStreak records the new consecutive-loss count, recomputes the throttling ratio, and moves the engine into shadow verification at 3 or more losses, resetting verification;
// a streak below 3 leaves an in-progress verification alone, a nil ctx returns ErrNilContext, and a negative count returns ErrInvalidLossCount.
func (e *ShadowRecoveryEngine) UpdateLossStreak(ctx context.Context, lossStreakConsecutiveCount int) (string, error) {
	if ctx == nil {
		return "", ErrNilContext
	}

	if lossStreakConsecutiveCount < 0 {
		return "", ErrInvalidLossCount
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	e.lossStreakConsecutiveCount = lossStreakConsecutiveCount
	e.riskThrottlingScaleRatio = CalculateStreakRiskMultiplier(lossStreakConsecutiveCount)

	if lossStreakConsecutiveCount >= 3 {
		e.riskStatus = RiskStatusShadowVerification
		e.shadowRecoveryVerifiedFlag = false
		e.shadowWinStreakCount = 0
	} else if e.riskStatus != RiskStatusShadowVerification {
		e.riskStatus = RiskStatusNormal
	}

	return e.riskStatus, nil
}

// RecordShadowOutcome tracks shadow setup paper outcomes during recovery.
// The throttler reports outcomes automatically from the closed positions
// in the position store, so a host whose paper trades flow through the
// store does not need to call this. Call it only for paper outcomes
// that do not flow through the store. An outcome counts once: calling
// this for an outcome the throttler already reported counts it twice.
func (e *ShadowRecoveryEngine) RecordShadowOutcome(ctx context.Context, pnl float64) (bool, error) {
	if ctx == nil {
		return false, ErrNilContext
	}

	e.mu.Lock()
	defer e.mu.Unlock()

	if e.riskStatus != RiskStatusShadowVerification {
		return e.shadowRecoveryVerifiedFlag, nil
	}

	if pnl > 0 {
		e.shadowWinStreakCount++
	} else {
		e.shadowWinStreakCount = 0
	}

	if e.shadowWinStreakCount >= 2 {
		e.shadowRecoveryVerifiedFlag = true
		e.riskStatus = RiskStatusNormal
		e.lossStreakConsecutiveCount = 0
		e.riskThrottlingScaleRatio = 1.0

		logActivityTo(e.logger, ctx, "RISK", "INFO", "Paper-Recovery Validation Engine verified 2 consecutive paper wins: Trading resumed", "", nil)
	}

	return e.shadowRecoveryVerifiedFlag, nil
}

// RiskStatus returns the engine's current risk state as set by UpdateLossStreak and RecordShadowOutcome; a nil ctx returns ErrNilContext.
func (e *ShadowRecoveryEngine) RiskStatus(ctx context.Context) (string, error) {
	if ctx == nil {
		return "", ErrNilContext
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.riskStatus, nil
}

// IsShadowRecoveryVerified reports whether shadow recovery has been verified by 2 consecutive paper wins;
// the flag is cleared whenever a new loss streak of 3 or more begins, and a nil ctx returns ErrNilContext.
func (e *ShadowRecoveryEngine) IsShadowRecoveryVerified(ctx context.Context) (bool, error) {
	if ctx == nil {
		return false, ErrNilContext
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.shadowRecoveryVerifiedFlag, nil
}

// RiskThrottlingScaleRatio returns the size multiplier currently in effect, from 1.0 down to 0.125 as the loss streak grows; a nil ctx returns 0 and ErrNilContext.
func (e *ShadowRecoveryEngine) RiskThrottlingScaleRatio(ctx context.Context) (float64, error) {
	if ctx == nil {
		return 0, ErrNilContext
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.riskThrottlingScaleRatio, nil
}

// LossStreakConsecutiveCount returns the consecutive-loss count last recorded by UpdateLossStreak; a nil ctx returns 0 and ErrNilContext.
func (e *ShadowRecoveryEngine) LossStreakConsecutiveCount(ctx context.Context) (int, error) {
	if ctx == nil {
		return 0, ErrNilContext
	}

	e.mu.RLock()
	defer e.mu.RUnlock()

	return e.lossStreakConsecutiveCount, nil
}
