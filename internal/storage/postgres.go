package storage

import (
	"context"
	"database/sql"
	"embed"
	"log"

	"github.com/jackc/pgx/v5/pgxpool"
	_ "github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"
)

//go:embed migrations/*.sql
var embedMigrations embed.FS

func InitPostgres(URL string) *pgxpool.Pool {
	var pool *pgxpool.Pool
	ctx := context.Background()

	var err error
	pool, err = pgxpool.New(ctx, URL)
	if err != nil {
		log.Fatalf("Unable to connect to database: %v\n", err)
	}

	if err := pool.Ping(ctx); err != nil {
		log.Fatalf("Unable to ping database: %v\n", err)
	}

	goose.SetBaseFS(embedMigrations)
	goose.SetDialect("postgres")
	db, err := sql.Open("pgx", URL)
	if err != nil {
		log.Fatalf("Failed to open standard db for migration: %v\n", err)
	}
	if err := goose.Up(db, "migrations"); err != nil {
		log.Fatalf("Failed to run migration: %v\n", err)
	}
	db.Close()

	return pool
}
