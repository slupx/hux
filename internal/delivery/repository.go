package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

var ErrNotFound = errors.New("delivery data not found")

type Repository struct {
	db *pgxpool.Pool
}

func NewRepository(db *pgxpool.Pool) *Repository {
	return &Repository{db: db}
}

func (r *Repository) ClaimBatch(ctx context.Context, limit int) ([]ClaimedDelivery, error) {
	const query = `
		UPDATE deliveries
		SET status = 'processing', updated_at = now()
		WHERE id IN (
			SELECT id
			FROM deliveries
			WHERE status = 'pending'
			  AND next_retry_at <= now()
			ORDER BY next_retry_at ASC
			LIMIT $1
			FOR UPDATE SKIP LOCKED
		)
		RETURNING id, event_id, target_id, attempt_count
	`

	rows, err := r.db.Query(ctx, query, limit)
	if err != nil {
		return nil, fmt.Errorf("claim deliveries: %w", err)
	}
	defer rows.Close()

	claimed := make([]ClaimedDelivery, 0)
	for rows.Next() {
		var d ClaimedDelivery
		if err := rows.Scan(&d.ID, &d.EventID, &d.TargetID, &d.AttemptCount); err != nil {
			return nil, fmt.Errorf("scan claimed delivery: %w", err)
		}
		claimed = append(claimed, d)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate claimed deliveries: %w", err)
	}

	return claimed, nil
}

// GetDeliveryData fetches the immutable webhook event and destination URL/secret for a delivery.
func (r *Repository) GetDeliveryData(ctx context.Context, eventID, targetID uuid.UUID) (*DeliveryData, error) {
	const query = `
		SELECT e.method, e.headers, e.raw_body, t.url, COALESCE(t.secret, '')
		FROM events e
		JOIN targets t ON t.id = $2
		WHERE e.id = $1
	`

	var (
		data       DeliveryData
		headersRaw []byte
	)
	err := r.db.QueryRow(ctx, query, eventID, targetID).Scan(
		&data.Method,
		&headersRaw,
		&data.RawBody,
		&data.TargetURL,
		&data.TargetSecret,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get delivery data: %w", err)
	}

	data.Headers = make(http.Header)
	if len(headersRaw) > 0 {
		if err := json.Unmarshal(headersRaw, &data.Headers); err != nil {
			return nil, fmt.Errorf("unmarshal event headers: %w", err)
		}
	}

	return &data, nil
}

func (r *Repository) RecordSuccess(ctx context.Context, attempt AttemptRecord) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin record success tx: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := insertAttempt(ctx, tx, attempt); err != nil {
		return err
	}

	const updateQuery = `
		UPDATE deliveries
		SET status = 'delivered',
		    attempt_count = attempt_count + 1,
		    updated_at = now()
		WHERE id = $1
	`
	if _, err := tx.Exec(ctx, updateQuery, attempt.DeliveryID); err != nil {
		return fmt.Errorf("mark delivery delivered: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit record success tx: %w", err)
	}
	return nil
}

func (r *Repository) RecordFailure(ctx context.Context, attempt AttemptRecord, update RetryUpdate) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin record failure tx: %w", err)
	}
	defer tx.Rollback(ctx)

	if err := insertAttempt(ctx, tx, attempt); err != nil {
		return err
	}

	const updateQuery = `
		UPDATE deliveries
		SET status = $2,
		    attempt_count = attempt_count + 1,
		    next_retry_at = $3,
		    updated_at = now()
		WHERE id = $1
	`
	if _, err := tx.Exec(ctx, updateQuery, attempt.DeliveryID, update.Status, update.NextRetryAt); err != nil {
		return fmt.Errorf("update failed delivery: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit record failure tx: %w", err)
	}
	return nil
}

func insertAttempt(ctx context.Context, tx pgx.Tx, attempt AttemptRecord) error {
	const query = `
		INSERT INTO delivery_attempts (delivery_id, status_code, response_body, duration_ms, error_message)
		VALUES ($1, $2, $3, $4, $5)
	`
	if _, err := tx.Exec(
		ctx,
		query,
		attempt.DeliveryID,
		attempt.StatusCode,
		attempt.ResponseBody,
		attempt.DurationMS,
		attempt.ErrorMessage,
	); err != nil {
		return fmt.Errorf("insert delivery attempt: %w", err)
	}
	return nil
}

