package engine

import (
	"context"
	"math/rand"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/alibaqbani/papertrade/types"
)

func TestLatencySampling(t *testing.T) {
	t.Run("Binance profile sampling", func(t *testing.T) {
		rng := rand.New(rand.NewSource(42))
		lb := NewLatencyBuffer(context.Background(), &LatencyConfig{
			// Initialized with a slow custom profile so the test proves
			// the dynamic lookup overrides it.
			Profile: ExchangeProfile{Name: "Custom", Mean: 200 * time.Millisecond, StdDev: 10 * time.Millisecond},
			Rand:    rng,
		})
		defer func() { _ = lb.Close() }()

		for range 100 {
			sample := lb.SampleLatency("binance") // dynamic lookup overrides to ProfileBinance (25ms)
			assert.GreaterOrEqual(t, sample, 1*time.Millisecond)
			assert.Less(t, sample, 80*time.Millisecond) // highly likely < 80ms
		}
	})

	t.Run("Default profile sampling", func(t *testing.T) {
		rng := rand.New(rand.NewSource(100))
		lb := NewLatencyBuffer(context.Background(), &LatencyConfig{
			Profile: ProfileBinance,
			Rand:    rng,
		})
		defer func() { _ = lb.Close() }()

		for range 100 {
			sample := lb.SampleLatency("")
			assert.GreaterOrEqual(t, sample, 1*time.Millisecond)
		}
	})

	t.Run("Lower bound 1ms cutoff", func(t *testing.T) {
		// Profile with huge stddev and negative mean to force low values
		lb := NewLatencyBuffer(context.Background(), &LatencyConfig{
			Profile: ExchangeProfile{
				Name:   "Extreme",
				Mean:   -100 * time.Millisecond,
				StdDev: 10 * time.Millisecond,
			},
		})
		defer func() { _ = lb.Close() }()

		sample := lb.SampleLatency("")
		assert.Equal(t, 1*time.Millisecond, sample)
	})

	t.Run("Custom LatencyFunc override", func(t *testing.T) {
		customLatency := 15 * time.Millisecond
		lb := NewLatencyBuffer(context.Background(), &LatencyConfig{
			LatencyFunc: func() time.Duration {
				return customLatency
			},
		})
		defer func() { _ = lb.Close() }()

		assert.Equal(t, customLatency, lb.SampleLatency(""))
	})
}

func TestSubmitOrder_DelayedRelease(t *testing.T) {
	lb := NewLatencyBuffer(context.Background(), &LatencyConfig{
		LatencyFunc: func() time.Duration {
			return 20 * time.Millisecond
		},
	})
	defer func() { _ = lb.Close() }()

	order := &types.Order{
		ID:       "ord-1",
		Symbol:   "BTCUSDT",
		Side:     types.SideBuy,
		Quantity: 1.0,
		Price:    50000.0,
	}

	err := lb.SubmitOrder(context.Background(), order)
	require.NoError(t, err)

	assert.Equal(t, 1, lb.InFlightOrdersCount())

	storedOrder, found := lb.GetOrder("ord-1")
	assert.True(t, found)
	assert.Equal(t, types.OrderStatusNew, storedOrder.Status)

	select {
	case released := <-lb.OutboundOrders():
		assert.Equal(t, "ord-1", released.ID)
		assert.Equal(t, types.SideBuy, released.Side)
	case <-time.After(200 * time.Millisecond):
		t.Fatal("timed out waiting for order release")
	}

	assert.Eventually(t, func() bool {
		return lb.InFlightOrdersCount() == 0
	}, 100*time.Millisecond, 10*time.Millisecond)
}

func TestCancelBeforeFill(t *testing.T) {
	// Order latency is 100ms, Cancel latency is 10ms
	lb := NewLatencyBuffer(context.Background(), &LatencyConfig{
		LatencyFunc: func() time.Duration {
			return 10 * time.Millisecond
		},
	})
	defer func() { _ = lb.Close() }()

	// Use custom latency for order: 100ms
	order := &types.Order{
		ID:       "ord-cancel-1",
		Symbol:   "ETHUSDT",
		Side:     types.SideBuy,
		Quantity: 2.0,
		Price:    3000.0,
	}

	// Override latencyFunc for order submit: 100ms
	lb.latencyFunc = func() time.Duration { return 100 * time.Millisecond }
	err := lb.SubmitOrder(context.Background(), order)
	require.NoError(t, err)

	// Cancel latency: 10ms
	lb.latencyFunc = func() time.Duration { return 10 * time.Millisecond }
	cancelErrCh, err := lb.SubmitCancel(context.Background(), "ord-cancel-1")
	require.NoError(t, err)
	assert.Equal(t, 1, lb.InFlightCancelsCount())

	// Cancel should succeed before order finishes 100ms delay
	select {
	case cancelErr := <-cancelErrCh:
		assert.NoError(t, cancelErr)
	case <-time.After(200 * time.Millisecond):
		t.Fatal("timed out waiting for cancel resolution")
	}

	storedOrder, found := lb.GetOrder("ord-cancel-1")
	assert.True(t, found)
	assert.Equal(t, types.OrderStatusCancelled, storedOrder.Status)

	// Attempting to fill canceled order should fail
	_, fillErr := lb.FillOrder("ord-cancel-1", 2.0, 3000.0)
	assert.ErrorIs(t, fillErr, ErrOrderAlreadyCanceled)

	// OutboundOrders should NOT receive canceled order
	select {
	case released := <-lb.OutboundOrders():
		t.Fatalf("unexpected order release: %v", released)
	case <-time.After(150 * time.Millisecond):
		// Expected: no release
	}
}

