package engine

import (
	"context"
	"errors"
	"math/rand"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/alibaqbani/papertrade/types"
)

var (
	// ErrOrderAlreadyFilled is returned when a cancel request arrives after an order has already filled.
	ErrOrderAlreadyFilled = errors.New("order already filled")

	// ErrOrderAlreadyCanceled is returned when trying to fill an order that has already been canceled.
	ErrOrderAlreadyCanceled = errors.New("order already canceled")

	// ErrBufferClosed is returned when submitting operations to a closed LatencyBuffer.
	ErrBufferClosed = errors.New("latency buffer closed")
)

// ExchangeProfile defines the normal distribution parameters (\mu, \sigma) for network latency.
type ExchangeProfile struct {
	Name   string
	Mean   time.Duration
	StdDev time.Duration
}

// Pre-defined exchange profiles.
var (
	ProfileBinance = ExchangeProfile{
		Name:   "Binance",
		Mean:   25 * time.Millisecond,
		StdDev: 5 * time.Millisecond,
	}
)

// GetLatencyProfile returns the exchange profile for the specified exchange.
// Binance is currently the only pre-defined profile; any other name falls
// back to it. This default is temporary until the exchange decision is made.
func GetLatencyProfile(exchange string) ExchangeProfile {
	switch strings.ToLower(exchange) {
	case "binance":
		return ProfileBinance
	default:
		return ProfileBinance
	}
}

// LatencyConfig configures a LatencyBuffer instance.
type LatencyConfig struct {
	Profile     ExchangeProfile
	Rand        *rand.Rand
	LatencyFunc func() time.Duration
	ChanSize    int
	MinLatency  time.Duration
	MaxLatency  time.Duration
	Jitter      time.Duration
}

type inFlightOrder struct {
	order       *types.Order
	submitTime  time.Time
	arrivalTime time.Time
	canceled    bool
	filled      bool
	released    bool
}

type inFlightCancel struct {
	orderID     string
	submitTime  time.Time
	arrivalTime time.Time
	doneChan    chan error
}

// LatencyBuffer manages submitted orders and cancellation requests with stochastic network latency
// and resolves race conditions between order fills and cancellations.
// It is safe for concurrent use.
type LatencyBuffer struct {
	mu          sync.RWMutex
	profile     ExchangeProfile
	rng         *rand.Rand
	rngMu       sync.Mutex
	latencyFunc func() time.Duration
	minLatency  time.Duration
	maxLatency  time.Duration

	// ctx is a lifetime context, derived from the context passed to
	// NewLatencyBuffer: it is cancelled by Close and exists only to
	// stop the buffer's background goroutines. It never carries a
	// request scope; every method takes its own context.
	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup

	orders  map[string]*inFlightOrder
	cancels map[string][]*inFlightCancel

	inFlightOrders  int64
	inFlightCancels int64

	outbound chan *types.Order
	closed   bool
}

// NewLatencyBuffer creates and starts a new LatencyBuffer.
func NewLatencyBuffer(ctx context.Context, cfg *LatencyConfig) *LatencyBuffer {
	if cfg == nil {
		cfg = &LatencyConfig{}
	}
	subCtx, cancel := context.WithCancel(ctx)

	chanSize := cfg.ChanSize
	if chanSize <= 0 {
		chanSize = 100
	}

	return &LatencyBuffer{
		profile:     cfg.Profile,
		rng:         cfg.Rand,
		latencyFunc: cfg.LatencyFunc,
		minLatency:  cfg.MinLatency,
		maxLatency:  cfg.MaxLatency,
		ctx:         subCtx,
		cancel:      cancel,
		orders:      make(map[string]*inFlightOrder),
		cancels:     make(map[string][]*inFlightCancel),
		outbound:    make(chan *types.Order, chanSize),
	}
}

