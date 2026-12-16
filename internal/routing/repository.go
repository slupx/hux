package routing

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	ErrNotFound         = errors.New("resource not found")
	ErrConflict         = errors.New("resource already exists")
	ErrInvalidReference = errors.New("referenced resource not found")
)

type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{
		db: db,
	}
}

func mapDBError(err error, op string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		switch pgErr.Code {
		case "23505": // unique_violation
			return ErrConflict
		case "23503": // foreign_key_violation
			return ErrInvalidReference
		}
	}
	return fmt.Errorf("%s: %w", op, err)
}

// Targets
// TODO(security): Encrypt target signing secrets at rest (e.g. AES-GCM with a
// KMS-managed key) for multi-tenant production deployments.

func (r *Repository) CreateTarget(ctx context.Context, name, url, secret string) (*Target, error) {
	const query = `
		INSERT INTO targets (name, url, secret)
		VALUES ($1, $2, NULLIF($3, ''))
		RETURNING id, name, url, COALESCE(secret, ''), created_at, updated_at
	`

	target := &Target{}
	err := r.db.QueryRow(ctx, query, name, url, secret).Scan(
		&target.ID,
		&target.Name,
		&target.URL,
		&target.Secret,
		&target.CreatedAt,
		&target.UpdatedAt,
	)
	if err != nil {
		return nil, mapDBError(err, "create target")
	}

	return target, nil
}

func (r *Repository) GetTarget(ctx context.Context, id uuid.UUID) (*Target, error) {
	const query = `
		SELECT id, name, url, COALESCE(secret, ''), created_at, updated_at
		FROM targets
		WHERE id = $1
	`

	target := &Target{}
	err := r.db.QueryRow(ctx, query, id).Scan(
		&target.ID,
		&target.Name,
		&target.URL,
		&target.Secret,
		&target.CreatedAt,
		&target.UpdatedAt,
	)
	if err != nil {
		return nil, mapDBError(err, "get target")
	}

	return target, nil
}

func (r *Repository) ListTargets(ctx context.Context) ([]Target, error) {
	const query = `
		SELECT id, name, url, COALESCE(secret, ''), created_at, updated_at
		FROM targets
		ORDER BY created_at DESC
	`

	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, mapDBError(err, "list targets")
	}
	defer rows.Close()

	targets := make([]Target, 0)
	for rows.Next() {
		var t Target
		if err := rows.Scan(&t.ID, &t.Name, &t.URL, &t.Secret, &t.CreatedAt, &t.UpdatedAt); err != nil {
			return nil, mapDBError(err, "scan target")
		}
		targets = append(targets, t)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(err, "iterate targets")
	}

	return targets, nil
}

func (r *Repository) UpdateTarget(ctx context.Context, id uuid.UUID, name, url, secret string) (*Target, error) {
	const query = `
		UPDATE targets
		SET name = $2, url = $3, secret = NULLIF($4, ''), updated_at = now()
		WHERE id = $1
		RETURNING id, name, url, COALESCE(secret, ''), created_at, updated_at
	`

	target := &Target{}
	err := r.db.QueryRow(ctx, query, id, name, url, secret).Scan(
		&target.ID,
		&target.Name,
		&target.URL,
		&target.Secret,
		&target.CreatedAt,
		&target.UpdatedAt,
	)
	if err != nil {
		return nil, mapDBError(err, "update target")
	}

	return target, nil
}

