package papertrade_test

import (
	"context"
	"testing"
	"time"

	"github.com/alibaqbani/papertrade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type mockPosService struct {
	mock.Mock
}

func (m *mockPosService) OpenPosition(ctx context.Context, params papertrade.OpenPositionParams) (*papertrade.Position, error) {
	args := m.Called(ctx, params)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Position), args.Error(1)
}

func (m *mockPosService) ClosePosition(ctx context.Context, userID, id string, price float64, reason string) (*papertrade.Position, error) {
	args := m.Called(ctx, userID, id, price, reason)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Position), args.Error(1)
}

func (m *mockPosService) ClosePartialPosition(ctx context.Context, userID, id string, price, qty float64, reason string) (*papertrade.Position, error) {
	args := m.Called(ctx, userID, id, price, qty, reason)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Position), args.Error(1)
}

func (m *mockPosService) UpdateStopLoss(ctx context.Context, userID, id string, newStop float64, reason string) (*papertrade.Position, error) {
	args := m.Called(ctx, userID, id, newStop, reason)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Position), args.Error(1)
}

func (m *mockPosService) UpdatePrice(ctx context.Context, symbol string, price float64) error {
	args := m.Called(ctx, symbol, price)

	return args.Error(0)
}

func (m *mockPosService) Get(ctx context.Context, userID, id string) (*papertrade.Position, error) {
	args := m.Called(ctx, userID, id)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Position), args.Error(1)
}

func (m *mockPosService) ListOpen(ctx context.Context, userID string) ([]*papertrade.Position, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*papertrade.Position), args.Error(1)
}

func (m *mockPosService) ListOpenBySymbol(ctx context.Context, userID, symbol string) ([]*papertrade.Position, error) {
	args := m.Called(ctx, userID, symbol)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*papertrade.Position), args.Error(1)
}

func (m *mockPosService) List(ctx context.Context, userID string) ([]*papertrade.Position, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*papertrade.Position), args.Error(1)
}

func (m *mockPosService) ListPositionsClosedSince(ctx context.Context, userID string, since time.Time) ([]*papertrade.Position, error) {
	args := m.Called(ctx, userID, since)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*papertrade.Position), args.Error(1)
}

func (m *mockPosService) UpdatePosition(ctx context.Context, p *papertrade.Position) error {
	args := m.Called(ctx, p)

	return args.Error(0)
}

type mockBus struct {
	mock.Mock
}

func (m *mockBus) PublishOrderEvent(ctx context.Context, o *papertrade.Order, eventType string) error {
	args := m.Called(ctx, o, eventType)

	return args.Error(0)
}

func (m *mockBus) PublishPositionEvent(ctx context.Context, p *papertrade.Position, eventType string) error {
	args := m.Called(ctx, p, eventType)

	return args.Error(0)
}

type adapterMockSettingsStore struct {
	mock.Mock
}

func (m *adapterMockSettingsStore) GetSettings(ctx context.Context, userID string) (*papertrade.Settings, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Settings), args.Error(1)
}

func (m *adapterMockSettingsStore) SaveSettings(ctx context.Context, s *papertrade.Settings) error {
	args := m.Called(ctx, s)

	return args.Error(0)
}

func (m *adapterMockSettingsStore) ListAll(ctx context.Context) ([]*papertrade.Settings, error) {
	args := m.Called(ctx)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*papertrade.Settings), args.Error(1)
}

func (m *adapterMockSettingsStore) GetSettingsBySymbol(
	ctx context.Context,
	exchange string,
	symbol string,
) ([]*papertrade.Settings, error) {
	args := m.Called(ctx, exchange, symbol)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*papertrade.Settings), args.Error(1)
}

type mockOrderStore struct {
	mock.Mock
}

func (m *mockOrderStore) SaveOrder(ctx context.Context, userID string, order *papertrade.Order) error {
	args := m.Called(ctx, userID, order)

	return args.Error(0)
}

