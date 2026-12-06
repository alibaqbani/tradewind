package execution

import (
	"context"
	"fmt"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"sync"
	"testing"
	"time"

	"github.com/alibaqbani/papertrade/types"
)

type enforcerMockSettingsStore struct {
	mock.Mock
}

func (m *enforcerMockSettingsStore) GetSettings(ctx context.Context, userID string) (*types.Settings, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*types.Settings), args.Error(1)
}

func (m *enforcerMockSettingsStore) SaveSettings(ctx context.Context, s *types.Settings) error {
	args := m.Called(ctx, s)

	return args.Error(0)
}

func (m *enforcerMockSettingsStore) ListAll(ctx context.Context) ([]*types.Settings, error) {
	args := m.Called(ctx)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*types.Settings), args.Error(1)
}

func (m *enforcerMockSettingsStore) GetSettingsBySymbol(ctx context.Context, exchange, symbol string) ([]*types.Settings, error) {
	args := m.Called(ctx, exchange, symbol)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*types.Settings), args.Error(1)
}

type enforcerMockFeeProvider struct {
	mock.Mock
}

func (m *enforcerMockFeeProvider) GetFeeRates(ctx context.Context, userID, exchange, symbol string) (types.FeeRates, error) {
	args := m.Called(ctx, userID, exchange, symbol)

	return args.Get(0).(types.FeeRates), args.Error(1)
}

// MockEnforcerPositionManager is a mock implementation of EnforcerPositionManager.
type MockEnforcerPositionManager struct {
	mock.Mock
}

func (m *MockEnforcerPositionManager) ListOpen(ctx context.Context, userID string) ([]*types.Position, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*types.Position), args.Error(1)
}

func (m *MockEnforcerPositionManager) ClosePosition(
	ctx context.Context,
	userID string,
	id string,
	price float64,
	reason string,
) (*types.Position, error) {
	args := m.Called(ctx, userID, id, price, reason)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*types.Position), args.Error(1)
}

func (m *MockEnforcerPositionManager) UpdateStopLoss(
	ctx context.Context,
	userID string,
	id string,
	newStop float64,
	reason string,
) (*types.Position, error) {
	args := m.Called(ctx, userID, id, newStop, reason)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*types.Position), args.Error(1)
}

func (m *MockEnforcerPositionManager) ClosePartialPosition(
	ctx context.Context,
	userID string,
	id string,
	price float64,
	closeQty float64,
	reason string,
) (*types.Position, error) {
	args := m.Called(ctx, userID, id, price, closeQty, reason)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*types.Position), args.Error(1)
}

// MockEnforcerBus is a mock implementation of EnforcerBus.
type MockEnforcerBus struct {
	mock.Mock
}

func (m *MockEnforcerBus) SubscribePositionEvents(
	ctx context.Context,
	handler func(context.Context, *types.PositionEvent),
) (func(), error) {
	args := m.Called(ctx, handler)

	var fn func()
	if args.Get(0) != nil {
		fn = args.Get(0).(func())
	}

	return fn, args.Error(1)
}

func TestRiskEnforcer_ZeroPrice_NoLiquidation(t *testing.T) {
	pm := new(MockEnforcerPositionManager)
	bus := new(MockEnforcerBus)
	enforcer := NewRiskEnforcer(pm, bus)

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()

	pos := &types.Position{
		ID:         "test-pos",
		Symbol:     "BTCUSDT",
		Side:       types.PositionSideLong,
		Status:     types.PositionStatusOpen,
		StopLoss:   50000.0,
		TakeProfit: 70000.0,
		EntryPrice: 60000.0,
	}

	// We don't expect ClosePosition to be called for a zero price.
	// In the buggy version, it WILL be called.

	// Test OnPriceUpdate with zero price
	enforcer.OnPriceUpdate(ctx, pos, 0.0)

	// Check if any liquidations were triggered (triggerLiquidation starts a goroutine)
	// We wait a bit to be sure.
	time.Sleep(100 * time.Millisecond)

	pm.AssertNotCalled(t, "ClosePosition", mock.Anything, mock.Anything, "test-pos", mock.Anything, mock.Anything)
}

