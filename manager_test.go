package tradewind

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

const testUserID = "user1"

type MockBus struct {
	mock.Mock
}

func (m *MockBus) PublishOrderEvent(ctx context.Context, o *Order, eventType string) error {
	args := m.Called(ctx, o, eventType)

	return args.Error(0)
}

func (m *MockBus) PublishPositionEvent(ctx context.Context, p *Position, eventType string) error {
	args := m.Called(ctx, p, eventType)

	return args.Error(0)
}

type MockFeeProvider struct {
	mock.Mock
}

func (m *MockFeeProvider) GetFeeRates(ctx context.Context, userID, exchange, symbol string) (FeeRates, error) {
	args := m.Called(ctx, userID, exchange, symbol)

	return args.Get(0).(FeeRates), args.Error(1)
}

type MockSettingsStore struct {
	mock.Mock
}

func (m *MockSettingsStore) GetSettings(ctx context.Context, userID string) (*Settings, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*Settings), args.Error(1)
}

func (m *MockSettingsStore) SaveSettings(ctx context.Context, s *Settings) error {
	args := m.Called(ctx, s)

	return args.Error(0)
}

func (m *MockSettingsStore) ListAll(ctx context.Context) ([]*Settings, error) {
	args := m.Called(ctx)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*Settings), args.Error(1)
}

// MockStore is a scripted PositionStore for error-handling tests.
type MockStore struct {
	mock.Mock
}

func (m *MockStore) Save(ctx context.Context, userID string, p *Position) error {
	args := m.Called(ctx, userID, p)

	return args.Error(0)
}

func (m *MockStore) Get(ctx context.Context, userID string, id string) (*Position, error) {
	args := m.Called(ctx, userID, id)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*Position), args.Error(1)
}

func (m *MockStore) List(ctx context.Context, userID string) ([]*Position, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*Position), args.Error(1)
}

func (m *MockStore) ListOpen(ctx context.Context, userID string) ([]*Position, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*Position), args.Error(1)
}

func (m *MockStore) ListOpenBySymbol(ctx context.Context, userID, symbol string) ([]*Position, error) {
	args := m.Called(ctx, userID, symbol)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*Position), args.Error(1)
}

func (m *MockStore) ListPositionsClosedSince(ctx context.Context, userID string, since time.Time) ([]*Position, error) {
	args := m.Called(ctx, userID, since)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*Position), args.Error(1)
}

func (m *MockStore) Delete(ctx context.Context, userID string, id string) error {
	args := m.Called(ctx, userID, id)

	return args.Error(0)
}

func (m *MockStore) ResetPaperWallet(ctx context.Context, userID string) error {
	args := m.Called(ctx, userID)

	return args.Error(0)
}

func (m *MockStore) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

type MockJournaler struct {
	mock.Mock
}

func (m *MockJournaler) LogEntry(ctx context.Context, pos *Position) error {
	args := m.Called(ctx, pos)

	return args.Error(0)
}

func TestPositions_OpenPosition_PriceDeviationRejected(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	bus := new(MockBus)
	positions := NewPositions(store, bus, nil)

	params := OpenPositionParams{
		UserID:       testUserID,
		Symbol:       "BTCUSDT",
		Side:         PositionSideLong,
		EntryPrice:   1.49, // BTC position with XRP price ($1.49)
		Notional:     100.0,
		ContextPrice: 79293.00,
	}

	p, err := positions.OpenPosition(ctx, params)
	assert.Error(t, err)
	assert.Nil(t, p)
	assert.Contains(t, err.Error(), "deviates >10% from context market price")
}

func TestPositions_OpenPosition_BracketSanity(t *testing.T) {
	ctx := context.Background()

	tests := []struct {
		name        string
		direction   string
		entryPrice  float64
		stopLoss    float64
		takeProfit  float64
		expectErr   bool
		errContains string
	}{
		// Long valid cases
		{
			name:       "Long with no brackets (SL=0, TP=0)",
			direction:  "LONG",
			entryPrice: 50000,
			stopLoss:   0,
			takeProfit: 0,
			expectErr:  false,
		},
		{
			name:       "Long with valid SL and TP",
			direction:  "LONG",
			entryPrice: 50000,
			stopLoss:   49000,
			takeProfit: 52000,
			expectErr:  false,
		},
		{
			name:       "Long with valid SL only",
			direction:  "LONG",
			entryPrice: 50000,
			stopLoss:   49000,
			takeProfit: 0,
			expectErr:  false,
		},
		{
			name:       "Long with valid TP only",
			direction:  "LONG",
			entryPrice: 50000,
			stopLoss:   0,
			takeProfit: 52000,
			expectErr:  false,
		},
		// Long invalid cases
		{
			name:        "Long with inverted SL (SL == entry)",
			direction:   "LONG",
			entryPrice:  50000,
			stopLoss:    50000,
			takeProfit:  52000,
			expectErr:   true,
			errContains: "long position stop loss",
		},
		{
			name:        "Long with inverted SL (SL > entry)",
			direction:   "LONG",
			entryPrice:  50000,
			stopLoss:    51000,
			takeProfit:  52000,
			expectErr:   true,
			errContains: "long position stop loss",
		},
		{
			name:        "Long with inverted TP (TP == entry)",
			direction:   "LONG",
			entryPrice:  50000,
			stopLoss:    49000,
			takeProfit:  50000,
			expectErr:   true,
			errContains: "long position take profit",
		},
		{
			name:        "Long with inverted TP (TP < entry)",
			direction:   "LONG",
			entryPrice:  50000,
			stopLoss:    49000,
			takeProfit:  48000,
			expectErr:   true,
			errContains: "long position take profit",
		},

		// Short valid cases
		{
			name:       "Short with no brackets (SL=0, TP=0)",
			direction:  "SHORT",
			entryPrice: 50000,
			stopLoss:   0,
			takeProfit: 0,
			expectErr:  false,
		},
		{
			name:       "Short with valid SL and TP",
			direction:  "SHORT",
			entryPrice: 50000,
			stopLoss:   51000,
			takeProfit: 48000,
			expectErr:  false,
		},
		{
			name:       "Short with valid SL only",
			direction:  "SHORT",
			entryPrice: 50000,
			stopLoss:   51000,
			takeProfit: 0,
			expectErr:  false,
		},
		{
			name:       "Short with valid TP only",
			direction:  "SHORT",
			entryPrice: 50000,
			stopLoss:   0,
			takeProfit: 48000,
			expectErr:  false,
		},
		// Short invalid cases
		{
			name:        "Short with inverted SL (SL == entry)",
			direction:   "SHORT",
			entryPrice:  50000,
			stopLoss:    50000,
			takeProfit:  48000,
			expectErr:   true,
			errContains: "short position stop loss",
		},
		{
			name:        "Short with inverted SL (SL < entry)",
			direction:   "SHORT",
			entryPrice:  50000,
			stopLoss:    49000,
			takeProfit:  48000,
			expectErr:   true,
			errContains: "short position stop loss",
		},
		{
			name:        "Short with inverted TP (TP == entry)",
			direction:   "SHORT",
			entryPrice:  50000,
			stopLoss:    51000,
			takeProfit:  50000,
			expectErr:   true,
			errContains: "short position take profit",
		},
		{
			name:        "Short with inverted TP (TP > entry)",
			direction:   "SHORT",
			entryPrice:  50000,
			stopLoss:    51000,
			takeProfit:  52000,
			expectErr:   true,
			errContains: "short position take profit",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			store := NewMemPositionStore()
			bus := new(MockBus)
			positions := NewPositions(store, bus, nil)

			params := OpenPositionParams{
				UserID:     testUserID,
				Symbol:     "BTCUSDT",
				Side:       PositionSide(tt.direction),
				EntryPrice: tt.entryPrice,
				Notional:   50000.0,
				StopLoss:   tt.stopLoss,
				TakeProfit: tt.takeProfit,
			}

			if !tt.expectErr {
				bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeOpened).Return(nil)
			}

			pos, err := positions.OpenPosition(ctx, params)

			if tt.expectErr {
				assert.Error(t, err)
				assert.ErrorIs(t, err, ErrInvalidBracketPrices)
				assert.Nil(t, pos)
				if tt.errContains != "" {
					assert.Contains(t, err.Error(), tt.errContains)
				}
				stored, getErr := store.List(ctx, testUserID)
				assert.NoError(t, getErr)
				assert.Empty(t, stored)
			} else {
				assert.NoError(t, err)
				assert.NotNil(t, pos)
				bus.AssertExpectations(t)
			}
		})
	}
}

