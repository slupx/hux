package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/slupx/hux/internal/stream"
)

const (
	maxWebhookBodyBytes = 5 << 20 // 5 MiB
	maxSlugLength       = 100
)

// Store defines the persistence contract required by Handler (Dependency Inversion Principle).
type Store interface {
	Ingest(ctx context.Context, slug string, input EventInput) (*IngestResult, error)
	GetEvent(ctx context.Context, id uuid.UUID) (*stream.StreamEvent, error)
}

// Metrics defines the instrumentation contract for webhook ingestion (DIP).
type Metrics interface {
	IncEventsIngested()
}

// Publisher broadcasts newly ingested events to live WebSocket listeners (DIP).
type Publisher interface {
	Publish(event stream.StreamEvent)
}

type Handler struct {
	store     Store
	metrics   Metrics
	publisher Publisher
}

func NewHandler(store Store) *Handler {
	return &Handler{store: store}
}

func (h *Handler) WithMetrics(m Metrics) *Handler {
	h.metrics = m
	return h
}

func (h *Handler) WithPublisher(p Publisher) *Handler {
	h.publisher = p
	return h
}

type errorResponse struct {
	Error string `json:"error"`
}

// HandleIngest captures an incoming webhook on /in/{slug}, stores the event,
// and enqueues deliveries for all targets connected to the pipe.
// TODO(security): Add per-pipe webhook signature verification (e.g. HMAC)
// and per-slug rate limiting before exposing to untrusted public traffic.
func (h *Handler) HandleIngest(w http.ResponseWriter, r *http.Request) {
	slug := strings.TrimSpace(chi.URLParam(r, "slug"))
	if slug == "" || len(slug) > maxSlugLength {
		writeError(w, http.StatusBadRequest, "invalid pipe slug")
		return
	}

	r.Body = http.MaxBytesReader(w, r.Body, maxWebhookBodyBytes)
	rawBody, err := io.ReadAll(r.Body)
	if err != nil {
		var maxBytesErr *http.MaxBytesError
		if errors.As(err, &maxBytesErr) {
			writeError(w, http.StatusRequestEntityTooLarge, "request body too large")
			return
		}
		writeError(w, http.StatusBadRequest, "failed to read request body")
		return
	}
	if rawBody == nil {
		rawBody = []byte{}
	}

	var payload []byte
	if isPostgresSafeJSON(rawBody) {
		payload = rawBody
	}

	input := EventInput{
		Method:  r.Method,
		Headers: r.Header.Clone(),
		RawBody: rawBody,
		Payload: payload,
	}

	result, err := h.store.Ingest(r.Context(), slug, input)
	if err != nil {
		if errors.Is(err, ErrPipeNotFound) {
			writeError(w, http.StatusNotFound, "pipe not found")
			return
		}
		slog.Error("ingest handler internal error", "slug", slug, "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	if h.metrics != nil {
		h.metrics.IncEventsIngested()
	}
	if h.publisher != nil {
		h.publisher.Publish(stream.StreamEvent{
			ID:         result.EventID,
			PipeID:     result.PipeID,
			Method:     input.Method,
			Headers:    input.Headers,
			RawBody:    input.RawBody,
			ReceivedAt: result.ReceivedAt,
		})
	}
	slog.Info("event ingested",
		"event_id", result.EventID.String(),
		"pipe_id", result.PipeID.String(),
		"method", input.Method,
		"deliveries_queued", result.DeliveriesQueued,
	)

	writeJSON(w, http.StatusAccepted, result)
}

// HandleGetEvent returns the raw stored event for GET /api/v1/events/{id} (used by `hux replay`).
func (h *Handler) HandleGetEvent(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid event id")
		return
	}

	event, err := h.store.GetEvent(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrEventNotFound) {
			writeError(w, http.StatusNotFound, "event not found")
			return
		}
		slog.Error("get event internal error", "event_id", id.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, event)
}

// isPostgresSafeJSON checks whether b is valid JSON and free of NUL escape sequences
// or NUL bytes, which PostgreSQL jsonb rejects.
func isPostgresSafeJSON(b []byte) bool {
	trimmed := bytes.TrimSpace(b)
	if len(trimmed) == 0 || !json.Valid(trimmed) {
		return false
	}
	if bytes.ContainsRune(trimmed, '\x00') || bytes.Contains(bytes.ToLower(trimmed), []byte(`\u0000`)) {
		return false
	}
	return true
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		slog.Error("failed to encode json response", "err", err)
	}
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, errorResponse{Error: message})
}
