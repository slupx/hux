package delivery

import (
	"net/http"
	"time"

	"github.com/google/uuid"
)

const (
	StatusPending    = "pending"
	StatusProcessing = "processing"
	StatusDelivered  = "delivered"
	StatusDLQ        = "dlq"
)

// ClaimedDelivery represents a pending delivery row locked and claimed by the worker pool.
type ClaimedDelivery struct {
	ID           uuid.UUID
	EventID      uuid.UUID
	TargetID     uuid.UUID
	AttemptCount int
}

// DeliveryData holds the immutable webhook payload and target URL needed to send a delivery.
type DeliveryData struct {
	Method       string
	Headers      http.Header
	RawBody      []byte
	TargetURL    string
	TargetSecret string
}

// AttemptRecord captures the outcome of a single HTTP delivery attempt.
type AttemptRecord struct {
	DeliveryID   uuid.UUID
	StatusCode   *int
	ResponseBody *string
	DurationMS   int
	ErrorMessage *string
}

// RetryUpdate describes how a failed delivery should be transitioned.
type RetryUpdate struct {
	Status      string
	NextRetryAt time.Time
}

// ListFilter holds query parameters for cursor-paginated delivery listing.
type ListFilter struct {
	Limit    int
	Cursor   *uuid.UUID
	Status   string
	PipeID   *uuid.UUID
	TargetID *uuid.UUID
	Search   string
}

// DeliveryListItem represents a single row in the deliveries table.
type DeliveryListItem struct {
	ID           uuid.UUID `json:"id"`
	EventID      uuid.UUID `json:"event_id"`
	PipeID       uuid.UUID `json:"pipe_id"`
	PipeName     string    `json:"pipe_name"`
	PipeSlug     string    `json:"pipe_slug"`
	TargetID     uuid.UUID `json:"target_id"`
	TargetName   string    `json:"target_name"`
	TargetURL    string    `json:"target_url"`
	Status       string    `json:"status"`
	AttemptCount int       `json:"attempt_count"`
	CreatedAt    time.Time `json:"created_at"`
	UpdatedAt    time.Time `json:"updated_at"`
	NextRetryAt  time.Time `json:"next_retry_at"`
}

// DeliveryListResponse is the cursor-paginated list response.
type DeliveryListResponse struct {
	Items      []DeliveryListItem `json:"items"`
	NextCursor *string            `json:"next_cursor"`
	HasMore    bool               `json:"has_more"`
}

// EventDetail holds the immutable webhook event details for the detail panel.
type EventDetail struct {
	ID         uuid.UUID   `json:"id"`
	Method     string      `json:"method"`
	Headers    http.Header `json:"headers"`
	RawBody    string      `json:"raw_body"`
	ReceivedAt time.Time   `json:"received_at"`
}

// AttemptDetail represents a single delivery attempt in chronological order.
type AttemptDetail struct {
	ID           uuid.UUID `json:"id"`
	StatusCode   *int      `json:"status_code"`
	ResponseBody *string   `json:"response_body"`
	DurationMS   int       `json:"duration_ms"`
	ErrorMessage *string   `json:"error_message"`
	CreatedAt    time.Time `json:"created_at"`
}

// DeliveryDetail is returned by GET /api/v1/deliveries/{id}.
type DeliveryDetail struct {
	DeliveryListItem
	Event    EventDetail     `json:"event"`
	Attempts []AttemptDetail `json:"attempts"`
}