// ListDeliveries returns cursor-paginated deliveries ordered newest-first by UUIDv7 id.
func (r *Repository) ListDeliveries(ctx context.Context, filter ListFilter) (*DeliveryListResponse, error) {
	limit := filter.Limit
	if limit <= 0 || limit > 100 {
		limit = 50
	}

	var (
		conditions []string
		args       []any
		argIdx     = 1
	)

	if filter.Cursor != nil {
		conditions = append(conditions, fmt.Sprintf("d.id < $%d", argIdx))
		args = append(args, *filter.Cursor)
		argIdx++
	}
	if filter.Status != "" {
		conditions = append(conditions, fmt.Sprintf("d.status = $%d", argIdx))
		args = append(args, filter.Status)
		argIdx++
	}
	if filter.PipeID != nil {
		conditions = append(conditions, fmt.Sprintf("e.pipe_id = $%d", argIdx))
		args = append(args, *filter.PipeID)
		argIdx++
	}
	if filter.TargetID != nil {
		conditions = append(conditions, fmt.Sprintf("d.target_id = $%d", argIdx))
		args = append(args, *filter.TargetID)
		argIdx++
	}
	if filter.Search != "" {
		conditions = append(conditions, fmt.Sprintf(`EXISTS (
			SELECT 1 FROM delivery_attempts da
			WHERE da.delivery_id = d.id
			  AND (da.error_message ILIKE $%d OR da.response_body ILIKE $%d)
		)`, argIdx, argIdx))
		args = append(args, "%"+filter.Search+"%")
		argIdx++
	}

	whereClause := ""
	if len(conditions) > 0 {
		whereClause = "WHERE " + strings.Join(conditions, " AND ")
	}

	query := fmt.Sprintf(`
		SELECT
			d.id, d.event_id,
			p.id, COALESCE(p.name, ''), p.slug,
			t.id, t.name, t.url,
			d.status, d.attempt_count, d.created_at, d.updated_at, d.next_retry_at
		FROM deliveries d
		JOIN events e ON e.id = d.event_id
		JOIN pipes p ON p.id = e.pipe_id
		JOIN targets t ON t.id = d.target_id
		%s
		ORDER BY d.id DESC
		LIMIT $%d
	`, whereClause, argIdx)
	args = append(args, limit+1)

	rows, err := r.db.Query(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list deliveries: %w", err)
	}
	defer rows.Close()

	items := make([]DeliveryListItem, 0, limit)
	for rows.Next() {
		var item DeliveryListItem
		if err := rows.Scan(
			&item.ID, &item.EventID,
			&item.PipeID, &item.PipeName, &item.PipeSlug,
			&item.TargetID, &item.TargetName, &item.TargetURL,
			&item.Status, &item.AttemptCount, &item.CreatedAt, &item.UpdatedAt, &item.NextRetryAt,
		); err != nil {
			return nil, fmt.Errorf("scan delivery item: %w", err)
		}
		items = append(items, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate deliveries: %w", err)
	}

	hasMore := len(items) > limit
	var nextCursor *string
	if hasMore {
		items = items[:limit]
		cursorStr := items[len(items)-1].ID.String()
		nextCursor = &cursorStr
	}

	return &DeliveryListResponse{
		Items:      items,
		NextCursor: nextCursor,
		HasMore:    hasMore,
	}, nil
}

// GetDeliveryDetail loads a single delivery with its immutable event and chronological attempts.
func (r *Repository) GetDeliveryDetail(ctx context.Context, id uuid.UUID) (*DeliveryDetail, error) {
	const detailQuery = `
		SELECT
			d.id, d.event_id,
			p.id, COALESCE(p.name, ''), p.slug,
			t.id, t.name, t.url,
			d.status, d.attempt_count, d.created_at, d.updated_at, d.next_retry_at,
			e.method, e.headers, e.raw_body, e.received_at
		FROM deliveries d
		JOIN events e ON e.id = d.event_id
		JOIN pipes p ON p.id = e.pipe_id
		JOIN targets t ON t.id = d.target_id
		WHERE d.id = $1
	`

	var (
		detail     DeliveryDetail
		headersRaw []byte
		rawBody    []byte
	)
	err := r.db.QueryRow(ctx, detailQuery, id).Scan(
		&detail.ID, &detail.EventID,
		&detail.PipeID, &detail.PipeName, &detail.PipeSlug,
		&detail.TargetID, &detail.TargetName, &detail.TargetURL,
		&detail.Status, &detail.AttemptCount, &detail.CreatedAt, &detail.UpdatedAt, &detail.NextRetryAt,
		&detail.Event.Method, &headersRaw, &rawBody, &detail.Event.ReceivedAt,
	)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("get delivery detail: %w", err)
	}

	detail.Event.ID = detail.EventID
	detail.Event.RawBody = string(rawBody)
	detail.Event.Headers = make(http.Header)
	if len(headersRaw) > 0 {
		if err := json.Unmarshal(headersRaw, &detail.Event.Headers); err != nil {
			return nil, fmt.Errorf("unmarshal event headers: %w", err)
		}
	}

	const attemptsQuery = `
		SELECT id, status_code, response_body, duration_ms, error_message, created_at
		FROM delivery_attempts
		WHERE delivery_id = $1
		ORDER BY created_at ASC, id ASC
	`
	rows, err := r.db.Query(ctx, attemptsQuery, id)
	if err != nil {
		return nil, fmt.Errorf("list delivery attempts: %w", err)
	}
	defer rows.Close()

	detail.Attempts = make([]AttemptDetail, 0)
	for rows.Next() {
		var a AttemptDetail
		if err := rows.Scan(
			&a.ID, &a.StatusCode, &a.ResponseBody, &a.DurationMS, &a.ErrorMessage, &a.CreatedAt,
		); err != nil {
			return nil, fmt.Errorf("scan delivery attempt: %w", err)
		}
		detail.Attempts = append(detail.Attempts, a)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate delivery attempts: %w", err)
	}

	return &detail, nil
}

