package config

import (
	"os"
	"strconv"
	"strings"
)

const (
	defaultEnv                   = "dev"
	defaultAdminUser             = "admin"
	defaultDeliveryWorkers       = 50
	defaultAttemptsRetentionDays = 14
)

type Config struct {
	Env                   string
	DatabaseURL           string
	Port                  string
	DeliveryWorkers       int
	AttemptsRetentionDays int
	AdminUser             string
	AdminPassword         string
}

func Load() *Config {
	env := strings.ToLower(strings.TrimSpace(os.Getenv("APP_ENV")))
	if env == "" {
		env = defaultEnv
	}

	adminUser := strings.TrimSpace(os.Getenv("HUX_ADMIN_USER"))
	if adminUser == "" {
		adminUser = defaultAdminUser
	}

	workers := defaultDeliveryWorkers
	if raw := os.Getenv("DELIVERY_WORKERS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			workers = parsed
		}
	}

	retentionDays := defaultAttemptsRetentionDays
	if raw := os.Getenv("ATTEMPTS_RETENTION_DAYS"); raw != "" {
		if parsed, err := strconv.Atoi(raw); err == nil && parsed > 0 {
			retentionDays = parsed
		}
	}

	return &Config{
		Env:                   env,
		DatabaseURL:           os.Getenv("DATABASE_URL"),
		Port:                  os.Getenv("PORT"),
		DeliveryWorkers:       workers,
		AttemptsRetentionDays: retentionDays,
		AdminUser:             adminUser,
		AdminPassword:         os.Getenv("HUX_ADMIN_PASSWORD"),
	}
}

func (c *Config) IsProd() bool {
	return c.Env == "prod" || c.Env == "production"
}
