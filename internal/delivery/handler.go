package delivery

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

const (
	defaultListLimit = 50
	maxListLimit     = 100
	maxSearchLength  = 256
	maxRetryBodySize = 64 << 10
)

// APIStore defines the read/retry persistence contract required by Handler (DIP).
type APIStore interface {
	ListDeliveries(ctx context.Context, filter ListFilter) (*DeliveryListResponse, error)
	GetDeliveryDetail(ctx context.Context, id uuid.UUID) (*DeliveryDetail, error)
	RetryDelivery(ctx context.Context, id uuid.UUID) error
	RetryAllDLQ(ctx context.Context, filter ListFilter) (int64, error)
}

var _ APIStore = (*Repository)(nil)

type Handler struct {
	store APIStore
}

func NewHandler(store APIStore) *Handler {
	return &Handler{store: store}
}

type errorResponse struct {
	Error string `json:"error"`
}

type retryDLQRequest struct {
	PipeID   string `json:"pipe_id"`
	TargetID string `json:"target_id"`
	Search   string `json:"search"`
}

func (h *Handler) ListDeliveries(w http.ResponseWriter, r *http.Request) {
	filter, err := parseListFilter(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	resp, err := h.store.ListDeliveries(r.Context(), filter)
	if err != nil {
		slog.Error("list deliveries error", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, resp)
}

func (h *Handler) GetDelivery(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid delivery id")
		return
	}

	detail, err := h.store.GetDeliveryDetail(r.Context(), id)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "delivery not found")
			return
		}
		slog.Error("get delivery error", "delivery_id", id.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, detail)
}

func (h *Handler) RetryDelivery(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid delivery id")
		return
	}

	if err := h.store.RetryDelivery(r.Context(), id); err != nil {
		if errors.Is(err, ErrNotFound) {
			writeError(w, http.StatusNotFound, "delivery not found")
			return
		}
		slog.Error("retry delivery error", "delivery_id", id.String(), "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"id":     id,
		"status": StatusPending,
	})
}

func (h *Handler) RetryAllDLQ(w http.ResponseWriter, r *http.Request) {
	var filter ListFilter

	r.Body = http.MaxBytesReader(w, r.Body, maxRetryBodySize)
	var req retryDLQRequest
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "invalid JSON request body")
		return
	}

	if req.PipeID != "" {
		id, err := uuid.Parse(req.PipeID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid pipe_id")
			return
		}
		filter.PipeID = &id
	}
	if req.TargetID != "" {
		id, err := uuid.Parse(req.TargetID)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid target_id")
			return
		}
		filter.TargetID = &id
	}
	search := strings.TrimSpace(req.Search)
	if len(search) > maxSearchLength {
		writeError(w, http.StatusBadRequest, "search query exceeds maximum length")
		return
	}
	filter.Search = search

	requeued, err := h.store.RetryAllDLQ(r.Context(), filter)
	if err != nil {
		slog.Error("retry dlq error", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"requeued": requeued,
	})
}

func parseListFilter(r *http.Request) (ListFilter, error) {
	q := r.URL.Query()
	filter := ListFilter{Limit: defaultListLimit}

	if raw := strings.TrimSpace(q.Get("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n <= 0 || n > maxListLimit {
			return ListFilter{}, errors.New("limit must be between 1 and 100")
		}
		filter.Limit = n
	}

	if raw := strings.TrimSpace(q.Get("cursor")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return ListFilter{}, errors.New("invalid cursor")
		}
		filter.Cursor = &id
	}

	if raw := strings.TrimSpace(q.Get("status")); raw != "" && raw != "all" {
		switch raw {
		case StatusPending, StatusProcessing, StatusDelivered, StatusDLQ:
			filter.Status = raw
		default:
			return ListFilter{}, errors.New("invalid status filter")
		}
	}

	if raw := strings.TrimSpace(q.Get("pipe_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return ListFilter{}, errors.New("invalid pipe_id")
		}
		filter.PipeID = &id
	}

	if raw := strings.TrimSpace(q.Get("target_id")); raw != "" {
		id, err := uuid.Parse(raw)
		if err != nil {
			return ListFilter{}, errors.New("invalid target_id")
		}
		filter.TargetID = &id
	}

	search := strings.TrimSpace(q.Get("search"))
	if len(search) > maxSearchLength {
		return ListFilter{}, errors.New("search query exceeds maximum length")
	}
	filter.Search = search

	return filter, nil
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
