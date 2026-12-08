package tradewind

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sync"
	"time"
)

// Errors returned by risk checks.
var (
	ErrInvalidConviction = errors.New("invalid conviction: must be between 0 and 1.1")
	ErrNilSetup          = errors.New("setup is nil")
	// ErrUserIDEmpty is returned when a user ID is required but not provided.
	ErrUserIDEmpty = errors.New("user ID cannot be empty")
	ErrSymbolEmpty = errors.New("symbol cannot be empty")
)

// Risk handles risk-related checks for trading operations.
// It is safe for concurrent use. The zero value is not usable; use NewRisk.
type Risk struct {
	mu            sync.RWMutex
	positionStore PositionStore
	settingsStore *cachedSettingsStore
	publisher     EventPublisher
	sizer         Sizer
	logger        Logger

	killSwitch *KillSwitch

	circuitBreaker *CircuitBreaker

	throttler *Throttler

	shadowEngine *ShadowRecoveryEngine

	userStates map[string]*userRiskState
}

type userRiskState struct {
	lastBreakerCheck  time.Time
	lastBreakerResult bool
	lastBreakerReason string
	halted            bool
	reason            string

	sizeMultiplier    float64
	throttleHalt      bool
	throttleUntil     time.Time
	throttleReason    string
	lastThrottleCheck time.Time
}

func (m *Risk) ensureStore() PositionStore {
	if m == nil {
		return NewMemPositionStore()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.positionStore == nil || isNilStore(m.positionStore) {
		m.positionStore = NewMemPositionStore()
	}

	return m.positionStore
}

// RiskOption is a functional option passed to NewRisk; WithSizer
// supplies a custom Sizer, and WithRiskLogger supplies the logger the
// risk manager and the kill switch, circuit breaker, throttler and
// shadow engine it owns write to. Without a logger the manager uses
// DefaultSizer and the process-global logger.
type RiskOption func(*Risk)

// WithSizer supplies the Sizer the risk manager uses for position
// sizing. When no Sizer is supplied, or a nil one, the risk manager
// uses DefaultSizer.
func WithSizer(sizer Sizer) RiskOption {
	return func(r *Risk) {
		if sizer != nil {
			r.sizer = sizer
		}
	}
}

// WithRiskLogger supplies the logger the risk manager writes to, and
// propagates it to the kill switch, circuit breaker, throttler and
// shadow engine NewRisk builds, so one logger covers the whole risk
// stack. Without one the manager writes to the process-global logger
// installed with SetLogger, and with neither set it is silent. A nil
// logger is ignored.
func WithRiskLogger(l Logger) RiskOption {
	return func(r *Risk) {
		if l == nil {
			return
		}
		r.logger = l
		if r.killSwitch != nil {
			r.killSwitch.logger = l
		}
		if r.circuitBreaker != nil {
			r.circuitBreaker.logger = l
		}
		if r.throttler != nil {
			r.throttler.logger = l
		}
		if r.shadowEngine != nil {
			r.shadowEngine.logger = l
		}
	}
}

// NewRisk creates a new Risk manager with the given stores and
// publisher. The publisher may be nil: with a nil publisher no risk
// events are published.
func NewRisk(store PositionStore, settingsStore SettingsStore, publisher EventPublisher, opts ...RiskOption) *Risk {
	if store == nil || isNilStore(store) {
		store = NewMemPositionStore()
	}
	shadowEngine := NewShadowRecoveryEngine()

	r := &Risk{
		positionStore:  store,
		settingsStore:  newCachedSettingsStore(settingsStore),
		publisher:      publisher,
		sizer:          NewDefaultSizer(settingsStore),
		killSwitch:     NewKillSwitch(publisher),
		circuitBreaker: NewCircuitBreaker(store, publisher),
		throttler:      NewThrottler(store, shadowEngine),
		shadowEngine:   shadowEngine,
		userStates:     make(map[string]*userRiskState),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(r)
		}
	}

	return r
}

