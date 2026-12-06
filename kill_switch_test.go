package papertrade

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
		ks.RecordLatency("binance", 600*time.Millisecond)

		halted, reason := ks.IsHalted()
		assert.True(t, halted)
		assert.Contains(t, reason, "Latency spike")
		assert.Equal(t, "TECHNICAL", ks.GetHaltType())
	})

	t.Run("Resume", func(t *testing.T) {
		ks.Resume(context.Background())
		halted, _ := ks.IsHalted()
		assert.False(t, halted)
	})

	t.Run("RecordError", func(t *testing.T) {
		ks.RecordError("binance", nil)
		ks.RecordError("binance", nil)
		ks.RecordError("binance", nil) // 3rd error

		halted, _ := ks.IsHalted()
		assert.True(t, halted)
	})

	t.Run("RecordSuccess", func(t *testing.T) {
		ks.Resume(context.Background())
		ks.RecordError("binance", nil)
		ks.RecordSuccess("binance")
		ks.RecordError("binance", nil)
		ks.RecordError("binance", nil)

		halted, _ := ks.IsHalted()
		assert.False(t, halted) // Should only be 2 consecutive errors
	})

	t.Run("Manual Halt", func(t *testing.T) {
		ks.Halt(context.Background(), "Manual", "MANUAL")
		halted, _ := ks.IsHalted()
		assert.True(t, halted)
		assert.Equal(t, "MANUAL", ks.GetHaltType())
	})
}
