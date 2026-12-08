package tradewind

import (
	"context"
	"fmt"
	"math"
	"sort"
	"sync"
	"time"
)

const keyLossStreak = "loss_streak"

// Throttler adjusts trading after win and loss streaks, shrinking position size or pausing trading from the streak thresholds in Settings, and routing prolonged loss streaks into per-symbol quarantine or shadow recovery when those defenses are enabled.
type Throttler struct {
	positionStore PositionStore
	shadowEngine  *ShadowRecoveryEngine
	logger        Logger

	mu sync.Mutex
	// shadowReportedWinID is the ID of the newest store win already
	// reported to the shadow engine. The engine counts every
	// RecordShadowOutcome call, so replaying a win twice would verify
	// recovery on a single real win.
	shadowReportedWinID string
}

func (t *Throttler) ensureStore() PositionStore {
	if t == nil {
		return NewMemPositionStore()
	}
	if t.positionStore == nil || isNilStore(t.positionStore) {
		t.positionStore = NewMemPositionStore()
	}

	return t.positionStore
}

// NewThrottler returns a throttler backed by store, or by a fresh in-memory position store when store is nil; only the first shadow engine argument is used, and the rest are ignored.
func NewThrottler(store PositionStore, shadowEngine ...*ShadowRecoveryEngine) *Throttler {
	if store == nil || isNilStore(store) {
		store = NewMemPositionStore()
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

// SetLogger supplies the logger the throttler writes to; without one
// it writes to the process-global logger installed with SetLogger,
// and with neither set it is silent. A nil logger is ignored. It is
// a method rather than an option because NewThrottler already takes a
// variadic argument for the shadow engine.
func (t *Throttler) SetLogger(l Logger) {
	if l != nil {
		t.logger = l
	}
}

// CalculateThrottles evaluates win/loss streaks and returns size adjustments or halts.
func (t *Throttler) CalculateThrottles(ctx context.Context, userID string, s *Settings) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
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

	if s.DrawdownDefenseEnabled {
		return t.applyDrawdownDefense(ctx, winStreak, lossStreak, lastLossTime, s, closed)
	}

	return t.applyThresholds(winStreak, lossStreak, lastLossTime, s)
}

func (t *Throttler) applyDrawdownDefense(ctx context.Context, winStreak, lossStreak int, lastLossTime time.Time, s *Settings, closed []*Position) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	if active, m, r := t.checkShadowRecoveryState(ctx, s, closed); active {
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

func (t *Throttler) checkShadowRecoveryState(ctx context.Context, s *Settings, closed []*Position) (active bool, multiplier float64, reason string) {
	if !s.ShadowRecoveryEnabled || t.shadowEngine == nil {
		return false, 1.0, ""
	}

	verified, _ := t.shadowEngine.IsShadowRecoveryVerified(ctx)
	if verified {
		return true, 1.0, "Shadow recovery verified: Trading resumed"
	}

	status, err := t.shadowEngine.RiskStatus(ctx)
	if err == nil && status == RiskStatusShadowVerification {
		// The throttler already reads the closed positions: the trailing
		// paper wins in the store are the shadow outcomes, so report
		// them to the engine. Only wins newer than the loss streak
		// count — a win is a position with PnL above the noise
		// epsilon, and the first loss ends the run, so wins recorded
		// before the streak never replay. Feed oldest first so the
		// engine counts consecutive wins in order.
		wins := trailingShadowWins(closed)
		if len(wins) == 0 {
			// The run broke. Report the loss so the engine's win
			// count resets instead of going stale — but only if the
			// throttler built that count: a host reporting wins
			// manually owns its own count, and the throttler must
			// not wipe it. Reporting the same loss on every
			// evaluation is idempotent (it only zeroes the count).
			t.mu.Lock()
			reportedID := t.shadowReportedWinID
			t.mu.Unlock()
			if reportedID != "" {
				for _, p := range closed {
					if p.RealizedPnL < -throttleNoiseEpsilon {
						_, _ = t.shadowEngine.RecordShadowOutcome(ctx, p.RealizedPnL)
						break
					}
				}
				t.mu.Lock()
				t.shadowReportedWinID = ""
				t.mu.Unlock()
			}
			return true, 0.0, "Shadow recovery mode active: trading paused until 2 consecutive paper wins"
		}
		// Report only wins the throttler has not reported yet: the
		// engine counts every call, so replaying an old win would
		// verify recovery on a single real win after two evaluations.
		t.mu.Lock()
		reportedID := t.shadowReportedWinID
		t.mu.Unlock()
		fresh := wins
		for i, w := range wins {
			if w.ID == reportedID {
				fresh = wins[i+1:]
				break
			}
		}
		for _, w := range fresh {
			verified, _ = t.shadowEngine.RecordShadowOutcome(ctx, w.RealizedPnL)
			if verified {
				break
			}
		}
		t.mu.Lock()
		t.shadowReportedWinID = wins[len(wins)-1].ID
		t.mu.Unlock()
		if verified {
			return true, 1.0, "Shadow recovery verified: Trading resumed"
		}
		return true, 0.0, "Shadow recovery mode active: trading paused until 2 consecutive paper wins"
	}

	return false, 1.0, ""
}

// trailingShadowWins returns the trailing consecutive win positions
// from the closed list, oldest first. A win is a position with PnL
// above the noise epsilon; noise (|PnL| <= epsilon) neither counts nor
// breaks the run; the first loss ends it.
func trailingShadowWins(closed []*Position) []*Position {
	wins := make([]*Position, 0, 2)
	for _, p := range closed {
		if p.RealizedPnL > throttleNoiseEpsilon {
			wins = append(wins, p)
			continue
		}
		if p.RealizedPnL < -throttleNoiseEpsilon {
			break
		}
	}
	for i, j := 0, len(wins)-1; i < j; i, j = i+1, j-1 {
		wins[i], wins[j] = wins[j], wins[i]
	}
	return wins
}

func (t *Throttler) handlePauseStreak(ctx context.Context, lossStreak int, s *Settings, closed []*Position) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	if s.PerSymbolQuarantineEnabled {
		singleSymbol, sym := t.isLossStreakSingleSymbol(closed, lossStreak)
		if singleSymbol {
			msg := fmt.Sprintf("Drawdown defense active: symbol %s quarantined (%d losses); unaffected pairs remain active", sym, lossStreak)
			logActivityTo(t.logger, ctx, "RISK", "WARN", msg, sym, map[string]any{keyLossStreak: lossStreak})

			return 1.0, false, time.Time{}, msg, nil
		}
	}

	if s.ShadowRecoveryEnabled && t.shadowEngine != nil {
		_, _ = t.shadowEngine.UpdateLossStreak(ctx, lossStreak)
		msg := fmt.Sprintf("Drawdown defense: %d consecutive losses shifted system to shadow recovery mode", lossStreak)
		logActivityTo(t.logger, ctx, "RISK", "WARN", msg, "", map[string]any{keyLossStreak: lossStreak})

		return 0.0, false, time.Time{}, msg, nil
	}

	return 1.0, false, time.Time{}, "", nil
}

func (t *Throttler) handleLossStreakDecay(ctx context.Context, lossStreak int, s *Settings) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	decayRate := s.LossStreakDecayRate
	if decayRate <= 0 {
		decayRate = 0.65
	}
	multiplier = math.Pow(decayRate, float64(lossStreak))
	reason = fmt.Sprintf("Size reduced %.0f%% due to %d consecutive losses (drawdown defense)", (1.0-multiplier)*100.0, lossStreak)

	logActivityTo(t.logger, ctx, "RISK", "WARN", fmt.Sprintf("Drawdown defense activated: Position size reduced due to %d consecutive losses", lossStreak), "", map[string]any{keyLossStreak: lossStreak, "multiplier": multiplier})

	return multiplier, false, time.Time{}, reason, nil
}

