package ingest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/slupx/hux/internal/stream"
)

const deliveryNotifyChannel = "new_delivery"

var (
	ErrPipeNotFound  = errors.New("pipe not found")
	ErrEventNotFound = errors.New("event not found")
)

type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

// Ingest atomically resolves the pipe by slug, persists the raw webhook event,
// and creates one pending delivery record for every target connected to that pipe.
func (r *Repository) Ingest(ctx context.Context, slug string, input EventInput) (*IngestResult, error) {
	headersJSON, err := json.Marshal(input.Headers)
	if err != nil {
		return nil, fmt.Errorf("marshal headers: %w", err)
	}

	rawBody := input.RawBody
	if rawBody == nil {
		rawBody = []byte{}
	}

	var payload any
	if len(input.Payload) > 0 {
		payload = input.Payload
	}

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin ingest tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var pipeID uuid.UUID
	const findPipeQuery = `SELECT id FROM pipes WHERE slug = $1`
	if err := tx.QueryRow(ctx, findPipeQuery, slug).Scan(&pipeID); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrPipeNotFound
		}
		return nil, fmt.Errorf("find pipe by slug: %w", err)
	}

	result := &IngestResult{PipeID: pipeID}
	const insertEventQuery = `
		INSERT INTO events (pipe_id, method, headers, raw_body, payload)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id, received_at
	`
	if err := tx.QueryRow(ctx, insertEventQuery, pipeID, input.Method, headersJSON, rawBody, payload).Scan(
		&result.EventID,
		&result.ReceivedAt,
	); err != nil {
		return nil, fmt.Errorf("insert event: %w", err)
	}

	const enqueueDeliveriesQuery = `
		INSERT INTO deliveries (event_id, target_id)
		SELECT $1, target_id
		FROM connections
		WHERE pipe_id = $2
	`
	tag, err := tx.Exec(ctx, enqueueDeliveriesQuery, result.EventID, pipeID)
	if err != nil {
		return nil, fmt.Errorf("enqueue deliveries: %w", err)
	}
	result.DeliveriesQueued = int(tag.RowsAffected())

	if result.DeliveriesQueued > 0 {
		if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, deliveryNotifyChannel, result.EventID.String()); err != nil {
			return nil, fmt.Errorf("notify delivery channel: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit ingest tx: %w", err)
	}

	return result, nil
}

// GetEvent fetches a stored immutable webhook event by ID for CLI replay.
func (r *Repository) GetEvent(ctx context.Context, id uuid.UUID) (*stream.StreamEvent, error) {
	const query = `
		SELECT id, pipe_id, method, headers, raw_body, received_at
		FROM events
		WHERE id = $1
	`

	var (
		ev         stream.StreamEvent
		headersRaw []byte
	)
	if err := r.db.QueryRow(ctx, query, id).Scan(
		&ev.ID,
		&ev.PipeID,
		&ev.Method,
		&headersRaw,
		&ev.RawBody,
		&ev.ReceivedAt,
	); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrEventNotFound
		}
		return nil, fmt.Errorf("get event: %w", err)
	}

	ev.Headers = make(http.Header)
	if len(headersRaw) > 0 {
		if err := json.Unmarshal(headersRaw, &ev.Headers); err != nil {
			return nil, fmt.Errorf("unmarshal event headers: %w", err)
		}
	}

	return &ev, nil
}
