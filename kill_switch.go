package tradewind

import (
	"context"
	"fmt"
	"sync"
	"time"
)

// KillSwitch handles technical trading halts based on latency and connectivity.
// It is safe for concurrent use. The zero value is not usable; use NewKillSwitch.
type KillSwitch struct {
	mu sync.RWMutex

	// Config
	latencyThreshold time.Duration
	errorThreshold   int

	// State
	halted            bool
	haltReason        string
	haltType          string
	consecutiveErrors int
	lastLatencies     []time.Duration

	publisher EventPublisher
}

// NewKillSwitch creates a new technical KillSwitch.
func NewKillSwitch(publisher EventPublisher) *KillSwitch {
	return &KillSwitch{
		latencyThreshold: 500 * time.Millisecond,
		errorThreshold:   3,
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

// HaltType returns the current halt type.
func (ks *KillSwitch) HaltType() string {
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
	LogInfo(ctx, "Trading RESUMED")
	LogActivity(ctx, "RISK", "INFO", "Trading operations resumed and clear", "", nil)
	ks.broadcastStatus(ctx)
}

func (ks *KillSwitch) halt(ctx context.Context, reason, haltType string) {
	if ks.halted {
		return
	}
	ks.halted = true
	ks.haltReason = reason
	ks.haltType = haltType
	LogWarn(ctx, "Trading HALTED", "reason", reason, "type", haltType)
	LogActivity(ctx, "RISK", "WARN", fmt.Sprintf("Kill switch activated: %s", reason), "", map[string]any{"halt_type": haltType})
	ks.broadcastStatus(ctx)
}

func (ks *KillSwitch) broadcastStatus(ctx context.Context) {
	if ks.publisher == nil {
		return
	}
	event := &SystemStatusEvent{
		Halted:   ks.halted,
		Reason:   ks.haltReason,
		HaltType: ks.haltType,
		Time:     time.Now().UTC(),
	}
	if err := ks.publisher.PublishSystemStatus(ctx, event); err != nil {
		LogError(ctx, "Failed to broadcast system status", "error", err)
	}
}
