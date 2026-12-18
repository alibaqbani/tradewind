package tradewind

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type mockPublisher struct {
	lastHalted bool
	lastReason string
}

func (m *mockPublisher) PublishSystemStatus(ctx context.Context, event *SystemStatusEvent) error {
	m.lastHalted = event.Halted
	m.lastReason = event.Reason

	return nil
}

func (m *mockPublisher) PublishRiskEvent(ctx context.Context, event *RiskEvent) error {
	return nil
}

func (m *mockPublisher) PublishPositionCloseRequest(ctx context.Context, req *PositionCloseRequest) error {
	return nil
}

type riskMockSettingsStore struct {
	settings map[string]*Settings
}

func (m *riskMockSettingsStore) GetSettings(ctx context.Context, userID string) (*Settings, error) {
	if s, ok := m.settings[userID]; ok {
		return s, nil
	}

	return nil, ErrNotFound
}

func (m *riskMockSettingsStore) SaveSettings(ctx context.Context, s *Settings) error {
	m.settings[s.UserID] = s

	return nil
}

func (m *riskMockSettingsStore) ListAll(ctx context.Context) ([]*Settings, error) {
	var results []*Settings
	for _, s := range m.settings {
		results = append(results, s)
	}

	return results, nil
}

func TestRisk_NilSafety(t *testing.T) {
	ctx := context.Background()

	t.Run("NewRisk with nil store does not panic", func(t *testing.T) {
		var nilStore PositionStore
		risk := NewRisk(nilStore, nil, nil)
		require.NotNil(t, risk)

		positions, err := risk.OpenPositions(ctx, "binance", "BTCUSDT")
		assert.NoError(t, err)
		assert.Nil(t, positions)

		err = risk.ClosePosition(ctx, "user1", "pos1", 50000.0, "TAKE_PROFIT")
		assert.NoError(t, err)

		canTrade, reason, err := risk.CanTrade(ctx, "user1", 100.0)
		assert.NoError(t, err)
		assert.True(t, canTrade)
		assert.Empty(t, reason)

		setup := &Setup{
			UserID: "user1",
			Symbol: "BTCUSDT",
		}
		allowed, _, err := risk.CanTradeSetup(ctx, setup, 100.0)
		assert.NoError(t, err)
		assert.True(t, allowed)
	})

	t.Run("Nil Risk pointer methods do not panic", func(t *testing.T) {
		var nilRisk *Risk

		positions, err := nilRisk.OpenPositions(ctx, "binance", "BTCUSDT")
		assert.NoError(t, err)
		assert.Nil(t, positions)

		err = nilRisk.ClosePosition(ctx, "user1", "pos1", 50000.0, "TAKE_PROFIT")
		assert.NoError(t, err)

		canTrade, reason, err := nilRisk.CanTrade(ctx, "user1", 100.0)
		assert.NoError(t, err)
		assert.True(t, canTrade)
		assert.Empty(t, reason)

		halted, reason := nilRisk.IsHalted()
		assert.False(t, halted)
		assert.Empty(t, reason)

		assert.Nil(t, nilRisk.KillSwitch())
		assert.Nil(t, nilRisk.ShadowRecoveryEngine())

		assert.Equal(t, 1.0, nilRisk.SizeMultiplier("user1"))

		nilRisk.Halt(ctx, "reason", "MANUAL")
		nilRisk.Resume(ctx)
		nilRisk.ResetUserState("user1")

		conf, err := nilRisk.RequiredConfidence(ctx, "user1", nil)
		assert.NoError(t, err)
		assert.Equal(t, 0.70, conf)
	})
}

func TestRisk_CanTrade(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}
	userID := "user1"

	// Default settings: 1% risk limit, 3 max positions, 10k max exposure
	risk := NewRisk(store, settingsStore, publisher)

	t.Run("Allow valid trade", func(t *testing.T) {
		canTrade, reason, err := risk.CanTrade(ctx, userID, 50.0)
		assert.NoError(t, err)
		assert.True(t, canTrade)
		assert.Empty(t, reason)
	})

	t.Run("Block trade exceeding max position size", func(t *testing.T) {
		// Default: 1% of 10,000 = 100
		canTrade, reason, err := risk.CanTrade(ctx, userID, 150.0)
		assert.NoError(t, err)
		assert.False(t, canTrade)
		assert.Contains(t, reason, "exceeds maximum allowed")
	})

	t.Run("Price does not affect the notional check", func(t *testing.T) {
		// size is the trade notional in quote currency: the same size
		// is allowed or blocked whatever price is passed.
		canTrade, _, err := risk.CanTrade(ctx, userID, 50.0)
		assert.NoError(t, err)
		assert.True(t, canTrade)

		canTrade, reason, err := risk.CanTrade(ctx, userID, 1000.0)
		assert.NoError(t, err)
		assert.False(t, canTrade)
		assert.Equal(t, "Position size 1000.00 exceeds maximum allowed (100.00, 1% of portfolio)", reason)
	})

	t.Run("Block trade when max open positions reached", func(t *testing.T) {
		store = NewMemPositionStore()
		risk = NewRisk(store, settingsStore, publisher)

		// Add 3 open positions (default max)
		for i := 0; i < 3; i++ {
			p := &Position{
				ID:     fmt.Sprintf("pos-%d", i),
				UserID: userID,
				Status: PositionStatusOpen,
			}
			err := store.Save(ctx, userID, p)
			require.NoError(t, err)
		}

		canTrade, reason, err := risk.CanTrade(ctx, userID, 10.0)
		assert.NoError(t, err)
		assert.False(t, canTrade)
		assert.Contains(t, reason, "Maximum number of open positions (3) reached")
	})

	t.Run("Multi-tenant isolation: User A blocked, User B allowed", func(t *testing.T) {
		store = NewMemPositionStore()
		risk = NewRisk(store, settingsStore, publisher)
		userA := "userA"
		userB := "userB"

		// Customize User A settings to 1 max position
		setA := NewDefaultSettings(userA)
		setA.MaxOpenPositions = 1
		require.NoError(t, settingsStore.SaveSettings(ctx, setA))

		pA := &Position{ID: "posA", UserID: userA, Status: PositionStatusOpen}
		require.NoError(t, store.Save(ctx, userA, pA))

		// User A should be blocked
		canTradeA, _, err := risk.CanTrade(ctx, userA, 10.0)
		assert.NoError(t, err)
		assert.False(t, canTradeA)

		// User B should be allowed
		canTradeB, _, err := risk.CanTrade(ctx, userB, 10.0)
		assert.NoError(t, err)
		assert.True(t, canTradeB)
	})

	t.Run("Block trade when total open exposure exceeds MaxExposure", func(t *testing.T) {
		store = NewMemPositionStore()
		risk = NewRisk(store, settingsStore, publisher)
		userExposure := "userExp"

		setExp := NewDefaultSettings(userExposure)
		setExp.MaxExposure = 10000.0
		setExp.RiskLimitPct = 50.0 // 50% of 10000 = 5000 single trade limit
		setExp.MaxOpenPositions = 5
		require.NoError(t, settingsStore.SaveSettings(ctx, setExp))

		pExp := &Position{
			ID:       "posExp1",
			UserID:   userExposure,
			Status:   PositionStatusOpen,
			Notional: 7000.0,
			Quantity: 7.0,
		}
		require.NoError(t, store.Save(ctx, userExposure, pExp))

		// New trade of 2,500 should be allowed (7000 + 2500 = 9500 <= 10000)
		canTrade, _, err := risk.CanTrade(ctx, userExposure, 2500.0)
		assert.NoError(t, err)
		assert.True(t, canTrade)

		// New trade of 4,000 should be blocked (7000 + 4000 = 11000 > 10000)
		canTrade, reason, err := risk.CanTrade(ctx, userExposure, 4000.0)
		assert.NoError(t, err)
		assert.False(t, canTrade)
		assert.Contains(t, reason, "exceeds maximum exposure limit")
	})
}

