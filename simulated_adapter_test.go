package tradewind_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
	"github.com/stretchr/testify/require"
)

type mockPosService struct {
	mock.Mock
}

func (m *mockPosService) OpenPosition(ctx context.Context, params tradewind.OpenPositionParams) (*tradewind.Position, error) {
	args := m.Called(ctx, params)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Position), args.Error(1)
}

func (m *mockPosService) ClosePosition(ctx context.Context, userID, id string, price float64, reason string) (*tradewind.Position, error) {
	args := m.Called(ctx, userID, id, price, reason)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Position), args.Error(1)
}

func (m *mockPosService) ClosePartialPosition(ctx context.Context, userID, id string, price, qty float64, reason string) (*tradewind.Position, error) {
	args := m.Called(ctx, userID, id, price, qty, reason)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Position), args.Error(1)
}

func (m *mockPosService) UpdateStopLoss(ctx context.Context, userID, id string, newStop float64, reason string) (*tradewind.Position, error) {
	args := m.Called(ctx, userID, id, newStop, reason)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Position), args.Error(1)
}

func (m *mockPosService) UpdatePrice(ctx context.Context, symbol string, price float64) error {
	args := m.Called(ctx, symbol, price)

	return args.Error(0)
}

func (m *mockPosService) Get(ctx context.Context, userID, id string) (*tradewind.Position, error) {
	args := m.Called(ctx, userID, id)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Position), args.Error(1)
}

func (m *mockPosService) ListOpen(ctx context.Context, userID string) ([]*tradewind.Position, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*tradewind.Position), args.Error(1)
}

func (m *mockPosService) ListOpenBySymbol(ctx context.Context, userID, symbol string) ([]*tradewind.Position, error) {
	args := m.Called(ctx, userID, symbol)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*tradewind.Position), args.Error(1)
}

func (m *mockPosService) List(ctx context.Context, userID string) ([]*tradewind.Position, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*tradewind.Position), args.Error(1)
}

func (m *mockPosService) ListPositionsClosedSince(ctx context.Context, userID string, since time.Time) ([]*tradewind.Position, error) {
	args := m.Called(ctx, userID, since)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*tradewind.Position), args.Error(1)
}

func (m *mockPosService) UpdatePosition(ctx context.Context, p *tradewind.Position) error {
	args := m.Called(ctx, p)

	return args.Error(0)
}

type mockBus struct {
	mock.Mock
}

func (m *mockBus) PublishOrderEvent(ctx context.Context, o *tradewind.Order, eventType string) error {
	args := m.Called(ctx, o, eventType)

	return args.Error(0)
}

func (m *mockBus) PublishPositionEvent(ctx context.Context, p *tradewind.Position, eventType string) error {
	args := m.Called(ctx, p, eventType)

	return args.Error(0)
}

type adapterMockSettingsStore struct {
	mock.Mock
}

func (m *adapterMockSettingsStore) GetSettings(ctx context.Context, userID string) (*tradewind.Settings, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Settings), args.Error(1)
}

func (m *adapterMockSettingsStore) SaveSettings(ctx context.Context, s *tradewind.Settings) error {
	args := m.Called(ctx, s)

	return args.Error(0)
}

func (m *adapterMockSettingsStore) ListAll(ctx context.Context) ([]*tradewind.Settings, error) {
	args := m.Called(ctx)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*tradewind.Settings), args.Error(1)
}

type mockOrderStore struct {
	mock.Mock
}

func (m *mockOrderStore) SaveOrder(ctx context.Context, userID string, order *tradewind.Order) error {
	args := m.Called(ctx, userID, order)

	return args.Error(0)
}

func (m *mockOrderStore) GetOrder(ctx context.Context, userID, id string) (*tradewind.Order, error) {
	args := m.Called(ctx, userID, id)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Order), args.Error(1)
}

func (m *mockOrderStore) ListOrders(ctx context.Context, userID string) ([]*tradewind.Order, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*tradewind.Order), args.Error(1)
}

func (m *mockOrderStore) ListOpenOrders(ctx context.Context, userID string) ([]*tradewind.Order, error) {
	args := m.Called(ctx, userID)

	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*tradewind.Order), args.Error(1)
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
func newTestAdapter(t *testing.T, ctx context.Context, posService tradewind.PositionService, bus tradewind.Bus, settingsStore tradewind.SettingsStore, opts ...tradewind.Option) *tradewind.SimulatedAdapter {
	t.Helper()
	adapter, err := tradewind.NewSimulatedAdapter(ctx, posService, tradewind.NewRisk(nil, nil, nil), bus, settingsStore, opts...)
	require.NoError(t, err)

	return adapter
}