func (m *mockOrderStore) GetOrder(ctx context.Context, userID, id string) (*papertrade.Order, error) {
	args := m.Called(ctx, userID, id)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Order), args.Error(1)
}

func (m *mockOrderStore) ListOrders(ctx context.Context, userID string) ([]*papertrade.Order, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*papertrade.Order), args.Error(1)
}

func (m *mockOrderStore) ListOpenOrders(ctx context.Context, userID string) ([]*papertrade.Order, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*papertrade.Order), args.Error(1)
}

func (m *mockOrderStore) CancelOrder(ctx context.Context, userID, id string) error {
	args := m.Called(ctx, userID, id)

	return args.Error(0)
}

func (m *mockOrderStore) DeleteOrder(ctx context.Context, userID, id string) error {
	args := m.Called(ctx, userID, id)

	return args.Error(0)
}

// newTestAdapter builds an adapter with a fresh risk manager and the
// given collaborators. Bus and settings store may be nil.
func newTestAdapter(t *testing.T, ctx context.Context, posService papertrade.PositionService, bus papertrade.Bus, settingsStore papertrade.SettingsStore, opts ...papertrade.Option) *papertrade.SimulatedAdapter {
	t.Helper()
	adapter, err := papertrade.NewSimulatedAdapter(ctx, posService, papertrade.NewRisk(nil, nil, nil), bus, settingsStore, opts...)
	require.NoError(t, err)

	return adapter
}