// RequiredConfidence returns the escalated confidence threshold based on loss streaks.
func (m *Risk) RequiredConfidence(ctx context.Context, userID string, s *Settings) (float64, error) {
	if m == nil || m.throttler == nil {
		if s != nil && s.ConfidenceThreshold > 0 {
			return s.ConfidenceThreshold, nil
		}

		return 0.70, nil
	}

	return m.throttler.RequiredConfidence(ctx, userID, s)
}

// ShadowRecoveryEngine returns the shadow recovery engine instance.
// The throttler reports paper outcomes to it automatically from the
// closed positions in the position store. Use the accessor to inspect
// recovery state, or to report outcomes that do not flow through the
// store via RecordShadowOutcome.
func (m *Risk) ShadowRecoveryEngine() *ShadowRecoveryEngine {
	if m == nil {
		return nil
	}

	return m.shadowEngine
}

// KillSwitch returns the technical kill switch built with this Risk, so callers can halt, resume, or read halt state directly; a nil receiver returns nil.
func (m *Risk) KillSwitch() *KillSwitch {
	if m == nil {
		return nil
	}

	return m.killSwitch
}

// Halt halts through the kill switch with the given reason and haltType, and does nothing when the receiver or its kill switch is nil.
func (m *Risk) Halt(ctx context.Context, reason, haltType string) {
	if m == nil || m.killSwitch == nil {
		return
	}
	m.killSwitch.Halt(ctx, reason, haltType)
}

// Resume clears every cached per-user risk state and resumes the kill switch; a nil receiver is a no-op.
func (m *Risk) Resume(ctx context.Context) {
	if m == nil {
		return
	}
	m.mu.Lock()
	m.userStates = make(map[string]*userRiskState)
	m.mu.Unlock()

	if m.killSwitch != nil {
		m.killSwitch.Resume(ctx)
	}
}

// ResetUserState clears the cached risk and breaker state for a specific user.
func (m *Risk) ResetUserState(userID string) {
	if m == nil || userID == "" {
		return
	}
	m.mu.Lock()
	delete(m.userStates, userID)
	m.mu.Unlock()
}

// IsHalted reports the kill switch's halt status and reason, or false and an empty reason when the receiver or its kill switch is nil.
func (m *Risk) IsHalted() (halted bool, reason string) {
	if m == nil || m.killSwitch == nil {
		return false, ""
	}

	return m.killSwitch.IsHalted()
}

// SizeMultiplier returns the cached behavioural size multiplier for userID, defaulting to 1.0 for a nil receiver, an unknown user, or a stored multiplier of zero or less.
func (m *Risk) SizeMultiplier(userID string) float64 {
	if m == nil {
		return 1.0
	}
	m.mu.RLock()
	defer m.mu.RUnlock()

	state, ok := m.userStates[userID]
	if !ok || state.sizeMultiplier <= 0 {
		return 1.0
	}

	return state.sizeMultiplier
}

// OpenPositions returns open positions for exchange and symbol across all users, listing by symbol first and then filtering by Exchange; a nil receiver returns nil, nil.
func (m *Risk) OpenPositions(ctx context.Context, exchange, symbol string) ([]*Position, error) {
	if m == nil {
		return nil, nil
	}
	store := m.ensureStore()
	positions, err := store.ListOpenBySymbol(ctx, "", symbol)
	if err != nil {
		logErrorTo(m.logger, ctx, "Failed to check for open positions by symbol", "symbol", symbol, "error", err)

		return nil, fmt.Errorf("list open positions by symbol %s: %w", symbol, err)
	}

	var results []*Position
	for _, p := range positions {
		if p.Exchange == exchange {
			results = append(results, p)
		}
	}

	return results, nil
}

// HasPosition reports whether any open position exists for exchange and symbol, returning false with the listing error when the lookup fails.
func (m *Risk) HasPosition(ctx context.Context, exchange, symbol string) (bool, error) {
	positions, err := m.OpenPositions(ctx, exchange, symbol)
	if err != nil {
		return false, err
	}

	return len(positions) > 0, nil
}