func TestSimulatedAdapter_PlaceOrder(t *testing.T) {
	ctx := context.Background()

	t.Run("Market order without depth stays NEW", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)
		mockStore := new(mockOrderStore)

		adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil)
		adapter.SetOrderStore(mockStore)
		defer func() {
			_ = adapter.Close()
		}()

		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*tradewind.Position{}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*tradewind.Order{}, nil).Once()
		mockStore.On("SaveOrder", mock.Anything, "user-1", mock.Anything).Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypePlaced).Return(nil).Once()

		// No depth in the book: a market order has nothing to fill
		// against, so it is accepted and stays NEW instead of failing.
		order := &tradewind.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     tradewind.SideBuy,
			Type:     tradewind.OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}

		accepted, err := adapter.PlaceOrder(ctx, order)
		assert.NoError(t, err)
		assert.Equal(t, tradewind.OrderStatusNew, accepted.Status)

		// Let the async match run: with no depth it fills nothing
		// and publishes nothing, so no further mock call may fire.
		time.Sleep(200 * time.Millisecond)

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
		mockBus.AssertExpectations(t)
	})

	t.Run("No reference price fails closed", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)
		mockStore := new(mockOrderStore)

		adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil)
		adapter.SetOrderStore(mockStore)
		defer func() {
			_ = adapter.Close()
		}()

		// No order price and no depth in the book: the funds check
		// cannot price the order, so it fails instead of passing
		// silently. No store call is made: the check fails at price
		// resolution, before loading committed funds.
		order := &tradewind.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     tradewind.SideBuy,
			Type:     tradewind.OrderTypeMarket,
			Quantity: 0.1,
		}

		filled, err := adapter.PlaceOrder(ctx, order)
		assert.ErrorIs(t, err, tradewind.ErrNoReferencePrice)
		assert.Nil(t, filled)

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
		mockBus.AssertExpectations(t)
	})

	t.Run("Store error fails the funds check", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)
		mockStore := new(mockOrderStore)

		adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil)
		adapter.SetOrderStore(mockStore)
		defer func() {
			_ = adapter.Close()
		}()

		mockPos.On("ListOpen", mock.Anything, "user-1").Return(nil, errors.New("position store down")).Once()

		order := &tradewind.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     tradewind.SideBuy,
			Type:     tradewind.OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}

		_, err := adapter.PlaceOrder(ctx, order)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "list open positions")
		assert.NotErrorIs(t, err, tradewind.ErrInsufficientFunds)

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
		mockBus.AssertExpectations(t)
	})

	t.Run("Unknown order type fails", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)
		mockStore := new(mockOrderStore)

		adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil)
		adapter.SetOrderStore(mockStore)
		defer func() {
			_ = adapter.Close()
		}()

		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*tradewind.Position{}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*tradewind.Order{}, nil).Once()
		mockStore.On("SaveOrder", mock.Anything, "user-1", mock.Anything).Return(nil).Twice()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypePlaced).Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypeRejected).Return(nil).Once()

		order := &tradewind.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     tradewind.SideBuy,
			Type:     "STOP_LIMIT",
			Quantity: 0.1,
			Price:    50000.0,
		}

		filled, err := adapter.PlaceOrder(ctx, order)
		assert.ErrorIs(t, err, tradewind.ErrUnsupportedOrderType)
		assert.Nil(t, filled)

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
		mockBus.AssertExpectations(t)
	})

	t.Run("Rejected when halted", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)

		riskManager := tradewind.NewRisk(nil, nil, nil)
		riskManager.Halt(ctx, "manual halt", "MANUAL")

		adapter, err := tradewind.NewSimulatedAdapter(ctx, mockPos, riskManager, mockBus, nil)
		require.NoError(t, err)
		defer func() {
			_ = adapter.Close()
		}()

		order := &tradewind.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Quantity: 1.0,
			Price:    5000.0,
		}

		// The halt check runs before the funds check, so no store
		// call is made; the rejection event carries the prepared
		// order, ID included.
		mockBus.On("PublishOrderEvent", mock.Anything, mock.MatchedBy(func(o *tradewind.Order) bool {
			return o.ID != "" && o.Status == tradewind.OrderStatusRejected
		}), tradewind.OrderEventTypeRejected).Return(nil).Once()

		_, err = adapter.PlaceOrder(ctx, order)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "trading halted")
		mockPos.AssertExpectations(t)
		mockBus.AssertExpectations(t)

		// A halted user with insufficient funds still gets the halt
		// error, not the funds error.
		bigOrder := &tradewind.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Quantity: 1000.0,
			Price:    5000.0,
		}
		mockBus.On("PublishOrderEvent", mock.Anything, mock.MatchedBy(func(o *tradewind.Order) bool {
			return o.ID != "" && o.Status == tradewind.OrderStatusRejected
		}), tradewind.OrderEventTypeRejected).Return(nil).Once()

		_, err = adapter.PlaceOrder(ctx, bigOrder)
		assert.Error(t, err)
		assert.Contains(t, err.Error(), "trading halted")
		assert.NotContains(t, err.Error(), "insufficient")
		mockBus.AssertExpectations(t)
	})

	t.Run("Nil Order", func(t *testing.T) {
		adapter := newTestAdapter(t, ctx, new(mockPosService), nil, nil)
		defer func() {
			_ = adapter.Close()
		}()

		_, err := adapter.PlaceOrder(ctx, nil)
		assert.ErrorIs(t, err, tradewind.ErrOrderNil)
	})

	t.Run("Nil dependencies rejected", func(t *testing.T) {
		_, err := tradewind.NewSimulatedAdapter(ctx, nil, tradewind.NewRisk(nil, nil, nil), nil, nil)
		assert.Error(t, err)

		_, err = tradewind.NewSimulatedAdapter(ctx, new(mockPosService), nil, nil, nil)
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

		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*tradewind.Position{}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*tradewind.Order{}, nil).Once()

		// Notional 50000 exceeds the default 10000 paper-trading funds.
		order := &tradewind.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     tradewind.SideBuy,
			Type:     tradewind.OrderTypeMarket,
			Quantity: 1.0,
			Price:    50000.0,
		}

		_, err := adapter.PlaceOrder(ctx, order)
		assert.ErrorIs(t, err, tradewind.ErrInsufficientFunds)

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
		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*tradewind.Position{{ID: "pos-1", Notional: 9000.0}}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*tradewind.Order{
			{ID: "ord-open", Quantity: 0.05, Price: 50000.0, Status: tradewind.OrderStatusNew},
		}, nil).Once()

		// New order notional 5000; 11500 + 5000 > 10000.
		order := &tradewind.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     tradewind.SideBuy,
			Type:     tradewind.OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}

		_, err := adapter.PlaceOrder(ctx, order)
		assert.ErrorIs(t, err, tradewind.ErrInsufficientFunds)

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
		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*tradewind.Position{{ID: "pos-1", Notional: 4000.0}}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*tradewind.Order{
			{ID: "ord-open", Quantity: 0.02, Price: 50000.0, Status: tradewind.OrderStatusNew},
		}, nil).Once()
		mockStore.On("SaveOrder", mock.Anything, "user-1", mock.Anything).Return(nil).Twice()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypePlaced).Return(nil).Once()
		filledCh := make(chan *tradewind.Order, 1)
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypeFilled).Return(nil).Once().Run(func(args mock.Arguments) {
			filledCh <- args.Get(1).(*tradewind.Order)
		})
		// The book fill emits a fill event; the adapter looks the order
		// up first. Returning not-found keeps the fill's own order.
		mockStore.On("GetOrder", mock.Anything, "user-1", mock.Anything).Return(nil, tradewind.ErrOrderNotFound).Once()

		// New order notional 5000; 5000 + 5000 == 10000 is allowed.
		// Depth for the fill: the funds boundary is the point here,
		// the order still needs a book to fill against.
		require.NoError(t, adapter.ApplyDepth(&tradewind.Depth{
			Symbol:    "BTCUSDT",
			Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
			Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}},
			Timestamp: time.Now(),
		}))

		order := &tradewind.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     tradewind.SideBuy,
			Type:     tradewind.OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}

		accepted, err := adapter.PlaceOrder(ctx, order)
		assert.NoError(t, err)
		assert.Equal(t, tradewind.OrderStatusNew, accepted.Status)

		// The fill arrives asynchronously through the latency buffer.
		filled := waitForFill(t, filledCh)
		assert.Equal(t, tradewind.OrderStatusFilled, filled.Status)

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
		mockBus.AssertExpectations(t)
	})

	t.Run("Priceless open orders are valued at their own symbol's book price", func(t *testing.T) {
		mockPos := new(mockPosService)
		mockBus := new(mockBus)
		mockStore := new(mockOrderStore)

		adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil)
		adapter.SetOrderStore(mockStore)
		defer func() {
			_ = adapter.Close()
		}()

		// No open positions. One open ETH order with no price: 0.5 ETH
		// at the ETH ask of 3000 commits 1500, not 0.5 x the new BTC
		// order's 50000 reference price (25000).
		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*tradewind.Position{}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*tradewind.Order{
			{ID: "ord-eth", Symbol: "ETHUSDT", Side: tradewind.SideBuy, Quantity: 0.5, Status: tradewind.OrderStatusNew},
		}, nil).Once()
		mockStore.On("SaveOrder", mock.Anything, "user-1", mock.Anything).Return(nil).Twice()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypePlaced).Return(nil).Once()
		filledCh := make(chan *tradewind.Order, 1)
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypeFilled).Return(nil).Once().Run(func(args mock.Arguments) {
			filledCh <- args.Get(1).(*tradewind.Order)
		})
		// The book fill emits a fill event; the adapter looks the order
		// up first. Returning not-found keeps the fill's own order.
		mockStore.On("GetOrder", mock.Anything, "user-1", mock.Anything).Return(nil, tradewind.ErrOrderNotFound).Once()

		// Depth for both books: ETH ask 3000 for the funds check, BTC
		// ask 50100 for the fill.
		require.NoError(t, adapter.ApplyDepth(&tradewind.Depth{
			Symbol:    "ETHUSDT",
			Bids:      []tradewind.Level{{Price: 2990, Quantity: 10}},
			Asks:      []tradewind.Level{{Price: 3000, Quantity: 10}},
			Timestamp: time.Now(),
		}))
		require.NoError(t, adapter.ApplyDepth(&tradewind.Depth{
			Symbol:    "BTCUSDT",
			Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
			Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}},
			Timestamp: time.Now(),
		}))

		// New order notional 5000; 1500 + 5000 = 6500 <= 10000, so the
		// funds check passes and the order fills.
		order := &tradewind.Order{
			UserID:   "user-1",
			Symbol:   "BTCUSDT",
			Side:     tradewind.SideBuy,
			Type:     tradewind.OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}

		accepted, err := adapter.PlaceOrder(ctx, order)
		assert.NoError(t, err)
		assert.Equal(t, tradewind.OrderStatusNew, accepted.Status)

		// The fill arrives asynchronously through the latency buffer.
		filled := waitForFill(t, filledCh)
		assert.Equal(t, tradewind.OrderStatusFilled, filled.Status)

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
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypePlaced).Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypeRejected).Return(nil).Once()

		// Notional 250000 far exceeds paper-trading funds, but reduce-only
		// orders are exempt from the check. The engine rejects it for
		// lack of a position; the point here is that the rejection is
		// not an insufficient-funds rejection.
		order := &tradewind.Order{
			UserID:     "user-1",
			Symbol:     "BTCUSDT",
			Side:       tradewind.SideSell,
			Type:       tradewind.OrderTypeMarket,
			Quantity:   5.0,
			Price:      50000.0,
			ReduceOnly: true,
		}

		_, err := adapter.PlaceOrder(ctx, order)
		assert.Error(t, err)
		assert.NotErrorIs(t, err, tradewind.ErrInsufficientFunds)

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
		allPositions := []*tradewind.Position{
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

	pe := tradewind.NewPaperMatchingEngine(ctx, &tradewind.PaperEngineConfig{
		MakerFeeRate: 0.0002,
		TakerFeeRate: 0.0005,
	})
	adapter := newTestAdapter(t, ctx, mockPos, mockBus, nil, tradewind.WithPaperEngine(pe))
	adapter.SetOrderStore(mockStore)
	defer func() {
		_ = adapter.Close()
	}()

	t.Run("CancelOrder", func(t *testing.T) {
		// Place a limit order first so the paper-trading engine has it registered
		limitOrder := &tradewind.Order{
			ID:          "oid-1",
			UserID:      "user-1",
			Symbol:      "BTCUSDT",
			Side:        tradewind.SideBuy,
			Type:        tradewind.OrderTypeLimit,
			Quantity:    0.1,
			Price:       40000.0,
			TimeInForce: tradewind.TimeInForceGTC,
		}
		mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*tradewind.Position{}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "user-1").Return([]*tradewind.Order{}, nil).Once()
		mockStore.On("SaveOrder", mock.Anything, "user-1", mock.Anything).Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypePlaced).Return(nil).Once()
		_, err := adapter.PlaceOrder(ctx, limitOrder)
		require.NoError(t, err)

		mockStore.On("CancelOrder", mock.Anything, "", "oid-1").Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.MatchedBy(func(o *tradewind.Order) bool {
			return o.ID == "oid-1" && o.Status == tradewind.OrderStatusCancelled
		}), tradewind.OrderEventTypeCancelled).Return(nil).Once()

		canceled, err := adapter.CancelOrder(ctx, "oid-1")
		assert.NoError(t, err)
		assert.Equal(t, "oid-1", canceled.ID)
		assert.Equal(t, tradewind.OrderStatusCancelled, canceled.Status)

		mockPos.AssertExpectations(t)
		mockStore.AssertExpectations(t)
		mockBus.AssertExpectations(t)
	})

	t.Run("GetOrderStatus from store", func(t *testing.T) {
		storedOrder := &tradewind.Order{
			ID:     "oid-2",
			Symbol: "BTCUSDT",
			Status: tradewind.OrderStatusNew,
		}
		mockStore.On("GetOrder", ctx, "", "oid-2").Return(storedOrder, nil).Once()

		order, err := adapter.GetOrderStatus(ctx, "oid-2")
		assert.NoError(t, err)
		assert.Equal(t, "oid-2", order.ID)
		assert.Equal(t, tradewind.OrderStatusNew, order.Status)
	})

	t.Run("GetOrderStatus unknown order returns ErrOrderNotFound", func(t *testing.T) {
		mockStore.On("GetOrder", ctx, "", "oid-3").Return(nil, tradewind.ErrOrderNotFound).Once()

		order, err := adapter.GetOrderStatus(ctx, "oid-3")
		assert.ErrorIs(t, err, tradewind.ErrOrderNotFound)
		assert.Nil(t, order)
	})

	t.Run("Execute wrapper", func(t *testing.T) {
		mockPos.On("ListOpen", mock.Anything, "u1").Return([]*tradewind.Position{}, nil).Once()
		mockStore.On("ListOpenOrders", mock.Anything, "u1").Return([]*tradewind.Order{}, nil).Once()
		mockStore.On("SaveOrder", mock.Anything, "u1", mock.Anything).Return(nil).Once()
		mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypePlaced).Return(nil).Once()

		// With no depth the market order is accepted and stays NEW
		// instead of failing synchronously.
		order := &tradewind.Order{UserID: "u1", Symbol: "BTCUSDT", Quantity: 0.1, Price: 50000.0, Side: tradewind.SideBuy, Type: tradewind.OrderTypeMarket}
		res, err := adapter.Execute(ctx, order)
		assert.NoError(t, err)
		assert.Equal(t, tradewind.OrderStatusNew, res.Status)

		// Let the async match run: with no depth it fills nothing
		// and publishes nothing, so no further mock call may fire.
		time.Sleep(200 * time.Millisecond)
	})

	t.Run("WithPaperEngineConfig Option", func(t *testing.T) {
		customAdapter := newTestAdapter(t, ctx, new(mockPosService), nil, nil, tradewind.WithPaperEngineConfig(&tradewind.PaperEngineConfig{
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
		assert.ErrorIs(t, err, tradewind.ErrInvalidDepth)
	})

	t.Run("ApplyDepth without an engine errors", func(t *testing.T) {
		var noEngine tradewind.SimulatedAdapter
		err := noEngine.ApplyDepth(&tradewind.Depth{Symbol: "BTCUSDT"})
		assert.ErrorIs(t, err, tradewind.ErrNoPaperEngine)
	})

	t.Run("ApplyDepth updates order book", func(t *testing.T) {
		depth := &tradewind.Depth{
			Symbol: "BTCUSDT",
			Bids: []tradewind.Level{
				{Price: 49950.0, Quantity: 3.0},
			},
			Asks: []tradewind.Level{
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

	depth := &tradewind.Depth{
		Symbol: "BTCUSDT",
		Asks: []tradewind.Level{
			{Price: 50000.0, Quantity: 1.0},
			{Price: 50100.0, Quantity: 2.0},
			{Price: 50200.0, Quantity: 5.0},
		},
		Bids: []tradewind.Level{
			{Price: 49900.0, Quantity: 2.0},
		},
	}
	err := adapter.ApplyDepth(depth)
	require.NoError(t, err)

	order := &tradewind.Order{
		UserID:   "user-1",
		Symbol:   "BTCUSDT",
		Side:     tradewind.SideBuy,
		Type:     tradewind.OrderTypeMarket,
		Quantity: 2.5,
		Price:    50000.0,
	}

	// The funds check and the engine's per-order fee resolution each
	// load the settings once.
	mockSettings.On("GetSettings", mock.Anything, "user-1").Return(&tradewind.Settings{InitialFunds: 1000000.0}, nil).Twice()
	mockPos.On("ListOpen", mock.Anything, "user-1").Return([]*tradewind.Position{}, nil).Once()
	mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypePlaced).Return(nil).Once()
	filledCh := make(chan *tradewind.Order, 1)
	mockBus.On("PublishOrderEvent", mock.Anything, mock.Anything, tradewind.OrderEventTypeFilled).Return(nil).Once().Run(func(args mock.Arguments) {
		filledCh <- args.Get(1).(*tradewind.Order)
	})

	accepted, err := adapter.PlaceOrder(ctx, order)
	assert.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, accepted.Status)

	// The fill arrives asynchronously through the latency buffer.
	filled := waitForFill(t, filledCh)
	assert.Equal(t, tradewind.OrderStatusFilled, filled.Status)
	assert.Equal(t, 2.5, filled.FilledQty)
	assert.GreaterOrEqual(t, filled.AvgFillPrice, 50060.0)

	mockSettings.AssertExpectations(t)
	mockPos.AssertExpectations(t)
	mockBus.AssertExpectations(t)
}

func TestSimulatedAdapter_MarketOrderPartialFillCancelsRemainder(t *testing.T) {
	ctx := context.Background()
	userID := "user-1"

	settings := tradewind.NewDefaultSettings(userID)
	settings.InitialFunds = 3000000
	settingsStore := tradewind.NewMemSettingsStore()
	require.NoError(t, settingsStore.SaveSettings(ctx, settings))

	posStore := tradewind.NewMemPositionStore()
	orderStore := tradewind.NewMemOrderStore()

	positions := tradewind.NewPositions(posStore, nil, nil)
	positions.SetSettingsStore(settingsStore)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	require.NoError(t, err)
	defer func() { _ = adapter.Close() }()
	adapter.SetOrderStore(orderStore)

	// The book holds 30 units on the ask side.
	require.NoError(t, adapter.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
		Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}, {Price: 50101, Quantity: 20}},
		Timestamp: time.Now(),
	}))

	// A buy for 40 units fills the 30 available; the remaining 10
	// are cancelled, so the order ends in a terminal state instead of
	// staying partially filled.
	order, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:   userID,
		Symbol:   "BTCUSDT",
		Side:     tradewind.SideBuy,
		Type:     tradewind.OrderTypeMarket,
		Quantity: 40.0,
		Price:    50000,
	})
	require.NoError(t, err)
	assert.Equal(t, tradewind.OrderStatusNew, order.Status)

	// The fill arrives asynchronously through the latency buffer.
	// The stored order agrees: cancelled, with the partial fill kept.
	stored := waitForOrderStatus(t, adapter, order.ID, tradewind.OrderStatusCancelled)
	assert.Equal(t, 30.0, stored.FilledQty)
}