func (t *Throttler) handleWinStreakReduction(winStreak int, s *Settings) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	multiplier = 1.0 - (s.WinStreakReductionPct / 100.0)
	reason = fmt.Sprintf("Size reduced %.0f%% due to %d consecutive wins", s.WinStreakReductionPct, winStreak)

	return multiplier, false, time.Time{}, reason, nil
}

func (t *Throttler) isLossStreakSingleSymbol(closed []*Position, lossStreak int) (isSingle bool, symbol string) {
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

// RequiredConfidenceThreshold computes the confidence threshold escalated during loss streaks.
func (t *Throttler) RequiredConfidenceThreshold(lossStreak int, s *Settings) float64 {
	baseConf := 0.70
	if s != nil && s.ConfidenceThreshold > 0 {
		baseConf = s.ConfidenceThreshold
	}

	if s == nil || !s.DrawdownDefenseEnabled || lossStreak <= 0 {
		return baseConf
	}

	ceiling := s.LossStreakConfidenceCeiling
	if ceiling <= 0 {
		ceiling = 0.85
	}

	if ceiling <= baseConf {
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

	return baseConf + (ceiling-baseConf)*step
}

// RequiredConfidence returns the confidence threshold escalated by the user's consecutive-loss streak, or 0.70 when userID is empty or s is nil;
// a store error returns the un-escalated settings threshold alongside the error.
func (t *Throttler) RequiredConfidence(ctx context.Context, userID string, s *Settings) (float64, error) {
	if userID == "" || s == nil {
		return 0.70, nil
	}

	closed, err := t.getClosedPositions(ctx, userID)
	if err != nil {
		return s.ConfidenceThreshold, err
	}

	_, lossStreak, _ := t.calculateStreaks(closed)

	return t.RequiredConfidenceThreshold(lossStreak, s), nil
}

// IsSymbolQuarantined checks if a specific symbol is quarantined due to symbol-level loss streak.
func (t *Throttler) IsSymbolQuarantined(ctx context.Context, userID, symbol string, s *Settings) (quarantined bool, reason string, err error) {
	if userID == "" || symbol == "" || s == nil || !s.DrawdownDefenseEnabled || !s.PerSymbolQuarantineEnabled {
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

func (t *Throttler) getClosedPositions(ctx context.Context, userID string) ([]*Position, error) {
	store := t.ensureStore()
	allPositions, err := store.List(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("failed to list positions: %w", err)
	}

	var closed []*Position

	for i := range allPositions {
		if allPositions[i].Status == PositionStatusClosed {
			closed = append(closed, allPositions[i])
		}
	}

	sort.Slice(closed, func(i, j int) bool {
		return closed[i].UpdatedAt.After(closed[j].UpdatedAt)
	})

	return closed, nil
}

const throttleNoiseEpsilon = 1e-4

func (t *Throttler) calculateStreaks(closed []*Position) (winStreak, lossStreak int, lastLossTime time.Time) {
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

func (t *Throttler) calculateStreaksForSymbol(closed []*Position, symbol string) (winStreak, lossStreak int, lastLossTime time.Time) {
	var symbolClosed []*Position
	for _, p := range closed {
		if p.Symbol == symbol {
			symbolClosed = append(symbolClosed, p)
		}
	}

	return t.calculateStreaks(symbolClosed)
}

func (t *Throttler) applyThresholds(winStreak, lossStreak int, lastLossTime time.Time, s *Settings) (multiplier float64, halted bool, haltUntil time.Time, reason string, err error) {
	now := time.Now().UTC()

	// 1. Pause Logic (3 losses)
	if s.LossStreakPauseThreshold > 0 && lossStreak >= s.LossStreakPauseThreshold {
		pauseDuration := time.Duration(s.LossStreakPauseDurationMin) * time.Minute
		haltUntil = lastLossTime.Add(pauseDuration)

		if now.Before(haltUntil) {
			return 1.0, true, haltUntil, fmt.Sprintf("Loss-streak pause: %d consecutive losses. Cooling down for %d min.", lossStreak, s.LossStreakPauseDurationMin), nil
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
