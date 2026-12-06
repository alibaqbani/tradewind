package risk

import (
	"context"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/alibaqbani/papertrade/types"
)

const keyLossStreak = "loss_streak"

// Throttler handles behavioral-based trading adjustments.
type Throttler struct {
	positionStore types.PositionStore
	shadowEngine  *ShadowRecoveryEngine
}

func (t *Throttler) ensureStore() types.PositionStore {
	if t == nil {
		return types.NewMemPositionStore()
	}
	if t.positionStore == nil || isNilStore(t.positionStore) {
		t.positionStore = types.NewMemPositionStore()
	}

	return t.positionStore
}

// NewThrottler creates a new Throttler instance.
func NewThrottler(store types.PositionStore, shadowEngine ...*ShadowRecoveryEngine) *Throttler {
	if store == nil || isNilStore(store) {
		store = types.NewMemPositionStore()
	}

	var se *ShadowRecoveryEngine
	if len(shadowEngine) > 0 {
		se = shadowEngine[0]
	}

	return &Throttler{
		positionStore: store,
		shadowEngine:  se,
	}
}

// SetShadowEngine sets or updates the shadow recovery engine.
func (t *Throttler) SetShadowEngine(shadowEngine *ShadowRecoveryEngine) {
	t.shadowEngine = shadowEngine
}

// CalculateThrottles evaluates win/loss streaks and returns size adjustments or halts.
func (t *Throttler) CalculateThrottles(ctx context.Context, userID string, s *types.Settings) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	if userID == "" || s == nil {
		return 1.0, false, time.Time{}, "", nil
	}

	closed, err := t.getClosedPositions(ctx, userID)
	if err != nil {
		return 1.0, false, time.Time{}, "", err
	}

	if len(closed) == 0 {
		return 1.0, false, time.Time{}, "", nil
	}

	winStreak, lossStreak, lastLossTime := t.calculateStreaks(closed)

	if s.SmartDrawdownDefenseEnabled {
		return t.applySmartDrawdown(ctx, winStreak, lossStreak, lastLossTime, s, closed)
	}

	return t.applyThresholds(winStreak, lossStreak, lastLossTime, s)
}

func (t *Throttler) applySmartDrawdown(ctx context.Context, winStreak, lossStreak int, lastLossTime time.Time, s *types.Settings, closed []*types.Position) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	if active, m, r := t.checkShadowRecoveryState(ctx, s); active {
		return m, false, time.Time{}, r, nil
	}

	pauseThreshold := s.LossStreakPauseThreshold
	if pauseThreshold <= 0 {
		pauseThreshold = 3
	}

	if lossStreak >= pauseThreshold {
		return t.handlePauseStreak(ctx, lossStreak, s, closed)
	}

	if lossStreak > 0 {
		return t.handleLossStreakDecay(ctx, lossStreak, s)
	}

	if s.WinStreakSizeThreshold > 0 && winStreak >= s.WinStreakSizeThreshold {
		return t.handleWinStreakReduction(winStreak, s)
	}

	return 1.0, false, time.Time{}, "", nil
}

func (t *Throttler) checkShadowRecoveryState(ctx context.Context, s *types.Settings) (active bool, multiplier float64, reason string) {
	if !s.ShadowRecoveryEnabled || t.shadowEngine == nil {
		return false, 1.0, ""
	}

	verified, _ := t.shadowEngine.IsShadowRecoveryVerified(ctx)
	if verified {
		return true, 1.0, "Shadow recovery verified: Trading resumed"
	}

	status, err := t.shadowEngine.GetRiskStatus(ctx)
	if err == nil && status == RiskStatusShadowVerification {
		return true, 0.0, "Shadow recovery mode active: trading paused until 2 consecutive paper wins"
	}

	return false, 1.0, ""
}

