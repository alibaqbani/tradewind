package papertrade_test

import (
	"context"
	"testing"

	"github.com/alibaqbani/papertrade"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

// MockExecutionGateway is a mock implementation of ExecutionAdapter and
// ExecutionService.
type MockExecutionGateway struct {
	mock.Mock
}

var (
	_ papertrade.ExecutionAdapter = (*MockExecutionGateway)(nil)
	_ papertrade.ExecutionService = (*MockExecutionGateway)(nil)
)

func (m *MockExecutionGateway) PlaceOrder(ctx context.Context, order *papertrade.Order) (*papertrade.Order, error) {
	args := m.Called(ctx, order)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Order), args.Error(1)
}

func (m *MockExecutionGateway) FetchPositions(ctx context.Context, userID string) ([]*papertrade.Position, error) {
	args := m.Called(ctx, userID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).([]*papertrade.Position), args.Error(1)
}

func (m *MockExecutionGateway) CancelOrder(ctx context.Context, orderID string) (*papertrade.Order, error) {
	args := m.Called(ctx, orderID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Order), args.Error(1)
}

func (m *MockExecutionGateway) GetOrderStatus(ctx context.Context, orderID string) (*papertrade.Order, error) {
	args := m.Called(ctx, orderID)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Order), args.Error(1)
}

func (m *MockExecutionGateway) Execute(ctx context.Context, order *papertrade.Order) (*papertrade.Order, error) {
	args := m.Called(ctx, order)
	if args.Get(0) == nil {
		return nil, args.Error(1)
	}

	return args.Get(0).(*papertrade.Order), args.Error(1)
}

func (m *MockExecutionGateway) HandleSettingsUpdate(ctx context.Context, settings *papertrade.Settings) error {
	args := m.Called(ctx, settings)

	return args.Error(0)
}

func TestExecutionGatewayInterface(t *testing.T) {
	mockGateway := new(MockExecutionGateway)
	ctx := context.Background()

	t.Run("PlaceOrder", func(t *testing.T) {
		order := &papertrade.Order{
			Symbol:        "BTCUSDT",
			Side:          papertrade.SideBuy,
			Type:          papertrade.OrderTypeLimit,
			Quantity:      1.0,
			Price:         50000.0,
			ClientOrderID: "client-123",
		}
		expectedOrder := *order
		expectedOrder.ID = "123"
		expectedOrder.Status = papertrade.OrderStatusNew

		mockGateway.On("PlaceOrder", ctx, order).Return(&expectedOrder, nil)

		result, err := mockGateway.PlaceOrder(ctx, order)

		assert.NoError(t, err)
		assert.Equal(t, "123", result.ID)
		assert.Equal(t, "client-123", result.ClientOrderID)
		assert.Equal(t, papertrade.OrderStatusNew, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("CancelOrder", func(t *testing.T) {
		expectedOrder := &papertrade.Order{
			ID:     "123",
			Symbol: "BTCUSDT",
			Status: papertrade.OrderStatusCancelled,
		}
		mockGateway.On("CancelOrder", ctx, "123").Return(expectedOrder, nil)

		result, err := mockGateway.CancelOrder(ctx, "123")

		assert.NoError(t, err)
		assert.Equal(t, "123", result.ID)
		assert.Equal(t, papertrade.OrderStatusCancelled, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("GetOrderStatus", func(t *testing.T) {
		expectedOrder := &papertrade.Order{
			ID:     "123",
			Symbol: "BTCUSDT",
			Status: papertrade.OrderStatusFilled,
		}
		mockGateway.On("GetOrderStatus", ctx, "123").Return(expectedOrder, nil)

		result, err := mockGateway.GetOrderStatus(ctx, "123")

		assert.NoError(t, err)
		assert.Equal(t, papertrade.OrderStatusFilled, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("Execute", func(t *testing.T) {
		order := &papertrade.Order{
			Symbol:   "BTCUSDT",
			Side:     papertrade.SideBuy,
			Type:     papertrade.OrderTypeMarket,
			Quantity: 0.1,
			Price:    50000.0,
		}
		expectedOrder := *order
		expectedOrder.ID = "124"
		expectedOrder.Status = papertrade.OrderStatusFilled

		mockGateway.On("Execute", ctx, order).Return(&expectedOrder, nil)

		result, err := mockGateway.Execute(ctx, order)

		assert.NoError(t, err)
		assert.Equal(t, "124", result.ID)
		assert.Equal(t, papertrade.OrderStatusFilled, result.Status)
		mockGateway.AssertExpectations(t)
	})

	t.Run("FetchPositions", func(t *testing.T) {
		expected := []*papertrade.Position{{ID: "pos-1", Symbol: "BTCUSDT", Status: papertrade.PositionStatusOpen}}
		mockGateway.On("FetchPositions", ctx, "user-1").Return(expected, nil)

		result, err := mockGateway.FetchPositions(ctx, "user-1")

		assert.NoError(t, err)
		assert.Equal(t, expected, result)
		mockGateway.AssertExpectations(t)
	})

	t.Run("HandleSettingsUpdate", func(t *testing.T) {
		settings := papertrade.NewDefaultSettings("")
		mockGateway.On("HandleSettingsUpdate", ctx, settings).Return(nil)

		err := mockGateway.HandleSettingsUpdate(ctx, settings)

		assert.NoError(t, err)
		mockGateway.AssertExpectations(t)
	})
}
