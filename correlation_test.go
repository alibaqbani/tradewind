package papertrade

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/mock"
)

type mockPositionStore struct {
	mock.Mock
}

func (m *mockPositionStore) List(ctx context.Context, userID string) ([]*Position, error) {
	args := m.Called(ctx, userID)

	return args.Get(0).([]*Position), args.Error(1)
}

func (m *mockPositionStore) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

func (m *mockPositionStore) ListOpenBySymbol(
	ctx context.Context,
	userID string,
	symbol string,
) ([]*Position, error) {
	args := m.Called(ctx, userID, symbol)

	return args.Get(0).([]*Position), args.Error(1)
}

func (m *mockPositionStore) Save(ctx context.Context, userID string, p *Position) error {
	args := m.Called(ctx, userID, p)

	return args.Error(0)
}

func (m *mockPositionStore) Get(ctx context.Context, userID string, id string) (*Position, error) {
	args := m.Called(ctx, userID, id)

	return args.Get(0).(*Position), args.Error(1)
}

func (m *mockPositionStore) Delete(ctx context.Context, userID string, id string) error {
	args := m.Called(ctx, userID, id)

	return args.Error(0)
}

func (m *mockPositionStore) ListPositionsClosedSince(
	ctx context.Context,
	userID string,
	since time.Time,
) ([]*Position, error) {
	args := m.Called(ctx, userID, since)

	return args.Get(0).([]*Position), args.Error(1)
}

func (m *mockPositionStore) ListOpen(ctx context.Context, userID string) ([]*Position, error) {
	args := m.Called(ctx, userID)

	return args.Get(0).([]*Position), args.Error(1)
}

func (m *mockPositionStore) ResetPaperWallet(ctx context.Context, userID string) error {
	args := m.Called(ctx, userID)

	return args.Error(0)
}

func TestCorrelationTracker_CheckThreshold(t *testing.T) {
	store := new(mockPositionStore)
	tracker := NewCorrelationTracker(store, 0.40) // 40% threshold

	portfolioValue := 100000.0 // Risk budget for 40% is 40000.0

	ctx := context.Background()

	// 1. No open positions, adding BTCUSDT should pass
	store.On("List", ctx, "").Return([]*Position{}, nil).Once()
	warnings, err := tracker.CheckThreshold(ctx, "BTCUSDT", 1.0, 30000.0, portfolioValue)
	assert.NoError(t, err)
	assert.Empty(t, warnings)

	// 2. Existing BTC position, adding more should warn
	store.On("List", ctx, "").Return([]*Position{
		{
			Symbol:       "BTCUSDT",
			Size:         1.0,
			CurrentPrice: 30000.0,
			Status:       PositionStatusOpen,
		},
	}, nil).Once()

	// Adding another 0.5 BTC at 30000 = 15000 more. Total 45000 > 40000
	warnings, err = tracker.CheckThreshold(ctx, "BTCUSDT", 0.5, 30000.0, portfolioValue)
	assert.NoError(t, err)
	assert.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "High BTC-related exposure detected")

	// 3. Different group assets should aggregate
	store.On("List", ctx, "").Return([]*Position{
		{
			Symbol:       "BTCUSDT",
			Size:         1.0,
			CurrentPrice: 20000.0,
			Status:       PositionStatusOpen,
		},
	}, nil).Once()

	// STX is in BTC-related group
	// Total group: 20000 (BTC) + 21000 (STX) = 41000 > 40000
	warnings, err = tracker.CheckThreshold(ctx, "STXUSDT", 10000.0, 2.1, portfolioValue)
	assert.NoError(t, err)
	assert.Len(t, warnings, 1)
	assert.Contains(t, warnings[0], "High BTC-related exposure detected")

	store.AssertExpectations(t)
}
