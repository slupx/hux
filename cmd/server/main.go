package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/joho/godotenv"
	"github.com/slupx/hux/internal/config"
	"github.com/slupx/hux/internal/delivery"
	"github.com/slupx/hux/internal/ingest"
	"github.com/slupx/hux/internal/metrics"
	"github.com/slupx/hux/internal/routing"
	"github.com/slupx/hux/internal/server"
	"github.com/slupx/hux/internal/storage"
)

func main() {
	logger := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{
		Level: slog.LevelInfo,
	}))
	slog.SetDefault(logger)

	_ = godotenv.Load()

	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool := storage.InitPostgres(cfg.DatabaseURL)
	defer pool.Close()

	appMetrics := metrics.New()

	deliveryRepo := delivery.NewRepository(pool)
	deliveryListener := delivery.NewPostgresListener(pool, delivery.NotifyChannel)
	deliveryListener.Start(ctx)
	defer deliveryListener.Wait()

	workerPool := delivery.NewWorkerPool(deliveryRepo, delivery.Options{
		NumWorkers: cfg.DeliveryWorkers,
		Notifier:   deliveryListener,
		Metrics:    appMetrics,
	})
	workerPool.Start(ctx)
	defer workerPool.Wait()

	deliveryHandler := delivery.NewHandler(deliveryRepo)

	routingRepo := routing.NewRepository(pool)
	routingHandler := routing.NewHandler(routingRepo)

	ingestRepo := ingest.NewRepository(pool)
	ingestHandler := ingest.NewHandler(ingestRepo).WithMetrics(appMetrics)

	svr := server.New(cfg.Port)
	svr.MountRoutes(routingHandler, ingestHandler, deliveryHandler, appMetrics.Handler())

	if err := svr.Start(ctx); err != nil {
		slog.Error("server exited with error", "err", err)
		stop()
	}
}
