package risk

import (
	"context"
	"fmt"
	"sort"
	"sync"
	"time"

	"github.com/alibaqbani/papertrade/types"
)

// CircuitBreaker tracks P&L and consecutive losses to trigger trading halts.
// It is safe for concurrent use.
type CircuitBreaker struct {
	mu            sync.RWMutex
	positionStore types.PositionStore
	publisher     types.EventPublisher

	lastReset time.Time
}

func (cb *CircuitBreaker) ensureStore() types.PositionStore {
	if cb == nil {
		return types.NewMemPositionStore()
	}
	cb.mu.Lock()
	defer cb.mu.Unlock()
	if cb.positionStore == nil || isNilStore(cb.positionStore) {
		cb.positionStore = types.NewMemPositionStore()
	}

	return cb.positionStore
}

// NewCircuitBreaker creates a new CircuitBreaker.
func NewCircuitBreaker(store types.PositionStore, publisher types.EventPublisher) *CircuitBreaker {
	if store == nil || isNilStore(store) {
		store = types.NewMemPositionStore()
	}

	return &CircuitBreaker{
		positionStore: store,
		publisher:     publisher,
		lastReset:     time.Now().UTC(),
	}
}

// Check evaluates the circuit breaker conditions for a specific user.
// Returns (tripped, reason, haltType, error)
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

	// Check Daily Loss Limit
	if tripped, reason := cb.checkDailyLossLimit(ctx, userID, portfolioValue, dailyLossLimit, closedToday, now); tripped {
		return true, reason, "CIRCUIT_BREAKER", nil
	}

	// Check Consecutive Losses
	if tripped, reason := cb.checkConsecutiveLossLimit(ctx, userID, consecutiveLossLimit, closedToday, now); tripped {
		return true, reason, "CIRCUIT_BREAKER", nil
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
			types.LogInfo(ctx, "Circuit Breaker reset for new day")
			types.LogActivity(ctx, "RISK", "INFO", "Circuit breaker risk counters reset for new trading day", "", nil)
		}
		cb.mu.Unlock()
	}
}

// subDollarLossEpsilon is the minimum threshold (e.g. $0.0001) for considering a loss non-negligible
// so that micro sub-dollar / sub-quote noise does not trip circuit breakers prematurely.
const subDollarLossEpsilon = 1e-4

func (cb *CircuitBreaker) checkDailyLossLimit(
	ctx context.Context,
	userID string,
	portfolioValue, dailyLossLimit float64,
	closedToday []*types.Position,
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
		types.LogActivity(ctx, "RISK", "WARN", reason, "", map[string]any{"pnl": dailyPnL, "limit": limit})

		return true, reason
	}

	return false, ""
}

func (cb *CircuitBreaker) checkConsecutiveLossLimit(
	ctx context.Context,
	userID string,
	consecutiveLossLimit int,
	closedToday []*types.Position,
	now time.Time,
) (tripped bool, reason string) {
	if consecutiveLossLimit <= 0 || len(closedToday) < consecutiveLossLimit {
		return false, ""
	}

	// Sort by UpdatedAt descending to get latest first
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
				types.LogActivity(ctx, "RISK", "WARN", reason, "", map[string]any{"consecutive_losses": consecutiveLosses})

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

	event := &types.RiskEvent{
		UserID:    userID,
		Type:      eventType,
		Value:     value,
		Limit:     limit,
		Message:   message,
		Timestamp: timestamp,
	}

	if err := cb.publisher.PublishRiskEvent(ctx, event); err != nil {
		types.LogError(ctx, "Failed to publish risk event", "error", err)
	}
}