func TestPositions_OpenPosition(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	bus := new(MockBus)
	positions := NewPositions(store, bus, nil)

	params := OpenPositionParams{
		UserID:     testUserID,
		Symbol:     "BTCUSDT",
		Side:       PositionSideLong,
		EntryPrice: 50000,
		Notional:   50000.0,
	}
	expectedQuantity := params.Notional / params.EntryPrice

	bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeOpened).Return(nil)

	p, err := positions.OpenPosition(ctx, params)
	assert.NoError(t, err)
	assert.NotNil(t, p)
	assert.NotEmpty(t, p.ID)
	assert.Equal(t, params.Symbol, p.Symbol)
	assert.Equal(t, PositionSideLong, p.Side)
	assert.Equal(t, PositionStatusOpen, p.Status)
	assert.Equal(t, params.Notional, p.Notional)
	assert.Equal(t, expectedQuantity, p.Quantity)
	assert.Equal(t, expectedQuantity, p.Size)
	assert.Equal(t, params.EntryPrice, p.EntryPrice)

	retrieved, err := store.Get(ctx, testUserID, p.ID)
	assert.NoError(t, err)
	assert.Equal(t, p.ID, retrieved.ID)

	bus.AssertExpectations(t)
}

func TestPositions_OpenPosition_InvalidSideAndQuantity(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	positions := NewPositions(store, nil, nil)

	base := OpenPositionParams{
		UserID:     testUserID,
		Symbol:     "BTCUSDT",
		Side:       PositionSideLong,
		EntryPrice: 50000,
		Quantity:   1.0,
	}

	t.Run("Empty side", func(t *testing.T) {
		params := base
		params.Side = ""
		_, err := positions.OpenPosition(ctx, params)
		assert.ErrorIs(t, err, ErrInvalidPositionSide)
	})

	t.Run("Unknown side", func(t *testing.T) {
		params := base
		params.Side = "SIDEWAYS"
		_, err := positions.OpenPosition(ctx, params)
		assert.ErrorIs(t, err, ErrInvalidPositionSide)
	})

	t.Run("Zero quantity with no notional", func(t *testing.T) {
		params := base
		params.Quantity = 0
		_, err := positions.OpenPosition(ctx, params)
		assert.ErrorIs(t, err, ErrQuantityPositive)
	})

	t.Run("Negative quantity", func(t *testing.T) {
		params := base
		params.Quantity = -1.0
		_, err := positions.OpenPosition(ctx, params)
		assert.ErrorIs(t, err, ErrQuantityPositive)
	})

	t.Run("Notional fallback still opens", func(t *testing.T) {
		params := base
		params.Quantity = 0
		params.Notional = 50000.0
		p, err := positions.OpenPosition(ctx, params)
		require.NoError(t, err)
		assert.Equal(t, 1.0, p.Quantity)
	})

	t.Run("Quantity clamped to zero by the step rule", func(t *testing.T) {
		positions.SetPrecisionRules(MarketRules{Symbol: "BTCUSDT", TickSize: 0.1, StepSize: 0.001})
		params := base
		params.Quantity = 0.0001
		_, err := positions.OpenPosition(ctx, params)
		assert.ErrorIs(t, err, ErrQuantityPositive)
	})
}

func TestPositions_UpdatePrice_Throttling(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	bus := new(MockBus)
	positions := NewPositions(store, bus, nil)

	p1 := &Position{
		ID:           "pos-throttle-1",
		UserID:       "",
		Symbol:       "BTCUSDT",
		Side:         PositionSideLong,
		Status:       PositionStatusOpen,
		Size:         1.0,
		EntryPrice:   50000,
		CurrentPrice: 50000,
	}
	_ = store.Save(ctx, "", p1)

	// PublishPositionEvent fires at most once per 100ms throttle window.
	bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeUpdated).Return(nil).Once()

	for i := 0; i < 5; i++ {
		err := positions.UpdatePrice(ctx, "BTCUSDT", 50000.0+float64(i*10))
		assert.NoError(t, err)
		time.Sleep(20 * time.Millisecond)
	}

	bus.AssertNumberOfCalls(t, "PublishPositionEvent", 1)

	// Simulate passage of >1s by adjusting lastPriceBroadcast entry
	positions.broadcastMu.Lock()
	positions.lastPriceBroadcast[p1.ID] = time.Now().Add(-1100 * time.Millisecond)
	positions.broadcastMu.Unlock()

	bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeUpdated).Return(nil).Once()

	err := positions.UpdatePrice(ctx, "BTCUSDT", 51000.0)
	assert.NoError(t, err)

	bus.AssertNumberOfCalls(t, "PublishPositionEvent", 2)
}

func TestPositions_ClosePosition(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	bus := new(MockBus)
	positions := NewPositions(store, bus, nil)
	userID := testUserID

	// Long position; paper-only library always applies adverse exit
	// slippage (0.001 default with no settings store), so the 51000 exit
	// resolves to 50949.
	p := &Position{
		ID:         "pos1",
		UserID:     userID,
		Symbol:     "BTCUSDT",
		Side:       PositionSideLong,
		Status:     PositionStatusOpen,
		Quantity:   1.0,
		Notional:   50000.0,
		Size:       1.0,
		EntryPrice: 50000,
		FeeRate:    0.001,
		EntryFee:   50.0,
	}
	_ = store.Save(ctx, userID, p)

	exitPrice := 51000.0
	// Resolved exit price = 51000 * (1 - 0.001) = 50949
	// GrossPnL = (50949 - 50000) * 1 = 949
	// ExitFee = 50949 * 1 * 0.0005 = 25.4745 (default taker rate: the
	// position's manually set FeeRate does not override the resolved
	// exit rate; the exit is a taker fill)
	// TotalFees = 50 + 25.4745 = 75.4745
	// RealizedPnL = 949 - 75.4745 = 873.5255
	expectedClosePrice := 50949.0
	expectedGrossPnL := 949.0
	expectedExitFee := 25.4745
	expectedTotalFees := 75.4745
	expectedRealizedPnL := 873.5255

	bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeClosed).Return(nil)

	closed, err := positions.ClosePosition(ctx, userID, p.ID, exitPrice, "")
	assert.NoError(t, err)
	assert.NotNil(t, closed)

	updated, err := store.Get(ctx, userID, p.ID)
	assert.NoError(t, err)
	assert.Equal(t, PositionStatusClosed, updated.Status)
	assert.InDelta(t, expectedClosePrice, updated.CurrentPrice, 0.0001)
	assert.InDelta(t, expectedGrossPnL, updated.GrossPnL, 0.0001)
	assert.InDelta(t, expectedExitFee, updated.ExitFee, 0.0001)
	assert.InDelta(t, expectedTotalFees, updated.TotalFees, 0.0001)
	assert.InDelta(t, expectedRealizedPnL, updated.RealizedPnL, 0.0001)
	assert.Equal(t, 0.0, updated.UnrealizedPnL)

	bus.AssertExpectations(t)
}