func TestRiskEnforcer_HandlePositionEvent(t *testing.T) {
	pm := new(MockEnforcerPositionManager)
	bus := new(MockEnforcerBus)
	enforcer := NewRiskEnforcer(pm, bus)

	p1 := &types.Position{ID: "pos1", UserID: "userA", Status: types.PositionStatusOpen}

	// Open position event
	enforcer.handlePositionEvent(context.Background(), &types.PositionEvent{
		Type: types.EventTypeOpened,
		Pos:  p1,
	})

	// Check cache
	key := "userA:pos1"
	val, ok := enforcer.cache.Load(key)
	assert.True(t, ok)
	assert.Equal(t, p1, val.(*types.Position))

	// Update position event
	p1.StopLoss = 55000
	enforcer.handlePositionEvent(context.Background(), &types.PositionEvent{
		Type: types.EventTypeUpdated,
		Pos:  p1,
	})
	val, ok = enforcer.cache.Load(key)
	assert.True(t, ok)
	assert.Equal(t, 55000.0, val.(*types.Position).StopLoss)

	// Update with non-open status should delete
	p1.Status = types.PositionStatusClosed
	enforcer.handlePositionEvent(context.Background(), &types.PositionEvent{
		Type: types.EventTypeUpdated,
		Pos:  p1,
	})
	_, ok = enforcer.cache.Load(key)
	assert.False(t, ok)

	// Open again
	p1.Status = types.PositionStatusOpen
	enforcer.handlePositionEvent(context.Background(), &types.PositionEvent{
		Type: types.EventTypeOpened,
		Pos:  p1,
	})

	// Close position event
	enforcer.handlePositionEvent(context.Background(), &types.PositionEvent{
		Type: types.EventTypeClosed,
		Pos:  p1,
	})

	_, ok = enforcer.cache.Load(key)
	assert.False(t, ok)

	// Test nil event
	enforcer.handlePositionEvent(context.Background(), &types.PositionEvent{Pos: nil})
}

func TestRiskEnforcer_Lifecycle(t *testing.T) {
	pm := new(MockEnforcerPositionManager)
	bus := new(MockEnforcerBus)
	enforcer := NewRiskEnforcer(pm, bus)

	ctx, cancel := context.WithCancel(context.Background())

	t.Run("Start and Stop", func(t *testing.T) {
		pm.On("ListOpen", mock.Anything, "").Return([]*types.Position{{ID: "p1", UserID: "u1"}}, nil).Once()
		bus.On("SubscribePositionEvents", mock.Anything, mock.Anything).Return(func() {}, nil).Once()

		go func() {
			time.Sleep(100 * time.Millisecond)
			cancel()
		}()

		err := enforcer.Start(ctx)
		assert.ErrorIs(t, err, context.Canceled)

		val, ok := enforcer.cache.Load("u1:p1")
		assert.True(t, ok)
		assert.Equal(t, "p1", val.(*types.Position).ID)
	})

	t.Run("OnPriceUpdate StopLoss Liquidation", func(t *testing.T) {
		pLong := &types.Position{
			ID:         "long-1",
			UserID:     "u1",
			Symbol:     "BTCUSDT",
			Side:       types.PositionSideLong,
			EntryPrice: 60000.0,
			StopLoss:   50000.0,
		}

		pm.On("ClosePosition", mock.Anything, "u1", "long-1", 49000.0, "STOP_LOSS").Return(nil, nil).Once()

		enforcer.OnPriceUpdate(context.Background(), pLong, 49000.0)

		// Wait for goroutine
		time.Sleep(100 * time.Millisecond)
		pm.AssertExpectations(t)

		price, ok := enforcer.getPrice("BTCUSDT")
		assert.True(t, ok)
		assert.Equal(t, 49000.0, price)
	})

	t.Run("OnPriceUpdate TakeProfit Liquidation", func(t *testing.T) {
		pLongTP := &types.Position{
			ID:         "long-tp",
			UserID:     "u1",
			Symbol:     "BTCUSDT",
			Side:       types.PositionSideLong,
			EntryPrice: 60000.0,
			TakeProfit: 70000.0,
		}

		pm.On("ClosePosition", mock.Anything, "u1", "long-tp", 71000.0, "TAKE_PROFIT").Return(nil, nil).Once()

		enforcer.OnPriceUpdate(context.Background(), pLongTP, 71000.0)

		// Wait for goroutine
		time.Sleep(100 * time.Millisecond)
		pm.AssertExpectations(t)
	})

	t.Run("CheckPositions Liquidation", func(t *testing.T) {
		pShort := &types.Position{
			ID:         "short-1",
			UserID:     "u2",
			Symbol:     "ETHUSDT",
			Side:       types.PositionSideShort,
			EntryPrice: 2500.0,
			StopLoss:   3000.0,
		}
		enforcer.cache.Store("u2:short-1", pShort)
		enforcer.updatePrice("ETHUSDT", 3100.0)

		pm.On("ClosePosition", mock.Anything, "u2", "short-1", 3100.0, "STOP_LOSS").Return(nil, nil).Once()

		enforcer.checkPositions(context.Background())

		// Wait for goroutine
		time.Sleep(100 * time.Millisecond)
		pm.AssertExpectations(t)
	})
}

