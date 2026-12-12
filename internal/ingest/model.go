package ingest

import (
	"net/http"
	"time"

	"github.com/google/uuid"
)

// EventInput represents a raw incoming webhook captured by the HTTP layer.
type EventInput struct {
	Method  string
	Headers http.Header
	RawBody []byte
	Payload []byte // Valid JSON bytes, or nil if the body is not valid JSON.
}

// IngestResult summarizes the persisted event and queued deliveries.
type IngestResult struct {
	EventID          uuid.UUID `json:"event_id"`
	PipeID           uuid.UUID `json:"pipe_id"`
	DeliveriesQueued int       `json:"deliveries_queued"`
	ReceivedAt       time.Time `json:"received_at"`
}