func (t *Throttler) handlePauseStreak(ctx context.Context, lossStreak int, s *types.Settings, closed []*types.Position) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	if s.PerSymbolQuarantineEnabled {
		singleSymbol, sym := t.isLossStreakSingleSymbol(closed, lossStreak)
		if singleSymbol {
			msg := fmt.Sprintf("Smart drawdown active: symbol %s quarantined (%d losses); unaffected pairs remain active", sym, lossStreak)
			types.LogActivity(ctx, "RISK", "WARN", msg, sym, map[string]any{keyLossStreak: lossStreak})

			return 1.0, false, time.Time{}, msg, nil
		}
	}

	if s.ShadowRecoveryEnabled && t.shadowEngine != nil {
		_, _ = t.shadowEngine.UpdateLossStreak(ctx, lossStreak)
		msg := fmt.Sprintf("Smart drawdown defense: %d consecutive losses shifted system to shadow recovery mode", lossStreak)
		types.LogActivity(ctx, "RISK", "WARN", msg, "", map[string]any{keyLossStreak: lossStreak})

		return 0.0, false, time.Time{}, msg, nil
	}

	return 1.0, false, time.Time{}, "", nil
}

func (t *Throttler) handleLossStreakDecay(ctx context.Context, lossStreak int, s *types.Settings) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	decayRate := s.LossStreakDecayRate
	if decayRate <= 0 {
		decayRate = 0.65
	}
	multiplier = math.Pow(decayRate, float64(lossStreak))
	reason = fmt.Sprintf("Size reduced %.0f%% due to %d consecutive losses (drawdown defense)", (1.0-multiplier)*100.0, lossStreak)

	types.LogActivity(ctx, "RISK", "WARN", fmt.Sprintf("Smart Drawdown Defense activated: Position size reduced due to %d consecutive losses", lossStreak), "", map[string]any{keyLossStreak: lossStreak, "multiplier": multiplier})

	return multiplier, false, time.Time{}, reason, nil
}

func (t *Throttler) handleWinStreakReduction(winStreak int, s *types.Settings) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	multiplier = 1.0 - (s.WinStreakReductionPct / 100.0)
	reason = fmt.Sprintf("Size reduced %.0f%% due to %d consecutive wins", s.WinStreakReductionPct, winStreak)

	return multiplier, false, time.Time{}, reason, nil
}

func (t *Throttler) isLossStreakSingleSymbol(closed []*types.Position, lossStreak int) (isSingle bool, symbol string) {
	if lossStreak <= 0 || len(closed) < lossStreak {
		return false, ""
	}

	firstSym := ""
	count := 0

	for i := range closed {
		p := closed[i]
		if p.RealizedPnL < -throttleNoiseEpsilon {
			if firstSym == "" {
				firstSym = p.Symbol
			} else if p.Symbol != firstSym {
				return false, ""
			}
			count++
			if count == lossStreak {
				return true, firstSym
			}
		} else if p.RealizedPnL > throttleNoiseEpsilon {
			break
		}
	}

	if count == lossStreak && firstSym != "" {
		return true, firstSym
	}

	return false, ""
}

// GetRequiredConfidenceThreshold computes the confidence threshold escalated during loss streaks.
func (t *Throttler) GetRequiredConfidenceThreshold(lossStreak int, s *types.Settings) float64 {
	baseConf := 0.70
	if s != nil && s.ConfidenceThreshold > 0 {
		baseConf = s.ConfidenceThreshold
	}

	if s == nil || !s.SmartDrawdownDefenseEnabled || lossStreak <= 0 {
		return baseConf
	}

	sniper := s.LossStreakSniperThreshold
	if sniper <= 0 {
		sniper = 0.85
	}

	if sniper <= baseConf {
		return baseConf
	}

	pauseThreshold := s.LossStreakPauseThreshold
	if pauseThreshold <= 1 {
		pauseThreshold = 3
	}
	maxStreak := pauseThreshold - 1

	step := float64(lossStreak) / float64(maxStreak)
	if step > 1.0 {
		step = 1.0
	}

	return baseConf + (sniper-baseConf)*step
}

// GetRequiredConfidence gets the escalated confidence threshold for a user.
func (t *Throttler) GetRequiredConfidence(ctx context.Context, userID string, s *types.Settings) (float64, error) {
	if userID == "" || s == nil {
		return 0.70, nil
	}

	closed, err := t.getClosedPositions(ctx, userID)
	if err != nil {
		return s.ConfidenceThreshold, err
	}

	_, lossStreak, _ := t.calculateStreaks(closed)

	return t.GetRequiredConfidenceThreshold(lossStreak, s), nil
}

