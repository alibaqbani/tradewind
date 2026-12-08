package tradewind

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"
)

// CircuitBreaker tracks P&L and consecutive losses to trigger trading halts.
// It is safe for concurrent use.
type CircuitBreaker struct {
	mu            sync.RWMutex
	positionStore PositionStore
	publisher     EventPublisher
	logger        Logger

	lastReset time.Time
}

func (cb *CircuitBreaker) ensureStore() PositionStore {
	if cb == nil {
		return NewMemPositionStore()
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if cb.positionStore == nil || isNilStore(cb.positionStore) {
		cb.positionStore = NewMemPositionStore()
	}

	return cb.positionStore
}

// NewCircuitBreaker returns a breaker backed by store, or by a fresh in-memory position store when store is nil; its daily counters start from the current day.
func NewCircuitBreaker(store PositionStore, publisher EventPublisher, opts ...CircuitBreakerOption) *CircuitBreaker {
	if store == nil || isNilStore(store) {
		store = NewMemPositionStore()
	}

	cb := &CircuitBreaker{
		positionStore: store,
		publisher:     publisher,
		lastReset:     time.Now().UTC(),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(cb)
		}
	}

	return cb
}

// CircuitBreakerOption is a functional option passed to NewCircuitBreaker; a nil option is ignored.
type CircuitBreakerOption func(*CircuitBreaker)

// WithCircuitBreakerLogger supplies the logger the breaker writes to;
// without one it writes to the process-global logger installed with
// SetLogger, and with neither set it is silent. A nil logger is
// ignored.
func WithCircuitBreakerLogger(l Logger) CircuitBreakerOption {
	return func(cb *CircuitBreaker) {
		if l != nil {
			cb.logger = l
		}
	}
}

// HaltTypeCircuitBreaker is the halt type Check reports when a limit trips.
const HaltTypeCircuitBreaker = "CIRCUIT_BREAKER"

// Check reports whether the user's daily-loss or consecutive-loss limit has tripped, judging only positions closed today, and returns haltType HaltTypeCircuitBreaker when tripped;
// a store error is returned with tripped false.
// Zero values: a dailyLossLimit of 0 or a portfolioValue of 0 makes the daily limit 0, so any daily P&L below the -$0.0001 noise epsilon trips — 0 means "any loss trips", not "disabled";
// a consecutiveLossLimit of 0 or less disables the consecutive-loss check.
func (cb *CircuitBreaker) Check(
	ctx context.Context,
	userID string,
	portfolioValue, dailyLossLimit float64,
	consecutiveLossLimit int,
) (tripped bool, reason, haltType string, err error) {
	now := time.Now().UTC()

	cb.autoResetNewDay(ctx, now)

	today := now.Truncate(24 * time.Hour)
	store := cb.ensureStore()
	closedToday, err := store.ListPositionsClosedSince(ctx, userID, today)
	if err != nil {
		return false, "", "", fmt.Errorf("failed to list positions: %w", err)
	}

	if tripped, reason := cb.checkDailyLossLimit(ctx, userID, portfolioValue, dailyLossLimit, closedToday, now); tripped {
		return true, reason, HaltTypeCircuitBreaker, nil
	}

	if tripped, reason := cb.checkConsecutiveLossLimit(ctx, userID, consecutiveLossLimit, closedToday, now); tripped {
		return true, reason, HaltTypeCircuitBreaker, nil
	}

	return false, "", "", nil
}

func (cb *CircuitBreaker) autoResetNewDay(ctx context.Context, now time.Time) {
	cb.mu.RLock()
	isNewDay := now.Year() != cb.lastReset.Year() || now.YearDay() != cb.lastReset.YearDay()
	cb.mu.RUnlock()

	if isNewDay {
		cb.mu.Lock()
		if now.Year() != cb.lastReset.Year() || now.YearDay() != cb.lastReset.YearDay() {
			cb.lastReset = now
			logInfoTo(cb.logger, ctx, "Circuit Breaker reset for new day")
			logActivityTo(cb.logger, ctx, "RISK", "INFO", "Circuit breaker risk counters reset for new trading day", "", nil)
		}
		cb.mu.Unlock()
	}
}

// subDollarLossEpsilon is the minimum loss (in USD — P&L here is denominated in dollars, so the epsilon is an absolute dollar amount, not a relative fraction)
// for considering a loss non-negligible, so that micro sub-dollar noise does not trip circuit breakers prematurely.
const subDollarLossEpsilon = 1e-4

func (cb *CircuitBreaker) checkDailyLossLimit(
	ctx context.Context,
	userID string,
	portfolioValue, dailyLossLimit float64,
	closedToday []*Position,
	now time.Time,
) (tripped bool, reason string) {
	var dailyPnL float64
	for _, p := range closedToday {
		dailyPnL += p.RealizedPnL
	}

	limit := -dailyLossLimit * portfolioValue
	// Avoid tripping on precision noise or sub-dollar boundary rounding issues
	if dailyPnL < limit-subDollarLossEpsilon {
		reason := fmt.Sprintf("Daily loss limit reached: %.2f (Limit: %.2f)", dailyPnL, limit)
		cb.emitRiskEvent(ctx, userID, "DAILY_LOSS", dailyPnL, limit, reason, now)
		logActivityTo(cb.logger, ctx, "RISK", "WARN", reason, "", map[string]any{"pnl": dailyPnL, "limit": limit})

		return true, reason
	}

	return false, ""
}

func (cb *CircuitBreaker) checkConsecutiveLossLimit(
	ctx context.Context,
	userID string,
	consecutiveLossLimit int,
	closedToday []*Position,
	now time.Time,
) (tripped bool, reason string) {
	if consecutiveLossLimit <= 0 || len(closedToday) < consecutiveLossLimit {
		return false, ""
	}

	sort.Slice(closedToday, func(i, j int) bool {
		return closedToday[i].UpdatedAt.After(closedToday[j].UpdatedAt)
	})

	consecutiveLosses := 0
	for _, p := range closedToday {
		if p.RealizedPnL < -subDollarLossEpsilon {
			consecutiveLosses++
			if consecutiveLosses >= consecutiveLossLimit {
				reason := fmt.Sprintf("Consecutive loss limit reached: %d", consecutiveLosses)
				cb.emitRiskEvent(
					ctx,
					userID,
					"CONSECUTIVE_LOSS",
					float64(consecutiveLosses),
					float64(consecutiveLossLimit),
					reason,
					now,
				)
				logActivityTo(cb.logger, ctx, "RISK", "WARN", reason, "", map[string]any{"consecutive_losses": consecutiveLosses})

				return true, reason
			}
		} else if p.RealizedPnL > subDollarLossEpsilon {
			// A non-negligible win resets the consecutive loss counter
			break
		}
	}

	return false, ""
}

func (cb *CircuitBreaker) emitRiskEvent(
	ctx context.Context,
	userID, eventType string,
	value, limit float64,
	message string,
	timestamp time.Time,
) {
	if cb.publisher == nil {
		return
	}

	event := &RiskEvent{
		UserID:    userID,
		Type:      eventType,
		Value:     value,
		Limit:     limit,
		Message:   message,
		Timestamp: timestamp,
	}

	if err := cb.publisher.PublishRiskEvent(ctx, event); err != nil {
		logErrorTo(cb.logger, ctx, "Failed to publish risk event", "error", err)
	}
}
