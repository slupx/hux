package stream

import (
	"net/http"
	"time"

	"github.com/google/uuid"
)

// StreamEvent is the wire format shared by live WebSocket streams and event replay fetches.
type StreamEvent struct {
	ID         uuid.UUID   `json:"id"`
	PipeID     uuid.UUID   `json:"pipe_id"`
	Method     string      `json:"method"`
	Headers    http.Header `json:"headers"`
	RawBody    []byte      `json:"raw_body"`
	ReceivedAt time.Time   `json:"received_at"`
}