func TestSimulatedAdapter_PlaceOrder(t *testing.T) {
	ctx := context.Background()

	t.Run("Success", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)
		mockStore := new(mockOrderStore)

		adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil)
		adapter.SetOrderStore(mockStore)
		defer func() {
			_ = adapter.Close()
		}()

		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*papertrade.Position{}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*papertrade.Order{}, nil).Once()
		mockStore.On("SaveOrder", mock.Anything, "user-1", mock.Anything).Return(nil).Twice()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypePlaced).Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypeFilled).Return(nil).Once()

		order := &papertrade.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     papertrade.SideBuy,
			Type:     papertrade.OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}

		filled, err := adapter.PlaceOrder(ctx, order)
		assert.NoError(t, err)
		assert.Equal(t, papertrade.OrderStatusFilled, filled.Status)
		assert.Equal(t, 0.1, filled.FilledQty)
		assert.InDelta(t, 50000.0, filled.AvgFillPrice, 100.0)
		assert.NotEmpty(t, filled.ID)
		assert.False(t, filled.UpdatedAt.IsZero())

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
		mockBus.AssertExpectations(t)
	})

	t.Run("Rejected when halted", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)

		riskManager := papertrade.NewRisk(nil, nil, nil)
		riskManager.Halt(ctx, "manual halt", "MANUAL")

		adapter, err := papertrade.NewSimulatedAdapter(ctx, mockPos, riskManager, mockBus, nil)
		require.NoError(t, err)
		defer func() {
			_ = adapter.Close()
		}()

		order := &papertrade.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Quantity: 1.0,
		}

		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypeRejected).Return(nil).Once()

		_, err = adapter.PlaceOrder(ctx, order)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "trading halted")
		mockBus.AssertExpectations(t)
	})

	t.Run("Nil Order", func(t *testing.T) {
		adapter := newTestAdapter(t, ctx, new(mockPosService), nil, nil)
		defer func() {
			_ = adapter.Close()
		}()

		_, err := adapter.PlaceOrder(ctx, nil)
		assert.ErrorIs(t, err, papertrade.ErrOrderNil)
	})

	t.Run("Nil dependencies rejected", func(t *testing.T) {
		_, err := papertrade.NewSimulatedAdapter(ctx, nil, papertrade.NewRisk(nil, nil, nil), nil, nil)
		assert.Error(t, err)

		_, err = papertrade.NewSimulatedAdapter(ctx, new(mockPosService), nil, nil, nil)
		assert.Error(t, err)
	})

	t.Run("Insufficient funds", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)
		mockStore := new(mockOrderStore)

		adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil)
		adapter.SetOrderStore(mockStore)
		defer func() {
			_ = adapter.Close()
		}()

		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*papertrade.Position{}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*papertrade.Order{}, nil).Once()

		// Notional 50000 exceeds the default 10000 paper funds.
		order := &papertrade.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     papertrade.SideBuy,
			Type:     papertrade.OrderTypeMarket,
			Quantity: 1.0,
			Price:    50000.0,
		}

		_, err := adapter.PlaceOrder(ctx, order)
		assert.ErrorIs(t, err, papertrade.ErrInsufficientFunds)

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
	})

	t.Run("Insufficient funds with committed positions and orders", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)
		mockStore := new(mockOrderStore)

		adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil)
		adapter.SetOrderStore(mockStore)
		defer func() {
			_ = adapter.Close()
		}()

		// Committed: 9000 (open position) + 2500 (open order) = 11500.
		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*papertrade.Position{{ID: "pos-1", Notional: 9000.0}}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*papertrade.Order{
			{ID: "ord-open", Quantity: 0.05, Price: 50000.0, Status: papertrade.OrderStatusNew},
		}, nil).Once()

		// New order notional 5000; 11500 + 5000 > 10000.
		order := &papertrade.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     papertrade.SideBuy,
			Type:     papertrade.OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}

		_, err := adapter.PlaceOrder(ctx, order)
		assert.ErrorIs(t, err, papertrade.ErrInsufficientFunds)

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
	})

	t.Run("Sufficient funds at the boundary", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)
		mockStore := new(mockOrderStore)

		adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil)
		adapter.SetOrderStore(mockStore)
		defer func() {
			_ = adapter.Close()
		}()

		// Committed: 4000 (open position) + 1000 (open order) = 5000.
		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*papertrade.Position{{ID: "pos-1", Notional: 4000.0}}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*papertrade.Order{
			{ID: "ord-open", Quantity: 0.02, Price: 50000.0, Status: papertrade.OrderStatusNew},
		}, nil).Once()
		mockStore.On("SaveOrder", mock.Anything, "user-1", mock.Anything).Return(nil).Twice()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypePlaced).Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypeFilled).Return(nil).Once()

		// New order notional 5000; 5000 + 5000 == 10000 is allowed.
		order := &papertrade.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     papertrade.SideBuy,
			Type:     papertrade.OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}

		filled, err := adapter.PlaceOrder(ctx, order)
		assert.NoError(t, err)
		assert.Equal(t, papertrade.OrderStatusFilled, filled.Status)

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
		mockBus.AssertExpectations(t)
	})

	t.Run("ReduceOnly skips the funds check", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)
		mockStore := new(mockOrderStore)

		adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil)
		adapter.SetOrderStore(mockStore)
		defer func() {
			_ = adapter.Close()
		}()

		// No ListOpen/ListOpenOrders expectations: the funds check must
		// not run for a reduce-only order, so any such call fails the test.
		mockStore.On("SaveOrder", mock.Anything, "user-1", mock.Anything).Return(nil).Twice()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypePlaced).Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypeRejected).Return(nil).Once()

		// Notional 250000 far exceeds paper funds, but reduce-only
		// orders are exempt from the check. The engine rejects it for
		// lack of a position; the point here is that the rejection is
		// not an insufficient-funds rejection.
		order := &papertrade.Order{
			UserID:     "user-1",
			Symbol:     "BTCUSDT",
			Side:       papertrade.SideSell,
			Type:       papertrade.OrderTypeMarket,
			Quantity:   5.0,
			Price:      50000.0,
			ReduceOnly: true,
		}

		_, err := adapter.PlaceOrder(ctx, order)
		assert.Error(t, err)
		assert.NotErrorIs(t, err, papertrade.ErrInsufficientFunds)

		mockStore.AssertExpectations(t)
		mockBus.AssertExpectations(t)
	})
}

