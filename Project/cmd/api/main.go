package main

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"time"

	_ "example.com/order-service/docs"
	"example.com/order-service/internal/handler"
	"example.com/order-service/internal/repository/postgres"
	"example.com/order-service/internal/service"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/jmoiron/sqlx"
)

// @title API сервиса заказов
// @version 1.0
// @description HTTP API для создания заказов, просмотра заказов и управления их статусами.
// @BasePath /
func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, nil))

	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		logger.Error("server stopped", slog.String("error", "DATABASE_URL is required"))
		os.Exit(1)
	}

	db, err := sqlx.Open("pgx", databaseURL)
	if err != nil {
		logger.Error("server stopped", slog.String("error", fmt.Errorf("open PostgreSQL connection: %w", err).Error()))
		os.Exit(1)
	}
	defer db.Close()
	db.SetMaxOpenConns(10)

	startupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.PingContext(startupCtx); err != nil {
		logger.Error("server stopped", slog.String("error", fmt.Errorf("connect to PostgreSQL: %w", err).Error()))
		os.Exit(1)
	}
	if err := postgres.MigrateUp(startupCtx, db.DB); err != nil {
		logger.Error("server stopped", slog.String("error", fmt.Errorf("apply PostgreSQL migrations: %w", err).Error()))
		os.Exit(1)
	}

	repository := postgres.NewOrderRepository(db)
	orderService := service.NewOrderService(repository)
	router := handler.NewRouter(orderService, logger)
	address := os.Getenv("HTTP_ADDR")
	if address == "" {
		address = ":8080"
	}
	logger.Info("starting HTTP server", slog.String("address", address))

	server := &http.Server{
		Addr:    address,
		Handler: router,
	}

	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		logger.Error("HTTP server stopped", slog.String("error", err.Error()))
		os.Exit(1)
	}
}