func TestPositions_AdverseExitSlippage(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	bus := new(MockBus)
	positions := NewPositions(store, bus, nil)
	userID := testUserID

	bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeClosed).Return(nil)

	t.Run("Long exit adverse slippage", func(t *testing.T) {
		// Long exit price 1000 with 0.001 (0.1%) slippage -> 1000 * (1 - 0.001) = 999
		p := &Position{
			ID:         "long-slippage-1",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			Status:     PositionStatusOpen,
			Quantity:   1.0,
			Notional:   1000.0,
			EntryPrice: 1000.0,
		}
		_ = store.Save(ctx, userID, p)

		_, err := positions.ClosePosition(ctx, userID, p.ID, 1000.0, "TP")
		assert.NoError(t, err)

		closed, err := store.Get(ctx, userID, p.ID)
		assert.NoError(t, err)
		assert.Equal(t, 999.0, closed.CurrentPrice)
	})

	t.Run("Short exit adverse slippage", func(t *testing.T) {
		// Short exit price 1000 with 0.001 (0.1%) slippage -> 1000 * (1 + 0.001) = 1001
		p := &Position{
			ID:         "short-slippage-1",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideShort,
			Status:     PositionStatusOpen,
			Quantity:   1.0,
			Notional:   1000.0,
			EntryPrice: 1000.0,
		}
		_ = store.Save(ctx, userID, p)

		_, err := positions.ClosePosition(ctx, userID, p.ID, 1000.0, "TP")
		assert.NoError(t, err)

		closed, err := store.Get(ctx, userID, p.ID)
		assert.NoError(t, err)
		assert.InDelta(t, 1001.0, closed.CurrentPrice, 0.0001)
	})

	t.Run("Zero slippage in settings means the default", func(t *testing.T) {
		settingsStore := NewMemSettingsStore()
		set := NewDefaultSettings(userID)
		set.Slippage = 0
		require.NoError(t, settingsStore.SaveSettings(ctx, set))
		positions.SetSettingsStore(settingsStore)

		p := &Position{
			ID:         "long-slippage-zero",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			Status:     PositionStatusOpen,
			Quantity:   1.0,
			Notional:   1000.0,
			EntryPrice: 1000.0,
		}
		_ = store.Save(ctx, userID, p)

		_, err := positions.ClosePosition(ctx, userID, p.ID, 1000.0, "TP")
		assert.NoError(t, err)

		closed, err := store.Get(ctx, userID, p.ID)
		assert.NoError(t, err)
		assert.Equal(t, 999.0, closed.CurrentPrice)
	})

	t.Run("Explicit slippage in settings overrides the default", func(t *testing.T) {
		settingsStore := NewMemSettingsStore()
		set := NewDefaultSettings(userID)
		set.Slippage = 0.002
		require.NoError(t, settingsStore.SaveSettings(ctx, set))
		positions.SetSettingsStore(settingsStore)

		p := &Position{
			ID:         "long-slippage-explicit",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			Status:     PositionStatusOpen,
			Quantity:   1.0,
			Notional:   1000.0,
			EntryPrice: 1000.0,
		}
		_ = store.Save(ctx, userID, p)

		_, err := positions.ClosePosition(ctx, userID, p.ID, 1000.0, "TP")
		assert.NoError(t, err)

		closed, err := store.Get(ctx, userID, p.ID)
		assert.NoError(t, err)
		assert.Equal(t, 998.0, closed.CurrentPrice)
	})
}

func TestPositions_ClosePosition_Short(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	bus := new(MockBus)
	positions := NewPositions(store, bus, nil)
	userID := testUserID

	// Short position; paper-only library always applies adverse exit
	// slippage (0.001 default with no settings store), so the 1900 exit
	// resolves to 1901.9.
	p := &Position{
		ID:         "pos2",
		UserID:     userID,
		Symbol:     "ETHUSDT",
		Side:       PositionSideShort,
		Status:     PositionStatusOpen,
		Quantity:   10.0,
		Notional:   20000.0,
		Size:       10.0,
		EntryPrice: 2000,
		FeeRate:    0.001,
		EntryFee:   20.0,
	}
	_ = store.Save(ctx, userID, p)

	exitPrice := 1900.0
	// Resolved exit price = 1900 * (1 + 0.001) = 1901.9
	// GrossPnL = (2000 - 1901.9) * 10 = 981
	// ExitFee = 1901.9 * 10 * 0.0005 = 9.5095 (default taker rate; see
	// TestPositions_ClosePosition)
	// TotalFees = 20 + 9.5095 = 29.5095
	// RealizedPnL = 981 - 29.5095 = 951.4905
	expectedGrossPnL := 981.0
	expectedExitFee := 9.5095
	expectedTotalFees := 29.5095
	expectedRealizedPnL := 951.4905

	bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeClosed).Return(nil)

	_, err := positions.ClosePosition(ctx, userID, p.ID, exitPrice, "")
	assert.NoError(t, err)

	updated, err := store.Get(ctx, userID, p.ID)
	assert.NoError(t, err)
	assert.InDelta(t, expectedGrossPnL, updated.GrossPnL, 0.0001)
	assert.InDelta(t, expectedExitFee, updated.ExitFee, 0.0001)
	assert.InDelta(t, expectedTotalFees, updated.TotalFees, 0.0001)
	assert.InDelta(t, expectedRealizedPnL, updated.RealizedPnL, 0.0001)
}

func TestPositions_UpdatePosition(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	bus := new(MockBus)
	positions := NewPositions(store, bus, nil)
	userID := testUserID

	p := &Position{
		ID:         "pos3",
		UserID:     userID,
		Symbol:     "BTCUSDT",
		Side:       PositionSideLong,
		Status:     PositionStatusOpen,
		Size:       1.0,
		EntryPrice: 50000,
	}
	_ = store.Save(ctx, userID, p)

	p.CurrentPrice = 50500
	p.UnrealizedPnL = 500

	bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeUpdated).Return(nil)

	err := positions.UpdatePosition(ctx, p)
	assert.NoError(t, err)

	updated, err := store.Get(ctx, userID, p.ID)
	assert.NoError(t, err)
	assert.Equal(t, 50500.0, updated.CurrentPrice)
	assert.Equal(t, 500.0, updated.UnrealizedPnL)
}

