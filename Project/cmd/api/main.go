package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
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
	if err := run(logger); err != nil {
		logger.Error("server stopped", slog.Any("error", err))
		os.Exit(1)
	}
	logger.Info("server stopped")
}

func run(logger *slog.Logger) (runErr error) {
	databaseURL := os.Getenv("DATABASE_URL")
	if databaseURL == "" {
		return fmt.Errorf("DATABASE_URL is required")
	}

	db, err := sqlx.Open("pgx", databaseURL)
	if err != nil {
		return fmt.Errorf("open PostgreSQL connection: %w", err)
	}
	defer func() {
		if err := db.Close(); err != nil {
			runErr = errors.Join(runErr, fmt.Errorf("close PostgreSQL connection: %w", err))
		}
	}()
	db.SetMaxOpenConns(20)

	startupCtx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := db.PingContext(startupCtx); err != nil {
		return fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	if err := postgres.MigrateUp(startupCtx, db.DB); err != nil {
		return fmt.Errorf("apply PostgreSQL migrations: %w", err)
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

	signalCtx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.ListenAndServe()
	}()

	select {
	case err := <-serverErrors:
		if err != nil && !errors.Is(err, http.ErrServerClosed) {
			runErr = fmt.Errorf("serve HTTP: %w", err)
		}
	case <-signalCtx.Done():
		logger.Info("shutdown signal received")
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()

		if err := server.Shutdown(shutdownCtx); err != nil {
			runErr = fmt.Errorf("gracefully shut down HTTP server: %w", err)
			if closeErr := server.Close(); closeErr != nil {
				runErr = errors.Join(runErr, fmt.Errorf("force close HTTP server: %w", closeErr))
			}
			logger.Warn("forced HTTP server close", slog.Any("error", err))
		}

		if err := <-serverErrors; err != nil && !errors.Is(err, http.ErrServerClosed) {
			runErr = errors.Join(runErr, fmt.Errorf("serve HTTP: %w", err))
		}
	}
	return runErr
}
