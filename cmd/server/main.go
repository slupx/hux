package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/joho/godotenv"
	"github.com/slupx/hux/internal/config"
	"github.com/slupx/hux/internal/delivery"
	"github.com/slupx/hux/internal/ingest"
	"github.com/slupx/hux/internal/routing"
	"github.com/slupx/hux/internal/server"
	"github.com/slupx/hux/internal/storage"
)

func main() {
	_ = godotenv.Load()

	cfg := config.Load()

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	pool := storage.InitPostgres(cfg.DatabaseURL)
	defer pool.Close()

	deliveryRepo := delivery.NewRepository(pool)
	deliveryListener := delivery.NewPostgresListener(pool, delivery.NotifyChannel)
	deliveryListener.Start(ctx)
	defer deliveryListener.Wait()

	workerPool := delivery.NewWorkerPool(deliveryRepo, delivery.Options{
		NumWorkers: cfg.DeliveryWorkers,
		Notifier:   deliveryListener,
	})
	workerPool.Start(ctx)
	defer workerPool.Wait()

	deliveryHandler := delivery.NewHandler(deliveryRepo)

	routingRepo := routing.NewRepository(pool)
	routingHandler := routing.NewHandler(routingRepo)

	ingestRepo := ingest.NewRepository(pool)
	ingestHandler := ingest.NewHandler(ingestRepo)

	svr := server.New(cfg.Port)
	svr.MountRoutes(routingHandler, ingestHandler, deliveryHandler)

	if err := svr.Start(ctx); err != nil {
		log.Println(err)
		stop()
	}
}