func TestPositions_UpdatePosition_RejectsInvertedBrackets(t *testing.T) {
	ctx := context.Background()

	// Each case starts from a valid stored position; the in-memory
	// copy is then given the bracket under test.
	cases := []struct {
		name       string
		side       PositionSide
		stop       float64
		takeProfit float64
		breakeven  bool
		wantErr    bool
	}{
		{"Long stop above entry", PositionSideLong, 51000, 0, false, true},
		{"Long take-profit below entry", PositionSideLong, 0, 49000, false, true},
		{"Short stop below entry", PositionSideShort, 49000, 0, false, true},
		{"Short take-profit above entry", PositionSideShort, 0, 51000, false, true},
		{"Valid brackets", PositionSideLong, 49000, 51000, false, false},
		{"Breakeven-protected stop above entry", PositionSideLong, 50100, 51000, true, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := NewMemPositionStore()
			positions := NewPositions(store, nil, nil)
			p := &Position{
				ID:         "pos-bracket",
				UserID:     testUserID,
				Symbol:     "BTCUSDT",
				Side:       tc.side,
				Status:     PositionStatusOpen,
				EntryPrice: 50000,
				StopLoss:   49000,
				TakeProfit: 51000,
			}
			if tc.side == PositionSideShort {
				p.StopLoss = 51000
				p.TakeProfit = 49000
			}
			_ = store.Save(ctx, testUserID, p)

			p.StopLoss = tc.stop
			p.TakeProfit = tc.takeProfit
			p.IsBreakevenProtected = tc.breakeven

			err := positions.UpdatePosition(ctx, p)
			if tc.wantErr {
				assert.ErrorIs(t, err, ErrInvalidBracketPrices)

				// The rejected save left the stored brackets untouched.
				updated, err := store.Get(ctx, testUserID, p.ID)
				assert.NoError(t, err)
				if tc.side == PositionSideLong {
					assert.Equal(t, 49000.0, updated.StopLoss)
					assert.Equal(t, 51000.0, updated.TakeProfit)
				} else {
					assert.Equal(t, 51000.0, updated.StopLoss)
					assert.Equal(t, 49000.0, updated.TakeProfit)
				}
			} else {
				assert.NoError(t, err)
			}
		})
	}
}

func TestPositions_UpdatePrice(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	bus := new(MockBus)
	positions := NewPositions(store, bus, nil)

	// The empty user ID is deliberate: this position receives global price updates.
	p1 := &Position{
		ID:           "pos1",
		UserID:       "",
		Symbol:       "BTCUSDT",
		Side:         PositionSideLong,
		Status:       PositionStatusOpen,
		Size:         1.0,
		EntryPrice:   50000,
		CurrentPrice: 50000,
	}
	p2 := &Position{
		ID:           "pos2",
		UserID:       "",
		Symbol:       "BTCUSDT",
		Side:         PositionSideShort,
		Status:       PositionStatusOpen,
		Size:         1.0,
		EntryPrice:   50000,
		CurrentPrice: 50000,
	}
	p3 := &Position{
		ID:           "pos3",
		UserID:       "",
		Symbol:       "ETHUSDT",
		Side:         PositionSideLong,
		Status:       PositionStatusOpen,
		Size:         1.0,
		EntryPrice:   2000,
		CurrentPrice: 2000,
	}
	_ = store.Save(ctx, "", p1)
	_ = store.Save(ctx, "", p2)
	_ = store.Save(ctx, "", p3)

	newPrice := 51000.0

	bus.On("PublishPositionEvent", ctx, mock.MatchedBy(func(p *Position) bool {
		return p.ID == "pos1" && p.CurrentPrice == 51000 && p.UnrealizedPnL == 1000 && p.UnrealizedPnLPct == 2.0
	}), EventTypeUpdated).Return(nil)

	bus.On("PublishPositionEvent", ctx, mock.MatchedBy(func(p *Position) bool {
		return p.ID == "pos2" && p.CurrentPrice == 51000 && p.UnrealizedPnL == -1000 && p.UnrealizedPnLPct == -2.0
	}), EventTypeUpdated).Return(nil)

	err := positions.UpdatePrice(ctx, "BTCUSDT", newPrice)
	assert.NoError(t, err)

	bus.AssertExpectations(t)
}

func TestPositions_Journaling(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	bus := new(MockBus)
	journaler := new(MockJournaler)
	positions := NewPositions(store, bus, journaler)

	params := OpenPositionParams{
		UserID:     testUserID,
		Symbol:     "BTCUSDT",
		Side:       PositionSideLong,
		EntryPrice: 50000,
		Notional:   1.0,
	}

	bus.On("PublishPositionEvent", ctx, mock.Anything, mock.Anything).Return(nil)
	journaler.On("LogEntry", ctx, mock.Anything).Return(nil).Times(2)

	p, _ := positions.OpenPosition(ctx, params)
	_, _ = positions.ClosePosition(ctx, testUserID, p.ID, 51000.0, "")

	journaler.AssertExpectations(t)
}

func TestPositions_Journaling_PartialClose(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	bus := new(MockBus)
	journaler := new(MockJournaler)
	positions := NewPositions(store, bus, journaler)

	params := OpenPositionParams{
		UserID:     testUserID,
		Symbol:     "BTCUSDT",
		Side:       PositionSideLong,
		EntryPrice: 50000,
		Quantity:   2.0,
	}

	bus.On("PublishPositionEvent", ctx, mock.Anything, mock.Anything).Return(nil)
	// One entry for the open, one for the closed leg.
	journaler.On("LogEntry", ctx, mock.Anything).Return(nil).Times(2)

	p, err := positions.OpenPosition(ctx, params)
	require.NoError(t, err)
	_, err = positions.ClosePartialPosition(ctx, testUserID, p.ID, 51000.0, 1.0, "TP1")
	require.NoError(t, err)

	journaler.AssertExpectations(t)
}

func TestPositions_Getters(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	positions := NewPositions(store, nil, nil)
	userID := testUserID

	p := &Position{ID: "pos1", UserID: userID, Symbol: "BTCUSDT", Status: PositionStatusOpen}
	_ = store.Save(ctx, userID, p)

	t.Run("Get", func(t *testing.T) {
		ret, err := positions.Get(ctx, userID, "pos1")
		assert.NoError(t, err)
		assert.Equal(t, "pos1", ret.ID)
	})

	t.Run("ListOpen", func(t *testing.T) {
		list, err := positions.ListOpen(ctx, userID)
		assert.NoError(t, err)
		assert.Len(t, list, 1)
	})

	t.Run("ListOpenBySymbol", func(t *testing.T) {
		list, err := positions.ListOpenBySymbol(ctx, userID, "BTCUSDT")
		assert.NoError(t, err)
		assert.Len(t, list, 1)
	})

	t.Run("ListPositionsClosedSince", func(t *testing.T) {
		pClosed := &Position{ID: "pos2", UserID: userID, Symbol: "BTCUSDT", Status: PositionStatusClosed}
		_ = store.Save(ctx, userID, pClosed)

		list, err := positions.ListPositionsClosedSince(ctx, userID, pClosed.UpdatedAt.Add(-1))
		assert.NoError(t, err)
		assert.Len(t, list, 1)
		assert.Equal(t, "pos2", list[0].ID)
	})
}