func TestRiskEnforcer_Errors(t *testing.T) {
	pm := new(MockEnforcerPositionManager)
	bus := new(MockEnforcerBus)
	enforcer := NewRiskEnforcer(pm, bus)
	ctx := context.Background()

	t.Run("ListOpen Error", func(t *testing.T) {
		pm.On("ListOpen", mock.Anything, "").Return([]*types.Position(nil), fmt.Errorf("db error")).Once()
		bus.On("SubscribePositionEvents", mock.Anything, mock.Anything).Return(func() {}, nil).Once()

		ctxT, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		_ = enforcer.Start(ctxT)
	})

	t.Run("Subscribe Error", func(t *testing.T) {
		pm.On("ListOpen", mock.Anything, "").Return([]*types.Position{}, nil).Once()
		bus.On("SubscribePositionEvents", mock.Anything, mock.Anything).Return(nil, fmt.Errorf("bus error")).Once()

		ctxT, cancel := context.WithTimeout(ctx, 50*time.Millisecond)
		defer cancel()
		_ = enforcer.Start(ctxT)
	})

	t.Run("ClosePosition Error", func(t *testing.T) {
		p := &types.Position{ID: "p-err", UserID: "u1", Symbol: "BTC", Side: types.PositionSideLong, EntryPrice: 120.0, StopLoss: 100}
		pm.On("ClosePosition", mock.Anything, "u1", "p-err", 90.0, "STOP_LOSS").Return(nil, fmt.Errorf("close error")).Once()

		enforcer.triggerLiquidation(ctx, p, 90.0, "STOP_LOSS")
		time.Sleep(100 * time.Millisecond)
		pm.AssertExpectations(t)
	})
}