func TestRisk_SizeFor(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}

	risk := NewRisk(store, settingsStore, publisher)
	userID := "user1"

	set := NewDefaultSettings(userID)
	set.MaxExposure = 100000.0
	set.MaxSymbolExposurePct = 25.0 // $25,000 cap
	set.SizingRiskMultiplier = 0.50
	require.NoError(t, settingsStore.SaveSettings(ctx, set))

	t.Run("High conviction with low volatility scales size toward exposure boundary (S_max)", func(t *testing.T) {
		setup := &Setup{
			UserID:     userID,
			Confidence: 0.90,
			Context: SetupContext{
				Sigma: 0.01, // Low volatility 1%
			},
		}

		// Conviction = 0.90 -> TargetSize = 100000 * clamp(0.90 / (0.50 * 0.0001), 0, 0.25) = 100000 * 0.25 = 25000.0
		size, err := risk.SizeFor(ctx, setup, 0.90)
		assert.NoError(t, err)
		assert.Equal(t, 25000.0, size, "High conviction with low volatility must scale size to S_max boundary ($25,000)")
	})

	t.Run("Ambiguous / low conviction scales size down smoothly without returning an error", func(t *testing.T) {
		setup := &Setup{
			UserID:     userID,
			Confidence: 0.01,
			Context: SetupContext{
				Sigma: 1.0, // High volatility 1.0 -> \sigma^2 = 1.0
			},
		}

		// Conviction = 0.01 -> TargetSize = 100000 * clamp(0.01 / (0.50 * 1.0), 0, 0.25) = 100000 * 0.02 = 2000.0
		size, err := risk.SizeFor(ctx, setup, 0.01)
		assert.NoError(t, err, "Low conviction must NOT return an error")
		assert.Equal(t, 2000.0, size, "Low conviction must scale size down smoothly to micro position")
	})

	t.Run("Zero conviction returns zero size without error", func(t *testing.T) {
		setup := &Setup{
			UserID:     userID,
			Confidence: 0.0,
			Context: SetupContext{
				Sigma: 0.02,
			},
		}

		size, err := risk.SizeFor(ctx, setup, 0.0)
		assert.NoError(t, err)
		assert.Equal(t, 0.0, size)
	})

	t.Run("Fixed-Fractional Sizing - Capped by risk capital on wide stop loss", func(t *testing.T) {
		userWide := "userWide"
		sWide := NewDefaultSettings(userWide)
		sWide.MaxExposure = 10000.0
		sWide.RiskLimitPct = 1.0 // $100 risk capital
		sWide.MaxSymbolExposurePct = 25.0
		require.NoError(t, settingsStore.SaveSettings(ctx, sWide))

		setup := &Setup{
			UserID:     userWide,
			Confidence: 0.8,
			EntryZone:  [2]float64{100.0, 100.0},
			StopLoss:   95.0, // 5% distance
			Context:    SetupContext{Sigma: 0.01},
		}

		// riskSizedNotional = 100 / 0.05 = $2,000
		size, err := risk.SizeFor(ctx, setup, 0.8)
		assert.NoError(t, err)
		assert.Equal(t, 2000.0, size)
	})
}

// fixedSizeSizer is a test Sizer that returns one fixed size for every
// setup. It proves the risk manager calls the supplied Sizer instead
// of DefaultSizer.
type fixedSizeSizer struct{ size float64 }

func (s fixedSizeSizer) CalculateSize(_ context.Context, _ *Setup, _ float64) (float64, error) {
	return s.size, nil
}

func TestRisk_WithSizer(t *testing.T) {
	ctx := context.Background()

	// The full setup from the README sizing example, which DefaultSizer
	// sizes at 2500.00 for $10,000 of equity.
	setup := &Setup{
		UserID:     "user-1",
		Symbol:     "BTCUSDT",
		Exchange:   "binance",
		Direction:  DirectionLong,
		EntryZone:  [2]float64{50000, 50100},
		StopLoss:   49000,
		Confidence: 0.8,
		Context: SetupContext{
			Price:         50000,
			Sigma:         0.02,
			RealizedVol:   0.02,
			BaselineSigma: 0.02,
		},
	}

	// A custom Sizer supplied through WithSizer is the one the risk
	// manager calls: the fixed 777.0 comes back unchanged, not the
	// 2500.00 DefaultSizer would return for this setup.
	risk := NewRisk(nil, nil, nil, WithSizer(fixedSizeSizer{size: 777.0}))
	size, err := risk.SizeFor(ctx, setup, 0.8)
	require.NoError(t, err)
	assert.Equal(t, 777.0, size)

	// WithSizer(nil) keeps the default: the same setup sizes through
	// DefaultSizer, exactly as a Risk built without options.
	plain := NewRisk(nil, nil, nil, WithSizer(nil))
	size, err = plain.SizeFor(ctx, setup, 0.8)
	require.NoError(t, err)
	assert.Equal(t, 2500.0, size)

	withoutOptions := NewRisk(nil, nil, nil)
	size, err = withoutOptions.SizeFor(ctx, setup, 0.8)
	require.NoError(t, err)
	assert.Equal(t, 2500.0, size)
}