func (r *Repository) DeleteTarget(ctx context.Context, id uuid.UUID) error {
	const query = `DELETE FROM targets WHERE id = $1`

	tag, err := r.db.Exec(ctx, query, id)
	if err != nil {
		return mapDBError(err, "delete target")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

// Pipes

func (r *Repository) CreatePipe(ctx context.Context, name, slug string) (*Pipe, error) {
	const query = `
		INSERT INTO pipes (name, slug)
		VALUES ($1, $2)
		RETURNING id, COALESCE(name, ''), slug, created_at, updated_at
	`

	pipe := &Pipe{}
	err := r.db.QueryRow(ctx, query, name, slug).Scan(
		&pipe.ID,
		&pipe.Name,
		&pipe.Slug,
		&pipe.CreatedAt,
		&pipe.UpdatedAt,
	)
	if err != nil {
		return nil, mapDBError(err, "create pipe")
	}

	return pipe, nil
}

func (r *Repository) GetPipe(ctx context.Context, id uuid.UUID) (*Pipe, error) {
	const query = `
		SELECT id, COALESCE(name, ''), slug, created_at, updated_at
		FROM pipes
		WHERE id = $1
	`

	pipe := &Pipe{}
	err := r.db.QueryRow(ctx, query, id).Scan(
		&pipe.ID,
		&pipe.Name,
		&pipe.Slug,
		&pipe.CreatedAt,
		&pipe.UpdatedAt,
	)
	if err != nil {
		return nil, mapDBError(err, "get pipe")
	}

	return pipe, nil
}

func (r *Repository) ListPipes(ctx context.Context) ([]Pipe, error) {
	const query = `
		SELECT id, COALESCE(name, ''), slug, created_at, updated_at
		FROM pipes
		ORDER BY created_at DESC
	`

	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, mapDBError(err, "list pipes")
	}
	defer rows.Close()

	pipes := make([]Pipe, 0)
	for rows.Next() {
		var p Pipe
		if err := rows.Scan(&p.ID, &p.Name, &p.Slug, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, mapDBError(err, "scan pipe")
		}
		pipes = append(pipes, p)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(err, "iterate pipes")
	}

	return pipes, nil
}

func (r *Repository) UpdatePipe(ctx context.Context, id uuid.UUID, name string) (*Pipe, error) {
	const query = `
		UPDATE pipes
		SET name = $2, updated_at = now()
		WHERE id = $1
		RETURNING id, COALESCE(name, ''), slug, created_at, updated_at
	`

	pipe := &Pipe{}
	err := r.db.QueryRow(ctx, query, id, name).Scan(
		&pipe.ID,
		&pipe.Name,
		&pipe.Slug,
		&pipe.CreatedAt,
		&pipe.UpdatedAt,
	)
	if err != nil {
		return nil, mapDBError(err, "update pipe")
	}

	return pipe, nil
}

func (r *Repository) DeletePipe(ctx context.Context, id uuid.UUID) error {
	const query = `DELETE FROM pipes WHERE id = $1`

	tag, err := r.db.Exec(ctx, query, id)
	if err != nil {
		return mapDBError(err, "delete pipe")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}

// Connections

func (r *Repository) CreateConnection(ctx context.Context, pipeID, targetID uuid.UUID) (*Connection, error) {
	const query = `
		INSERT INTO connections (pipe_id, target_id)
		VALUES ($1, $2)
		RETURNING id, pipe_id, target_id
	`

	conn := &Connection{}
	err := r.db.QueryRow(ctx, query, pipeID, targetID).Scan(
		&conn.ID,
		&conn.PipeID,
		&conn.TargetID,
	)
	if err != nil {
		return nil, mapDBError(err, "create connection")
	}

	return conn, nil
}

func (r *Repository) GetConnection(ctx context.Context, id uuid.UUID) (*Connection, error) {
	const query = `
		SELECT id, pipe_id, target_id
		FROM connections
		WHERE id = $1
	`

	conn := &Connection{}
	err := r.db.QueryRow(ctx, query, id).Scan(
		&conn.ID,
		&conn.PipeID,
		&conn.TargetID,
	)
	if err != nil {
		return nil, mapDBError(err, "get connection")
	}

	return conn, nil
}

func (r *Repository) ListConnections(ctx context.Context) ([]Connection, error) {
	const query = `
		SELECT id, pipe_id, target_id
		FROM connections
		ORDER BY id DESC
	`

	rows, err := r.db.Query(ctx, query)
	if err != nil {
		return nil, mapDBError(err, "list connections")
	}
	defer rows.Close()

	conns := make([]Connection, 0)
	for rows.Next() {
		var c Connection
		if err := rows.Scan(&c.ID, &c.PipeID, &c.TargetID); err != nil {
			return nil, mapDBError(err, "scan connection")
		}
		conns = append(conns, c)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(err, "iterate connections")
	}

	return conns, nil
}

func (r *Repository) ListConnectionsByPipe(ctx context.Context, pipeID uuid.UUID) ([]Connection, error) {
	const query = `
		SELECT id, pipe_id, target_id
		FROM connections
		WHERE pipe_id = $1
		ORDER BY id DESC
	`

	rows, err := r.db.Query(ctx, query, pipeID)
	if err != nil {
		return nil, mapDBError(err, "list connections by pipe")
	}
	defer rows.Close()

	conns := make([]Connection, 0)
	for rows.Next() {
		var c Connection
		if err := rows.Scan(&c.ID, &c.PipeID, &c.TargetID); err != nil {
			return nil, mapDBError(err, "scan connection")
		}
		conns = append(conns, c)
	}
	if err := rows.Err(); err != nil {
		return nil, mapDBError(err, "iterate connections by pipe")
	}

	return conns, nil
}

func (r *Repository) UpdateConnection(ctx context.Context, id, pipeID, targetID uuid.UUID) (*Connection, error) {
	const query = `
		UPDATE connections
		SET pipe_id = $2, target_id = $3
		WHERE id = $1
		RETURNING id, pipe_id, target_id
	`

	conn := &Connection{}
	err := r.db.QueryRow(ctx, query, id, pipeID, targetID).Scan(
		&conn.ID,
		&conn.PipeID,
		&conn.TargetID,
	)
	if err != nil {
		return nil, mapDBError(err, "update connection")
	}

	return conn, nil
}

func (r *Repository) DeleteConnection(ctx context.Context, id uuid.UUID) error {
	const query = `DELETE FROM connections WHERE id = $1`

	tag, err := r.db.Exec(ctx, query, id)
	if err != nil {
		return mapDBError(err, "delete connection")
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	return nil
}
