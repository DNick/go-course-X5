package order

import (
	"context"
	"time"
)

// Repository describes the storage operations required by the business layer.
type Repository interface {
	Create(ctx context.Context, value Order) (Order, error)
	GetByID(ctx context.Context, id int64) (Order, error)
	List(ctx context.Context) ([]Order, error)
	UpdateStatus(ctx context.Context, id int64, expectedStatus, newStatus Status, changedAt time.Time) error
}
