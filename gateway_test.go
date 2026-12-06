package papertrade

import (
	"context"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// MockExecutionGateway is a mock implementation of ExecutionAdapter and
// ExecutionService.
type MockExecutionGateway struct {
	mock.Mock
}

var (
	_ ExecutionAdapter = (*MockExecutionGateway)(nil)
	_ ExecutionService = (*MockExecutionGateway)(nil)
)

func (m *MockExecutionGateway) PlaceOrder(ctx context.Context, order *Order) (*Order, error) {
	args := m.Called(ctx, order)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*Order), args.Error(1)
}

func (m *MockExecutionGateway) FetchPositions(ctx context.Context, userID string) ([]*Position, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*Position), args.Error(1)
}

func (m *MockExecutionGateway) CancelOrder(ctx context.Context, orderID string) (*Order, error) {
	args := m.Called(ctx, orderID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*Order), args.Error(1)
}

func (m *MockExecutionGateway) GetOrderStatus(ctx context.Context, orderID string) (*Order, error) {
	args := m.Called(ctx, orderID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*Order), args.Error(1)
}

func (m *MockExecutionGateway) Execute(ctx context.Context, order *Order) (*Order, error) {
	args := m.Called(ctx, order)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*Order), args.Error(1)
}

func (m *MockExecutionGateway) HandleSettingsUpdate(ctx context.Context, settings *Settings) error {
	args := m.Called(ctx, settings)

	return args.Error(0)
}

func TestExecutionGatewayInterface(t *testing.T) {
	mockGateway := new(MockExecutionGateway)
	ctx := context.Background()

	t.Run("PlaceOrder", func(t *testing.T) {
		order := &Order{
			Symbol:        "BTCUSDT",
			Side:          SideBuy,
			Type:          OrderTypeLimit,
			Quantity:      1.0,
			Price:         50000.0,
			ClientOrderID: "client-123",
		}
		expectedOrder := *order
		expectedOrder.ID = "123"
		expectedOrder.Status = OrderStatusNew

		mockGateway.On("PlaceOrder", ctx, order).Return(&expectedOrder, nil)

		result, err := mockGateway.PlaceOrder(ctx, order)

		assert.NoError(t, err)
		assert.Equal(t, "123", result.ID)
		assert.Equal(t, "client-123", result.ClientOrderID)
		assert.Equal(t, OrderStatusNew, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("CancelOrder", func(t *testing.T) {
		expectedOrder := &Order{
			ID:     "123",
			Symbol: "BTCUSDT",
			Status: OrderStatusCancelled,
		}
		mockGateway.On("CancelOrder", ctx, "123").Return(expectedOrder, nil)

		result, err := mockGateway.CancelOrder(ctx, "123")

		assert.NoError(t, err)
		assert.Equal(t, "123", result.ID)
		assert.Equal(t, OrderStatusCancelled, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("GetOrderStatus", func(t *testing.T) {
		expectedOrder := &Order{
			ID:     "123",
			Symbol: "BTCUSDT",
			Status: OrderStatusFilled,
		}
		mockGateway.On("GetOrderStatus", ctx, "123").Return(expectedOrder, nil)

		result, err := mockGateway.GetOrderStatus(ctx, "123")

		assert.NoError(t, err)
		assert.Equal(t, OrderStatusFilled, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("Execute", func(t *testing.T) {
		order := &Order{
			Symbol:   "BTCUSDT",
			Side:     SideBuy,
			Type:     OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}
		expectedOrder := *order
		expectedOrder.ID = "124"
		expectedOrder.Status = OrderStatusFilled

		mockGateway.On("Execute", ctx, order).Return(&expectedOrder, nil)

		result, err := mockGateway.Execute(ctx, order)

		assert.NoError(t, err)
		assert.Equal(t, "124", result.ID)
		assert.Equal(t, OrderStatusFilled, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("FetchPositions", func(t *testing.T) {
		expected := []*Position{{ID: "pos-1", Symbol: "BTCUSDT", Status: PositionStatusOpen}}
		mockGateway.On("FetchPositions", ctx, "user-1").Return(expected, nil)

		result, err := mockGateway.FetchPositions(ctx, "user-1")

		assert.NoError(t, err)
		assert.Equal(t, expected, result)
		mockGateway.AssertExpectations(t)
	})

	t.Run("HandleSettingsUpdate", func(t *testing.T) {
		settings := NewDefaultSettings("")
		mockGateway.On("HandleSettingsUpdate", ctx, settings).Return(nil)

		err := mockGateway.HandleSettingsUpdate(ctx, settings)

		assert.NoError(t, err)
		mockGateway.AssertExpectations(t)
	})
}