func TestRisk_CheckKillSwitch(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}
	userID := "user1"

	risk := NewRisk(store, settingsStore, publisher)

	t.Run("Halt when daily loss exceeded", func(t *testing.T) {
		// Customize settings for user: 100k exposure, 3% limit (3000 loss)
		set := NewDefaultSettings(userID)
		set.MaxExposure = 100000.0
		set.DailyLossLimitPct = 3.0
		require.NoError(t, settingsStore.SaveSettings(ctx, set))

		p1 := &Position{
			ID:          "p1",
			UserID:      userID,
			Status:      PositionStatusClosed,
			RealizedPnL: -2000.0,
			UpdatedAt:   time.Now().UTC(),
		}
		p2 := &Position{
			ID:          "p2",
			UserID:      userID,
			Status:      PositionStatusClosed,
			RealizedPnL: -1500.0,
			UpdatedAt:   time.Now().UTC(),
		}
		require.NoError(t, store.Save(ctx, userID, p1))
		require.NoError(t, store.Save(ctx, userID, p2))

		halted, reason, err := risk.CheckKillSwitch(ctx, userID)
		assert.NoError(t, err)
		assert.True(t, halted)
		assert.Contains(t, reason, "Daily loss limit reached")
	})

	t.Run("Ignore positions closed yesterday", func(t *testing.T) {
		store = NewMemPositionStore()
		risk = NewRisk(store, settingsStore, publisher)

		set := NewDefaultSettings(userID)
		set.MaxExposure = 100000.0
		set.DailyLossLimitPct = 3.0
		require.NoError(t, settingsStore.SaveSettings(ctx, set))

		p1 := &Position{
			ID:          "p1",
			UserID:      userID,
			Status:      PositionStatusClosed,
			RealizedPnL: -5000.0,
			UpdatedAt:   time.Now().UTC().Add(-25 * time.Hour),
		}
		require.NoError(t, store.Save(ctx, userID, p1))

		halted, _, err := risk.CheckKillSwitch(ctx, userID)
		assert.NoError(t, err)
		assert.False(t, halted)
	})

	t.Run("Reset halt at midnight", func(t *testing.T) {
		store = NewMemPositionStore()
		risk = NewRisk(store, settingsStore, publisher)

		risk.circuitBreaker.lastReset = time.Now().UTC().Add(-25 * time.Hour)

		// Trip breaker for user
		p1 := &Position{
			ID:          "p1",
			UserID:      userID,
			Status:      PositionStatusClosed,
			RealizedPnL: -5000.0,
			UpdatedAt:   time.Now().UTC().Add(-26 * time.Hour),
		}
		require.NoError(t, store.Save(ctx, userID, p1))

		halted, _, err := risk.CheckKillSwitch(ctx, userID)
		assert.NoError(t, err)
		assert.False(t, halted) // Should have reset for new day
	})

	t.Run("Halt on consecutive losses", func(t *testing.T) {
		store = NewMemPositionStore()
		risk = NewRisk(store, settingsStore, publisher)

		baseTime := time.Now().UTC()
		for i := 0; i < 3; i++ {
			p := &Position{
				ID:          fmt.Sprintf("loss-%d", i),
				UserID:      userID,
				Status:      PositionStatusClosed,
				RealizedPnL: -100.0,
				UpdatedAt:   baseTime.Add(time.Duration(i) * time.Millisecond),
			}
			require.NoError(t, store.Save(ctx, userID, p))
		}

		halted, reason, err := risk.CheckKillSwitch(ctx, userID)
		assert.NoError(t, err)
		assert.True(t, halted)
		assert.Contains(t, reason, "Consecutive loss limit reached")
	})

	t.Run("Multi-tenant isolation for halts", func(t *testing.T) {
		store = NewMemPositionStore()
		risk = NewRisk(store, settingsStore, publisher)
		userA := "userA"
		userB := "userB"

		setA := NewDefaultSettings(userA)
		setA.DailyLossLimitPct = 1.0
		setA.MaxExposure = 10000.0
		require.NoError(t, settingsStore.SaveSettings(ctx, setA))

		pA := &Position{
			ID:          "pA",
			UserID:      userA,
			Status:      PositionStatusClosed,
			RealizedPnL: -500.0,
			UpdatedAt:   time.Now().UTC(),
		}
		require.NoError(t, store.Save(ctx, userA, pA))

		haltedA, _, err := risk.CheckKillSwitch(ctx, userA)
		assert.NoError(t, err)
		assert.True(t, haltedA)

		haltedB, _, err := risk.CheckKillSwitch(ctx, userB)
		assert.NoError(t, err)
		assert.False(t, haltedB)
	})

	t.Run("Do not trip on minor sub-dollar noise", func(t *testing.T) {
		store = NewMemPositionStore()
		risk = NewRisk(store, settingsStore, publisher)
		userSub := "userSubDollar"

		setSub := NewDefaultSettings(userSub)
		setSub.DailyLossLimitPct = 5.0
		setSub.MaxExposure = 100.0 // Daily limit = -5.00
		require.NoError(t, settingsStore.SaveSettings(ctx, setSub))

		// Realized PnL exactly at -5.00 (within subDollarLossEpsilon threshold)
		pSub := &Position{
			ID:          "pSub",
			UserID:      userSub,
			Status:      PositionStatusClosed,
			RealizedPnL: -5.00000001,
			UpdatedAt:   time.Now().UTC(),
		}
		require.NoError(t, store.Save(ctx, userSub, pSub))

		halted, _, err := risk.CheckKillSwitch(ctx, userSub)
		assert.NoError(t, err)
		assert.False(t, halted)
	})
}

