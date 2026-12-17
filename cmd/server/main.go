package main

import (
	"context"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/joho/godotenv"
	"github.com/slupx/hux/internal/auth"
	"github.com/slupx/hux/internal/config"
	"github.com/slupx/hux/internal/delivery"
	"github.com/slupx/hux/internal/ingest"
	"github.com/slupx/hux/internal/metrics"
	"github.com/slupx/hux/internal/routing"
	"github.com/slupx/hux/internal/server"
	"github.com/slupx/hux/internal/storage"
	"github.com/slupx/hux/internal/stream"
)

func main() {
	_ = godotenv.Load()

	cfg := config.Load()

	opts := &slog.HandlerOptions{Level: slog.LevelInfo}
	var handler slog.Handler
	if cfg.IsProd() {
		handler = slog.NewJSONHandler(os.Stdout, opts)
	} else {
		handler = slog.NewTextHandler(os.Stdout, opts)
	}
	slog.SetDefault(slog.New(handler))

	authService, err := auth.NewService(cfg.AdminUser, cfg.AdminPassword, cfg.IsProd())
	if err != nil {
		slog.Error("invalid auth configuration", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool := storage.InitPostgres(cfg.DatabaseURL)
	defer pool.Close()

	appMetrics := metrics.New()

	deliveryRepo := delivery.NewRepository(pool)

	retentionMgr := delivery.NewRetentionManager(deliveryRepo, delivery.RetentionOptions{
		RetentionDays: cfg.AttemptsRetentionDays,
	})
	if err := retentionMgr.RunOnce(ctx); err != nil {
		slog.Error("failed initial delivery_attempts partition setup", "err", err)
		os.Exit(1)
	}
	retentionMgr.Start(ctx)
	defer retentionMgr.Wait()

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

	streamHub := stream.NewHub()
	streamHandler := stream.NewHandler(streamHub)

	ingestRepo := ingest.NewRepository(pool)
	ingestHandler := ingest.NewHandler(ingestRepo).WithMetrics(appMetrics).WithPublisher(streamHub)

	svr := server.New(cfg.Port)
	svr.MountRoutes(authService, routingHandler, ingestHandler, deliveryHandler, streamHandler, appMetrics.Handler())

	if err := svr.Start(ctx); err != nil {
		slog.Error("server exited with error", "err", err)
		stop()
	}
}