// RetryDelivery requeues a single delivery for immediate processing and notifies listeners.
func (r *Repository) RetryDelivery(ctx context.Context, id uuid.UUID) error {
	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin retry delivery tx: %w", err)
	}
	defer tx.Rollback(ctx)

	const query = `
		UPDATE deliveries
		SET status = 'pending',
		    attempt_count = 0,
		    next_retry_at = now(),
		    updated_at = now()
		WHERE id = $1
	`
	tag, err := tx.Exec(ctx, query, id)
	if err != nil {
		return fmt.Errorf("retry delivery: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}

	if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel, id.String()); err != nil {
		return fmt.Errorf("notify delivery channel: %w", err)
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit retry delivery tx: %w", err)
	}
	return nil
}

// RetryAllDLQ requeues all DLQ deliveries matching the active filters and notifies listeners.
func (r *Repository) RetryAllDLQ(ctx context.Context, filter ListFilter) (int64, error) {
	var (
		conditions = []string{"d.status = 'dlq'"}
		args       []any
		argIdx     = 1
	)

	if filter.PipeID != nil {
		conditions = append(conditions, fmt.Sprintf("e.pipe_id = $%d", argIdx))
		args = append(args, *filter.PipeID)
		argIdx++
	}
	if filter.TargetID != nil {
		conditions = append(conditions, fmt.Sprintf("d.target_id = $%d", argIdx))
		args = append(args, *filter.TargetID)
		argIdx++
	}
	if filter.Search != "" {
		conditions = append(conditions, fmt.Sprintf(`EXISTS (
			SELECT 1 FROM delivery_attempts da
			WHERE da.delivery_id = d.id
			  AND (da.error_message ILIKE $%d OR da.response_body ILIKE $%d)
		)`, argIdx, argIdx))
		args = append(args, "%"+filter.Search+"%")
		argIdx++
	}

	query := fmt.Sprintf(`
		UPDATE deliveries d
		SET status = 'pending',
		    attempt_count = 0,
		    next_retry_at = now(),
		    updated_at = now()
		FROM events e
		WHERE e.id = d.event_id
		  AND %s
	`, strings.Join(conditions, " AND "))

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return 0, fmt.Errorf("begin retry dlq tx: %w", err)
	}
	defer tx.Rollback(ctx)

	tag, err := tx.Exec(ctx, query, args...)
	if err != nil {
		return 0, fmt.Errorf("retry dlq deliveries: %w", err)
	}

	requeued := tag.RowsAffected()
	if requeued > 0 {
		if _, err := tx.Exec(ctx, `SELECT pg_notify($1, $2)`, NotifyChannel, "retry_dlq"); err != nil {
			return 0, fmt.Errorf("notify delivery channel: %w", err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return 0, fmt.Errorf("commit retry dlq tx: %w", err)
	}
	return requeued, nil
}

const (
	attemptPartitionPrefix = "delivery_attempts_"
	attemptPartitionLayout = "2006_01_02"
	partitionLockKey       = int64(4829104712) // fixed advisory lock key for partition DDL
)

// EnsureAttemptPartitions creates daily UTC range partitions for delivery_attempts
// covering [startDay, startDay + daysAhead] inclusive.
func (r *Repository) EnsureAttemptPartitions(ctx context.Context, startDay time.Time, daysAhead int) error {
	base := startDay.UTC().Truncate(24 * time.Hour)

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin ensure partitions tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, partitionLockKey).Scan(&locked); err != nil {
		return fmt.Errorf("acquire partition lock: %w", err)
	}
	if !locked {
		return nil
	}

	for d := 0; d <= daysAhead; d++ {
		day := base.AddDate(0, 0, d)
		nextDay := day.AddDate(0, 0, 1)
		tableName := attemptPartitionPrefix + day.Format(attemptPartitionLayout)

		ddl := fmt.Sprintf(
			`CREATE TABLE IF NOT EXISTS %s PARTITION OF delivery_attempts FOR VALUES FROM ('%s') TO ('%s')`,
			pgx.Identifier{tableName}.Sanitize(),
			day.Format("2006-01-02 15:04:05+00"),
			nextDay.Format("2006-01-02 15:04:05+00"),
		)
		if _, err := tx.Exec(ctx, ddl); err != nil {
			return fmt.Errorf("create partition %s: %w", tableName, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit ensure partitions tx: %w", err)
	}
	return nil
}

// DropExpiredAttemptPartitions drops daily delivery_attempts partitions whose upper bound
// (day + 1 day) is at or before cutoff, returning the dropped partition names.
func (r *Repository) DropExpiredAttemptPartitions(ctx context.Context, cutoff time.Time) ([]string, error) {
	cutoffUTC := cutoff.UTC().Truncate(24 * time.Hour)

	tx, err := r.db.Begin(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin drop partitions tx: %w", err)
	}
	defer tx.Rollback(ctx)

	var locked bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock($1)`, partitionLockKey).Scan(&locked); err != nil {
		return nil, fmt.Errorf("acquire partition lock: %w", err)
	}
	if !locked {
		return nil, nil
	}

	const listQuery = `
		SELECT c.relname
		FROM pg_inherits i
		JOIN pg_class c ON c.oid = i.inhrelid
		WHERE i.inhparent = 'delivery_attempts'::regclass
	`
	rows, err := tx.Query(ctx, listQuery)
	if err != nil {
		return nil, fmt.Errorf("list attempt partitions: %w", err)
	}

	var toDrop []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return nil, fmt.Errorf("scan partition name: %w", err)
		}
		if !strings.HasPrefix(name, attemptPartitionPrefix) {
			continue
		}
		suffix := strings.TrimPrefix(name, attemptPartitionPrefix)
		partDay, parseErr := time.ParseInLocation(attemptPartitionLayout, suffix, time.UTC)
		if parseErr != nil {
			continue
		}
		// Partition covers [partDay, partDay + 1 day); drop once its entire day is older than cutoff.
		if !partDay.AddDate(0, 0, 1).After(cutoffUTC) {
			toDrop = append(toDrop, name)
		}
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return nil, fmt.Errorf("iterate attempt partitions: %w", err)
	}
	rows.Close()

	for _, name := range toDrop {
		ddl := fmt.Sprintf(`DROP TABLE IF EXISTS %s`, pgx.Identifier{name}.Sanitize())
		if _, err := tx.Exec(ctx, ddl); err != nil {
			return nil, fmt.Errorf("drop partition %s: %w", name, err)
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return nil, fmt.Errorf("commit drop partitions tx: %w", err)
	}
	return toDrop, nil
}