func TestRisk_KillSwitchMethods(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}
	risk := NewRisk(store, settingsStore, publisher)

	assert.NotNil(t, risk.KillSwitch())
	assert.NotNil(t, risk.ShadowRecoveryEngine())

	conf, err := risk.RequiredConfidence(ctx, "u1", nil)
	assert.NoError(t, err)
	assert.Equal(t, 0.70, conf)

	s := &Settings{ConfidenceThreshold: 0.82}
	conf2, err2 := risk.RequiredConfidence(ctx, "u1", s)
	assert.NoError(t, err2)
	assert.Equal(t, 0.82, conf2)

	risk.Halt(ctx, "Manual halt test", "MANUAL")
	halted, reason := risk.IsHalted()
	assert.True(t, halted)
	assert.Equal(t, "Manual halt test", reason)

	risk.Resume(ctx)
	halted, _ = risk.IsHalted()
	assert.False(t, halted)
}

func TestRisk_Resume_ClearsUserStates(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}
	userID := "user-resume-test"

	risk := NewRisk(store, settingsStore, publisher)

	// User setting: Daily loss limit 3% of 100,000 = 3,000
	set := NewDefaultSettings(userID)
	set.MaxExposure = 100000.0
	set.DailyLossLimitPct = 3.0
	require.NoError(t, settingsStore.SaveSettings(ctx, set))

	// Trip circuit breaker with loss
	p1 := &Position{
		ID:          "p1",
		UserID:      userID,
		Status:      PositionStatusClosed,
		RealizedPnL: -5000.0,
		UpdatedAt:   time.Now().UTC(),
	}
	require.NoError(t, store.Save(ctx, userID, p1))

	// Check kill switch / trade check to trip circuit breaker and cache state
	canTrade, _, err := risk.CanTrade(ctx, userID, 10.0)
	assert.NoError(t, err)
	assert.False(t, canTrade)

	// Clear positions in store (e.g. simulated paper wallet reset or paper trade clear)
	store = NewMemPositionStore()
	risk.positionStore = store
	risk.circuitBreaker = NewCircuitBreaker(store, publisher)

	risk.Resume(ctx)

	// Check userStates cache is cleared and subsequent trading is allowed
	risk.mu.RLock()
	assert.Empty(t, risk.userStates)
	risk.mu.RUnlock()

	canTradeAfterResume, _, err := risk.CanTrade(ctx, userID, 10.0)
	assert.NoError(t, err)
	assert.True(t, canTradeAfterResume)
}

func TestCircuitBreaker_Check_ZeroValueSemantics(t *testing.T) {
	ctx := context.Background()
	userID := "user-cb-zero"

	// No positions: nothing trips, even with zero limits.
	cb := NewCircuitBreaker(NewMemPositionStore(), nil)
	tripped, _, haltType, err := cb.Check(ctx, userID, 0, 0, 0)
	require.NoError(t, err)
	assert.False(t, tripped)
	assert.Empty(t, haltType)

	// A loss trips when the daily limit is 0: zero means "any loss
	// trips", not "disabled".
	store := NewMemPositionStore()
	cb = NewCircuitBreaker(store, nil)
	require.NoError(t, store.Save(ctx, userID, &Position{
		ID: "p1", UserID: userID, Status: PositionStatusClosed,
		RealizedPnL: -1.0, UpdatedAt: time.Now().UTC(),
	}))
	tripped, _, haltType, err = cb.Check(ctx, userID, 10000, 0, 0)
	require.NoError(t, err)
	assert.True(t, tripped)
	assert.Equal(t, HaltTypeCircuitBreaker, haltType)

	// A sub-epsilon loss does not trip: $0.0001 of noise is ignored.
	store2 := NewMemPositionStore()
	cb2 := NewCircuitBreaker(store2, nil)
	require.NoError(t, store2.Save(ctx, userID, &Position{
		ID: "p1", UserID: userID, Status: PositionStatusClosed,
		RealizedPnL: -0.00005, UpdatedAt: time.Now().UTC(),
	}))
	tripped, _, _, err = cb2.Check(ctx, userID, 10000, 0, 0)
	require.NoError(t, err)
	assert.False(t, tripped)

	// A zero consecutive-loss limit disables that check: three losses
	// in a row do not trip it (daily limit 100% of 10000 is not
	// reached by -300 either).
	store3 := NewMemPositionStore()
	cb3 := NewCircuitBreaker(store3, nil)
	for i := 0; i < 3; i++ {
		require.NoError(t, store3.Save(ctx, userID, &Position{
			ID: fmt.Sprintf("p%d", i), UserID: userID, Status: PositionStatusClosed,
			RealizedPnL: -100.0, UpdatedAt: time.Now().UTC(),
		}))
	}
	tripped, _, _, err = cb3.Check(ctx, userID, 10000, 1.0, 0)
	require.NoError(t, err)
	assert.False(t, tripped)
}

