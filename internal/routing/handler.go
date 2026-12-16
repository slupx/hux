package routing

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

const (
	maxBodyBytes    = 1 << 20 // 1 MiB
	maxNameLength   = 255
	maxURLLength    = 2048
	maxSecretLength = 256
	slugByteLen     = 16 // 128 bits of entropy -> 22-char URL-safe slug
)

// Store defines the persistence contract required by Handler (Dependency Inversion Principle).
type Store interface {
	CreateTarget(ctx context.Context, name, targetURL, secret string) (*Target, error)
	GetTarget(ctx context.Context, id uuid.UUID) (*Target, error)
	ListTargets(ctx context.Context) ([]Target, error)
	UpdateTarget(ctx context.Context, id uuid.UUID, name, targetURL, secret string) (*Target, error)
	DeleteTarget(ctx context.Context, id uuid.UUID) error

	CreatePipe(ctx context.Context, name, slug string) (*Pipe, error)
	GetPipe(ctx context.Context, id uuid.UUID) (*Pipe, error)
	ListPipes(ctx context.Context) ([]Pipe, error)
	UpdatePipe(ctx context.Context, id uuid.UUID, name string) (*Pipe, error)
	DeletePipe(ctx context.Context, id uuid.UUID) error

	CreateConnection(ctx context.Context, pipeID, targetID uuid.UUID) (*Connection, error)
	GetConnection(ctx context.Context, id uuid.UUID) (*Connection, error)
	ListConnections(ctx context.Context) ([]Connection, error)
	ListConnectionsByPipe(ctx context.Context, pipeID uuid.UUID) ([]Connection, error)
	UpdateConnection(ctx context.Context, id, pipeID, targetID uuid.UUID) (*Connection, error)
	DeleteConnection(ctx context.Context, id uuid.UUID) error
}

type Handler struct {
	store Store
}

func NewHandler(store Store) *Handler {
	return &Handler{store: store}
}

// Request payloads

type targetRequest struct {
	Name   string `json:"name"`
	URL    string `json:"url"`
	Secret string `json:"secret"`
}

type pipeRequest struct {
	Name string `json:"name"`
}

type connectionRequest struct {
	PipeID   uuid.UUID `json:"pipe_id"`
	TargetID uuid.UUID `json:"target_id"`
}

type errorResponse struct {
	Error string `json:"error"`
}

// Targets handlers

func (h *Handler) CreateTarget(w http.ResponseWriter, r *http.Request) {
	var req targetRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	name, targetURL, secret, err := validateTargetRequest(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	target, err := h.store.CreateTarget(r.Context(), name, targetURL, secret)
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, target)
}

func (h *Handler) GetTarget(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid target id")
		return
	}

	target, err := h.store.GetTarget(r.Context(), id)
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, target)
}

func (h *Handler) ListTargets(w http.ResponseWriter, r *http.Request) {
	targets, err := h.store.ListTargets(r.Context())
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, targets)
}

func (h *Handler) UpdateTarget(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid target id")
		return
	}

	var req targetRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	name, targetURL, secret, err := validateTargetRequest(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	target, err := h.store.UpdateTarget(r.Context(), id, name, targetURL, secret)
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, target)
}

func (h *Handler) DeleteTarget(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid target id")
		return
	}

	if err := h.store.DeleteTarget(r.Context(), id); err != nil {
		handleStoreError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Pipes handlers

func (h *Handler) CreatePipe(w http.ResponseWriter, r *http.Request) {
	var req pipeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	name, err := validatePipeRequest(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	slug, err := generateSlug()
	if err != nil {
		handleStoreError(w, err)
		return
	}

	pipe, err := h.store.CreatePipe(r.Context(), name, slug)
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, pipe)
}

func (h *Handler) GetPipe(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pipe id")
		return
	}

	pipe, err := h.store.GetPipe(r.Context(), id)
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, pipe)
}

func (h *Handler) ListPipes(w http.ResponseWriter, r *http.Request) {
	pipes, err := h.store.ListPipes(r.Context())
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, pipes)
}

func (h *Handler) UpdatePipe(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pipe id")
		return
	}

	var req pipeRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	name, err := validatePipeRequest(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	pipe, err := h.store.UpdatePipe(r.Context(), id, name)
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, pipe)
}

func (h *Handler) DeletePipe(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pipe id")
		return
	}

	if err := h.store.DeletePipe(r.Context(), id); err != nil {
		handleStoreError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) ListPipeConnections(w http.ResponseWriter, r *http.Request) {
	pipeID, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid pipe id")
		return
	}

	conns, err := h.store.ListConnectionsByPipe(r.Context(), pipeID)
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, conns)
}