func TestRiskEnforcer_EvaluateLiquidation(t *testing.T) {
	enforcer := NewRiskEnforcer(nil, nil)
	ctx := context.Background()

	tests := []struct {
		name           string
		pos            *types.Position
		price          float64
		expectedResult bool
		expectedReason string
	}{
		{"Long SL", &types.Position{ID: "p1", Side: types.PositionSideLong, EntryPrice: 150, StopLoss: 100}, 99, true, "STOP_LOSS"},
		{"Long SL BE", &types.Position{ID: "p2", Side: types.PositionSideLong, EntryPrice: 150, StopLoss: 100, IsBreakevenProtected: true}, 99, true, "STOP_LOSS_BREAKEVEN"},
		{"Long TP", &types.Position{ID: "p3", Side: types.PositionSideLong, EntryPrice: 150, TakeProfit: 200}, 201, true, "TAKE_PROFIT"},
		{"Short SL", &types.Position{ID: "p4", Side: types.PositionSideShort, EntryPrice: 150, StopLoss: 200}, 201, true, "STOP_LOSS"},
		{"Short SL BE", &types.Position{ID: "p5", Side: types.PositionSideShort, EntryPrice: 150, StopLoss: 200, IsBreakevenProtected: true}, 201, true, "STOP_LOSS_BREAKEVEN"},
		{"Short TP", &types.Position{ID: "p6", Side: types.PositionSideShort, EntryPrice: 150, TakeProfit: 100}, 99, true, "TAKE_PROFIT"},
		{"No SL/TP", &types.Position{ID: "p7", Side: types.PositionSideLong, EntryPrice: 150}, 150, false, ""},
		{"Zero price", &types.Position{ID: "p8", Side: types.PositionSideLong, EntryPrice: 150, StopLoss: 100}, 0, false, ""},
		{"Inverted Long TP", &types.Position{ID: "p9", Side: types.PositionSideLong, EntryPrice: 150, TakeProfit: 120}, 120, false, ""},
		{"Inverted Short TP", &types.Position{ID: "p10", Side: types.PositionSideShort, EntryPrice: 150, TakeProfit: 180}, 180, false, ""},
		{"Inverted Long SL", &types.Position{ID: "p11", Side: types.PositionSideLong, EntryPrice: 150, StopLoss: 180}, 170, false, ""},
		{"Inverted Short SL", &types.Position{ID: "p12", Side: types.PositionSideShort, EntryPrice: 150, StopLoss: 120}, 130, false, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			shouldLiq, reason := enforcer.evaluateLiquidation(ctx, tt.pos, tt.price)
			assert.Equal(t, tt.expectedResult, shouldLiq)
			assert.Equal(t, tt.expectedReason, reason)
		})
	}

	t.Run("Trailing Stop Loss Reason", func(t *testing.T) {
		pTrailing := &types.Position{ID: "pos-trail", Side: types.PositionSideLong, EntryPrice: 150.0, StopLoss: 100.0}
		enforcer.markTrailingStopActive("pos-trail")
		shouldLiq, reason := enforcer.evaluateLiquidation(ctx, pTrailing, 99.0)
		assert.True(t, shouldLiq)
		assert.Equal(t, "TRAILING_STOP_LOSS", reason)
	})
}

func TestRiskEnforcer_AutoBreakevenRatcheting_Long(t *testing.T) {
	pm := new(MockEnforcerPositionManager)
	bus := new(MockEnforcerBus)
	enforcer := NewRiskEnforcer(pm, bus)
	ctx := context.Background()

	pos := &types.Position{
		ID:                   "be-long-1",
		UserID:               "user-be",
		Symbol:               "BTCUSDT",
		Side:                 types.PositionSideLong,
		Status:               types.PositionStatusOpen,
		Quantity:             1.0,
		EntryPrice:           100.0,
		StopLoss:             95.0,
		IsBreakevenProtected: false,
	}

	// At entry: 100.0 -> PnLPct = 0%
	enforcer.OnPriceUpdate(ctx, pos, 100.0)
	assert.False(t, pos.IsBreakevenProtected)

	// Price rises to 100.8 (+0.80% < 1.20% default trigger) -> should NOT trigger breakeven
	enforcer.OnPriceUpdate(ctx, pos, 100.8)
	assert.False(t, pos.IsBreakevenProtected)
	assert.Equal(t, 95.0, pos.StopLoss)
	pm.AssertNotCalled(t, "UpdateStopLoss", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)

	// Price rises to 101.3 (+1.30% >= 1.20% default trigger) -> SHOULD trigger breakeven
	// Friction = maker(0.0002) + taker(0.0005) + slippage(0.001) = 0.0017
	// beStop = 100.0 * (1.0 + 0.0017) = 100.17
	pm.On("UpdateStopLoss", mock.Anything, "user-be", "be-long-1", 100.17, "BREAKEVEN").Return(nil, nil).Once()

	enforcer.OnPriceUpdate(ctx, pos, 101.3)

	pm.AssertExpectations(t)
	assert.True(t, pos.IsBreakevenProtected)
	assert.Equal(t, 100.17, pos.StopLoss)

	// Further tick at higher price should not trigger UpdateStopLoss again for breakeven
	enforcer.OnPriceUpdate(ctx, pos, 102.0)
}