func TestCircuitBreaker_ConsecutiveLossAndBoundaries(t *testing.T) {
	ctx := context.Background()
	baseTime := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)

	newMockBreaker := func(userID string, positions []*Position, storeErr error) (*CircuitBreaker, *MockStore) {
		store := new(MockStore)
		store.On("ListPositionsClosedSince", mock.Anything, userID, mock.Anything).Return(positions, storeErr)
		return NewCircuitBreaker(store, nil), store
	}

	t.Run("consecutiveLossLimit of 1 trips on a single loss", func(t *testing.T) {
		cb, store := newMockBreaker("u1", []*Position{
			{ID: "loss1", UserID: "u1", Status: PositionStatusClosed, RealizedPnL: -1.0, UpdatedAt: baseTime},
		}, nil)

		tripped, reason, haltType, err := cb.Check(ctx, "u1", 10000, 1.0, 1)
		require.NoError(t, err)
		assert.True(t, tripped)
		assert.Contains(t, reason, "Consecutive loss limit reached")
		assert.Equal(t, HaltTypeCircuitBreaker, haltType)
		store.AssertExpectations(t)
	})

	t.Run("win after earlier losses resets consecutive loss streak", func(t *testing.T) {
		// Oldest-first, the reverse of the newest-first order the breaker needs.
		cb, store := newMockBreaker("u2", []*Position{
			{ID: "l1", UserID: "u2", Status: PositionStatusClosed, RealizedPnL: -10.0, UpdatedAt: baseTime.Add(1 * time.Minute)},
			{ID: "l2", UserID: "u2", Status: PositionStatusClosed, RealizedPnL: -10.0, UpdatedAt: baseTime.Add(2 * time.Minute)},
			{ID: "w1", UserID: "u2", Status: PositionStatusClosed, RealizedPnL: 5.0, UpdatedAt: baseTime.Add(3 * time.Minute)},
			{ID: "l3", UserID: "u2", Status: PositionStatusClosed, RealizedPnL: -10.0, UpdatedAt: baseTime.Add(4 * time.Minute)},
		}, nil)

		tripped, reason, haltType, err := cb.Check(ctx, "u2", 10000, 1.0, 2)
		require.NoError(t, err)
		assert.False(t, tripped)
		assert.Empty(t, reason)
		assert.Empty(t, haltType)
		store.AssertExpectations(t)
	})

	t.Run("sub-dollar epsilon boundaries are ignored for daily and consecutive checks", func(t *testing.T) {
		// Exact -0.0001 must not trip daily limit=0 or count as a consecutive loss.
		cb, store := newMockBreaker("u3", []*Position{
			{ID: "eps-loss", UserID: "u3", Status: PositionStatusClosed, RealizedPnL: -1e-4, UpdatedAt: baseTime},
		}, nil)

		tripped, _, _, err := cb.Check(ctx, "u3", 10000, 0, 1)
		require.NoError(t, err)
		assert.False(t, tripped)
		store.AssertExpectations(t)

		// Exact +0.0001 win does not reset an existing consecutive loss streak.
		cb2, store2 := newMockBreaker("u3b", []*Position{
			{ID: "l1", UserID: "u3b", Status: PositionStatusClosed, RealizedPnL: -5.0, UpdatedAt: baseTime.Add(1 * time.Minute)},
			{ID: "eps-win", UserID: "u3b", Status: PositionStatusClosed, RealizedPnL: 1e-4, UpdatedAt: baseTime.Add(2 * time.Minute)},
			{ID: "l2", UserID: "u3b", Status: PositionStatusClosed, RealizedPnL: -5.0, UpdatedAt: baseTime.Add(3 * time.Minute)},
		}, nil)

		tripped, reason, haltType, err := cb2.Check(ctx, "u3b", 10000, 1.0, 2)
		require.NoError(t, err)
		assert.True(t, tripped)
		assert.Contains(t, reason, "Consecutive loss limit reached")
		assert.Equal(t, HaltTypeCircuitBreaker, haltType)
		store2.AssertExpectations(t)
	})

	t.Run("store error returns tripped false and wraps error", func(t *testing.T) {
		storeErr := errors.New("store unavailable")
		cb, store := newMockBreaker("u4", nil, storeErr)

		tripped, reason, haltType, err := cb.Check(ctx, "u4", 10000, 0.05, 2)
		require.ErrorIs(t, err, storeErr)
		assert.False(t, tripped)
		assert.Empty(t, reason)
		assert.Empty(t, haltType)
		store.AssertExpectations(t)
	})
}

func TestRisk_ResetUserState(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}
	userID := "user-reset-test"

	risk := NewRisk(store, settingsStore, publisher)

	// Call ResetUserState with empty userID - should do nothing and not crash
	risk.ResetUserState("")

	set := NewDefaultSettings(userID)
	set.MaxExposure = 100000.0
	set.DailyLossLimitPct = 3.0
	require.NoError(t, settingsStore.SaveSettings(ctx, set))

	p1 := &Position{
		ID:          "p1",
		UserID:      userID,
		Status:      PositionStatusClosed,
		RealizedPnL: -5000.0,
		UpdatedAt:   time.Now().UTC(),
	}
	require.NoError(t, store.Save(ctx, userID, p1))

	canTrade, _, err := risk.CanTrade(ctx, userID, 10.0)
	assert.NoError(t, err)
	assert.False(t, canTrade)

	// Verify state is cached in userStates
	risk.mu.RLock()
	_, exists := risk.userStates[userID]
	risk.mu.RUnlock()
	assert.True(t, exists)

	store = NewMemPositionStore()
	risk.positionStore = store
	risk.circuitBreaker = NewCircuitBreaker(store, publisher)

	// Before ResetUserState, CanTrade would still return false from cached user state (for 1s window)
	canTradeCached, _, err := risk.CanTrade(ctx, userID, 10.0)
	assert.NoError(t, err)
	assert.False(t, canTradeCached)

	risk.ResetUserState(userID)

	// Verify user state was deleted from cache
	risk.mu.RLock()
	_, existsAfter := risk.userStates[userID]
	risk.mu.RUnlock()
	assert.False(t, existsAfter)

	// Forces a fresh calculation against position store, which is now clean -> trade allowed
	canTradeFresh, _, err := risk.CanTrade(ctx, userID, 10.0)
	assert.NoError(t, err)
	assert.True(t, canTradeFresh)
}

func TestRisk_PositionAndSyncMethods(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}
	risk := NewRisk(store, settingsStore, publisher)
	userID := "userPos"

	p := &Position{
		ID:       "p1",
		UserID:   userID,
		Exchange: "binance",
		Symbol:   "BTC/USDT",
		Status:   PositionStatusOpen,
	}
	require.NoError(t, store.Save(ctx, userID, p))

	has, err := risk.HasPosition(ctx, "binance", "BTC/USDT")
	assert.NoError(t, err)
	assert.True(t, has)

	hasNo, err := risk.HasPosition(ctx, "binance", "ETH/USDT")
	assert.NoError(t, err)
	assert.False(t, hasNo)

	openPositions, err := risk.OpenPositions(ctx, "binance", "BTC/USDT")
	assert.NoError(t, err)
	assert.Len(t, openPositions, 1)

	err = risk.Sync(ctx, userID)
	assert.NoError(t, err)

	err = risk.ClosePosition(ctx, userID, "p1", 50000.0, "take_profit")
	assert.NoError(t, err)

	mult := risk.SizeMultiplier(userID)
	assert.Equal(t, 1.0, mult)
}