func TestPositions_ResolveFeeRate_OrderTypeAware(t *testing.T) {
	ctx := context.Background()

	t.Run("From Settings Store", func(t *testing.T) {
		store := NewMemPositionStore()
		mockSettings := new(MockSettingsStore)
		positions := NewPositions(store, nil, nil)
		positions.SetSettingsStore(mockSettings)

		userSet := &Settings{
			UserID:       testUserID,
			MakerFeeRate: 0.0002,
			TakerFeeRate: 0.0006,
		}
		mockSettings.On("GetSettings", ctx, testUserID).Return(userSet, nil)

		makerRate := positions.resolveFeeRate(ctx, testUserID, "binance", "BTCUSDT", OrderTypeLimitPassive)
		assert.Equal(t, 0.0002, makerRate)

		takerRate := positions.resolveFeeRate(ctx, testUserID, "binance", "BTCUSDT", OrderTypeMarketableLimit)
		assert.Equal(t, 0.0006, takerRate)

		marketRate := positions.resolveFeeRate(ctx, testUserID, "binance", "BTCUSDT", "MARKET")
		assert.Equal(t, 0.0006, marketRate)

		mockSettings.AssertExpectations(t)
	})

	t.Run("From Fee Provider Fallback", func(t *testing.T) {
		store := NewMemPositionStore()
		mockProvider := new(MockFeeProvider)
		positions := NewPositions(store, nil, nil)
		positions.SetFeeProvider(mockProvider)

		feeRates := FeeRates{
			Maker: 0.0003,
			Taker: 0.0005,
		}
		mockProvider.On("GetFeeRates", ctx, testUserID, "binance", "ETHUSDT").Return(feeRates, nil).Times(2)

		makerRate := positions.resolveFeeRate(ctx, testUserID, "binance", "ETHUSDT", OrderTypeLimitPassive)
		assert.Equal(t, 0.0003, makerRate)

		takerRate := positions.resolveFeeRate(ctx, testUserID, "binance", "ETHUSDT", OrderTypeMarketableLimit)
		assert.Equal(t, 0.0005, takerRate)

		mockProvider.AssertExpectations(t)
	})
}

func TestPositions_FeeSettlement_OpenAndCloseTypes(t *testing.T) {
	ctx := context.Background()

	t.Run("Passive Limit Entry and Take Profit Exit", func(t *testing.T) {
		store := NewMemPositionStore()
		bus := new(MockBus)
		mockSettings := new(MockSettingsStore)
		positions := NewPositions(store, bus, nil)
		positions.SetSettingsStore(mockSettings)

		userSet := &Settings{
			UserID:       testUserID,
			MakerFeeRate: 0.0002,
			TakerFeeRate: 0.0006,
		}
		mockSettings.On("GetSettings", ctx, testUserID).Return(userSet, nil)

		bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeOpened).Return(nil)
		bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeClosed).Return(nil)

		params := OpenPositionParams{
			UserID:     testUserID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			OrderType:  OrderTypeLimitPassive,
			EntryPrice: 50000,
			Notional:   50000.0,
		}

		p, err := positions.OpenPosition(ctx, params)
		assert.NoError(t, err)
		assert.Equal(t, 0.0002, p.FeeRate)
		assert.Equal(t, 10.0, p.EntryFee) // 50000 * 0.0002

		// Close via Take Profit (resting limit order -> Maker rate).
		// The mock settings carry Slippage 0, which means the 0.001
		// default, so the exit fills at 52000 * (1 - 0.001).
		closePrice := 52000.0 * (1 - 0.001)
		_, err = positions.ClosePosition(ctx, testUserID, p.ID, 52000.0, "TAKE_PROFIT")
		assert.NoError(t, err)

		closed, err := store.Get(ctx, testUserID, p.ID)
		assert.NoError(t, err)
		assert.InDelta(t, closePrice*1.0*0.0002, closed.ExitFee, 1e-9)
		assert.InDelta(t, 10.0+closePrice*1.0*0.0002, closed.TotalFees, 1e-9)
		assert.InDelta(t, (closePrice-50000.0)*1.0, closed.GrossPnL, 1e-9)
		assert.InDelta(t, (closePrice-50000.0)*1.0-(10.0+closePrice*1.0*0.0002), closed.RealizedPnL, 1e-9)

		bus.AssertExpectations(t)
		mockSettings.AssertExpectations(t)
	})

	t.Run("Take-profit reason spellings all pay maker on exit", func(t *testing.T) {
		for _, reason := range []string{"take-profit", "take_profit", "Take-Profit"} {
			store := NewMemPositionStore()
			publisher := new(MockBus)
			mockSettings := new(MockSettingsStore)
			positions := NewPositions(store, publisher, nil)
			positions.SetSettingsStore(mockSettings)

			userSet := &Settings{
				UserID:       testUserID,
				MakerFeeRate: 0.0002,
				TakerFeeRate: 0.0006,
			}
			mockSettings.On("GetSettings", ctx, testUserID).Return(userSet, nil)

			publisher.On("PublishPositionEvent", ctx, mock.Anything, EventTypeOpened).Return(nil)
			publisher.On("PublishPositionEvent", ctx, mock.Anything, EventTypeClosed).Return(nil)

			p, err := positions.OpenPosition(ctx, OpenPositionParams{
				UserID:     testUserID,
				Symbol:     "BTCUSDT",
				Side:       PositionSideLong,
				OrderType:  OrderTypeLimitPassive,
				EntryPrice: 50000,
				Notional:   50000.0,
			})
			require.NoError(t, err)

			// The mock settings carry Slippage 0, which means the 0.001
			// default, so the exit fills at 52000 * (1 - 0.001).
			closePrice := 52000.0 * (1 - 0.001)
			_, err = positions.ClosePosition(ctx, testUserID, p.ID, 52000.0, reason)
			require.NoError(t, err)

			closed, err := store.Get(ctx, testUserID, p.ID)
			require.NoError(t, err)
			assert.InDelta(t, closePrice*1.0*0.0002, closed.ExitFee, 1e-9, "reason %q", reason)

			publisher.AssertExpectations(t)
			mockSettings.AssertExpectations(t)
		}
	})

	t.Run("Marketable Limit Entry and Stop Loss Exit", func(t *testing.T) {
		store := NewMemPositionStore()
		bus := new(MockBus)
		mockSettings := new(MockSettingsStore)
		positions := NewPositions(store, bus, nil)
		positions.SetSettingsStore(mockSettings)

		userSet := &Settings{
			UserID:       testUserID,
			MakerFeeRate: 0.0002,
			TakerFeeRate: 0.0006,
		}
		mockSettings.On("GetSettings", ctx, testUserID).Return(userSet, nil)

		bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeOpened).Return(nil)
		bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeClosed).Return(nil)

		params := OpenPositionParams{
			UserID:     testUserID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			OrderType:  OrderTypeMarketableLimit,
			EntryPrice: 50000,
			Notional:   50000.0,
		}

		p, err := positions.OpenPosition(ctx, params)
		assert.NoError(t, err)
		assert.Equal(t, 0.0006, p.FeeRate)
		assert.InDelta(t, 30.0, p.EntryFee, 1e-6) // 50000 * 0.0006

		// Close via Stop Loss (aggressive market stop -> Taker rate).
		// The mock settings carry Slippage 0, which means the 0.001
		// default, so the exit fills at 49000 * (1 - 0.001).
		closePrice := 49000.0 * (1 - 0.001)
		_, err = positions.ClosePosition(ctx, testUserID, p.ID, 49000.0, "STOP_LOSS")
		assert.NoError(t, err)

		closed, err := store.Get(ctx, testUserID, p.ID)
		assert.NoError(t, err)
		assert.InDelta(t, closePrice*1.0*0.0006, closed.ExitFee, 1e-6)
		assert.InDelta(t, 30.0+closePrice*1.0*0.0006, closed.TotalFees, 1e-6)
		assert.InDelta(t, (closePrice-50000.0)*1.0, closed.GrossPnL, 1e-6)
		assert.InDelta(t, (closePrice-50000.0)*1.0-(30.0+closePrice*1.0*0.0006), closed.RealizedPnL, 1e-6)

		bus.AssertExpectations(t)
		mockSettings.AssertExpectations(t)
	})
}