// IsSymbolQuarantined checks if a specific symbol is quarantined due to symbol-level loss streak.
func (t *Throttler) IsSymbolQuarantined(ctx context.Context, userID, symbol string, s *types.Settings) (quarantined bool, reason string, err error) {
	if userID == "" || symbol == "" || s == nil || !s.SmartDrawdownDefenseEnabled || !s.PerSymbolQuarantineEnabled {
		return false, "", nil
	}

	closed, err := t.getClosedPositions(ctx, userID)
	if err != nil {
		return false, "", err
	}

	_, symbolLossStreak, _ := t.calculateStreaksForSymbol(closed, symbol)

	pauseThreshold := s.LossStreakPauseThreshold
	if pauseThreshold <= 0 {
		pauseThreshold = 3
	}

	if symbolLossStreak >= pauseThreshold {
		return true, fmt.Sprintf("Symbol %s is quarantined due to %d consecutive losses", symbol, symbolLossStreak), nil
	}

	return false, "", nil
}

func (t *Throttler) getClosedPositions(ctx context.Context, userID string) ([]*types.Position, error) {
	store := t.ensureStore()
	allPositions, err := store.List(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list positions: %w", err)
	}

	var closed []*types.Position

	for i := range allPositions {
		if allPositions[i].Status == types.PositionStatusClosed {
			closed = append(closed, allPositions[i])
		}
	}

	// Sort by UpdatedAt descending to get latest first
	sort.Slice(closed, func(i, j int) bool {
		return closed[i].UpdatedAt.After(closed[j].UpdatedAt)
	})

	return closed, nil
}

const throttleNoiseEpsilon = 1e-4

func (t *Throttler) calculateStreaks(closed []*types.Position) (winStreak, lossStreak int, lastLossTime time.Time) {
	for i := range closed {
		p := closed[i]

		switch {
		case p.RealizedPnL > throttleNoiseEpsilon:
			if lossStreak == 0 {
				winStreak++
			} else {
				return winStreak, lossStreak, lastLossTime
			}
		case p.RealizedPnL < -throttleNoiseEpsilon:
			if winStreak == 0 {
				if lossStreak == 0 {
					lastLossTime = p.UpdatedAt
				}

				lossStreak++
			} else {
				return winStreak, lossStreak, lastLossTime
			}
		default:
			continue
		}
	}

	return winStreak, lossStreak, lastLossTime
}

func (t *Throttler) calculateStreaksForSymbol(closed []*types.Position, symbol string) (winStreak, lossStreak int, lastLossTime time.Time) {
	var symbolClosed []*types.Position
	for _, p := range closed {
		if p.Symbol == symbol {
			symbolClosed = append(symbolClosed, p)
		}
	}

	return t.calculateStreaks(symbolClosed)
}

func (t *Throttler) applyThresholds(winStreak, lossStreak int, lastLossTime time.Time, s *types.Settings) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	now := time.Now().UTC()

	// 1. Pause Logic (3 losses)
	if s.LossStreakPauseThreshold > 0 && lossStreak >= s.LossStreakPauseThreshold {
		pauseDuration := time.Duration(s.BehavioralPauseDurationMin) * time.Minute
		haltUntil = lastLossTime.Add(pauseDuration)

		if now.Before(haltUntil) {
			return 1.0, true, haltUntil, fmt.Sprintf("Behavioral pause: %d consecutive losses. Cooling down for %d min.", lossStreak, s.BehavioralPauseDurationMin), nil
		}
	}

	// 2. Geometric Size Reduction (Losses)
	if lossStreak > 0 {
		multiplier = CalculateStreakRiskMultiplier(lossStreak)
		if multiplier < 1.0 {
			reason = fmt.Sprintf("Size reduced %.0f%% due to %d consecutive losses", (1.0-multiplier)*100.0, lossStreak)

			return multiplier, false, time.Time{}, reason, nil
		}
	}

	// 3. Size Reduction (Wins - overconfidence protection)
	if s.WinStreakSizeThreshold > 0 && winStreak >= s.WinStreakSizeThreshold {
		multiplier = 1.0 - (s.WinStreakReductionPct / 100.0)
		reason = fmt.Sprintf("Size reduced %.0f%% due to %d consecutive wins", s.WinStreakReductionPct, winStreak)

		return multiplier, false, time.Time{}, reason, nil
	}

	return 1.0, false, time.Time{}, "", nil
}