// Sync initializes the manager state for a user by calculating current daily P&L.
func (m *Risk) Sync(ctx context.Context, userID string) error {
	_, _, err := m.CheckKillSwitch(ctx, userID)

	return err
}

// ClosePosition implements the processor.PositionProvider interface by publishing
// a closure request to the execution service.
func (m *Risk) ClosePosition(ctx context.Context, userID, id string, price float64, reason string) error {
	if m == nil {
		return nil
	}
	req := &PositionCloseRequest{
		UserID:    userID,
		PosID:     id,
		Price:     price,
		Reason:    reason,
		Timestamp: time.Now().UTC(),
	}

	// The symbol is needed for routing; when it is empty, the executor attempts to resolve it.
	store := m.ensureStore()
	p, err := store.Get(ctx, userID, id)
	if err == nil && p != nil {
		req.Symbol = p.Symbol
	}

	if m.publisher == nil {
		return nil
	}

	return m.publisher.PublishPositionCloseRequest(ctx, req)
}

// HandleSettingsUpdate replaces the cached settings for the user in set, so later risk checks use the new values without refetching; a nil set is ignored.
func (m *Risk) HandleSettingsUpdate(ctx context.Context, set *Settings) {
	if set == nil {
		return
	}
	logInfoTo(m.logger, ctx, "️ Risk Manager: Updating cached settings", "userID", set.UserID)
	m.settingsStore.Update(set)
}

// CheckKillSwitch checks if any kill switch trigger (technical or drawdown) has been reached for a user.
func (m *Risk) CheckKillSwitch(ctx context.Context, userID string) (halted bool, reason string, err error) {
	if halted, reason := m.killSwitch.IsHalted(); halted {
		if m.killSwitch.HaltType() == "TECHNICAL" {
			return true, reason, nil
		}
	}

	state := m.getOrCreateUserState(userID)

	userSettings, err := m.getSettings(ctx, userID)
	if err != nil {
		logErrorTo(m.logger, ctx, "Failed to fetch user settings", "user", userID, "error", err)
	}

	if userSettings == nil {
		userSettings = NewDefaultSettings(userID)
	}

	if tripped, breakerReason, err := m.performBreakerCheck(ctx, userID, state, userSettings); tripped || err != nil {
		return tripped, breakerReason, err
	}

	return m.performThrottleCheck(ctx, userID, state, userSettings)
}

func (m *Risk) getOrCreateUserState(userID string) *userRiskState {
	m.mu.RLock()
	state, ok := m.userStates[userID]
	m.mu.RUnlock()

	if !ok {
		m.mu.Lock()
		state, ok = m.userStates[userID]

		if !ok {
			state = &userRiskState{
				sizeMultiplier: 1.0,
			}
			m.userStates[userID] = state
		}
		m.mu.Unlock()
	}

	return state
}

func (m *Risk) performBreakerCheck(ctx context.Context, userID string, state *userRiskState, s *Settings) (tripped bool, reason string, err error) {
	m.mu.RLock()
	lastCheck := state.lastBreakerCheck
	lastResult := state.lastBreakerResult
	lastReason := state.lastBreakerReason
	m.mu.RUnlock()

	if time.Since(lastCheck) < 1*time.Second {
		return lastResult, lastReason, nil
	}

	tripped, reason, _, err = m.circuitBreaker.Check(ctx, userID, s.MaxExposure, s.DailyLossLimitPct/100.0, s.ConsecutiveLossLimit)
	if err != nil {
		return false, "", fmt.Errorf("circuit breaker check: %w", err)
	}

	m.mu.Lock()
	state.lastBreakerCheck = time.Now().UTC()
	state.lastBreakerResult = tripped
	state.lastBreakerReason = reason
	state.halted = tripped
	state.reason = reason
	m.mu.Unlock()

	if tripped {
		logActivityTo(m.logger, ctx, "RISK", "WARN", fmt.Sprintf("Circuit breaker trip evaluated: %s", reason), "", nil)
	}

	return tripped, reason, nil
}