// SampleLatency samples a latency duration according to \Delta t ~ max(1ms, N(\mu, \sigma^2)).
func (lb *LatencyBuffer) SampleLatency(exchange string) time.Duration {
	if lb.latencyFunc != nil {
		return lb.latencyFunc()
	}

	prof := lb.profile
	if exchange != "" {
		prof = GetLatencyProfile(exchange)
	}

	if prof.Mean == 0 && lb.minLatency > 0 {
		lb.rngMu.Lock()
		var r float64
		if lb.rng != nil {
			r = lb.rng.Float64()
		} else {
			//nolint:gosec // math/rand is sufficient for simulated paper trading network latency
			r = rand.Float64()
		}
		lb.rngMu.Unlock()

		diff := lb.maxLatency - lb.minLatency
		sample := lb.minLatency
		if diff > 0 {
			sample += time.Duration(r * float64(diff))
		}
		if sample < 1*time.Millisecond {
			sample = 1 * time.Millisecond
		}

		return sample
	}

	lb.rngMu.Lock()
	var r float64
	if lb.rng != nil {
		r = lb.rng.NormFloat64()
	} else {
		//nolint:gosec // math/rand is sufficient for simulated paper trading network latency
		r = rand.NormFloat64()
	}
	lb.rngMu.Unlock()

	meanMs := float64(prof.Mean) / float64(time.Millisecond)
	stdDevMs := float64(prof.StdDev) / float64(time.Millisecond)

	sampleMs := meanMs + r*stdDevMs
	if sampleMs < 1.0 {
		sampleMs = 1.0
	}

	return time.Duration(sampleMs * float64(time.Millisecond))
}

// SubmitOrder enqueues an order with stochastic latency.
func (lb *LatencyBuffer) SubmitOrder(ctx context.Context, order *types.Order) error {
	if order == nil {
		return ErrNilOrder
	}

	lb.mu.Lock()
	if lb.closed {
		lb.mu.Unlock()

		return ErrBufferClosed
	}

	delay := lb.SampleLatency(order.Exchange)
	now := time.Now()

	ordCopy := *order
	if ordCopy.Status == "" {
		ordCopy.Status = types.OrderStatusNew
	}

	item := &inFlightOrder{
		order:       &ordCopy,
		submitTime:  now,
		arrivalTime: now.Add(delay),
	}

	lb.orders[order.ID] = item
	atomic.AddInt64(&lb.inFlightOrders, 1)
	lb.wg.Add(1)
	lb.mu.Unlock()

	go lb.processOrderInFlight(item, delay)

	return nil
}

func (lb *LatencyBuffer) processOrderInFlight(item *inFlightOrder, delay time.Duration) {
	defer lb.wg.Done()
	defer atomic.AddInt64(&lb.inFlightOrders, -1)

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-lb.ctx.Done():
		return
	case <-timer.C:
		lb.mu.Lock()
		if lb.closed || item.canceled {
			lb.mu.Unlock()

			return
		}

		item.released = true
		ordCopy := *item.order
		lb.mu.Unlock()

		select {
		case lb.outbound <- &ordCopy:
		case <-lb.ctx.Done():
		}
	}
}

// SubmitCancel enqueues a cancellation request for an order with stochastic latency.
// It returns a channel that receives the cancellation result error when processed.
func (lb *LatencyBuffer) SubmitCancel(ctx context.Context, orderID string) (<-chan error, error) {
	lb.mu.Lock()
	if lb.closed {
		lb.mu.Unlock()

		return nil, ErrBufferClosed
	}

	exchange := ""
	if item, ok := lb.orders[orderID]; ok && item.order != nil {
		exchange = item.order.Exchange
	}

	delay := lb.SampleLatency(exchange)
	now := time.Now()
	doneChan := make(chan error, 1)

	cancelReq := &inFlightCancel{
		orderID:     orderID,
		submitTime:  now,
		arrivalTime: now.Add(delay),
		doneChan:    doneChan,
	}

	lb.cancels[orderID] = append(lb.cancels[orderID], cancelReq)
	atomic.AddInt64(&lb.inFlightCancels, 1)
	lb.wg.Add(1)
	lb.mu.Unlock()

	go lb.processCancelInFlight(cancelReq, delay)

	return doneChan, nil
}