func TestRiskEnforcer_AutoBreakevenRatcheting_Short(t *testing.T) {
	pm := new(MockEnforcerPositionManager)
	bus := new(MockEnforcerBus)
	enforcer := NewRiskEnforcer(pm, bus)
	ctx := context.Background()

	pos := &types.Position{
		ID:                   "be-short-1",
		UserID:               "user-be",
		Symbol:               "BTCUSDT",
		Side:                 types.PositionSideShort,
		Status:               types.PositionStatusOpen,
		Quantity:             1.0,
		EntryPrice:           100.0,
		StopLoss:             105.0,
		IsBreakevenProtected: false,
	}

	// Price drops to 99.1 (+0.90% profit < 1.20% default trigger) -> should NOT trigger breakeven
	enforcer.OnPriceUpdate(ctx, pos, 99.1)
	assert.False(t, pos.IsBreakevenProtected)
	assert.Equal(t, 105.0, pos.StopLoss)
	pm.AssertNotCalled(t, "UpdateStopLoss", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything)

	// Price drops to 98.6 (+1.40% profit >= 1.20% default trigger) -> SHOULD trigger breakeven
	// Friction = 0.0017 -> beStop = 100.0 * (1.0 - 0.0017) = 99.83
	pm.On("UpdateStopLoss", mock.Anything, "user-be", "be-short-1", 99.83, "BREAKEVEN").Return(nil, nil).Once()

	enforcer.OnPriceUpdate(ctx, pos, 98.6)

	pm.AssertExpectations(t)
	assert.True(t, pos.IsBreakevenProtected)
	assert.Equal(t, 99.83, pos.StopLoss)
}

func TestRiskEnforcer_AutoBreakevenRatcheting_UserSettingsOverride(t *testing.T) {
	pm := new(MockEnforcerPositionManager)
	bus := new(MockEnforcerBus)
	mockSettings := new(enforcerMockSettingsStore)
	enforcer := NewRiskEnforcer(pm, bus)
	enforcer.SetSettingsStore(mockSettings)
	ctx := context.Background()

	pos := &types.Position{
		ID:                   "be-override-1",
		UserID:               "user-override",
		Symbol:               "BTCUSDT",
		Side:                 types.PositionSideLong,
		Status:               types.PositionStatusOpen,
		Quantity:             1.0,
		EntryPrice:           100.0,
		StopLoss:             95.0,
		IsBreakevenProtected: false,
	}

	// User setting overrides autoBETriggerPct to 0.0040 (0.40%)
	// The taker fee here is an explicit user-set value, not the default.
	userSet := &types.Settings{
		UserID:                  "user-override",
		AutoBreakevenEnabled:    true,
		AutoBreakevenTriggerPct: 0.0040,
		Slippage:                0.001,
		MakerFeeRate:            0.0002,
		TakerFeeRate:            0.0006,
	}

	mockSettings.On("GetSettings", mock.Anything, "user-override").Return(userSet, nil)

	// Price at 100.3 (+0.30% < 0.40% override) -> should NOT trigger breakeven
	enforcer.OnPriceUpdate(ctx, pos, 100.3)
	assert.False(t, pos.IsBreakevenProtected)

	// Price at 100.4 (+0.40% >= 0.40% override) -> SHOULD trigger breakeven
	pm.On("UpdateStopLoss", mock.Anything, "user-override", "be-override-1", 100.18, "BREAKEVEN").Return(nil, nil).Once()

	enforcer.OnPriceUpdate(ctx, pos, 100.4)

	pm.AssertExpectations(t)
	assert.True(t, pos.IsBreakevenProtected)
	assert.Equal(t, 100.18, pos.StopLoss)
}