func (m *Risk) performThrottleCheck(ctx context.Context, userID string, state *userRiskState, s *Settings) (halted bool, reason string, err error) {
	m.mu.RLock()
	lastCheck := state.lastThrottleCheck
	m.mu.RUnlock()

	if time.Since(lastCheck) > 5*time.Second {
		multiplier, throttleHalted, until, throttleReason, err := m.throttler.CalculateThrottles(ctx, userID, s)
		if err != nil {
			logErrorTo(m.logger, ctx, "Failed to calculate throttles", "user", userID, "error", err)
		} else {
			m.mu.Lock()
			state.sizeMultiplier = multiplier
			state.throttleHalt = throttleHalted
			state.throttleUntil = until
			state.throttleReason = throttleReason
			state.lastThrottleCheck = time.Now().UTC()
			m.mu.Unlock()
		}
	}

	m.mu.RLock()
	defer m.mu.RUnlock()

	if state.throttleHalt && time.Now().UTC().Before(state.throttleUntil) {
		return true, state.throttleReason, nil
	}

	return false, "", nil
}

// CanTrade checks whether a new trade can be placed under the risk limits for a user.
// size is the trade notional in quote currency.
func (m *Risk) CanTrade(ctx context.Context, userID string, size float64) (allowed bool, reason string, err error) {
	if m == nil {
		return true, "", nil
	}

	// 0. Check Kill Switch
	halted, reason, err := m.CheckKillSwitch(ctx, userID)
	if err != nil {
		return false, "", err
	}
	if halted {
		return false, reason, nil
	}

	// Fetch settings outside the lock
	userSettings, err := m.getSettings(ctx, userID)
	if err != nil {
		logErrorTo(m.logger, ctx, "Failed to fetch user settings for trade check", "user", userID, "error", err)
	}

	if userSettings == nil {
		userSettings = NewDefaultSettings(userID)
	}

	// 1. Enforce maximum number of open positions for this user
	store := m.ensureStore()
	positions, err := store.ListOpen(ctx, userID)
	if err != nil {
		return false, "", fmt.Errorf("failed to check open positions: %w", err)
	}

	if len(positions) >= userSettings.MaxOpenPositions {
		return false, fmt.Sprintf("Maximum number of open positions (%d) reached", userSettings.MaxOpenPositions), nil
	}

	tradeNotional := size

	// 2. Enforce maximum single position size (in quote notional)
	maxPositionSizePercent := userSettings.RiskLimitPct / 100.0
	maxAllowedSize := userSettings.MaxExposure * maxPositionSizePercent
	if tradeNotional > maxAllowedSize {
		return false, fmt.Sprintf("Position size %.2f exceeds maximum allowed (%.2f, %.0f%% of portfolio)",
			tradeNotional, maxAllowedSize, maxPositionSizePercent*100), nil
	}

	// 3. Enforce maximum total open exposure against total open notionals
	currentOpenNotional := calculateTotalOpenNotional(positions)

	if currentOpenNotional+tradeNotional > userSettings.MaxExposure {
		return false, fmt.Sprintf("Total exposure %.2f (open: %.2f + new: %.2f) exceeds maximum exposure limit (%.2f)",
			currentOpenNotional+tradeNotional, currentOpenNotional, tradeNotional, userSettings.MaxExposure), nil
	}

	return true, "", nil
}