func TestSimulatedAdapter_FetchPositions(t *testing.T) {
	mockPos := new(mockPosService)
	ctx := context.Background()

	adapter := newTestAdapter(t, ctx, mockPos, nil, nil)
	defer func() {
		_ = adapter.Close()
	}()

	t.Run("Returns all open positions", func(t *testing.T) {
		allPositions := []*papertrade.Position{
			{ID: "1"},
			{ID: "2"},
			{ID: "3"},
		}

		mockPos.On("ListOpen", ctx, "user-1").Return(allPositions, nil).Once()

		results, err := adapter.FetchPositions(ctx, "user-1")
		assert.NoError(t, err)
		assert.Len(t, results, 3)
		assert.Equal(t, "1", results[0].ID)
		assert.Equal(t, "2", results[1].ID)
		assert.Equal(t, "3", results[2].ID)

		mockPos.AssertExpectations(t)
	})
}

func TestSimulatedAdapter_OtherMethods(t *testing.T) {
	mockPos := new(mockPosService)
	mockStore := new(mockOrderStore)
	mockBus := new(mockBus)
	ctx := context.Background()

	pe := papertrade.NewPaperMatchingEngine(ctx, &papertrade.PaperEngineConfig{
		MakerFeeRate: 0.0002,
		TakerFeeRate: 0.0005,
	})
	adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil, papertrade.WithPaperEngine(pe))
	adapter.SetOrderStore(mockStore)
	defer func() {
		_ = adapter.Close()
	}()

	t.Run("CancelOrder", func(t *testing.T) {
		// Place a limit order first so paper matching engine has it registered
		limitOrder := &papertrade.Order{
			ID:          "oid-1",
			UserID:      "user-1",
			Symbol:      "BTCUSDT",
			Side:        papertrade.SideBuy,
			Type:        papertrade.OrderTypeLimit,
			Quantity:    0.1,
			Price:       40000.0,
			TimeInForce: papertrade.TimeInForceGTC,
		}
		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*papertrade.Position{}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*papertrade.Order{}, nil).Once()
		mockStore.On("SaveOrder", mock.Anything, "user-1", mock.Anything).Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypePlaced).Return(nil).Once()
		_, err := adapter.PlaceOrder(ctx, limitOrder)
		require.NoError(t, err)

		mockStore.On("CancelOrder", mock.Anything, "", "oid-1").Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.MatchedBy(func(o *papertrade.Order) bool {
			return o.ID == "oid-1" && o.Status == papertrade.OrderStatusCancelled
		}), papertrade.OrderEventTypeCancelled).Return(nil).Once()

		canceled, err := adapter.CancelOrder(ctx, "oid-1")
		assert.NoError(t, err)
		assert.Equal(t, "oid-1", canceled.ID)
		assert.Equal(t, papertrade.OrderStatusCancelled, canceled.Status)

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
		mockBus.AssertExpectations(t)
	})

	t.Run("GetOrderStatus from store", func(t *testing.T) {
		storedOrder := &papertrade.Order{
			ID:     "oid-2",
			Symbol: "BTCUSDT",
			Status: papertrade.OrderStatusNew,
		}
		mockStore.On("GetOrder", ctx, "", "oid-2").Return(storedOrder, nil).Once()

		order, err := adapter.GetOrderStatus(ctx, "oid-2")
		assert.NoError(t, err)
		assert.Equal(t, "oid-2", order.ID)
		assert.Equal(t, papertrade.OrderStatusNew, order.Status)
	})

	t.Run("GetOrderStatus fallback", func(t *testing.T) {
		mockStore.On("GetOrder", ctx, "", "oid-3").Return(nil, papertrade.ErrOrderNotFound).Once()

		order, err := adapter.GetOrderStatus(ctx, "oid-3")
		assert.NoError(t, err)
		assert.Equal(t, "oid-3", order.ID)
		assert.Equal(t, papertrade.OrderStatusFilled, order.Status)
	})

	t.Run("Execute wrapper", func(t *testing.T) {
		mockPos.On("ListOpen", mock.Anything, "u1").Return([]*papertrade.Position{}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "u1").Return([]*papertrade.Order{}, nil).Once()
		mockStore.On("SaveOrder", mock.Anything, "u1", mock.Anything).Return(nil).Twice()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypePlaced).Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypeFilled).Return(nil).Once()

		order := &papertrade.Order{UserID: "u1", Symbol: "BTCUSDT", Quantity: 0.1, Price: 50000.0, Side: papertrade.SideBuy, Type: papertrade.OrderTypeMarket}
		res, err := adapter.Execute(ctx, order)
		assert.NoError(t, err)
		assert.Equal(t, papertrade.OrderStatusFilled, res.Status)
	})

	t.Run("WithPaperEngineConfig Option", func(t *testing.T) {
		customAdapter := newTestAdapter(t, ctx, new(mockPosService), nil, nil, papertrade.WithPaperEngineConfig(&papertrade.PaperEngineConfig{
			MakerFeeRate: 0.0001,
		}))
		defer func() {
			_ = customAdapter.Close()
		}()

		assert.NotNil(t, customAdapter.PaperEngine())
	})
}

