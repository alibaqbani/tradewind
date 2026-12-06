package tradewind

import (
	"context"
	"errors"
	"fmt"
	"sync"
)

// MemOrderStore is an in-memory, thread-safe OrderStore. It stores
// copies of orders so callers cannot mutate stored state through a
// returned pointer, and returns copies for the same reason. Orders are
// keyed by order ID; listings filter by the order's UserID. A lookup
// with an empty userID matches an order of any user, which is how the
// adapter looks orders up by ID alone. The zero value is not usable;
// use NewMemOrderStore.
type MemOrderStore struct {
	mu     sync.RWMutex
	orders map[string]Order
}

// NewMemOrderStore creates a new MemOrderStore.
func NewMemOrderStore() *MemOrderStore {
	return &MemOrderStore{
		orders: make(map[string]Order),
	}
}

// SaveOrder stores a copy of the order in memory.
func (s *MemOrderStore) SaveOrder(_ context.Context, _ string, order *Order) error {
	if order == nil {
		return ErrOrderNil
	}
	if order.ID == "" {
		return errors.New("order ID cannot be empty")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.orders[order.ID] = *order

	return nil
}

// GetOrder retrieves a copy of an order by ID.
func (s *MemOrderStore) GetOrder(_ context.Context, userID, id string) (*Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	o, ok := s.orders[id]
	if !ok || (userID != "" && o.UserID != userID) {
		return nil, fmt.Errorf("%w: %s", ErrOrderNotFound, id)
	}

	ord := o

	return &ord, nil
}

// ListOrders returns copies of all orders for a user.
func (s *MemOrderStore) ListOrders(_ context.Context, userID string) ([]*Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	orders := make([]*Order, 0)
	for _, o := range s.orders {
		if o.UserID != userID {
			continue
		}
		ord := o
		orders = append(orders, &ord)
	}

	return orders, nil
}

// ListOpenOrders returns copies of the user's orders with status NEW
// or PARTIALLY_FILLED.
func (s *MemOrderStore) ListOpenOrders(_ context.Context, userID string) ([]*Order, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	orders := make([]*Order, 0)
	for _, o := range s.orders {
		if o.UserID != userID {
			continue
		}
		if o.Status != OrderStatusNew && o.Status != OrderStatusPartiallyFilled {
			continue
		}
		ord := o
		orders = append(orders, &ord)
	}

	return orders, nil
}

// CancelOrder marks an order cancelled.
func (s *MemOrderStore) CancelOrder(_ context.Context, userID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	o, ok := s.orders[id]
	if !ok || (userID != "" && o.UserID != userID) {
		return fmt.Errorf("%w: %s", ErrOrderNotFound, id)
	}

	o.Status = OrderStatusCancelled
	s.orders[id] = o

	return nil
}

// DeleteOrder removes an order from the store.
func (s *MemOrderStore) DeleteOrder(_ context.Context, userID, id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	o, ok := s.orders[id]
	if !ok || (userID != "" && o.UserID != userID) {
		return fmt.Errorf("%w: %s", ErrOrderNotFound, id)
	}

	delete(s.orders, id)

	return nil
}