// CanTradeSetup validates a trade setup against symbol position limits, exposure heat budgets, and portfolio cluster caps.
func (m *Risk) CanTradeSetup(ctx context.Context, setup *Setup, size float64) (allowed bool, reason string, err error) {
	if reason, err := m.validateSetupInput(setup); err != nil || reason != "" {
		return false, reason, err
	}

	halted, reason, err := m.CheckKillSwitch(ctx, setup.UserID)
	if err != nil || halted {
		logActivityTo(m.logger, ctx, "RISK", "WARN", fmt.Sprintf("Candidate setup for %s blocked by kill switch: %s", setup.Symbol, reason), setup.Symbol, nil)

		return false, reason, err
	}

	userSettings, err := m.getSettings(ctx, setup.UserID)
	if err != nil {
		logErrorTo(m.logger, ctx, "Failed to fetch user settings for trade setup check", "user", setup.UserID, "error", err)
	}
	if userSettings == nil {
		userSettings = NewDefaultSettings(setup.UserID)
	}

	allowed, reason, err = m.validateSetupRiskLimits(ctx, setup, size, userSettings)
	if !allowed {
		logActivityTo(m.logger, ctx, "RISK", "WARN", fmt.Sprintf("Risk limits rejected candidate for %s: %s", setup.Symbol, reason), setup.Symbol, nil)
	} else {
		logActivityTo(m.logger, ctx, "RISK", "INFO", fmt.Sprintf("Risk limits cleared candidate setup for %s", setup.Symbol), setup.Symbol, nil)
	}

	return allowed, reason, err
}

func (m *Risk) validateSetupRiskLimits(ctx context.Context, setup *Setup, size float64, userSettings *Settings) (allowed bool, reason string, err error) {
	store := m.ensureStore()
	positions, err := store.ListOpen(ctx, setup.UserID)
	if err != nil {
		return false, "", fmt.Errorf("failed to check open positions: %w", err)
	}

	if len(positions) >= userSettings.MaxOpenPositions {
		return false, fmt.Sprintf("Maximum number of open positions (%d) reached", userSettings.MaxOpenPositions), nil
	}

	if userSettings.DrawdownDefenseEnabled && userSettings.PerSymbolQuarantineEnabled {
		if quarantined, qReason, qErr := m.throttler.IsSymbolQuarantined(ctx, setup.UserID, setup.Symbol, userSettings); qErr == nil && quarantined {
			return false, qReason, nil
		}
	}

	if ok, reason := checkSetupRiskRewardAndGuard(setup, userSettings); !ok {
		return false, reason, nil
	}

	symbolPositions := filterSymbolPositions(positions, setup.Symbol)

	if ok, reason := checkSymbolPositionLimits(setup, symbolPositions, userSettings); !ok {
		return false, reason, nil
	}

	ok, reason := checkExposureAndClusterLimits(setup, size, positions, symbolPositions, userSettings)

	return ok, reason, nil
}

func checkSetupRiskRewardAndGuard(setup *Setup, userSettings *Settings) (allowed bool, reason string) {
	if setup.RiskReward > 0 && userSettings.MinRiskRewardRatio > 0 {
		if setup.RiskReward < userSettings.MinRiskRewardRatio {
			return false, fmt.Sprintf("setup risk/reward ratio %.2f is below minimum requirement %.2f", setup.RiskReward, userSettings.MinRiskRewardRatio)
		}
	}

	if userSettings.OFIGuardEnabled {
		if setup.Direction == DirectionLong && setup.Context.OFI < -1.5 {
			return false, fmt.Sprintf("OFI guard active: negative order flow imbalance %.2f opposes long direction", setup.Context.OFI)
		}
		if setup.Direction == DirectionShort && setup.Context.OFI > 1.5 {
			return false, fmt.Sprintf("OFI guard active: positive order flow imbalance %.2f opposes short direction", setup.Context.OFI)
		}
	}

	return true, ""
}

func (m *Risk) validateSetupInput(setup *Setup) (string, error) {
	if setup == nil {
		return "setup is nil", ErrNilSetup
	}
	if setup.UserID == "" {
		return "user ID cannot be empty", ErrUserIDEmpty
	}
	if setup.Symbol == "" {
		return "symbol cannot be empty", ErrSymbolEmpty
	}

	return "", nil
}

func filterSymbolPositions(positions []*Position, symbol string) []*Position {
	var symbolPositions []*Position
	for _, p := range positions {
		if p.Symbol == symbol {
			symbolPositions = append(symbolPositions, p)
		}
	}

	return symbolPositions
}

