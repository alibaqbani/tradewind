package tradewind_test

import (
	"context"
	"testing"

	"github.com/alibaqbani/tradewind"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// MockExecutionGateway is a mock implementation of ExecutionAdapter and
// ExecutionService.
type MockExecutionGateway struct {
	mock.Mock
}

var (
	_ tradewind.ExecutionAdapter = (*MockExecutionGateway)(nil)
	_ tradewind.ExecutionService = (*MockExecutionGateway)(nil)
)

func (m *MockExecutionGateway) PlaceOrder(ctx context.Context, order *tradewind.Order) (*tradewind.Order, error) {
	args := m.Called(ctx, order)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Order), args.Error(1)
}

func (m *MockExecutionGateway) FetchPositions(ctx context.Context, userID string) ([]*tradewind.Position, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*tradewind.Position), args.Error(1)
}

func (m *MockExecutionGateway) CancelOrder(ctx context.Context, orderID string) (*tradewind.Order, error) {
	args := m.Called(ctx, orderID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Order), args.Error(1)
}

func (m *MockExecutionGateway) GetOrderStatus(ctx context.Context, orderID string) (*tradewind.Order, error) {
	args := m.Called(ctx, orderID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Order), args.Error(1)
}

func (m *MockExecutionGateway) Execute(ctx context.Context, order *tradewind.Order) (*tradewind.Order, error) {
	args := m.Called(ctx, order)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*tradewind.Order), args.Error(1)
}

func (m *MockExecutionGateway) HandleSettingsUpdate(ctx context.Context, settings *tradewind.Settings) error {
	args := m.Called(ctx, settings)

	return args.Error(0)
}

func TestExecutionGatewayInterface(t *testing.T) {
	mockGateway := new(MockExecutionGateway)
	ctx := context.Background()

	t.Run("PlaceOrder", func(t *testing.T) {
		order := &tradewind.Order{
			Symbol:        "BTCUSDT",
			Side:          tradewind.SideBuy,
			Type:          tradewind.OrderTypeLimit,
			Quantity:      1.0,
			Price:         50000.0,
			ClientOrderID: "client-123",
		}
		expectedOrder := *order
		expectedOrder.ID = "123"
		expectedOrder.Status = tradewind.OrderStatusNew

		mockGateway.On("PlaceOrder", ctx, order).Return(&expectedOrder, nil)

		result, err := mockGateway.PlaceOrder(ctx, order)

		assert.NoError(t, err)
		assert.Equal(t, "123", result.ID)
		assert.Equal(t, "client-123", result.ClientOrderID)
		assert.Equal(t, tradewind.OrderStatusNew, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("CancelOrder", func(t *testing.T) {
		expectedOrder := &tradewind.Order{
			ID:     "123",
			Symbol: "BTCUSDT",
			Status: tradewind.OrderStatusCancelled,
		}
		mockGateway.On("CancelOrder", ctx, "123").Return(expectedOrder, nil)

		result, err := mockGateway.CancelOrder(ctx, "123")

		assert.NoError(t, err)
		assert.Equal(t, "123", result.ID)
		assert.Equal(t, tradewind.OrderStatusCancelled, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("GetOrderStatus", func(t *testing.T) {
		expectedOrder := &tradewind.Order{
			ID:     "123",
			Symbol: "BTCUSDT",
			Status: tradewind.OrderStatusFilled,
		}
		mockGateway.On("GetOrderStatus", ctx, "123").Return(expectedOrder, nil)

		result, err := mockGateway.GetOrderStatus(ctx, "123")

		assert.NoError(t, err)
		assert.Equal(t, tradewind.OrderStatusFilled, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("Execute", func(t *testing.T) {
		order := &tradewind.Order{
			Symbol:   "BTCUSDT",
			Side:     tradewind.SideBuy,
			Type:     tradewind.OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}
		expectedOrder := *order
		expectedOrder.ID = "124"
		expectedOrder.Status = tradewind.OrderStatusFilled

		mockGateway.On("Execute", ctx, order).Return(&expectedOrder, nil)

		result, err := mockGateway.Execute(ctx, order)

		assert.NoError(t, err)
		assert.Equal(t, "124", result.ID)
		assert.Equal(t, tradewind.OrderStatusFilled, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("FetchPositions", func(t *testing.T) {
		expected := []*tradewind.Position{{ID: "pos-1", Symbol: "BTCUSDT", Status: tradewind.PositionStatusOpen}}
		mockGateway.On("FetchPositions", ctx, "user-1").Return(expected, nil)

		result, err := mockGateway.FetchPositions(ctx, "user-1")

		assert.NoError(t, err)
		assert.Equal(t, expected, result)
		mockGateway.AssertExpectations(t)
	})

	t.Run("HandleSettingsUpdate", func(t *testing.T) {
		settings := tradewind.NewDefaultSettings("")
		mockGateway.On("HandleSettingsUpdate", ctx, settings).Return(nil)

		err := mockGateway.HandleSettingsUpdate(ctx, settings)

		assert.NoError(t, err)
		mockGateway.AssertExpectations(t)
	})
}
