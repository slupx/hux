package storage

import (
	"context"
	"database/sql"
	"embed"
	"log/slog"
	"os"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var embedMigrations embed.FS

func InitPostgres(URL string) *pgxpool.Pool {
	ctx := context.Background()

	pool, err := pgxpool.New(ctx, URL)
	if err != nil {
		slog.Error("unable to connect to database", "err", err)
		os.Exit(1)
	}

	if err := pool.Ping(ctx); err != nil {
		slog.Error("unable to ping database", "err", err)
		os.Exit(1)
	}

	goose.SetBaseFS(embedMigrations)
	goose.SetDialect("postgres")
	db, err := sql.Open("pgx", URL)
	if err != nil {
		slog.Error("failed to open standard db for migration", "err", err)
		os.Exit(1)
	}
	if err := goose.Up(db, "migrations"); err != nil {
		slog.Error("failed to run migration", "err", err)
		os.Exit(1)
	}
	db.Close()

	slog.Info("postgres connected and migrations applied")
	return pool
}