func isOpposingDirection(posSide, setupDir string) bool {
	return (posSide == DirectionLong && setupDir == DirectionShort) ||
		(posSide == DirectionShort && setupDir == DirectionLong)
}

func checkOpposingPositions(setup *Setup, symbolPositions []*Position) (allowed bool, reason string) {
	for _, p := range symbolPositions {
		if string(p.Side) != "" && setup.Direction != "" {
			if isOpposingDirection(string(p.Side), setup.Direction) {
				return false, fmt.Sprintf("opposing position (%s) already exists for %s in One-Way mode", p.Side, setup.Symbol)
			}
		}
	}

	return true, ""
}

func checkPyramidingLimits(setup *Setup, symbolPositions []*Position, userSettings *Settings) (allowed bool, reason string) {
	minR := userSettings.PyramidingMinRMultiple
	if minR <= 0 {
		minR = 1.0
	}
	riskCapital := userSettings.MaxExposure * (userSettings.RiskLimitPct / 100.0)
	if riskCapital <= 0 {
		riskCapital = 100.0
	}

	for _, p := range symbolPositions {
		if p.UnrealizedPnL <= 0 {
			return false, fmt.Sprintf("scale-in rejected: existing position %s is not de-risked (PnL: %.2f)", p.ID, p.UnrealizedPnL)
		}
		currentR := p.UnrealizedPnL / riskCapital
		if currentR < minR {
			return false, fmt.Sprintf("scale-in rejected: existing position %s R-multiple %.2fR is below required minimum %.2fR", p.ID, currentR, minR)
		}
	}

	entryPrice := setup.EntryZone[0]
	for _, p := range symbolPositions {
		if p.EntryPrice > 0 && math.Abs(entryPrice-p.EntryPrice)/p.EntryPrice < 0.005 {
			return false, fmt.Sprintf("scale-in rejected: entry price %.2f too close to existing entry %.2f", entryPrice, p.EntryPrice)
		}
	}

	return true, ""
}

func checkSymbolPositionLimits(
	setup *Setup,
	symbolPositions []*Position,
	userSettings *Settings,
) (allowed bool, reason string) {
	if allowed, reason := checkOpposingPositions(setup, symbolPositions); !allowed {
		return false, reason
	}

	maxPerSym := userSettings.MaxPositionsPerSymbol
	if maxPerSym <= 0 {
		maxPerSym = 1
	}

	if len(symbolPositions) < maxPerSym {
		return true, ""
	}

	if !userSettings.PyramidingAllowed {
		return false, fmt.Sprintf("maximum open positions for symbol %s (%d) reached", setup.Symbol, maxPerSym)
	}

	return checkPyramidingLimits(setup, symbolPositions, userSettings)
}

func checkDirectionalClusterLimit(
	setup *Setup,
	positions []*Position,
	userSettings *Settings,
) (allowed bool, reason string) {
	if len(positions) < 3 {
		return true, ""
	}

	maxClusterPct := userSettings.MaxDirectionalClusterPct
	if maxClusterPct <= 0 {
		maxClusterPct = 70.0
	}

	sameDirCount := 0
	for _, p := range positions {
		if string(p.Side) == setup.Direction {
			sameDirCount++
		}
	}

	ratio := float64(sameDirCount+1) / float64(len(positions)+1)
	if ratio > (maxClusterPct / 100.0) {
		return false, fmt.Sprintf("portfolio directional cluster cap reached (%.0f%% in %s)", ratio*100.0, setup.Direction)
	}

	return true, ""
}

