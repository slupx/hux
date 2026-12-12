package config

import (
	"os"
	"strconv"
	"strings"
)

const (
	defaultEnv             = "dev"
	defaultDeliveryWorkers = 50
)

type Config struct {
	Env             string
	DatabaseURL     string
	Port            string
	DeliveryWorkers int
}

func Load() *Config {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	if env == "" {
		env = defaultEnv
	}

	workers := defaultDeliveryWorkers
	if raw := os.Getenv("DELIVERY_WORKERS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			workers = parsed
		}
	}

	return &Config{
		Env:             env,
		DatabaseURL:     os.Getenv("DATABASE_URL"),
		Port:            os.Getenv("PORT"),
		DeliveryWorkers: workers,
	}
}

func (c *Config) IsProd() bool {
	return c.Env == "prod" || c.Env == "production"
}