func TestPositions_SettersAndReset(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	positions := NewPositions(store, nil, nil)

	positions.SetSettingsStore(nil)
	positions.SetFeeProvider(nil)

	err := positions.ResetPaperWallet(ctx, "")
	assert.ErrorIs(t, err, ErrUserIDRequired)

	err = positions.ResetPaperWallet(ctx, testUserID)
	assert.NoError(t, err)
}

// noResetPositionStore is a PositionStore without the PaperWalletResetter capability.
type noResetPositionStore struct {
	PositionStore
}

func TestPositions_ResetPaperWalletUnsupportedStore(t *testing.T) {
	ctx := context.Background()
	positions := NewPositions(&noResetPositionStore{NewMemPositionStore()}, nil, nil)

	err := positions.ResetPaperWallet(ctx, testUserID)
	assert.ErrorIs(t, err, ErrPaperWalletResetUnsupported)
}

func TestPositions_LoadNormalizesQuantity(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	positions := NewPositions(store, nil, nil)

	// Quantity wins when both are set and disagree.
	require.NoError(t, store.Save(ctx, testUserID, &Position{
		ID: testUserID + "-qty-wins", UserID: testUserID, Status: PositionStatusOpen, Quantity: 3, Size: 9,
	}))
	got, err := positions.Get(ctx, testUserID, testUserID+"-qty-wins")
	require.NoError(t, err)
	assert.Equal(t, 3.0, got.Quantity)
	assert.Equal(t, 3.0, got.Size)

	// A lone Size backfills Quantity.
	require.NoError(t, store.Save(ctx, testUserID, &Position{
		ID: testUserID + "-size-only", UserID: testUserID, Status: PositionStatusOpen, Size: 5,
	}))
	got, err = positions.Get(ctx, testUserID, testUserID+"-size-only")
	require.NoError(t, err)
	assert.Equal(t, 5.0, got.Quantity)
	assert.Equal(t, 5.0, got.Size)

	// Lists normalize too.
	list, err := positions.List(ctx, testUserID)
	require.NoError(t, err)
	require.Len(t, list, 2)
	for _, p := range list {
		assert.Equal(t, p.Quantity, p.Size)
	}
}

func TestPositions_UpdateStopLoss(t *testing.T) {
	ctx := context.Background()

	t.Run("Long_Position_Valid_Ratchet", func(t *testing.T) {
		store := NewMemPositionStore()
		bus := new(MockBus)
		positions := NewPositions(store, bus, nil)
		userID := testUserID

		pos := &Position{
			ID:         "pos-long-1",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			Status:     PositionStatusOpen,
			EntryPrice: 50000.0,
			StopLoss:   49000.0,
		}
		_ = store.Save(ctx, userID, pos)

		bus.On("PublishPositionEvent", ctx, mock.MatchedBy(func(p *Position) bool {
			return p.ID == "pos-long-1" && p.StopLoss == 49500.0 && p.IsBreakevenProtected == true
		}), EventTypeUpdated).Return(nil)

		_, err := positions.UpdateStopLoss(ctx, userID, pos.ID, 49500.0, "BREAKEVEN")
		assert.NoError(t, err)

		updated, err := store.Get(ctx, userID, pos.ID)
		assert.NoError(t, err)
		assert.Equal(t, 49500.0, updated.StopLoss)
		assert.True(t, updated.IsBreakevenProtected)

		bus.AssertExpectations(t)
	})

	t.Run("Long_Position_Invalid_Ratchet_Down", func(t *testing.T) {
		store := NewMemPositionStore()
		positions := NewPositions(store, nil, nil)
		userID := testUserID

		pos := &Position{
			ID:         "pos-long-2",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			Status:     PositionStatusOpen,
			EntryPrice: 50000.0,
			StopLoss:   49000.0,
		}
		_ = store.Save(ctx, userID, pos)

		_, err := positions.UpdateStopLoss(ctx, userID, pos.ID, 48500.0, "")
		assert.ErrorIs(t, err, ErrInvalidStopLoss)
		assert.Contains(t, err.Error(), "must be > current stop")
	})

	t.Run("Short_Position_Valid_Ratchet", func(t *testing.T) {
		store := NewMemPositionStore()
		bus := new(MockBus)
		positions := NewPositions(store, bus, nil)
		userID := testUserID

		pos := &Position{
			ID:         "pos-short-1",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideShort,
			Status:     PositionStatusOpen,
			EntryPrice: 50000.0,
			StopLoss:   51000.0,
		}
		_ = store.Save(ctx, userID, pos)

		bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeUpdated).Return(nil)

		_, err := positions.UpdateStopLoss(ctx, userID, pos.ID, 50500.0, "TRAILING_STOP")
		assert.NoError(t, err)

		updated, err := store.Get(ctx, userID, pos.ID)
		assert.NoError(t, err)
		assert.Equal(t, 50500.0, updated.StopLoss)

		bus.AssertExpectations(t)
	})

	t.Run("Short_Position_Invalid_Ratchet_Up", func(t *testing.T) {
		store := NewMemPositionStore()
		positions := NewPositions(store, nil, nil)
		userID := testUserID

		pos := &Position{
			ID:         "pos-short-2",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideShort,
			Status:     PositionStatusOpen,
			EntryPrice: 50000.0,
			StopLoss:   51000.0,
		}
		_ = store.Save(ctx, userID, pos)

		_, err := positions.UpdateStopLoss(ctx, userID, pos.ID, 51500.0, "")
		assert.ErrorIs(t, err, ErrInvalidStopLoss)
		assert.Contains(t, err.Error(), "must be < current stop")
	})

	t.Run("Long_Position_Inverted_Stop_Rejected", func(t *testing.T) {
		store := NewMemPositionStore()
		positions := NewPositions(store, nil, nil)
		userID := testUserID

		pos := &Position{
			ID:         "pos-long-inverted",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			Status:     PositionStatusOpen,
			EntryPrice: 50000.0,
			StopLoss:   49000.0,
		}
		_ = store.Save(ctx, userID, pos)

		// A long stop above entry would never trigger, so the
		// position would lose its protection silently.
		_, err := positions.UpdateStopLoss(ctx, userID, pos.ID, 51000.0, "")
		assert.ErrorIs(t, err, ErrInvalidBracketPrices)

		updated, err := store.Get(ctx, userID, pos.ID)
		assert.NoError(t, err)
		assert.Equal(t, 49000.0, updated.StopLoss)
	})

	t.Run("Short_Position_Inverted_Stop_Rejected", func(t *testing.T) {
		store := NewMemPositionStore()
		positions := NewPositions(store, nil, nil)
		userID := testUserID

		pos := &Position{
			ID:         "pos-short-inverted",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideShort,
			Status:     PositionStatusOpen,
			EntryPrice: 50000.0,
			StopLoss:   51000.0,
		}
		_ = store.Save(ctx, userID, pos)

		_, err := positions.UpdateStopLoss(ctx, userID, pos.ID, 49000.0, "")
		assert.ErrorIs(t, err, ErrInvalidBracketPrices)
	})

	t.Run("Breakeven_Stop_Above_Entry_Allowed", func(t *testing.T) {
		store := NewMemPositionStore()
		publisher := new(MockBus)
		positions := NewPositions(store, publisher, nil)
		userID := testUserID

		pos := &Position{
			ID:         "pos-long-be",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			Status:     PositionStatusOpen,
			EntryPrice: 50000.0,
			StopLoss:   49000.0,
		}
		_ = store.Save(ctx, userID, pos)

		// A breakeven stop sits above entry for a long by design.
		publisher.On("PublishPositionEvent", ctx, mock.Anything, EventTypeUpdated).Return(nil)

		_, err := positions.UpdateStopLoss(ctx, userID, pos.ID, 50100.0, "BREAKEVEN")
		assert.NoError(t, err)

		updated, err := store.Get(ctx, userID, pos.ID)
		assert.NoError(t, err)
		assert.Equal(t, 50100.0, updated.StopLoss)
		assert.True(t, updated.IsBreakevenProtected)

		publisher.AssertExpectations(t)
	})

	t.Run("Invalid_StopLoss_Zero_Or_Negative", func(t *testing.T) {
		store := NewMemPositionStore()
		positions := NewPositions(store, nil, nil)

		_, err := positions.UpdateStopLoss(ctx, testUserID, "pos1", 0.0, "")
		assert.ErrorIs(t, err, ErrInvalidStopLoss)
	})

	t.Run("Position_Closed_Returns_Error", func(t *testing.T) {
		store := NewMemPositionStore()
		positions := NewPositions(store, nil, nil)
		userID := testUserID

		pos := &Position{
			ID:     "pos-closed",
			UserID: userID,
			Status: PositionStatusClosed,
		}
		_ = store.Save(ctx, userID, pos)

		_, err := positions.UpdateStopLoss(ctx, userID, pos.ID, 49000.0, "")
		assert.ErrorIs(t, err, ErrPositionClosed)
	})
}