func checkExposureAndClusterLimits(
	setup *Setup,
	size float64,
	positions, symbolPositions []*Position,
	userSettings *Settings,
) (allowed bool, reason string) {
	maxSymbolPct := userSettings.MaxSymbolExposurePct
	if maxSymbolPct <= 0 {
		maxSymbolPct = 25.0
	}
	maxAllowedSymbolNotional := userSettings.MaxExposure * (maxSymbolPct / 100.0)
	currentSymbolNotional := calculateTotalOpenNotional(symbolPositions)
	if currentSymbolNotional+size > maxAllowedSymbolNotional {
		return false, fmt.Sprintf("symbol exposure %.2f (current: %.2f + new: %.2f) exceeds symbol heat limit %.2f",
			currentSymbolNotional+size, currentSymbolNotional, size, maxAllowedSymbolNotional)
	}

	currentTotalNotional := calculateTotalOpenNotional(positions)
	if currentTotalNotional+size > userSettings.MaxExposure {
		return false, fmt.Sprintf("total exposure %.2f exceeds maximum exposure limit %.2f", currentTotalNotional+size, userSettings.MaxExposure)
	}

	return checkDirectionalClusterLimit(setup, positions, userSettings)
}

func calculateTotalOpenNotional(positions []*Position) float64 {
	var total float64
	for _, p := range positions {
		pNotional := p.Notional
		if pNotional == 0 {
			switch {
			case p.Quantity > 0 && p.CurrentPrice > 0:
				pNotional = p.Quantity * p.CurrentPrice
			case p.Quantity > 0 && p.EntryPrice > 0:
				pNotional = p.Quantity * p.EntryPrice
			default:
				pNotional = p.Size
			}
		}
		total += pNotional
	}

	return total
}

func (m *Risk) getSettings(ctx context.Context, userID string) (*Settings, error) {
	if userID == "" || m.settingsStore == nil {
		return nil, nil
	}
	s, err := m.settingsStore.GetSettings(ctx, userID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return nil, nil
		}

		return nil, err
	}

	return s, nil
}

func applyFixedFractionalRisk(targetSize float64, setup *Setup, userSettings *Settings) float64 {
	entryPrice := 0.0
	if len(setup.EntryZone) > 0 {
		entryPrice = setup.EntryZone[0]
	}
	stopLossPrice := setup.StopLoss

	if entryPrice <= 0 || stopLossPrice <= 0 {
		return targetSize
	}

	stopDistancePct := math.Abs(entryPrice-stopLossPrice) / entryPrice
	if stopDistancePct < 0.002 {
		return targetSize
	}

	riskCapital := userSettings.MaxExposure * (userSettings.RiskLimitPct / 100.0)
	riskSizedNotional := riskCapital / stopDistancePct
	if targetSize > riskSizedNotional {
		return riskSizedNotional
	}

	return targetSize
}

func applyExposureBoundaries(targetSize float64, userSettings *Settings) float64 {
	maxSymPct := userSettings.MaxSymbolExposurePct
	if maxSymPct <= 0 {
		maxSymPct = 25.0
	}
	maxAllowedSymbol := userSettings.MaxExposure * (maxSymPct / 100.0)
	if targetSize > maxAllowedSymbol {
		targetSize = maxAllowedSymbol
	}
	if targetSize > userSettings.MaxExposure {
		targetSize = userSettings.MaxExposure
	}

	return targetSize
}

func resolveSetupSigma(setup *Setup) float64 {
	if setup == nil {
		return 0.01
	}

	switch {
	case setup.Context.Sigma > 0:
		return setup.Context.Sigma
	case setup.Context.RealizedVol > 0:
		return setup.Context.RealizedVol
	case setup.Context.BaselineSigma > 0:
		return setup.Context.BaselineSigma
	default:
		return 0.01
	}
}

func extractSetupAlphaComposite(setup *Setup, conviction float64) float64 {
	alphaComposite := math.Abs(conviction)
	if setup != nil && setup.Context.Analytics != nil {
		if val, ok := setup.Context.Analytics["alpha_composite"].(float64); ok {
			alphaComposite = math.Abs(val)
		} else if val, ok := setup.Context.Analytics["alpha_total"].(float64); ok {
			alphaComposite = math.Abs(val)
		}
	}

	return math.Max(0.0, math.Min(1.0, alphaComposite))
}

