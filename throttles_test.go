package tradewind_test

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestThrottler_SmartDrawdownDefense(t *testing.T) {
	ctx := context.Background()
	userID := "test-smart-drawdown-user"

	t.Run("Loss streak 1 and 2 scales size smoothly without time pause", func(t *testing.T) {
		store := tradewind.NewMemPositionStore()
		shadowEngine := tradewind.NewShadowRecoveryEngine()
		throttler := tradewind.NewThrottler(store, shadowEngine)
		s := tradewind.NewDefaultSettings(userID)
		s.SmartDrawdownDefenseEnabled = true
		s.LossStreakDecayRate = 0.65

		// 1 Loss
		p1 := &tradewind.Position{
			ID:          "loss-1",
			UserID:      userID,
			Symbol:      "BTCUSDT",
			Status:      tradewind.PositionStatusClosed,
			RealizedPnL: -100.0,
			UpdatedAt:   time.Now().Add(-2 * time.Minute),
		}
		require.NoError(t, store.Save(ctx, userID, p1))

		multiplier, halted, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.False(t, halted)
		assert.InDelta(t, 0.65, multiplier, 1e-4)
		assert.Contains(t, reason, "Size reduced 35% due to 1 consecutive losses (drawdown defense)")

		// 2 Losses
		p2 := &tradewind.Position{
			ID:          "loss-2",
			UserID:      userID,
			Symbol:      "BTCUSDT",
			Status:      tradewind.PositionStatusClosed,
			RealizedPnL: -150.0,
			UpdatedAt:   time.Now().Add(-1 * time.Minute),
		}
		require.NoError(t, store.Save(ctx, userID, p2))

		multiplier, halted, _, reason, err = throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.False(t, halted)
		assert.InDelta(t, 0.4225, multiplier, 1e-4)
		assert.Contains(t, reason, "Size reduced 58% due to 2 consecutive losses (drawdown defense)")
	})

	t.Run("Dynamic confidence threshold escalation", func(t *testing.T) {
		store := tradewind.NewMemPositionStore()
		throttler := tradewind.NewThrottler(store)
		s := tradewind.NewDefaultSettings(userID)
		s.SmartDrawdownDefenseEnabled = true
		s.ConfidenceThreshold = 0.70
		s.LossStreakSniperThreshold = 0.85

		// 0 losses -> base 0.70
		conf0 := throttler.RequiredConfidenceThreshold(0, s)
		assert.InDelta(t, 0.70, conf0, 1e-4)

		// 1 loss -> escalated 0.775
		conf1 := throttler.RequiredConfidenceThreshold(1, s)
		assert.InDelta(t, 0.775, conf1, 1e-4)

		// 2 losses -> sniper threshold 0.85
		conf2 := throttler.RequiredConfidenceThreshold(2, s)
		assert.InDelta(t, 0.85, conf2, 1e-4)

		// RequiredConfidence method with store positions
		p1 := &tradewind.Position{
			ID:          "loss-c1",
			UserID:      userID,
			Status:      tradewind.PositionStatusClosed,
			RealizedPnL: -50.0,
			UpdatedAt:   time.Now(),
		}
		require.NoError(t, store.Save(ctx, userID, p1))

		confFromStore, err := throttler.RequiredConfidence(ctx, userID, s)
		assert.NoError(t, err)
		assert.InDelta(t, 0.775, confFromStore, 1e-4)
	})

	t.Run("Shadow recovery transition and automatic unlock after 2 consecutive paper wins without fake live trades", func(t *testing.T) {
		store := tradewind.NewMemPositionStore()
		shadowEngine := tradewind.NewShadowRecoveryEngine()
		throttler := tradewind.NewThrottler(store, shadowEngine)
		s := tradewind.NewDefaultSettings(userID)
		s.SmartDrawdownDefenseEnabled = true
		s.ShadowRecoveryEnabled = true
		s.PerSymbolQuarantineEnabled = false // Multi-symbol or global streak test

		// Create 3 losses across 2 symbols -> triggers global shadow mode
		p1 := &tradewind.Position{ID: "l1", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: -100.0, UpdatedAt: time.Now().Add(1 * time.Minute)}
		p2 := &tradewind.Position{ID: "l2", UserID: userID, Symbol: "ETHUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: -100.0, UpdatedAt: time.Now().Add(2 * time.Minute)}
		p3 := &tradewind.Position{ID: "l3", UserID: userID, Symbol: "SOLUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: -100.0, UpdatedAt: time.Now().Add(3 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, p1))
		require.NoError(t, store.Save(ctx, userID, p2))
		require.NoError(t, store.Save(ctx, userID, p3))

		multiplier, halted, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.False(t, halted)
		assert.Equal(t, 0.0, multiplier)
		assert.Contains(t, reason, "Smart drawdown defense: 3 consecutive losses shifted system to shadow recovery mode")

		status, err := shadowEngine.RiskStatus(ctx)
		assert.NoError(t, err)
		assert.Equal(t, tradewind.RiskStatusShadowVerification, status)

		// 1st paper win on shadowEngine
		verified, err := shadowEngine.RecordShadowOutcome(ctx, 100.0)
		assert.NoError(t, err)
		assert.False(t, verified)

		multiplier, halted, _, reason, err = throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.False(t, halted)
		assert.Equal(t, 0.0, multiplier)
		assert.Contains(t, reason, "Shadow recovery mode active")

		// 2nd consecutive paper win -> unlocks trading automatically without needing a fake live trade in store!
		verified, err = shadowEngine.RecordShadowOutcome(ctx, 120.0)
		assert.NoError(t, err)
		assert.True(t, verified)

		multiplier, halted, _, reason, err = throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.False(t, halted)
		assert.Equal(t, 1.0, multiplier)
		assert.Contains(t, reason, "Shadow recovery verified: Trading resumed")
	})

	t.Run("Shadow recovery unlocks automatically from paper wins closed in the store", func(t *testing.T) {
		store := tradewind.NewMemPositionStore()
		shadowEngine := tradewind.NewShadowRecoveryEngine()
		throttler := tradewind.NewThrottler(store, shadowEngine)
		s := tradewind.NewDefaultSettings(userID)
		s.SmartDrawdownDefenseEnabled = true
		s.ShadowRecoveryEnabled = true
		s.PerSymbolQuarantineEnabled = false

		// 3 losses -> shadow recovery mode, trading paused.
		for i := 1; i <= 3; i++ {
			p := &tradewind.Position{ID: fmt.Sprintf("s-loss-%d", i), UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: -100.0, UpdatedAt: time.Now().Add(time.Duration(i) * time.Minute)}
			require.NoError(t, store.Save(ctx, userID, p))
		}

		multiplier, _, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.Equal(t, 0.0, multiplier)
		assert.Contains(t, reason, "shifted system to shadow recovery mode")

		// 1 paper win closed in the store is not enough to resume.
		w1 := &tradewind.Position{ID: "s-win-1", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: 100.0, UpdatedAt: time.Now().Add(4 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, w1))

		multiplier, _, _, reason, err = throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.Equal(t, 0.0, multiplier)
		assert.Contains(t, reason, "Shadow recovery mode active")

		// 2nd consecutive paper win closed in the store resumes trading
		// without any manual RecordShadowOutcome call.
		w2 := &tradewind.Position{ID: "s-win-2", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: 120.0, UpdatedAt: time.Now().Add(5 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, w2))

		multiplier, _, _, reason, err = throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.Equal(t, 1.0, multiplier)
		assert.Contains(t, reason, "Shadow recovery verified: Trading resumed")
	})

	t.Run("One win evaluated twice does not verify", func(t *testing.T) {
		store := tradewind.NewMemPositionStore()
		shadowEngine := tradewind.NewShadowRecoveryEngine()
		throttler := tradewind.NewThrottler(store, shadowEngine)
		s := tradewind.NewDefaultSettings(userID)
		s.SmartDrawdownDefenseEnabled = true
		s.ShadowRecoveryEnabled = true
		s.PerSymbolQuarantineEnabled = false

		for i := 1; i <= 3; i++ {
			p := &tradewind.Position{ID: fmt.Sprintf("d-loss-%d", i), UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: -100.0, UpdatedAt: time.Now().Add(time.Duration(i) * time.Minute)}
			require.NoError(t, store.Save(ctx, userID, p))
		}
		_, _, _, _, err := throttler.CalculateThrottles(ctx, userID, s)
		require.NoError(t, err)

		w1 := &tradewind.Position{ID: "d-win-1", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: 100.0, UpdatedAt: time.Now().Add(4 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, w1))

		// The same single win, evaluated twice, must not count twice:
		// one real win is not two consecutive wins.
		for i := 0; i < 2; i++ {
			multiplier, _, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
			assert.NoError(t, err)
			assert.Equal(t, 0.0, multiplier)
			assert.Contains(t, reason, "Shadow recovery mode active")
		}

		// A genuine second win still resumes trading.
		w2 := &tradewind.Position{ID: "d-win-2", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: 120.0, UpdatedAt: time.Now().Add(5 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, w2))
		multiplier, _, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.Equal(t, 1.0, multiplier)
		assert.Contains(t, reason, "Shadow recovery verified: Trading resumed")
	})

	t.Run("A loss between wins resets the recovery count", func(t *testing.T) {
		store := tradewind.NewMemPositionStore()
		shadowEngine := tradewind.NewShadowRecoveryEngine()
		throttler := tradewind.NewThrottler(store, shadowEngine)
		s := tradewind.NewDefaultSettings(userID)
		s.SmartDrawdownDefenseEnabled = true
		s.ShadowRecoveryEnabled = true
		s.PerSymbolQuarantineEnabled = false

		for i := 1; i <= 3; i++ {
			p := &tradewind.Position{ID: fmt.Sprintf("r-loss-%d", i), UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: -100.0, UpdatedAt: time.Now().Add(time.Duration(i) * time.Minute)}
			require.NoError(t, store.Save(ctx, userID, p))
		}
		_, _, _, _, err := throttler.CalculateThrottles(ctx, userID, s)
		require.NoError(t, err)

		// Win, loss, win: the loss breaks the run, so the second win
		// is only the first consecutive win, not the second.
		w1 := &tradewind.Position{ID: "r-win-1", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: 100.0, UpdatedAt: time.Now().Add(4 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, w1))
		multiplier, _, _, _, err := throttler.CalculateThrottles(ctx, userID, s)
		require.NoError(t, err)
		assert.Equal(t, 0.0, multiplier)

		l := &tradewind.Position{ID: "r-loss-4", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: -50.0, UpdatedAt: time.Now().Add(5 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, l))
		multiplier, _, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
		require.NoError(t, err)
		assert.Equal(t, 0.0, multiplier)
		assert.Contains(t, reason, "Shadow recovery mode active")

		w2 := &tradewind.Position{ID: "r-win-2", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: 100.0, UpdatedAt: time.Now().Add(6 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, w2))
		multiplier, _, _, _, err = throttler.CalculateThrottles(ctx, userID, s)
		require.NoError(t, err)
		assert.Equal(t, 0.0, multiplier)

		w3 := &tradewind.Position{ID: "r-win-3", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: 100.0, UpdatedAt: time.Now().Add(7 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, w3))
		multiplier, _, _, reason, err = throttler.CalculateThrottles(ctx, userID, s)
		require.NoError(t, err)
		assert.Equal(t, 1.0, multiplier)
		assert.Contains(t, reason, "Shadow recovery verified: Trading resumed")
	})

	t.Run("Noise between wins does not break the recovery run", func(t *testing.T) {
		store := tradewind.NewMemPositionStore()
		shadowEngine := tradewind.NewShadowRecoveryEngine()
		throttler := tradewind.NewThrottler(store, shadowEngine)
		s := tradewind.NewDefaultSettings(userID)
		s.SmartDrawdownDefenseEnabled = true
		s.ShadowRecoveryEnabled = true
		s.PerSymbolQuarantineEnabled = false

		for i := 1; i <= 3; i++ {
			p := &tradewind.Position{ID: fmt.Sprintf("n-loss-%d", i), UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: -100.0, UpdatedAt: time.Now().Add(time.Duration(i) * time.Minute)}
			require.NoError(t, store.Save(ctx, userID, p))
		}
		_, _, _, _, err := throttler.CalculateThrottles(ctx, userID, s)
		require.NoError(t, err)

		w1 := &tradewind.Position{ID: "n-win-1", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: 100.0, UpdatedAt: time.Now().Add(4 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, w1))
		// A breakeven close (PnL 0) is noise: it neither counts as a
		// win nor breaks the run.
		n := &tradewind.Position{ID: "n-noise-1", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: 0.0, UpdatedAt: time.Now().Add(5 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, n))
		multiplier, _, _, _, err := throttler.CalculateThrottles(ctx, userID, s)
		require.NoError(t, err)
		assert.Equal(t, 0.0, multiplier)

		w2 := &tradewind.Position{ID: "n-win-2", UserID: userID, Symbol: "BTCUSDT", Status: tradewind.PositionStatusClosed, RealizedPnL: 100.0, UpdatedAt: time.Now().Add(6 * time.Minute)}
		require.NoError(t, store.Save(ctx, userID, w2))
		multiplier, _, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
		require.NoError(t, err)
		assert.Equal(t, 1.0, multiplier)
		assert.Contains(t, reason, "Shadow recovery verified: Trading resumed")
	})

	t.Run("Per-symbol quarantine isolates losing symbol while leaving unaffected pairs active with full capital", func(t *testing.T) {
		store := tradewind.NewMemPositionStore()
		throttler := tradewind.NewThrottler(store)
		s := tradewind.NewDefaultSettings(userID)
		s.SmartDrawdownDefenseEnabled = true
		s.PerSymbolQuarantineEnabled = true

		// 3 losses isolated on BTCUSDT
		for i := 1; i <= 3; i++ {
			p := &tradewind.Position{
				ID:          fmt.Sprintf("btc-loss-%d", i),
				UserID:      userID,
				Symbol:      "BTCUSDT",
				Status:      tradewind.PositionStatusClosed,
				RealizedPnL: -100.0,
				UpdatedAt:   time.Now().Add(time.Duration(i) * time.Minute),
			}
			require.NoError(t, store.Save(ctx, userID, p))
		}

		// BTCUSDT should be quarantined
		quarantinedBTC, reasonBTC, err := throttler.IsSymbolQuarantined(ctx, userID, "BTCUSDT", s)
		assert.NoError(t, err)
		assert.True(t, quarantinedBTC)
		assert.Contains(t, reasonBTC, "Symbol BTCUSDT is quarantined due to 3 consecutive losses")

		// ETHUSDT (0 losses) should NOT be quarantined
		quarantinedETH, _, err := throttler.IsSymbolQuarantined(ctx, userID, "ETHUSDT", s)
		assert.NoError(t, err)
		assert.False(t, quarantinedETH)

		// CalculateThrottles returns multiplier = 1.0 so unaffected pairs (e.g. ETHUSDT) remain active!
		multiplier, halted, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.False(t, halted)
		assert.Equal(t, 1.0, multiplier)
		assert.Contains(t, reason, "symbol BTCUSDT quarantined (3 losses); unaffected pairs remain active")
	})
}

func TestThrottler_LegacyBehavior(t *testing.T) {
	store := tradewind.NewMemPositionStore()
	throttler := tradewind.NewThrottler(store)
	userID := "legacy-user"
	s := tradewind.NewDefaultSettings(userID)
	s.SmartDrawdownDefenseEnabled = false // Legacy mode

	ctx := context.Background()

	t.Run("Empty history", func(t *testing.T) {
		multiplier, halted, _, _, err := throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.Equal(t, 1.0, multiplier)
		assert.False(t, halted)
	})

	t.Run("Win streak reduction", func(t *testing.T) {
		for i := 0; i < 5; i++ {
			p := &tradewind.Position{
				ID:          fmt.Sprintf("win-%d", i),
				UserID:      userID,
				Status:      tradewind.PositionStatusClosed,
				RealizedPnL: 100,
				UpdatedAt:   time.Now().Add(time.Duration(i) * time.Minute),
			}
			_ = store.Save(ctx, userID, p)
		}

		multiplier, halted, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.Equal(t, 0.75, multiplier)
		assert.False(t, halted)
		assert.Contains(t, reason, "Size reduced 25% due to 5 consecutive wins")
	})

	t.Run("Loss streak reduction", func(t *testing.T) {
		store = tradewind.NewMemPositionStore()
		throttler = tradewind.NewThrottler(store)
		for i := 0; i < 2; i++ {
			p := &tradewind.Position{
				ID:          fmt.Sprintf("loss-%d", i),
				UserID:      userID,
				Status:      tradewind.PositionStatusClosed,
				RealizedPnL: -100,
				UpdatedAt:   time.Now().Add(time.Duration(i) * time.Minute),
			}
			_ = store.Save(ctx, userID, p)
		}

		multiplier, halted, _, reason, err := throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.Equal(t, 0.25, multiplier)
		assert.False(t, halted)
		assert.Contains(t, reason, "Size reduced 75% due to 2 consecutive losses")
	})

	t.Run("Loss streak pause", func(t *testing.T) {
		store = tradewind.NewMemPositionStore()
		throttler = tradewind.NewThrottler(store)
		for i := 0; i < 3; i++ {
			p := &tradewind.Position{
				ID:          fmt.Sprintf("pause-loss-%d", i),
				UserID:      userID,
				Status:      tradewind.PositionStatusClosed,
				RealizedPnL: -100,
				UpdatedAt:   time.Now().Add(time.Duration(i) * time.Minute),
			}
			_ = store.Save(ctx, userID, p)
		}

		_, halted, until, reason, err := throttler.CalculateThrottles(ctx, userID, s)
		assert.NoError(t, err)
		assert.True(t, halted)
		assert.True(t, time.Now().Before(until))
		assert.Contains(t, reason, "Behavioral pause: 3 consecutive losses")
	})
}