func TestRisk_HotReload(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}
	userID := "user-reload"

	risk := NewRisk(store, settingsStore, publisher)

	t.Run("Immediate enforcement of updated MaxOpenPositions", func(t *testing.T) {
		set := NewDefaultSettings(userID)
		set.MaxOpenPositions = 5
		// We don't even need to save to settingsStore if we use HandleSettingsUpdate
		risk.HandleSettingsUpdate(ctx, set)

		for i := 0; i < 3; i++ {
			p := &Position{
				ID:     fmt.Sprintf("pos-%d", i),
				UserID: userID,
				Status: PositionStatusOpen,
			}
			require.NoError(t, store.Save(ctx, userID, p))
		}

		canTrade, _, err := risk.CanTrade(ctx, userID, 10.0)
		assert.NoError(t, err)
		assert.True(t, canTrade)

		set2 := NewDefaultSettings(userID)
		set2.MaxOpenPositions = 2
		risk.HandleSettingsUpdate(ctx, set2)

		canTrade2, reason, err := risk.CanTrade(ctx, userID, 10.0)
		assert.NoError(t, err)
		assert.False(t, canTrade2)
		assert.Contains(t, reason, "Maximum number of open positions (2) reached")
	})

	t.Run("Immediate enforcement of updated RiskLimitPct", func(t *testing.T) {
		// Use fresh userID to avoid interference from previous subtest positions
		userID := "user-reload-2"
		// 1. Initial limit 10% of 10,000 = 1000
		set := NewDefaultSettings(userID)
		set.RiskLimitPct = 10.0
		set.MaxExposure = 10000.0
		risk.HandleSettingsUpdate(ctx, set)

		canTrade, _, err := risk.CanTrade(ctx, userID, 500.0)
		assert.NoError(t, err)
		assert.True(t, canTrade)

		set2 := NewDefaultSettings(userID)
		set2.RiskLimitPct = 1.0
		set2.MaxExposure = 10000.0
		risk.HandleSettingsUpdate(ctx, set2)

		canTrade2, reason, err := risk.CanTrade(ctx, userID, 500.0)
		assert.NoError(t, err)
		assert.False(t, canTrade2)
		assert.Contains(t, reason, "exceeds maximum allowed")
	})
}