func TestFillBeforeCancel_RaceCondition(t *testing.T) {
	// Order latency is 5ms, Cancel latency is 50ms
	lb := NewLatencyBuffer(context.Background(), &LatencyConfig{
		LatencyFunc: func() time.Duration { return 5 * time.Millisecond },
	})
	defer func() { _ = lb.Close() }()

	order := &types.Order{
		ID:       "ord-fill-1",
		Symbol:   "SOLUSDT",
		Side:     types.SideSell,
		Quantity: 10.0,
		Price:    150.0,
	}

	err := lb.SubmitOrder(context.Background(), order)
	require.NoError(t, err)

	// Wait for order release
	select {
	case released := <-lb.OutboundOrders():
		assert.Equal(t, "ord-fill-1", released.ID)
	case <-time.After(100 * time.Millisecond):
		t.Fatal("timed out waiting for order release")
	}

	// Mark order filled at exchange
	filledOrd, fillErr := lb.FillOrder("ord-fill-1", 10.0, 150.0)
	require.NoError(t, fillErr)
	assert.Equal(t, types.OrderStatusFilled, filledOrd.Status)

	// Submit cancel with 20ms latency
	lb.latencyFunc = func() time.Duration { return 20 * time.Millisecond }
	cancelErrCh, err := lb.SubmitCancel(context.Background(), "ord-fill-1")
	require.NoError(t, err)

	// Cancel request arrives after fill, so it must return ErrOrderAlreadyFilled
	select {
	case cancelErr := <-cancelErrCh:
		assert.ErrorIs(t, cancelErr, ErrOrderAlreadyFilled)
	case <-time.After(200 * time.Millisecond):
		t.Fatal("timed out waiting for cancel response")
	}
}

func TestCancelOrder_HelperAndNotFound(t *testing.T) {
	lb := NewLatencyBuffer(context.Background(), &LatencyConfig{
		LatencyFunc: func() time.Duration { return 5 * time.Millisecond },
	})
	defer func() { _ = lb.Close() }()

	// Cancel non-existent order
	err := lb.CancelOrder(context.Background(), "non-existent")
	assert.ErrorIs(t, err, types.ErrOrderNotFound)

	// Context canceled while waiting for cancel
	ctx, cancel := context.WithCancel(context.Background())
	lb.latencyFunc = func() time.Duration { return 500 * time.Millisecond }

	order := &types.Order{ID: "ord-ctx-1", Quantity: 1.0}
	require.NoError(t, lb.SubmitOrder(context.Background(), order))

	go func() {
		time.Sleep(10 * time.Millisecond)
		cancel()
	}()

	err = lb.CancelOrder(ctx, "ord-ctx-1")
	assert.ErrorIs(t, err, context.Canceled)
}

func TestFillOrder_NotFoundAndPartialFill(t *testing.T) {
	lb := NewLatencyBuffer(context.Background(), &LatencyConfig{
		LatencyFunc: func() time.Duration { return 5 * time.Millisecond },
	})
	defer func() { _ = lb.Close() }()

	// Non-existent order fill
	_, err := lb.FillOrder("missing", 1.0, 100.0)
	assert.ErrorIs(t, err, types.ErrOrderNotFound)

	// Partial fill
	order := &types.Order{ID: "ord-part-1", Quantity: 10.0}
	require.NoError(t, lb.SubmitOrder(context.Background(), order))

	partOrd, err := lb.FillOrder("ord-part-1", 4.0, 100.0)
	require.NoError(t, err)
	assert.Equal(t, types.OrderStatusPartiallyFilled, partOrd.Status)
	assert.Equal(t, 4.0, partOrd.FilledQty)
}

func TestSubmitOrder_NilOrder(t *testing.T) {
	lb := NewLatencyBuffer(context.Background(), &LatencyConfig{})
	defer func() { _ = lb.Close() }()

	err := lb.SubmitOrder(context.Background(), nil)
	assert.ErrorIs(t, err, ErrNilOrder)
}

func TestClosedBuffer(t *testing.T) {
	lb := NewLatencyBuffer(context.Background(), &LatencyConfig{})
	require.NoError(t, lb.Close())

	// Idempotent close
	assert.NoError(t, lb.Close())

	err := lb.SubmitOrder(context.Background(), &types.Order{ID: "ord-1"})
	assert.ErrorIs(t, err, ErrBufferClosed)

	_, err = lb.SubmitCancel(context.Background(), "ord-1")
	assert.ErrorIs(t, err, ErrBufferClosed)

	_, err = lb.FillOrder("ord-1", 1.0, 100.0)
	assert.ErrorIs(t, err, ErrBufferClosed)
}

func TestGracefulShutdown_DrainQueue(t *testing.T) {
	parentCtx, parentCancel := context.WithCancel(context.Background())
	lb := NewLatencyBuffer(parentCtx, &LatencyConfig{
		LatencyFunc: func() time.Duration { return 5 * time.Second },
	})

	order := &types.Order{ID: "ord-long-1", Quantity: 1.0}
	require.NoError(t, lb.SubmitOrder(context.Background(), order))
	_, err := lb.SubmitCancel(context.Background(), "ord-long-1")
	require.NoError(t, err)

	assert.Greater(t, lb.InFlightOrdersCount(), 0)
	assert.Greater(t, lb.InFlightCancelsCount(), 0)

	// Cancel parent context
	parentCancel()

	done := make(chan struct{})
	go func() {
		_ = lb.Close()
		close(done)
	}()

	select {
	case <-done:
		// Success: drained and closed gracefully without blocking
	case <-time.After(1 * time.Second):
		t.Fatal("Close() timed out waiting for queue drain")
	}
}