func TestPositions_ClosePartialPosition(t *testing.T) {
	ctx := context.Background()

	t.Run("Partial_Close_Long_Success", func(t *testing.T) {
		store := NewMemPositionStore()
		bus := new(MockBus)
		positions := NewPositions(store, bus, nil)
		userID := testUserID

		pos := &Position{
			ID:         "pos-partial-1",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			Status:     PositionStatusOpen,
			Quantity:   2.0,
			Size:       2.0,
			Notional:   100000.0,
			Margin:     10000.0,
			EntryPrice: 50000.0,
			FeeRate:    0.001,
			EntryFee:   100.0,
		}
		_ = store.Save(ctx, userID, pos)

		closeQty := 1.0
		exitPrice := 52000.0
		// Paper-only library always applies adverse exit slippage
		// (0.001 default with no settings store): resolved exit price is
		// 52000 * (1 - 0.001) = 51948.
		// Fraction = 1.0 / 2.0 = 0.5
		// Partial EntryFee = 100 * 0.5 = 50.0
		// Partial ExitFee = 51948 * 1.0 * 0.0005 = 25.974 (default taker
		// rate; see TestPositions_ClosePosition)
		// Partial GrossPnL = (51948 - 50000) * 1.0 = 1948.0
		// Partial RealizedPnL = 1948.0 - (50 + 25.974) = 1872.026
		// Active Quantity remaining = 1.0
		// Active EntryFee remaining = 50.0
		// Active Notional = 1.0 * 50000 = 50000.0
		// Active Margin = 10000 * (1 - 0.5) = 5000.0

		bus.On("PublishPositionEvent", ctx, mock.MatchedBy(func(p *Position) bool {
			return p.ID == "pos-partial-1" && p.Quantity == 1.0 && p.Status == PositionStatusOpen && p.RealizedPnL == 1872.026
		}), EventTypeUpdated).Return(nil)
		bus.On("PublishPositionEvent", ctx, mock.MatchedBy(func(p *Position) bool {
			return p.ID != "pos-partial-1" && p.Status == PositionStatusClosed && p.Quantity == 1.0 && p.RealizedPnL == 1872.026 && p.CloseReason == "TP1"
		}), EventTypeClosed).Return(nil)

		res, err := positions.ClosePartialPosition(ctx, userID, pos.ID, exitPrice, closeQty, "TP1")
		assert.NoError(t, err)
		assert.NotNil(t, res)
		assert.Equal(t, PositionStatusOpen, res.Status)
		assert.Equal(t, 1.0, res.Quantity)
		assert.Equal(t, 1.0, res.Size)
		assert.Equal(t, 50000.0, res.Notional)
		assert.Equal(t, 5000.0, res.Margin)
		assert.Equal(t, 50.0, res.EntryFee)
		assert.InDelta(t, 1872.026, res.RealizedPnL, 0.0001)

		stored, err := store.Get(ctx, userID, pos.ID)
		assert.NoError(t, err)
		assert.Equal(t, 1.0, stored.Quantity)
		assert.Equal(t, PositionStatusOpen, stored.Status)

		closed, err := positions.ListPositionsClosedSince(ctx, userID, time.Now().Add(-time.Hour))
		assert.NoError(t, err)
		assert.Len(t, closed, 1)
		assert.Equal(t, PositionStatusClosed, closed[0].Status)
		assert.NotEqual(t, "pos-partial-1", closed[0].ID)
		assert.Equal(t, 1.0, closed[0].Quantity)
		assert.InDelta(t, 1872.026, closed[0].RealizedPnL, 0.0001)
		assert.Equal(t, "TP1", closed[0].CloseReason)

		bus.AssertExpectations(t)
	})

	t.Run("Partial_Close_Full_Quantity_Delegates_To_ClosePosition", func(t *testing.T) {
		store := NewMemPositionStore()
		bus := new(MockBus)
		positions := NewPositions(store, bus, nil)
		userID := testUserID

		pos := &Position{
			ID:         "pos-full-delegate",
			UserID:     userID,
			Symbol:     "BTCUSDT",
			Side:       PositionSideLong,
			Status:     PositionStatusOpen,
			Quantity:   1.0,
			Notional:   50000.0,
			EntryPrice: 50000.0,
		}
		_ = store.Save(ctx, userID, pos)

		bus.On("PublishPositionEvent", ctx, mock.Anything, EventTypeClosed).Return(nil)

		res, err := positions.ClosePartialPosition(ctx, userID, pos.ID, 51000.0, 1.5, "TP_FINAL")
		assert.NoError(t, err)
		assert.NotNil(t, res)
		assert.Equal(t, PositionStatusClosed, res.Status)

		bus.AssertExpectations(t)
	})

	t.Run("Invalid_Quantity_Returns_Error", func(t *testing.T) {
		store := NewMemPositionStore()
		positions := NewPositions(store, nil, nil)

		res, err := positions.ClosePartialPosition(ctx, testUserID, "pos1", 50000.0, 0.0, "TP")
		assert.ErrorIs(t, err, ErrInvalidQuantity)
		assert.Nil(t, res)
	})

	t.Run("Closed_Position_Returns_Error", func(t *testing.T) {
		store := NewMemPositionStore()
		positions := NewPositions(store, nil, nil)
		userID := testUserID

		pos := &Position{
			ID:     "pos-closed-partial",
			UserID: userID,
			Status: PositionStatusClosed,
		}
		_ = store.Save(ctx, userID, pos)

		res, err := positions.ClosePartialPosition(ctx, userID, pos.ID, 50000.0, 0.5, "TP")
		assert.ErrorIs(t, err, ErrPositionClosed)
		assert.Nil(t, res)
	})
}

