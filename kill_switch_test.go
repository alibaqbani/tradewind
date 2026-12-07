package tradewind

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestKillSwitch_Unit(t *testing.T) {
	pub := &mockPublisher{}
	ks := NewKillSwitch(pub)

	t.Run("RecordLatency", func(t *testing.T) {
		ks.RecordLatency(600 * time.Millisecond)

		halted, reason := ks.IsHalted()
		assert.True(t, halted)
		assert.Contains(t, reason, "Latency spike")
		assert.Equal(t, "TECHNICAL", ks.HaltType())
	})

	t.Run("Resume", func(t *testing.T) {
		ks.Resume(context.Background())
		halted, _ := ks.IsHalted()
		assert.False(t, halted)
	})

	t.Run("RecordError", func(t *testing.T) {
		ks.RecordError(nil)
		ks.RecordError(nil)
		ks.RecordError(nil)

		halted, _ := ks.IsHalted()
		assert.True(t, halted)
	})

	t.Run("RecordSuccess", func(t *testing.T) {
		ks.Resume(context.Background())
		ks.RecordError(nil)
		ks.RecordSuccess()
		ks.RecordError(nil)
		ks.RecordError(nil)

		halted, _ := ks.IsHalted()
		assert.False(t, halted) // Should only be 2 consecutive errors
	})

	t.Run("Manual Halt", func(t *testing.T) {
		ks.Halt(context.Background(), "Manual", "MANUAL")
		halted, _ := ks.IsHalted()
		assert.True(t, halted)
		assert.Equal(t, "MANUAL", ks.HaltType())
	})
}

func TestKillSwitch_Options(t *testing.T) {
	pub := &mockPublisher{}

	t.Run("custom thresholds", func(t *testing.T) {
		ks := NewKillSwitch(pub, WithLatencyThreshold(100*time.Millisecond), WithErrorThreshold(1))

		ks.RecordLatency(50 * time.Millisecond)
		halted, _ := ks.IsHalted()
		assert.False(t, halted)

		ks.RecordLatency(150 * time.Millisecond)
		halted, _ = ks.IsHalted()
		assert.True(t, halted)

		ks.Resume(context.Background())
		ks.RecordError(assert.AnError)
		halted, reason := ks.IsHalted()
		assert.True(t, halted)
		assert.Contains(t, reason, assert.AnError.Error())
	})

	t.Run("non-positive thresholds keep the defaults", func(t *testing.T) {
		ks := NewKillSwitch(pub, WithLatencyThreshold(0), WithErrorThreshold(-1))

		ks.RecordLatency(400 * time.Millisecond)
		halted, _ := ks.IsHalted()
		assert.False(t, halted)

		ks.RecordError(nil)
		ks.RecordError(nil)
		halted, _ = ks.IsHalted()
		assert.False(t, halted)

		ks.RecordError(nil)
		halted, _ = ks.IsHalted()
		assert.True(t, halted)
	})
}