// CancelOrder submits a cancel request and waits for completion or context cancellation.
func (lb *LatencyBuffer) CancelOrder(ctx context.Context, orderID string) error {
	ch, err := lb.SubmitCancel(ctx, orderID)
	if err != nil {
		return err
	}

	select {
	case resErr := <-ch:
		return resErr
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (lb *LatencyBuffer) processCancelInFlight(req *inFlightCancel, delay time.Duration) {
	defer lb.wg.Done()
	defer atomic.AddInt64(&lb.inFlightCancels, -1)

	timer := time.NewTimer(delay)
	defer timer.Stop()

	select {
	case <-lb.ctx.Done():
		req.doneChan <- lb.ctx.Err()

		return
	case <-timer.C:
		lb.mu.Lock()
		defer lb.mu.Unlock()

		item, exists := lb.orders[req.orderID]
		if !exists {
			req.doneChan <- types.ErrOrderNotFound

			return
		}

		if item.filled || item.order.Status == types.OrderStatusFilled {
			req.doneChan <- ErrOrderAlreadyFilled

			return
		}

		item.canceled = true
		item.order.Status = types.OrderStatusCancelled
		req.doneChan <- nil
	}
}

// FillOrder marks an order as filled in the buffer.
// Returns ErrOrderAlreadyCanceled if the order was canceled prior to fill arrival.
func (lb *LatencyBuffer) FillOrder(orderID string, filledQty, avgPrice float64) (*types.Order, error) {
	lb.mu.Lock()
	defer lb.mu.Unlock()

	if lb.closed {
		return nil, ErrBufferClosed
	}

	item, exists := lb.orders[orderID]
	if !exists {
		return nil, types.ErrOrderNotFound
	}

	if item.canceled || item.order.Status == types.OrderStatusCancelled {
		return nil, ErrOrderAlreadyCanceled
	}

	item.filled = true
	item.order.FilledQty = filledQty
	if filledQty >= item.order.Quantity {
		item.order.Status = types.OrderStatusFilled
	} else {
		item.order.Status = types.OrderStatusPartiallyFilled
	}
	item.order.AvgFillPrice = avgPrice
	item.order.UpdatedAt = time.Now()

	ordCopy := *item.order

	return &ordCopy, nil
}

// GetOrder returns a copy of the order if found.
func (lb *LatencyBuffer) GetOrder(orderID string) (*types.Order, bool) {
	lb.mu.RLock()
	defer lb.mu.RUnlock()

	item, exists := lb.orders[orderID]
	if !exists {
		return nil, false
	}

	ordCopy := *item.order

	return &ordCopy, true
}

// OutboundOrders returns the read-only channel for released orders.
func (lb *LatencyBuffer) OutboundOrders() <-chan *types.Order {
	return lb.outbound
}

// InFlightOrdersCount returns the number of active in-flight orders.
func (lb *LatencyBuffer) InFlightOrdersCount() int {
	return int(atomic.LoadInt64(&lb.inFlightOrders))
}

// InFlightCancelsCount returns the number of active in-flight cancel requests.
func (lb *LatencyBuffer) InFlightCancelsCount() int {
	return int(atomic.LoadInt64(&lb.inFlightCancels))
}

// Close gracefully stops the LatencyBuffer and waits for in-flight tasks to complete.
func (lb *LatencyBuffer) Close() error {
	lb.mu.Lock()
	if lb.closed {
		lb.mu.Unlock()

		return nil
	}
	lb.closed = true
	lb.mu.Unlock()

	lb.cancel()
	lb.wg.Wait()
	close(lb.outbound)

	return nil
}