func TestRisk_CanTradeSetup(t *testing.T) {
	ctx := context.Background()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}

	t.Run("Validation errors", func(t *testing.T) {
		store := NewMemPositionStore()
		risk := NewRisk(store, settingsStore, publisher)

		allowed, reason, err := risk.CanTradeSetup(ctx, nil, 100.0)
		assert.False(t, allowed)
		assert.Equal(t, "setup is nil", reason)
		assert.ErrorIs(t, err, ErrNilSetup)

		allowed, reason, err = risk.CanTradeSetup(ctx, &Setup{Symbol: "BTCUSDT"}, 100.0)
		assert.False(t, allowed)
		assert.Equal(t, "user ID cannot be empty", reason)
		assert.ErrorIs(t, err, ErrUserIDEmpty)

		allowed, reason, err = risk.CanTradeSetup(ctx, &Setup{UserID: "u1"}, 100.0)
		assert.False(t, allowed)
		assert.Equal(t, "symbol cannot be empty", reason)
		assert.ErrorIs(t, err, ErrSymbolEmpty)
	})

	t.Run("Rejects setup when RiskReward is below MinRiskRewardRatio", func(t *testing.T) {
		store := NewMemPositionStore()
		risk := NewRisk(store, settingsStore, publisher)
		userID := "user-rr-limit"

		set := NewDefaultSettings(userID)
		set.MinRiskRewardRatio = 2.0
		require.NoError(t, settingsStore.SaveSettings(ctx, set))

		setupLowRR := &Setup{
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Direction:  DirectionLong,
			RiskReward: 1.5,
		}

		allowed, reason, err := risk.CanTradeSetup(ctx, setupLowRR, 100.0)
		assert.NoError(t, err)
		assert.False(t, allowed)
		assert.Contains(t, reason, "risk/reward ratio 1.50 is below minimum requirement 2.00")
	})

	t.Run("Rejects setup when OFIGuardEnabled and OFI opposes direction", func(t *testing.T) {
		store := NewMemPositionStore()
		risk := NewRisk(store, settingsStore, publisher)
		userID := "user-ofi-guard"

		set := NewDefaultSettings(userID)
		set.OFIGuardEnabled = true
		require.NoError(t, settingsStore.SaveSettings(ctx, set))

		setupOpposingOFI := &Setup{
			UserID:    userID,
			Symbol:    "BTCUSDT",
			Direction: DirectionLong,
			Context:   SetupContext{OFI: -2.0},
		}

		allowed, reason, err := risk.CanTradeSetup(ctx, setupOpposingOFI, 100.0)
		assert.NoError(t, err)
		assert.False(t, allowed)
		assert.Contains(t, reason, "OFI guard active")
	})

	t.Run("Rejects second position when MaxPositionsPerSymbol == 1", func(t *testing.T) {
		store := NewMemPositionStore()
		risk := NewRisk(store, settingsStore, publisher)
		userID := "user-sym-limit"

		set := NewDefaultSettings(userID)
		set.MaxPositionsPerSymbol = 1
		set.PyramidingAllowed = false
		set.MaxOpenPositions = 5
		require.NoError(t, settingsStore.SaveSettings(ctx, set))

		pos := &Position{
			ID:            "p-btc-1",
			UserID:        userID,
			Symbol:        "BTCUSDT",
			Side:          PositionSideLong,
			Status:        PositionStatusOpen,
			EntryPrice:    50000.0,
			Notional:      1000.0,
			UnrealizedPnL: 50.0,
		}
		require.NoError(t, store.Save(ctx, userID, pos))

		setup := &Setup{
			UserID:    userID,
			Symbol:    "BTCUSDT",
			Direction: DirectionLong,
			EntryZone: [2]float64{51000.0, 51000.0},
		}

		allowed, reason, err := risk.CanTradeSetup(ctx, setup, 500.0)
		assert.NoError(t, err)
		assert.False(t, allowed)
		assert.Contains(t, reason, "maximum open positions for symbol BTCUSDT (1) reached")
	})

	t.Run("Rejects opposing position on same symbol", func(t *testing.T) {
		store := NewMemPositionStore()
		risk := NewRisk(store, settingsStore, publisher)
		userID := "user-opposing"

		set := NewDefaultSettings(userID)
		set.MaxPositionsPerSymbol = 2
		set.PyramidingAllowed = true
		require.NoError(t, settingsStore.SaveSettings(ctx, set))

		pos := &Position{
			ID:            "p-btc-long",
			UserID:        userID,
			Symbol:        "BTCUSDT",
			Side:          PositionSideLong,
			Status:        PositionStatusOpen,
			EntryPrice:    50000.0,
			Notional:      1000.0,
			UnrealizedPnL: 100.0,
		}
		require.NoError(t, store.Save(ctx, userID, pos))

		setupShort := &Setup{
			UserID:    userID,
			Symbol:    "BTCUSDT",
			Direction: DirectionShort,
			EntryZone: [2]float64{52000.0, 52000.0},
		}

		allowed, reason, err := risk.CanTradeSetup(ctx, setupShort, 500.0)
		assert.NoError(t, err)
		assert.False(t, allowed)
		assert.Contains(t, reason, "opposing position (LONG) already exists for BTCUSDT in One-Way mode")
	})

	t.Run("Scale-in governance checks", func(t *testing.T) {
		userID := "user-scale-in"

		set := NewDefaultSettings(userID)
		set.MaxPositionsPerSymbol = 1
		set.PyramidingAllowed = true
		set.PyramidingMinRMultiple = 0.5
		set.MaxOpenPositions = 5
		require.NoError(t, settingsStore.SaveSettings(ctx, set))

		t.Run("Rejects scale-in when position not in profit", func(t *testing.T) {
			store := NewMemPositionStore()
			risk := NewRisk(store, settingsStore, publisher)

			posLoss := &Position{
				ID:            "p-btc-loss",
				UserID:        userID,
				Symbol:        "BTCUSDT",
				Side:          PositionSideLong,
				Status:        PositionStatusOpen,
				EntryPrice:    50000.0,
				Notional:      1000.0,
				UnrealizedPnL: -10.0, // Not de-risked
			}
			require.NoError(t, store.Save(ctx, userID, posLoss))

			setup := &Setup{
				UserID:    userID,
				Symbol:    "BTCUSDT",
				Direction: DirectionLong,
				EntryZone: [2]float64{51000.0, 51000.0},
			}

			allowed, reason, err := risk.CanTradeSetup(ctx, setup, 500.0)
			assert.NoError(t, err)
			assert.False(t, allowed)
			assert.Contains(t, reason, "scale-in rejected: existing position p-btc-loss is not de-risked")
		})

		t.Run("Rejects scale-in when entry price too close (< 0.5%)", func(t *testing.T) {
			store := NewMemPositionStore()
			risk := NewRisk(store, settingsStore, publisher)

			posProfit := &Position{
				ID:            "p-btc-profit",
				UserID:        userID,
				Symbol:        "BTCUSDT",
				Side:          PositionSideLong,
				Status:        PositionStatusOpen,
				EntryPrice:    50000.0,
				Notional:      1000.0,
				UnrealizedPnL: 50.0,
			}
			require.NoError(t, store.Save(ctx, userID, posProfit))

			// Entry price 50100 is 0.2% away from 50000 (< 0.5%)
			setupClose := &Setup{
				UserID:    userID,
				Symbol:    "BTCUSDT",
				Direction: DirectionLong,
				EntryZone: [2]float64{50100.0, 50100.0},
			}

			allowed, reason, err := risk.CanTradeSetup(ctx, setupClose, 500.0)
			assert.NoError(t, err)
			assert.False(t, allowed)
			assert.Contains(t, reason, "too close to existing entry")
		})

		t.Run("Authorizes scale-in when de-risked and price separated", func(t *testing.T) {
			store := NewMemPositionStore()
			risk := NewRisk(store, settingsStore, publisher)

			posProfit := &Position{
				ID:            "p-btc-profit",
				UserID:        userID,
				Symbol:        "BTCUSDT",
				Side:          PositionSideLong,
				Status:        PositionStatusOpen,
				EntryPrice:    50000.0,
				Notional:      1000.0,
				UnrealizedPnL: 50.0,
			}
			require.NoError(t, store.Save(ctx, userID, posProfit))

			// Entry price 51000 is 2% away from 50000 (>= 0.5%)
			setupFar := &Setup{
				UserID:    userID,
				Symbol:    "BTCUSDT",
				Direction: DirectionLong,
				EntryZone: [2]float64{51000.0, 51000.0},
			}

			allowed, reason, err := risk.CanTradeSetup(ctx, setupFar, 500.0)
			assert.NoError(t, err)
			assert.True(t, allowed)
			assert.Empty(t, reason)
		})
	})

	t.Run("Enforces symbol heat notional limit", func(t *testing.T) {
		store := NewMemPositionStore()
		risk := NewRisk(store, settingsStore, publisher)
		userID := "user-heat"

		set := NewDefaultSettings(userID)
		set.MaxExposure = 10000.0
		set.MaxSymbolExposurePct = 25.0 // Max symbol notional = 2500
		set.MaxOpenPositions = 5
		set.MaxPositionsPerSymbol = 5
		set.PyramidingAllowed = true
		require.NoError(t, settingsStore.SaveSettings(ctx, set))

		// Current open notional on BTCUSDT = 2000
		pos := &Position{
			ID:            "p-heat-1",
			UserID:        userID,
			Symbol:        "BTCUSDT",
			Side:          PositionSideLong,
			Status:        PositionStatusOpen,
			EntryPrice:    50000.0,
			Notional:      2000.0,
			UnrealizedPnL: 100.0,
		}
		require.NoError(t, store.Save(ctx, userID, pos))

		setup := &Setup{
			UserID:    userID,
			Symbol:    "BTCUSDT",
			Direction: DirectionLong,
			EntryZone: [2]float64{51000.0, 51000.0},
		}

		// Size 400 is allowed (2000 + 400 = 2400 <= 2500)
		allowed, _, err := risk.CanTradeSetup(ctx, setup, 400.0)
		assert.NoError(t, err)
		assert.True(t, allowed)

		// Size 600 is rejected (2000 + 600 = 2600 > 2500)
		allowed, reason, err := risk.CanTradeSetup(ctx, setup, 600.0)
		assert.NoError(t, err)
		assert.False(t, allowed)
		assert.Contains(t, reason, "exceeds symbol heat limit")
	})

	t.Run("Enforces portfolio directional cluster cap", func(t *testing.T) {
		store := NewMemPositionStore()
		risk := NewRisk(store, settingsStore, publisher)
		userID := "user-cluster"

		set := NewDefaultSettings(userID)
		set.MaxOpenPositions = 10
		set.MaxDirectionalClusterPct = 70.0
		require.NoError(t, settingsStore.SaveSettings(ctx, set))

		p1 := &Position{ID: "p1", UserID: userID, Symbol: "BTCUSDT", Side: PositionSideLong, Status: PositionStatusOpen, Notional: 100.0}
		p2 := &Position{ID: "p2", UserID: userID, Symbol: "ETHUSDT", Side: PositionSideLong, Status: PositionStatusOpen, Notional: 100.0}
		p3 := &Position{ID: "p3", UserID: userID, Symbol: "SOLUSDT", Side: PositionSideShort, Status: PositionStatusOpen, Notional: 100.0}
		require.NoError(t, store.Save(ctx, userID, p1))
		require.NoError(t, store.Save(ctx, userID, p2))
		require.NoError(t, store.Save(ctx, userID, p3))

		// Attempting another LONG setup: total positions becomes 4 (3 LONG, 1 SHORT).
		// Ratio LONG = 3/4 = 75% > 70% cluster cap -> REJECTED
		setupLong := &Setup{
			UserID:    userID,
			Symbol:    "ADAUSDT",
			Direction: DirectionLong,
			EntryZone: [2]float64{1.0, 1.0},
		}

		allowed, reason, err := risk.CanTradeSetup(ctx, setupLong, 100.0)
		assert.NoError(t, err)
		assert.False(t, allowed)
		assert.Contains(t, reason, "portfolio directional cluster cap reached (75% in LONG)")

		// Attempting SHORT setup: total positions becomes 4 (2 LONG, 2 SHORT).
		// Ratio SHORT = 2/4 = 50% <= 70% cluster cap -> ALLOWED
		setupShort := &Setup{
			UserID:    userID,
			Symbol:    "ADAUSDT",
			Direction: DirectionShort,
			EntryZone: [2]float64{1.0, 1.0},
		}

		allowedShort, _, err := risk.CanTradeSetup(ctx, setupShort, 100.0)
		assert.NoError(t, err)
		assert.True(t, allowedShort)
	})
}