func TestPositions_ClosePosition_AccumulatesRealizedPnL(t *testing.T) {
	ctx := context.Background()

	// A partial close followed by a full close: the final closed
	// position's RealizedPnL is the sum of both closes, not just the
	// final fraction's P&L.
	store := NewMemPositionStore()
	positions := NewPositions(store, nil, nil)
	userID := testUserID

	pos := &Position{
		ID:         "pos-accumulate-1",
		UserID:     userID,
		Symbol:     "BTCUSDT",
		Side:       PositionSideLong,
		Status:     PositionStatusOpen,
		Quantity:   2.0,
		Size:       2.0,
		Notional:   100000.0,
		Margin:     10000.0,
		EntryPrice: 50000.0,
		FeeRate:    0.001,
		EntryFee:   100.0,
	}
	_ = store.Save(ctx, userID, pos)

	// Partial close of 1.0 BTC at 52000. Paper-only exit slippage
	// (0.001 default, no settings store) resolves the price to
	// 52000 * (1 - 0.001) = 51948.
	// Fraction = 0.5; partial entry fee = 50.0; partial exit fee =
	// 51948 * 1.0 * 0.0005 = 25.974 (default taker rate; see
	// TestPositions_ClosePosition); partial gross = 1948.0;
	// partial realised = 1948.0 - (50 + 25.974) = 1872.026.
	remaining, err := positions.ClosePartialPosition(ctx, userID, pos.ID, 52000.0, 1.0, "TP1")
	assert.NoError(t, err)
	assert.Equal(t, PositionStatusOpen, remaining.Status)
	assert.InDelta(t, 1872.026, remaining.RealizedPnL, 1e-6)

	// Full close of the remaining 1.0 BTC at 52000: the final
	// fraction's realised P&L is again 1872.026, so the returned
	// position holds the total, 3744.052. The stored record carries
	// only this close's fraction, 1872.026.
	closed, err := positions.ClosePosition(ctx, userID, pos.ID, 52000.0, "TP2")
	assert.NoError(t, err)
	assert.Equal(t, PositionStatusClosed, closed.Status)
	// GrossPnL describes the final fraction only.
	assert.InDelta(t, 1948.0, closed.GrossPnL, 1e-6)
	assert.InDelta(t, 3744.052, closed.RealizedPnL, 1e-6)
	assert.InDelta(t, 0.0, closed.UnrealizedPnL, 1e-12)

	stored, err := store.Get(ctx, userID, pos.ID)
	assert.NoError(t, err)
	assert.InDelta(t, 1872.026, stored.RealizedPnL, 1e-6)
}

func TestPositions_ListPositionsClosedSince(t *testing.T) {
	ctx := context.Background()
	now := time.Now()
	since := now.Add(-1 * time.Hour)

	t.Run("Success_RetrievesClosedPositions", func(t *testing.T) {
		store := NewMemPositionStore()
		positions := NewPositions(store, nil, nil)

		pClosedRecent := &Position{
			ID:        "pos1",
			UserID:    testUserID,
			Symbol:    "BTCUSDT",
			Status:    PositionStatusClosed,
			UpdatedAt: now.Add(-30 * time.Minute),
		}
		pClosedOld := &Position{
			ID:        "pos2",
			UserID:    testUserID,
			Symbol:    "ETHUSDT",
			Status:    PositionStatusClosed,
			UpdatedAt: now.Add(-2 * time.Hour),
		}
		pOpen := &Position{
			ID:        "pos3",
			UserID:    testUserID,
			Symbol:    "SOLUSDT",
			Status:    PositionStatusOpen,
			UpdatedAt: now.Add(-10 * time.Minute),
		}
		pClosedOtherUser := &Position{
			ID:        "pos4",
			UserID:    "user2",
			Symbol:    "BTCUSDT",
			Status:    PositionStatusClosed,
			UpdatedAt: now.Add(-15 * time.Minute),
		}

		_ = store.Save(ctx, testUserID, pClosedRecent)
		_ = store.Save(ctx, testUserID, pClosedOld)
		_ = store.Save(ctx, testUserID, pOpen)
		_ = store.Save(ctx, "user2", pClosedOtherUser)

		res, err := positions.ListPositionsClosedSince(ctx, testUserID, since)
		assert.NoError(t, err)
		assert.Len(t, res, 1)
		assert.Equal(t, "pos1", res[0].ID)
	})

	t.Run("Error_PropagatesFromStore", func(t *testing.T) {
		mockStore := new(MockStore)
		positions := NewPositions(mockStore, nil, nil)

		expectedErr := errors.New("db connection failed")
		mockStore.On("ListPositionsClosedSince", ctx, testUserID, since).Return(nil, expectedErr)

		res, err := positions.ListPositionsClosedSince(ctx, testUserID, since)
		assert.Error(t, err)
		assert.Nil(t, res)
		assert.True(t, errors.Is(err, expectedErr))

		mockStore.AssertExpectations(t)
	})
}

func TestPositions_NilPublisherSafety(t *testing.T) {
	ctx := context.Background()
	store := NewMemPositionStore()
	positions := NewPositions(store, nil, nil)

	params := OpenPositionParams{
		UserID:     testUserID,
		Symbol:     "BTCUSDT",
		Side:       PositionSideLong,
		EntryPrice: 50000,
		Notional:   50000.0,
	}

	pos, err := positions.OpenPosition(ctx, params)
	assert.NoError(t, err)
	assert.NotNil(t, pos)

	pos.CurrentPrice = 51000.0
	err = positions.UpdatePosition(ctx, pos)
	assert.NoError(t, err)

	_, err = positions.ClosePosition(ctx, testUserID, pos.ID, 51000.0, "TP")
	assert.NoError(t, err)
}

func TestPositions_NilAndTypedNilStoreHandling(t *testing.T) {
	ctx := context.Background()

	t.Run("Untyped Nil Store", func(t *testing.T) {
		positions := NewPositions(nil, nil, nil)
		err := positions.UpdatePrice(ctx, "BTCUSDT", 50000.0)
		assert.NoError(t, err)

		open, err := positions.ListOpen(ctx, "user1")
		assert.NoError(t, err)
		assert.Empty(t, open)
	})

	t.Run("Typed Nil Pointer Store", func(t *testing.T) {
		var nilStore *MockStore
		positions := NewPositions(nilStore, nil, nil)
		err := positions.UpdatePrice(ctx, "BTCUSDT", 50000.0)
		assert.NoError(t, err)

		open, err := positions.ListOpen(ctx, "user1")
		assert.NoError(t, err)
		assert.Empty(t, open)
	})
}
