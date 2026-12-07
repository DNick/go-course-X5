package postgres

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"example.com/order-service/internal/order"
	"github.com/jmoiron/sqlx"
)

type OrderRepository struct {
	db *sqlx.DB
}

func NewOrderRepository(db *sqlx.DB) *OrderRepository {
	return &OrderRepository{db: db}
}

func (r *OrderRepository) Create(ctx context.Context, value order.Order) (order.Order, error) {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return order.Order{}, fmt.Errorf("begin create order transaction: %w", err)
	}
	defer tx.Rollback()

	err = tx.QueryRowContext(ctx,
		`INSERT INTO orders (total_price, status, created_at) VALUES ($1, $2, $3) RETURNING id`,
		value.TotalPrice, value.Status, value.CreatedAt,
	).Scan(&value.ID)
	if err != nil {
		return order.Order{}, fmt.Errorf("insert order: %w", err)
	}

	for _, item := range value.Items {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO order_items (order_id, name, quantity, price) VALUES ($1, $2, $3, $4)`,
			value.ID, item.Name, item.Quantity, item.Price,
		)
		if err != nil {
			return order.Order{}, fmt.Errorf("insert order item: %w", err)
		}
	}

	for _, change := range value.History {
		_, err = tx.ExecContext(ctx,
			`INSERT INTO order_status_history (order_id, status, changed_at) VALUES ($1, $2, $3)`,
			value.ID, change.Status, change.ChangedAt,
		)
		if err != nil {
			return order.Order{}, fmt.Errorf("insert order status history: %w", err)
		}
	}

	if err = tx.Commit(); err != nil {
		return order.Order{}, fmt.Errorf("commit create order transaction: %w", err)
	}
	return value, nil
}

func (r *OrderRepository) GetByID(ctx context.Context, id int64) (order.Order, error) {
	var value order.Order
	err := r.db.QueryRowContext(ctx,
		`SELECT id, total_price, status, created_at FROM orders WHERE id = $1`, id,
	).Scan(&value.ID, &value.TotalPrice, &value.Status, &value.CreatedAt)

	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return order.Order{}, order.ErrOrderNotFound
		}
		return order.Order{}, fmt.Errorf("scan order: %w", err)
	}
	if err := r.loadOrderDetails(ctx, &value); err != nil {
		return order.Order{}, err
	}
	return value, nil
}

func (r *OrderRepository) List(ctx context.Context) ([]order.Order, error) {
	rows, err := r.db.QueryContext(ctx,
		`SELECT id, total_price, status, created_at FROM orders ORDER BY id`,
	)
	if err != nil {
		return nil, fmt.Errorf("query list orders: %w", err)
	}

	values := make([]order.Order, 0)
	for rows.Next() {
		var value order.Order
		err := rows.Scan(&value.ID, &value.TotalPrice, &value.Status, &value.CreatedAt)
		if err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan order: %w", err)
		}
		values = append(values, value)
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("read orders: %w", err)
	}
	if err := rows.Close(); err != nil {
		return nil, fmt.Errorf("close order rows: %w", err)
	}

	for i := range values {
		if err := r.loadOrderDetails(ctx, &values[i]); err != nil {
			return nil, err
		}
	}
	return values, nil
}

func (r *OrderRepository) UpdateStatus(
	ctx context.Context,
	id int64,
	expectedStatus, newStatus order.Status,
	changedAt time.Time,
) error {
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin update order status transaction: %w", err)
	}
	defer tx.Rollback()

	var currentStatus order.Status
	err = tx.QueryRowContext(ctx,
		`SELECT status FROM orders WHERE id = $1 FOR UPDATE`, id,
	).Scan(&currentStatus)
	if errors.Is(err, sql.ErrNoRows) {
		return order.ErrOrderNotFound
	}
	if err != nil {
		return fmt.Errorf("get order status for update: %w", err)
	}

	if currentStatus != expectedStatus {
		return order.ErrInvalidStatusTransition
	}

	_, err = tx.ExecContext(ctx, `UPDATE orders SET status = $1 WHERE id = $2`, newStatus, id)
	if err != nil {
		return fmt.Errorf("update order status: %w", err)
	}
	_, err = tx.ExecContext(ctx,
		`INSERT INTO order_status_history (order_id, status, changed_at) VALUES ($1, $2, $3)`,
		id, newStatus, changedAt,
	)
	if err != nil {
		return fmt.Errorf("insert order status history: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit update order status transaction: %w", err)
	}
	return nil
}

func (r *OrderRepository) loadOrderDetails(ctx context.Context, value *order.Order) error {
	value.Items = make([]order.Item, 0)
	itemsRows, err := r.db.QueryContext(ctx,
		`SELECT name, quantity, price FROM order_items WHERE order_id = $1 ORDER BY id`, value.ID,
	)
	if err != nil {
		return fmt.Errorf("query order items: %w", err)
	}
	for itemsRows.Next() {
		var item order.Item
		if err := itemsRows.Scan(&item.Name, &item.Quantity, &item.Price); err != nil {
			itemsRows.Close()
			return fmt.Errorf("read order item: %w", err)
		}
		value.Items = append(value.Items, item)
	}
	if err := itemsRows.Err(); err != nil {
		itemsRows.Close()
		return fmt.Errorf("read order items: %w", err)
	}
	if err := itemsRows.Close(); err != nil {
		return fmt.Errorf("close order item rows: %w", err)
	}

	value.History = make([]order.StatusChange, 0)
	historyRows, err := r.db.QueryContext(ctx,
		`SELECT status, changed_at FROM order_status_history WHERE order_id = $1 ORDER BY id`, value.ID,
	)
	if err != nil {
		return fmt.Errorf("query order status history: %w", err)
	}
	for historyRows.Next() {
		var change order.StatusChange
		if err := historyRows.Scan(&change.Status, &change.ChangedAt); err != nil {
			historyRows.Close()
			return fmt.Errorf("read order status history: %w", err)
		}
		value.History = append(value.History, change)
	}
	if err := historyRows.Err(); err != nil {
		historyRows.Close()
		return fmt.Errorf("read order status history: %w", err)
	}
	if err := historyRows.Close(); err != nil {
		return fmt.Errorf("close order status history rows: %w", err)
	}
	return nil
}

var _ order.Repository = (*OrderRepository)(nil)