func TestRiskEnforcer_ATRTrailingStopRatcheting(t *testing.T) {
	pm := new(MockEnforcerPositionManager)
	bus := new(MockEnforcerBus)
	mockSettings := new(enforcerMockSettingsStore)
	enforcer := NewRiskEnforcer(pm, bus)
	enforcer.SetSettingsStore(mockSettings)

	ctx := context.Background()

	t.Run("Long Position Trailing Stop Ratchet & Monotonicity", func(t *testing.T) {
		pos := &types.Position{
			ID:           "trail-long-1",
			UserID:       "user-trail",
			Symbol:       "BTCUSDT",
			Side:         types.PositionSideLong,
			Status:       types.PositionStatusOpen,
			Quantity:     1.0,
			EntryPrice:   100.0,
			StopLoss:     95.0,
			HighestPrice: 100.0,
			LowestPrice:  100.0,
		}

		userSet := &types.Settings{
			UserID:                    "user-trail",
			AutoBreakevenEnabled:      false,
			TrailingStopEnabled:       true,
			TrailingStopTriggerPct:    0.0060, // +0.60%
			TrailingStopATRMultiplier: 1.50,
			Slippage:                  0.001,
			MakerFeeRate:              0.0002,
			TakerFeeRate:              0.0005,
		}

		mockSettings.On("GetSettings", mock.Anything, "user-trail").Return(userSet, nil)

		// Dynamic volatility buffer fallback: max(0.0, 0.010) * 100.0 = 1.0
		// atrDist = 1.50 * 1.0 = 1.50
		// Price reaches 101.0 (+1.0% profit >= +0.60% trigger)
		// HighestPrice = 101.0 -> trailingStop = 101.0 - 1.50 = 99.50 (> StopLoss 95.0)
		pm.On("UpdateStopLoss", mock.Anything, "user-trail", "trail-long-1", 99.50, "TRAILING_STOP").Return(nil, nil).Once()

		enforcer.OnPriceUpdate(ctx, pos, 101.0)
		assert.Equal(t, 99.50, pos.StopLoss)
		assert.True(t, enforcer.isTrailingStopActive("trail-long-1"))

		// Price peaks to 103.0
		// HighestPrice = 103.0 -> trailingStop = 103.0 - 1.50 = 101.50 (> 99.50)
		pm.On("UpdateStopLoss", mock.Anything, "user-trail", "trail-long-1", 101.50, "TRAILING_STOP").Return(nil, nil).Once()

		enforcer.OnPriceUpdate(ctx, pos, 103.0)
		assert.Equal(t, 101.50, pos.StopLoss)

		// Price pulls back to 102.0 -> HighestPrice stays 103.0, trailingStop stays 101.50
		// Should NOT call UpdateStopLoss (strictly monotonic)
		enforcer.OnPriceUpdate(ctx, pos, 102.0)
		assert.Equal(t, 101.50, pos.StopLoss)

		// Price drops to 101.0 (at or below 101.50 SL) -> triggers automated liquidation with TRAILING_STOP_LOSS
		pm.On("ClosePosition", mock.Anything, "user-trail", "trail-long-1", 101.0, "TRAILING_STOP_LOSS").Return(nil, nil).Once()

		enforcer.OnPriceUpdate(ctx, pos, 101.0)

		time.Sleep(100 * time.Millisecond)
		pm.AssertExpectations(t)
	})

	t.Run("Long Position Dynamic Volatility Trailing Stop", func(t *testing.T) {
		pos := &types.Position{
			ID:           "trail-long-dyn",
			UserID:       "user-trail-dyn",
			Symbol:       "BTCUSDT",
			Side:         types.PositionSideLong,
			Status:       types.PositionStatusOpen,
			Quantity:     1.0,
			EntryPrice:   100.0,
			StopLoss:     90.0,
			HighestPrice: 100.0,
			LowestPrice:  100.0,
			RealizedVol:  0.025, // 2.5% realized volatility
		}

		userSet := &types.Settings{
			UserID:                    "user-trail-dyn",
			AutoBreakevenEnabled:      false,
			TrailingStopEnabled:       true,
			TrailingStopTriggerPct:    0.0060,
			TrailingStopATRMultiplier: 1.50,
		}

		mockSettings.On("GetSettings", mock.Anything, "user-trail-dyn").Return(userSet, nil)

		// volBuffer = max(0.025, 0.010) * 100.0 = 2.50
		// atrDist = 1.50 * 2.50 = 3.75
		// Price reaches 102.0 (+2.0% >= 0.60% trigger)
		// HighestPrice = 102.0 -> trailingStop = 102.0 - 3.75 = 98.25 (> 90.0 SL)
		pm.On("UpdateStopLoss", mock.Anything, "user-trail-dyn", "trail-long-dyn", 98.25, "TRAILING_STOP").Return(nil, nil).Once()

		enforcer.OnPriceUpdate(ctx, pos, 102.0)
		assert.Equal(t, 98.25, pos.StopLoss)

		// Price peaks to 105.0 -> trailingStop = 105.0 - 3.75 = 101.25 (> 98.25)
		pm.On("UpdateStopLoss", mock.Anything, "user-trail-dyn", "trail-long-dyn", 101.25, "TRAILING_STOP").Return(nil, nil).Once()

		enforcer.OnPriceUpdate(ctx, pos, 105.0)
		assert.Equal(t, 101.25, pos.StopLoss)
	})

	t.Run("Long Position Static ATR Multiplier Ignores Hurst Regime", func(t *testing.T) {
		pos := &types.Position{
			ID:           "trail-long-t6",
			UserID:       "user-trail-t6",
			Symbol:       "BTCUSDT",
			Side:         types.PositionSideLong,
			Status:       types.PositionStatusOpen,
			Quantity:     1.0,
			EntryPrice:   100.0,
			StopLoss:     90.0,
			HighestPrice: 100.0,
			LowestPrice:  100.0,
			RealizedVol:  0.02,
			Hurst:        0.65, // Trending regime: the static 1.50 multiplier still applies.
		}

		userSet := &types.Settings{
			UserID:                    "user-trail-t6",
			AutoBreakevenEnabled:      false,
			TrailingStopEnabled:       true,
			TrailingStopTriggerPct:    0.0060,
			TrailingStopATRMultiplier: 1.50,
		}

		mockSettings.On("GetSettings", mock.Anything, "user-trail-t6").Return(userSet, nil)

		// volBuffer = max(0.02, 0.01) * 100 = 2.0
		// atrMult is always the static 1.50, so atrDist = 1.50 * 2.0 = 3.0
		// Price reaches 105.0
		// trailingStop = 105.0 - 3.0 = 102.0
		pm.On("UpdateStopLoss", mock.Anything, "user-trail-t6", "trail-long-t6", 102.0, "TRAILING_STOP").Return(nil, nil).Once()

		enforcer.OnPriceUpdate(ctx, pos, 105.0)
		assert.Equal(t, 102.0, pos.StopLoss)
	})
}

func TestRiskEnforcer_Concurrency(t *testing.T) {
	pm := new(MockEnforcerPositionManager)
	bus := new(MockEnforcerBus)
	enforcer := NewRiskEnforcer(pm, bus)

	pos := &types.Position{
		ID:           "concurrent-pos",
		UserID:       "u-conc",
		Symbol:       "BTCUSDT",
		Side:         types.PositionSideLong,
		Status:       types.PositionStatusOpen,
		Quantity:     1.0,
		EntryPrice:   100.0,
		StopLoss:     90.0,
		HighestPrice: 100.0,
		LowestPrice:  100.0,
	}

	pm.On("UpdateStopLoss", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()
	pm.On("ClosePosition", mock.Anything, mock.Anything, mock.Anything, mock.Anything, mock.Anything).Return(nil, nil).Maybe()

	var wg sync.WaitGroup
	workers := 20
	ticksPerWorker := 100

	ctx := context.Background()

	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			for j := 0; j < ticksPerWorker; j++ {
				price := 100.0 + float64((workerID+j)%10) - 2.0
				enforcer.OnPriceUpdate(ctx, pos, price)
				enforcer.checkPositions(ctx)
			}
		}(i)
	}

	wg.Wait()
}
