package handler

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"

	"example.com/order-service/internal/order"
	"github.com/go-chi/chi/v5"
	httpSwagger "github.com/swaggo/http-swagger/v2"
)

type OrderService interface {
	Create(ctx context.Context, input order.CreateOrderInput) (order.Order, error)
	GetByID(ctx context.Context, id int64) (order.Order, error)
	List(ctx context.Context) ([]order.Order, error)
	UpdateStatus(ctx context.Context, id int64, status order.Status) (order.Order, error)
	History(ctx context.Context, id int64) ([]order.StatusChange, error)
}

type Handler struct {
	service OrderService
	logger  *slog.Logger
}

func NewRouter(service OrderService, logger *slog.Logger) http.Handler {
	h := &Handler{service: service, logger: logger}
	router := chi.NewRouter()
	router.Use(requestLoggingMiddleware(logger))
	router.Use(recoveryMiddleware(logger))

	router.Get("/swagger/*", httpSwagger.Handler())
	router.Get("/health", h.health)
	router.Route("/api/v1/orders", func(r chi.Router) {
		r.Post("/", h.createOrder)
		r.Get("/", h.getOrdersList)
		r.Get("/{id}", h.getOrderByID)
		r.Patch("/{id}/status", h.changeOrderStatus)
		r.Get("/{id}/history", h.getOrderHistory)
	})

	return router
}

// @Summary Проверить доступность сервиса
// @Tags Сервис
// @Produce json
// @Success 200 {object} map[string]string
// @Router /health [get]
func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// @Summary Создать заказ
// @Description Названия позиций не должны быть пустыми, количество и цена должны быть положительными.
// @Tags Заказы
// @Accept json
// @Produce json
// @Param order body order.CreateOrderInput true "Данные нового заказа"
// @Success 201 {object} order.Order
// @Failure 400 {object} errorResponse "Некорректное тело запроса или данные заказа"
// @Failure 500 {object} errorResponse "Внутренняя ошибка сервера"
// @Router /api/v1/orders [post]
func (h *Handler) createOrder(w http.ResponseWriter, r *http.Request) {
	var input order.CreateOrderInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid request body",
			Code:  "INVALID_REQUEST_BODY",
		})
		return
	}

	value, err := h.service.Create(r.Context(), input)
	if err != nil {
		if errors.Is(err, order.ErrInvalidOrder) {
			writeJSON(w, http.StatusBadRequest, errorResponse{
				Error: err.Error(),
				Code:  "INVALID_ORDER",
			})
			return
		}
		h.writeInternalError(w, "failed to create order", err)
		return
	}

	writeJSON(w, http.StatusCreated, value)
}

// @Summary Получить список заказов
// @Tags Заказы
// @Produce json
// @Success 200 {array} order.Order
// @Failure 500 {object} errorResponse "Не удалось получить список заказов"
// @Router /api/v1/orders [get]
func (h *Handler) getOrdersList(w http.ResponseWriter, r *http.Request) {
	value, err := h.service.List(r.Context())
	if err != nil {
		h.writeInternalError(w, "failed to list orders", err)
		return
	}

	writeJSON(w, http.StatusOK, value)
}

// @Summary Получить заказ по идентификатору
// @Tags Заказы
// @Produce json
// @Param id path int64 true "Идентификатор заказа"
// @Success 200 {object} order.Order
// @Failure 400 {object} errorResponse "Некорректный идентификатор"
// @Failure 404 {object} errorResponse "Заказ не найден"
// @Failure 500 {object} errorResponse "Внутренняя ошибка сервера"
// @Router /api/v1/orders/{id} [get]
func (h *Handler) getOrderByID(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)

	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid order ID",
			Code:  "INVALID_ORDER_ID",
		})
		return
	}

	value, err := h.service.GetByID(r.Context(), id)
	if err != nil {
		if errors.Is(err, order.ErrOrderNotFound) {
			writeJSON(w, http.StatusNotFound, errorResponse{
				Error: err.Error(),
				Code:  "ORDER_NOT_FOUND",
			})
			return
		}
		h.writeInternalError(w, "failed to get order", err)
		return
	}

	writeJSON(w, http.StatusOK, value)
}