// waitForFill waits for an async fill publish captured on a channel,
// failing the test on timeout.
func waitForFill(t *testing.T, ch <-chan *tradewind.Order) *tradewind.Order {
	t.Helper()
	select {
	case filled := <-ch:
		return filled
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the async fill")
		return nil
	}
}

// waitForOrderStatus polls GetOrderStatus until the order reaches one of
// the wanted statuses, or fails the test on timeout. Orders fill
// asynchronously through the latency buffer, so their terminal status
// is only visible after a short wait.
func waitForOrderStatus(t *testing.T, adapter *tradewind.SimulatedAdapter, orderID string, want ...tradewind.OrderStatus) *tradewind.Order {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		stored, err := adapter.GetOrderStatus(ctx, orderID)
		if err == nil {
			for _, w := range want {
				if stored.Status == w {
					return stored
				}
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("order %s did not reach status %v in time", orderID, want)
	return nil
}

func TestSimulatedAdapter_IOCLimitPartialFillCancelsRemainder(t *testing.T) {
	ctx := context.Background()
	userID := "user-1"

	settings := tradewind.NewDefaultSettings(userID)
	settings.InitialFunds = 3000000
	settingsStore := tradewind.NewMemSettingsStore()
	require.NoError(t, settingsStore.SaveSettings(ctx, settings))

	posStore := tradewind.NewMemPositionStore()
	orderStore := tradewind.NewMemOrderStore()

	positions := tradewind.NewPositions(posStore, nil, nil)
	positions.SetSettingsStore(settingsStore)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	require.NoError(t, err)
	defer func() { _ = adapter.Close() }()
	adapter.SetOrderStore(orderStore)

	// The book holds 30 units on the ask side.
	require.NoError(t, adapter.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
		Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}, {Price: 50101, Quantity: 20}},
		Timestamp: time.Now(),
	}))

	// A crossing IOC buy for 40 units fills the 30 available; the
	// remaining 10 are cancelled by the engine, so the stored order
	// must agree instead of staying partially filled.
	order, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:      userID,
		Symbol:      "BTCUSDT",
		Side:        tradewind.SideBuy,
		Type:        tradewind.OrderTypeLimit,
		TimeInForce: tradewind.TimeInForceIOC,
		Quantity:    40.0,
		Price:       50200,
	})
	require.NoError(t, err)

	stored := waitForOrderStatus(t, adapter, order.ID, tradewind.OrderStatusCancelled)
	assert.Equal(t, 30.0, stored.FilledQty)
}

