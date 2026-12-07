package handler

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"example.com/order-service/internal/order"
)

type failingOrderService struct {
	err error
}

func (s failingOrderService) Create(context.Context, order.CreateOrderInput) (order.Order, error) {
	return order.Order{}, s.err
}

func (s failingOrderService) GetByID(context.Context, int64) (order.Order, error) {
	return order.Order{}, s.err
}

func (s failingOrderService) List(context.Context) ([]order.Order, error) {
	return nil, s.err
}

func (s failingOrderService) UpdateStatus(context.Context, int64, order.Status) (order.Order, error) {
	return order.Order{}, s.err
}

func (s failingOrderService) History(context.Context, int64) ([]order.StatusChange, error) {
	return nil, s.err
}

func TestDatabaseErrors(t *testing.T) {
	tests := []struct {
		name   string
		method string
		path   string
		body   string
	}{
		{
			name:   "create",
			method: http.MethodPost,
			path:   "/api/v1/orders/",
			body:   `{"items":[{"name":"Book","quantity":1,"price":100}]}`,
		},
		{name: "list", method: http.MethodGet, path: "/api/v1/orders/"},
		{name: "get", method: http.MethodGet, path: "/api/v1/orders/1"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			handler := NewRouter(
				failingOrderService{err: errors.New("database connection details")},
				slog.New(slog.NewTextHandler(io.Discard, nil)),
			)
			request := httptest.NewRequest(tt.method, tt.path, strings.NewReader(tt.body))
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			if response.Code != http.StatusInternalServerError {
				t.Fatalf("status = %d, want %d", response.Code, http.StatusInternalServerError)
			}
			if strings.Contains(response.Body.String(), "database connection details") {
				t.Fatal("response exposed internal database error")
			}
			if !strings.Contains(response.Body.String(), `"code":"INTERNAL_SERVER_ERROR"`) {
				t.Fatalf("unexpected error response: %s", response.Body.String())
			}
		})
	}
}