// Connections handlers

func (h *Handler) CreateConnection(w http.ResponseWriter, r *http.Request) {
	var req connectionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := validateConnectionRequest(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	conn, err := h.store.CreateConnection(r.Context(), req.PipeID, req.TargetID)
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusCreated, conn)
}

func (h *Handler) GetConnection(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid connection id")
		return
	}

	conn, err := h.store.GetConnection(r.Context(), id)
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, conn)
}

func (h *Handler) ListConnections(w http.ResponseWriter, r *http.Request) {
	if pipeIDParam := r.URL.Query().Get("pipe_id"); pipeIDParam != "" {
		pipeID, err := uuid.Parse(pipeIDParam)
		if err != nil {
			writeError(w, http.StatusBadRequest, "invalid pipe_id query parameter")
			return
		}
		conns, err := h.store.ListConnectionsByPipe(r.Context(), pipeID)
		if err != nil {
			handleStoreError(w, err)
			return
		}
		writeJSON(w, http.StatusOK, conns)
		return
	}

	conns, err := h.store.ListConnections(r.Context())
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, conns)
}

func (h *Handler) UpdateConnection(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid connection id")
		return
	}

	var req connectionRequest
	if err := decodeJSON(w, r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	if err := validateConnectionRequest(req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}

	conn, err := h.store.UpdateConnection(r.Context(), id, req.PipeID, req.TargetID)
	if err != nil {
		handleStoreError(w, err)
		return
	}

	writeJSON(w, http.StatusOK, conn)
}

func (h *Handler) DeleteConnection(w http.ResponseWriter, r *http.Request) {
	id, err := parseIDParam(r, "id")
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid connection id")
		return
	}

	if err := h.store.DeleteConnection(r.Context(), id); err != nil {
		handleStoreError(w, err)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// Validation & HTTP helpers

func validateTargetRequest(req targetRequest) (string, string, string, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", "", "", errors.New("name is required")
	}
	if len(name) > maxNameLength {
		return "", "", "", errors.New("name exceeds maximum length")
	}

	rawURL := strings.TrimSpace(req.URL)
	if rawURL == "" {
		return "", "", "", errors.New("url is required")
	}
	if len(rawURL) > maxURLLength {
		return "", "", "", errors.New("url exceeds maximum length")
	}

	parsed, err := url.ParseRequestURI(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Host == "" {
		return "", "", "", errors.New("url must be a valid http or https URL")
	}
	// TODO(security): Enforce SSRF protections (block private/loopback/link-local IPs
	// on resolution) when delivering webhooks in production environments.

	secret := strings.TrimSpace(req.Secret)
	if len(secret) > maxSecretLength {
		return "", "", "", errors.New("secret exceeds maximum length")
	}

	return name, rawURL, secret, nil
}

func validatePipeRequest(req pipeRequest) (string, error) {
	name := strings.TrimSpace(req.Name)
	if name == "" {
		return "", errors.New("name is required")
	}
	if len(name) > maxNameLength {
		return "", errors.New("name exceeds maximum length")
	}

	return name, nil
}

func generateSlug() (string, error) {
	b := make([]byte, slugByteLen)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func validateConnectionRequest(req connectionRequest) error {
	if req.PipeID == uuid.Nil {
		return errors.New("pipe_id is required")
	}
	if req.TargetID == uuid.Nil {
		return errors.New("target_id is required")
	}
	return nil
}

func parseIDParam(r *http.Request, param string) (uuid.UUID, error) {
	return uuid.Parse(chi.URLParam(r, param))
}

func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) error {
	r.Body = http.MaxBytesReader(w, r.Body, maxBodyBytes)
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()

	if err := dec.Decode(dst); err != nil {
		return errors.New("invalid JSON request body")
	}
	if err := dec.Decode(&struct{}{}); err != io.EOF {
		return errors.New("request body must contain a single JSON object")
	}
	return nil
}

func handleStoreError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "resource not found")
	case errors.Is(err, ErrConflict):
		writeError(w, http.StatusConflict, "resource already exists")
	case errors.Is(err, ErrInvalidReference):
		writeError(w, http.StatusBadRequest, "referenced resource does not exist")
	default:
		slog.Error("routing handler internal error", "err", err)
		writeError(w, http.StatusInternalServerError, "internal server error")
	}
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