func TestSimulatedAdapter_ApplyDepth(t *testing.T) {
	adapter := newTestAdapter(t, context.Background(), new(mockPosService), nil, nil)
	defer func() {
		_ = adapter.Close()
	}()

	t.Run("ApplyDepth nil depth", func(t *testing.T) {
		err := adapter.ApplyDepth(nil)
		assert.ErrorIs(t, err, papertrade.ErrInvalidDepth)
	})

	t.Run("ApplyDepth updates order book", func(t *testing.T) {
		depth := &papertrade.Depth{
			Symbol: "BTCUSDT",
			Bids: []papertrade.Level{
				{Price: 49950.0, Quantity: 3.0},
			},
			Asks: []papertrade.Level{
				{Price: 50050.0, Quantity: 4.0},
			},
		}

		err := adapter.ApplyDepth(depth)
		assert.NoError(t, err)

		bestBid, bestAsk := adapter.PaperEngine().BestBidAsk()
		assert.Equal(t, 49950.0, bestBid)
		assert.Equal(t, 50050.0, bestAsk)
	})
}

func TestSimulatedAdapter_MultiLevelOrderBookExecution(t *testing.T) {
	mockPos := new(mockPosService)
	mockBus := new(mockBus)
	mockSettings := new(adapterMockSettingsStore)
	ctx := context.Background()

	adapter := newTestAdapter(t, ctx, mockPos, mockBus, mockSettings)
	defer func() {
		_ = adapter.Close()
	}()

	depth := &papertrade.Depth{
		Symbol: "BTCUSDT",
		Asks: []papertrade.Level{
			{Price: 50000.0, Quantity: 1.0},
			{Price: 50100.0, Quantity: 2.0},
			{Price: 50200.0, Quantity: 5.0},
		},
		Bids: []papertrade.Level{
			{Price: 49900.0, Quantity: 2.0},
		},
	}
	err := adapter.ApplyDepth(depth)
	require.NoError(t, err)

	order := &papertrade.Order{
		UserID:   "user-1",
		Symbol:   "BTCUSDT",
		Side:     papertrade.SideBuy,
		Type:     papertrade.OrderTypeMarket,
		Quantity: 2.5,
		Price:    50000.0,
	}

	mockSettings.On("GetSettings", mock.Anything, "user-1").Return(&papertrade.Settings{InitialFunds: 1000000.0}, nil).Once()
	mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*papertrade.Position{}, nil).Once()
	mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypePlaced).Return(nil).Once()
	mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, papertrade.OrderEventTypeFilled).Return(nil).Once()

	filled, err := adapter.PlaceOrder(ctx, order)
	assert.NoError(t, err)
	assert.Equal(t, papertrade.OrderStatusFilled, filled.Status)
	assert.Equal(t, 2.5, filled.FilledQty)
	assert.GreaterOrEqual(t, filled.AvgFillPrice, 50060.0)

	mockSettings.AssertExpectations(t)
	mockPos.AssertExpectations(t)
	mockBus.AssertExpectations(t)
}
