package risk

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/alibaqbani/papertrade/types"
)

// KillSwitch handles technical trading halts based on latency and connectivity.
// It is safe for concurrent use.
type KillSwitch struct {
	mu sync.RWMutex

	// Config
	latencyThreshold time.Duration
	errorThreshold   int
	checkInterval    time.Duration

	// State
	halted            bool
	haltReason        string
	haltType          string
	consecutiveErrors int
	lastLatencies     []time.Duration

	publisher      types.EventPublisher
	healthCheckers []func() (bool, string)
}

// NewKillSwitch creates a new technical KillSwitch.
func NewKillSwitch(publisher types.EventPublisher) *KillSwitch {
	return &KillSwitch{
		latencyThreshold: 500 * time.Millisecond,
		errorThreshold:   3,
		checkInterval:    5 * time.Second,
		publisher:        publisher,
		lastLatencies:    make([]time.Duration, 0, 10),
	}
}

// RecordLatency records a single order latency measurement.
func (ks *KillSwitch) RecordLatency(_ string, d time.Duration) {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	ks.lastLatencies = append(ks.lastLatencies, d)
	if len(ks.lastLatencies) > 10 {
		ks.lastLatencies = ks.lastLatencies[1:]
	}

	if d > ks.latencyThreshold {
		ks.halt(
			context.Background(),
			fmt.Sprintf("Latency spike detected: %v (Threshold: %v)", d, ks.latencyThreshold),
			"TECHNICAL",
		)
	}
}

// RecordError records a connection or execution error.
func (ks *KillSwitch) RecordError(_ string, _ error) {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	ks.consecutiveErrors++
	if ks.consecutiveErrors >= ks.errorThreshold {
		ks.halt(
			context.Background(),
			fmt.Sprintf("Consecutive connection errors: %d", ks.consecutiveErrors),
			"TECHNICAL",
		)
	}
}

// RecordSuccess resets the consecutive error counter.
func (ks *KillSwitch) RecordSuccess(_ string) {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	ks.consecutiveErrors = 0
}

// IsHalted returns the current halt status and reason.
func (ks *KillSwitch) IsHalted() (halted bool, reason string) {
	ks.mu.RLock()
	defer ks.mu.RUnlock()

	return ks.halted, ks.haltReason
}

// GetHaltType returns the current halt type.
func (ks *KillSwitch) GetHaltType() string {
	ks.mu.RLock()
	defer ks.mu.RUnlock()

	return ks.haltType
}

// Halt manually halts the system.
func (ks *KillSwitch) Halt(ctx context.Context, reason, haltType string) {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	ks.halt(ctx, reason, haltType)
}

// Resume manually resumes trading.
func (ks *KillSwitch) Resume(ctx context.Context) {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	if !ks.halted {
		return
	}
	ks.halted = false
	ks.haltReason = ""
	ks.haltType = ""
	ks.consecutiveErrors = 0
	types.LogInfo(ctx, "Trading RESUMED")
	types.LogActivity(ctx, "RISK", "INFO", "Trading operations resumed and clear", "", nil)
	ks.broadcastStatus(ctx)
}

// AddHealthChecker adds a periodic health check function.
func (ks *KillSwitch) AddHealthChecker(checker func() (bool, string)) {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	ks.healthCheckers = append(ks.healthCheckers, checker)
}

// Start runs the periodic health check loop.
func (ks *KillSwitch) Start(ctx context.Context) {
	ticker := time.NewTicker(ks.checkInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			ks.checkHealth(ctx)
		}
	}
}

func (ks *KillSwitch) checkHealth(ctx context.Context) {
	ks.mu.RLock()
	checkers := ks.healthCheckers
	ks.mu.RUnlock()

	for _, checker := range checkers {
		healthy, reason := checker()
		if !healthy {
			ks.mu.Lock()
			ks.halt(ctx, fmt.Sprintf("Health check failed: %s", reason), "TECHNICAL")
			ks.mu.Unlock()

			return
		}
	}
}

func (ks *KillSwitch) halt(ctx context.Context, reason, haltType string) {
	if ks.halted {
		return
	}
	ks.halted = true
	ks.haltReason = reason
	ks.haltType = haltType
	types.LogWarn(ctx, "Trading HALTED", "reason", reason, "type", haltType)
	types.LogActivity(ctx, "RISK", "WARN", fmt.Sprintf("Kill switch activated: %s", reason), "", map[string]any{"halt_type": haltType})
	ks.broadcastStatus(ctx)
}

func (ks *KillSwitch) broadcastStatus(ctx context.Context) {
	if ks.publisher == nil {
		return
	}
	event := &types.SystemStatusEvent{
		Halted:   ks.halted,
		Reason:   ks.haltReason,
		HaltType: ks.haltType,
		Time:     time.Now().UTC(),
	}
	if err := ks.publisher.PublishSystemStatus(ctx, event); err != nil {
		types.LogError(ctx, "Failed to broadcast system status", "error", err)
	}
}
