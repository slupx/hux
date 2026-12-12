package config

import (
	"os"
	"strconv"
)

const defaultDeliveryWorkers = 50

type Config struct {
	DatabaseURL     string
	Port            string
	DeliveryWorkers int
}

func Load() *Config {
	workers := defaultDeliveryWorkers
	if raw := os.Getenv("DELIVERY_WORKERS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			workers = parsed
		}
	}

	return &Config{
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		Port:            os.Getenv("PORT"),
		DeliveryWorkers: workers,
	}
}