func TestRisk_SizeFor_VolatilityScaled(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}
	risk := NewRisk(store, settingsStore, publisher)
	userID := "user-vol"

	sVol := NewDefaultSettings(userID)
	sVol.SizingRiskMultiplier = 0.35
	sVol.MaxExposure = 20000.0
	sVol.MaxSymbolExposurePct = 25.0
	sVol.DailyLossLimitPct = 10.0
	require.NoError(t, settingsStore.SaveSettings(ctx, sVol))

	t.Run("High conviction with low volatility caps at symbol exposure boundary", func(t *testing.T) {
		setup := &Setup{
			UserID:     userID,
			Confidence: 0.85,
			Context:    SetupContext{Sigma: 0.01},
		}

		// TargetSize = 20000 * clamp(0.85 / (0.35 * 0.0001), 0, 0.25) = 20000 * 0.25 = 5000.0
		size, err := risk.SizeFor(ctx, setup, 0.85)
		assert.NoError(t, err)
		assert.Equal(t, 5000.0, size)
	})

	t.Run("Low conviction scales size down smoothly", func(t *testing.T) {
		setup := &Setup{
			UserID:     userID,
			Confidence: 0.05,
			Context:    SetupContext{Sigma: 1.0},
		}

		// TargetSize = 20000 * (0.05 / (0.35 * 1.0)) = 2857.14
		size, err := risk.SizeFor(ctx, setup, 0.05)
		assert.NoError(t, err)
		assert.Equal(t, 2857.14, size)
	})

	t.Run("Continuous volatility sizing with default sizing multiplier", func(t *testing.T) {
		sLegacy := NewDefaultSettings("user-legacy")
		sLegacy.MaxExposure = 100000.0
		sLegacy.MaxSymbolExposurePct = 25.0
		require.NoError(t, settingsStore.SaveSettings(ctx, sLegacy))

		setup := &Setup{
			UserID:     "user-legacy",
			Confidence: 0.80,
			Context:    SetupContext{Sigma: 0.01},
		}

		size, err := risk.SizeFor(ctx, setup, 0.80)
		assert.NoError(t, err)
		assert.Equal(t, 25000.0, size)
	})
}

// TestRisk_SizeFor_ConvictionOverridesConfidence proves the conviction
// argument is the conviction used for the call: the same setup sizes
// differently for different convictions, the caller's setup is not
// modified, and an alpha composite in Analytics overrides the argument.
func TestRisk_SizeFor_ConvictionOverridesConfidence(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	settingsStore := &riskMockSettingsStore{settings: make(map[string]*Settings)}
	publisher := &mockPublisher{}
	risk := NewRisk(store, settingsStore, publisher)
	userID := "user-conv"

	sVol := NewDefaultSettings(userID)
	sVol.SizingRiskMultiplier = 0.35
	sVol.MaxExposure = 20000.0
	sVol.MaxSymbolExposurePct = 25.0
	sVol.DailyLossLimitPct = 10.0
	require.NoError(t, settingsStore.SaveSettings(ctx, sVol))

	setup := &Setup{
		UserID:     userID,
		Confidence: 0.05,
		Context:    SetupContext{Sigma: 1.0},
	}

	// Conviction 0.05 sizes from 0.05: 20000 * (0.05 / (0.35 * 1.0)) = 2857.14.
	size, err := risk.SizeFor(ctx, setup, 0.05)
	assert.NoError(t, err)
	assert.Equal(t, 2857.14, size)

	// Same setup, conviction 0.9: 20000 * min(0.9 / 0.35, 0.25) = 5000.0.
	size, err = risk.SizeFor(ctx, setup, 0.9)
	assert.NoError(t, err)
	assert.Equal(t, 5000.0, size)

	assert.Equal(t, 0.05, setup.Confidence)

	alphaSetup := &Setup{
		UserID:     userID,
		Confidence: 0.05,
		Context: SetupContext{
			Sigma:     1.0,
			Analytics: map[string]any{"alpha_composite": 0.05},
		},
	}
	size, err = risk.SizeFor(ctx, alphaSetup, 0.9)
	assert.NoError(t, err)
	assert.Equal(t, 2857.14, size)
}
