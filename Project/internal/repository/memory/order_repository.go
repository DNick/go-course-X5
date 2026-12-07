package memory

import (
	"context"
	"sync"
	"time"

	"example.com/order-service/internal/order"
)

type OrderRepository struct {
	mu     sync.RWMutex
	items  []order.Order
	nextID int64
}

func NewOrderRepository() *OrderRepository {
	return &OrderRepository{
		items:  make([]order.Order, 0),
		nextID: 1,
	}
}

func (r *OrderRepository) Create(_ context.Context, value order.Order) (order.Order, error) {
	r.mu.Lock()
	defer r.mu.Unlock()

	value.ID = r.nextID
	r.nextID++
	r.items = append(r.items, value)
	return cloneOrder(value), nil
}

func (r *OrderRepository) GetByID(_ context.Context, id int64) (order.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	for _, value := range r.items {
		if value.ID == id {
			return cloneOrder(value), nil
		}
	}

	return order.Order{}, order.ErrOrderNotFound
}

func (r *OrderRepository) List(_ context.Context) ([]order.Order, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()

	items := make([]order.Order, len(r.items))
	for i, value := range r.items {
		items[i] = cloneOrder(value)
	}
	return items, nil
}

func (r *OrderRepository) UpdateStatus(_ context.Context, id int64, expectedStatus, newStatus order.Status, changedAt time.Time) error {
	r.mu.Lock()
	defer r.mu.Unlock()

	for i, v := range r.items {
		if v.ID == id {
			if v.Status != expectedStatus {
				return order.ErrInvalidStatusTransition
			}
			r.items[i].Status = newStatus
			r.items[i].History = append(r.items[i].History, order.StatusChange{
				Status:    newStatus,
				ChangedAt: changedAt,
			})
			return nil
		}
	}
	return order.ErrOrderNotFound
}

func cloneOrder(value order.Order) order.Order {
	value.Items = append([]order.Item(nil), value.Items...)
	value.History = append([]order.StatusChange(nil), value.History...)
	return value
}