// @Summary Изменить статус заказа
// @Description Разрешённые переходы: new -> processing или cancelled; processing -> completed или cancelled. Статусы completed и cancelled конечные.
// @Tags Заказы
// @Accept json
// @Produce json
// @Param id path int64 true "Идентификатор заказа"
// @Param status body order.UpdateStatusInput true "Новый статус заказа"
// @Success 200 {object} order.Order
// @Failure 400 {object} errorResponse "Некорректный идентификатор, тело запроса или статус"
// @Failure 404 {object} errorResponse "Заказ не найден"
// @Failure 409 {object} errorResponse "Переход между статусами не разрешён"
// @Failure 500 {object} errorResponse "Внутренняя ошибка сервера"
// @Router /api/v1/orders/{id}/status [patch]
func (h *Handler) changeOrderStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)

	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid order ID",
			Code:  "INVALID_ORDER_ID",
		})
		return
	}
	var input order.UpdateStatusInput
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid request body",
			Code:  "INVALID_REQUEST_BODY",
		})
		return
	}

	value, err := h.service.UpdateStatus(r.Context(), id, input.Status)
	if err != nil {
		switch {
		case errors.Is(err, order.ErrOrderNotFound):
			writeJSON(w, http.StatusNotFound, errorResponse{
				Error: err.Error(),
				Code:  "ORDER_NOT_FOUND",
			})
		case errors.Is(err, order.ErrInvalidStatusTransition):
			writeJSON(w, http.StatusConflict, errorResponse{
				Error: err.Error(),
				Code:  "INVALID_STATUS_TRANSITION",
			})
		case errors.Is(err, order.ErrInvalidStatus):
			writeJSON(w, http.StatusBadRequest, errorResponse{
				Error: err.Error(),
				Code:  "INVALID_STATUS",
			})
		default:
			h.logger.Error("failed to update order status",
				slog.Int64("order_id", id),
				slog.Any("error", err),
			)
			writeJSON(w, http.StatusInternalServerError, errorResponse{
				Error: "internal server error",
				Code:  "INTERNAL_SERVER_ERROR",
			})
		}
		return
	}

	writeJSON(w, http.StatusOK, value)
}

// @Summary Получить историю статусов заказа
// @Tags Заказы
// @Produce json
// @Param id path int64 true "Идентификатор заказа"
// @Success 200 {array} order.StatusChange
// @Failure 400 {object} errorResponse "Некорректный идентификатор"
// @Failure 404 {object} errorResponse "Заказ не найден"
// @Failure 500 {object} errorResponse "Внутренняя ошибка сервера"
// @Router /api/v1/orders/{id}/history [get]
func (h *Handler) getOrderHistory(w http.ResponseWriter, r *http.Request) {

	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)

	if err != nil {
		writeJSON(w, http.StatusBadRequest, errorResponse{
			Error: "invalid order ID",
			Code:  "INVALID_ORDER_ID",
		})
		return
	}

	value, err := h.service.History(r.Context(), id)
	if err != nil {
		switch {
		case errors.Is(err, order.ErrOrderNotFound):
			writeJSON(w, http.StatusNotFound, errorResponse{
				Error: err.Error(),
				Code:  "ORDER_NOT_FOUND",
			})
		default:
			h.logger.Error("failed to get order history",
				slog.Int64("order_id", id),
				slog.Any("error", err),
			)
			writeJSON(w, http.StatusInternalServerError, errorResponse{
				Error: "internal server error",
				Code:  "INTERNAL_SERVER_ERROR",
			})
		}
		return
	}

	writeJSON(w, http.StatusOK, value)

}

type errorResponse struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func (h *Handler) writeInternalError(w http.ResponseWriter, message string, err error) {
	h.logger.Error(message, slog.Any("error", err))
	writeJSON(w, http.StatusInternalServerError, errorResponse{
		Error: "internal server error",
		Code:  "INTERNAL_SERVER_ERROR",
	})
}