// calculateVolatilityScaledSize sizes a setup from realized volatility:
// it targets a fixed fractional risk per trade, scales the size down
// when volatility is high relative to its baseline, and caps total
// exposure. The conviction used is the setup's own Confidence (the
// Sizer interface carries no separate conviction argument); when the
// setup carries an alpha composite in its analytics, that overrides
// the confidence value.
func calculateVolatilityScaledSize(ctx context.Context, setup *Setup, accountEquity float64, userSettings *Settings) (float64, error) {
	if setup == nil {
		return 0, ErrNilSetup
	}
	if accountEquity <= 0 {
		accountEquity = 10000.0
	}
	if userSettings == nil {
		userSettings = NewDefaultSettings("")
	}

	alphaComposite := extractSetupAlphaComposite(setup, setup.Confidence)

	lambdaRisk := userSettings.SizingRiskMultiplier
	if lambdaRisk <= 0 {
		lambdaRisk = 0.50
	}

	sigma := resolveSetupSigma(setup)
	sigmaSq := sigma * sigma
	if sigmaSq < 1e-6 {
		sigmaSq = 1e-6
	}

	sMax := 0.25
	if userSettings.MaxSymbolExposurePct > 0 {
		sMax = userSettings.MaxSymbolExposurePct / 100.0
	}

	rawFraction := alphaComposite / (lambdaRisk * sigmaSq)
	clampedFraction := math.Max(0.0, math.Min(sMax, rawFraction))

	targetSize := accountEquity * clampedFraction
	targetSize = applyFixedFractionalRisk(targetSize, setup, userSettings)

	return applyExposureBoundaries(targetSize, userSettings), nil
}

// SizeFor determines the recommended position size based on continuous volatility-scaled position sizing.
// The conviction argument is the conviction used for this call: it
// overrides the setup's Confidence, and the caller's setup is not
// modified. When the setup carries an alpha composite in its analytics,
// that overrides the conviction argument instead; see DefaultSizer.
// The conviction argument is validated (it must be between 0 and 1.1).
//
// Note the third argument is conviction, not account equity: unlike
// Sizer.CalculateSize, which takes account equity, this method reads
// MaxExposure (the exposure cap) from the user's settings and takes the
// trade's conviction instead. Passing account equity here sizes the
// trade wrong.
func (m *Risk) SizeFor(ctx context.Context, setup *Setup, conviction float64) (float64, error) {
	if setup == nil {
		return 0, ErrNilSetup
	}
	if conviction < 0 || conviction > 1.1 {
		return 0, ErrInvalidConviction
	}

	userSettings, err := m.getSettings(ctx, setup.UserID)
	if err != nil {
		logErrorTo(m.logger, ctx, "Failed to fetch user settings for size calculation", "user", setup.UserID, "error", err)
	}

	if userSettings == nil {
		userSettings = NewDefaultSettings(setup.UserID)
	}

	accountEquity := userSettings.MaxExposure
	if accountEquity <= 0 {
		accountEquity = 10000.0
	}

	// The streak size multiplier used to be applied inside the
	// volatility-scaled calculation, which is now a package-level function
	// with no per-user state, so it is folded into the equity passed to the
	// sizer. Sizing is linear in equity, so this reproduces the original
	// result exactly for the default sizer (the multiplier is applied before
	// the fixed-fractional cap and exposure boundaries).
	accountEquity *= m.SizeMultiplier(setup.UserID)

	// The conviction argument is the conviction for this call: size
	// from a copy with Confidence set to it, so the caller's setup is
	// not modified.
	sizedSetup := *setup
	sizedSetup.Confidence = conviction

	sizer := m.sizer
	if sizer == nil {
		sizer = NewDefaultSizer(m.settingsStore)
	}

	targetSize, err := sizer.CalculateSize(ctx, &sizedSetup, accountEquity)
	if err != nil {
		return 0, err
	}

	return math.Round(targetSize*100) / 100, nil
}