func TestSimulatedAdapter_FillPopulatesOrderFeeAndNotional(t *testing.T) {
	ctx := context.Background()
	userID := "user-1"

	settings := tradewind.NewDefaultSettings(userID)
	settings.InitialFunds = 3000000
	settingsStore := tradewind.NewMemSettingsStore()
	require.NoError(t, settingsStore.SaveSettings(ctx, settings))

	posStore := tradewind.NewMemPositionStore()
	orderStore := tradewind.NewMemOrderStore()

	positions := tradewind.NewPositions(posStore, nil, nil)
	positions.SetSettingsStore(settingsStore)
	risk := tradewind.NewRisk(posStore, settingsStore, nil)

	adapter, err := tradewind.NewSimulatedAdapter(ctx, positions, risk, nil, settingsStore)
	require.NoError(t, err)
	defer func() { _ = adapter.Close() }()
	adapter.SetOrderStore(orderStore)

	require.NoError(t, adapter.ApplyDepth(&tradewind.Depth{
		Symbol:    "BTCUSDT",
		Bids:      []tradewind.Level{{Price: 50000, Quantity: 10}},
		Asks:      []tradewind.Level{{Price: 50100, Quantity: 10}},
		Timestamp: time.Now(),
	}))

	order, err := adapter.PlaceOrder(ctx, &tradewind.Order{
		UserID:   userID,
		Symbol:   "BTCUSDT",
		Side:     tradewind.SideBuy,
		Type:     tradewind.OrderTypeMarket,
		Quantity: 2.0,
		Price:    50000,
	})
	require.NoError(t, err)

	// Market orders fill asynchronously through the latency buffer.
	order = waitForOrderStatus(t, adapter, order.ID, tradewind.OrderStatusFilled)
	assert.InDelta(t, 2.0*order.AvgFillPrice, order.Notional, 1e-9)
	assert.InDelta(t, order.Notional*0.0005, order.Fee, 1e-9)

	// The stored order carries the same fee and filled notional.
	stored, err := adapter.GetOrderStatus(ctx, order.ID)
	require.NoError(t, err)
	assert.InDelta(t, order.Notional, stored.Notional, 1e-9)
	assert.InDelta(t, order.Fee, stored.Fee, 1e-9)
}
