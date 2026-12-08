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

	latencyThreshold time.Duration
	errorThreshold   int

	halted            bool
	haltReason        string
	haltType          string
	consecutiveErrors int

	publisher EventPublisher
	logger    Logger
}

// KillSwitchOption configures a KillSwitch; a nil option is ignored.
type KillSwitchOption func(*KillSwitch)

// WithLatencyThreshold sets the single-latency halt threshold; a non-positive duration keeps the 500ms default.
func WithLatencyThreshold(d time.Duration) KillSwitchOption {
	return func(ks *KillSwitch) {
		if d > 0 {
			ks.latencyThreshold = d
		}
	}
}

// WithErrorThreshold sets how many consecutive errors halt trading; a non-positive count keeps the default of 3.
func WithErrorThreshold(n int) KillSwitchOption {
	return func(ks *KillSwitch) {
		if n > 0 {
			ks.errorThreshold = n
		}
	}
}

// WithKillSwitchLogger supplies the logger the kill switch writes to;
// without one it writes to the process-global logger installed with
// SetLogger, and with neither set it is silent. A nil logger is
// ignored.
func WithKillSwitchLogger(l Logger) KillSwitchOption {
	return func(ks *KillSwitch) {
		if l != nil {
			ks.logger = l
		}
	}
}

// NewKillSwitch returns a switch that halts on a single latency over the latency threshold (default 500ms) or errorThreshold consecutive errors (default 3); a nil publisher simply means halt status is never broadcast.
func NewKillSwitch(publisher EventPublisher, opts ...KillSwitchOption) *KillSwitch {
	ks := &KillSwitch{
		latencyThreshold: 500 * time.Millisecond,
		errorThreshold:   3,
		publisher:        publisher,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(ks)
		}
	}

	return ks
}

// RecordLatency halts with type TECHNICAL when d exceeds the latency threshold.
func (ks *KillSwitch) RecordLatency(d time.Duration) {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	if d > ks.latencyThreshold {
		ks.halt(
			context.Background(),
			fmt.Sprintf("Latency spike detected: %v (Threshold: %v)", d, ks.latencyThreshold),
			"TECHNICAL",
		)
	}
}

// RecordError increments the consecutive-error count and halts with type TECHNICAL once it reaches the error threshold; the error itself is only reported in the halt reason, and only RecordSuccess resets the count.
func (ks *KillSwitch) RecordError(err error) {
	ks.mu.Lock()
	defer ks.mu.Unlock()

	ks.consecutiveErrors++
	if ks.consecutiveErrors >= ks.errorThreshold {
		reason := fmt.Sprintf("Consecutive connection errors: %d", ks.consecutiveErrors)
		if err != nil {
			reason = fmt.Sprintf("%s (last: %v)", reason, err)
		}
		ks.halt(
			context.Background(),
			reason,
			"TECHNICAL",
		)
	}
}

// RecordSuccess resets the consecutive error counter.
func (ks *KillSwitch) RecordSuccess() {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	ks.consecutiveErrors = 0
}

// IsHalted reports whether the switch is currently halted and, when it is, the reason recorded at halt time; the reason is empty while trading is allowed.
func (ks *KillSwitch) IsHalted() (halted bool, reason string) {
	ks.mu.RLock()
	defer ks.mu.RUnlock()

	return ks.halted, ks.haltReason
}

// HaltType returns the type recorded at the last halt, such as TECHNICAL, or an empty string when the switch has never halted or has since resumed.
func (ks *KillSwitch) HaltType() string {
	ks.mu.RLock()
	defer ks.mu.RUnlock()

	return ks.haltType
}

// Halt halts immediately with the given reason and haltType, logging the halt and broadcasting it; calling it while already halted leaves the first halt's reason and type in place.
func (ks *KillSwitch) Halt(ctx context.Context, reason, haltType string) {
	ks.mu.Lock()
	defer ks.mu.Unlock()
	ks.halt(ctx, reason, haltType)
}

// Resume clears the halt, its reason and type, and the consecutive-error count, then logs and broadcasts the resumption; it does nothing when the switch is not halted.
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
	logInfoTo(ks.logger, ctx, "Trading RESUMED")
	logActivityTo(ks.logger, ctx, "RISK", "INFO", "Trading operations resumed and clear", "", nil)
	ks.broadcastStatus(ctx)
}

func (ks *KillSwitch) halt(ctx context.Context, reason, haltType string) {
	if ks.halted {
		return
	}
	ks.halted = true
	ks.haltReason = reason
	ks.haltType = haltType
	logWarnTo(ks.logger, ctx, "Trading HALTED", "reason", reason, "type", haltType)
	logActivityTo(ks.logger, ctx, "RISK", "WARN", fmt.Sprintf("Kill switch activated: %s", reason), "", map[string]any{"halt_type": haltType})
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
		logErrorTo(ks.logger, ctx, "Failed to broadcast system status", "error", err)
	}
}
