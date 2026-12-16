package ingest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"github.com/slupx/hux/internal/stream"
)

type mockStore struct {
	lastSlug  string
	lastInput EventInput
	result    *IngestResult
	event     *stream.StreamEvent
	err       error
}

func (m *mockStore) Ingest(_ context.Context, slug string, input EventInput) (*IngestResult, error) {
	m.lastSlug = slug
	m.lastInput = input
	if m.err != nil {
		return nil, m.err
	}
	return m.result, nil
}

func (m *mockStore) GetEvent(_ context.Context, _ uuid.UUID) (*stream.StreamEvent, error) {
	if m.err != nil {
		return nil, m.err
	}
	if m.event == nil {
		return nil, ErrEventNotFound
	}
	return m.event, nil
}

func newTestRouter(store Store) chi.Router {
	r := chi.NewRouter()
	h := NewHandler(store)
	r.Post("/in/{slug}", h.HandleIngest)
	r.Get("/in/{slug}", h.HandleIngest)
	return r
}

func TestHandleIngestJSON(t *testing.T) {
	eventID := uuid.New()
	pipeID := uuid.New()
	now := time.Now().UTC().Truncate(time.Second)

	store := &mockStore{
		result: &IngestResult{
			EventID:          eventID,
			PipeID:           pipeID,
			DeliveriesQueued: 3,
			ReceivedAt:       now,
		},
	}

	r := newTestRouter(store)
	body := `{"type":"invoice.paid","amount":4200}`
	req := httptest.NewRequest(http.MethodPost, "/in/abc123slug", bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Webhook-Signature", "sig_test")
	rec := httptest.NewRecorder()

	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusAccepted {
		t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected nosniff header, got %q", got)
	}
	if store.lastSlug != "abc123slug" {
		t.Fatalf("expected slug abc123slug, got %q", store.lastSlug)
	}
	if store.lastInput.Method != http.MethodPost {
		t.Fatalf("expected method POST, got %q", store.lastInput.Method)
	}
	if string(store.lastInput.RawBody) != body {
		t.Fatalf("expected raw body %q, got %q", body, string(store.lastInput.RawBody))
	}
	if string(store.lastInput.Payload) != body {
		t.Fatalf("expected json payload %q, got %q", body, string(store.lastInput.Payload))
	}
	if store.lastInput.Headers.Get("X-Webhook-Signature") != "sig_test" {
		t.Fatalf("expected signature header to be captured")
	}

	var resp IngestResult
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if resp.EventID != eventID || resp.PipeID != pipeID || resp.DeliveriesQueued != 3 {
		t.Fatalf("unexpected response: %+v", resp)
	}
}

func TestHandleIngestNonJSONAndNullByte(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"plain text", "hello webhook"},
		{"json with unicode nul escape", `{"text":"bad\u0000byte"}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			store := &mockStore{
				result: &IngestResult{
					EventID:          uuid.New(),
					PipeID:           uuid.New(),
					DeliveriesQueued: 1,
					ReceivedAt:       time.Now().UTC(),
				},
			}
			r := newTestRouter(store)
			req := httptest.NewRequest(http.MethodPost, "/in/testslug", bytes.NewBufferString(tc.body))
			rec := httptest.NewRecorder()

			r.ServeHTTP(rec, req)

			if rec.Code != http.StatusAccepted {
				t.Fatalf("expected 202, got %d: %s", rec.Code, rec.Body.String())
			}
			if string(store.lastInput.RawBody) != tc.body {
				t.Fatalf("expected raw body to be preserved")
			}
			if store.lastInput.Payload != nil {
				t.Fatalf("expected nil payload for %s, got %q", tc.name, string(store.lastInput.Payload))
			}
		})
	}
}

func TestHandleIngestPipeNotFound(t *testing.T) {
	store := &mockStore{err: ErrPipeNotFound}
	r := newTestRouter(store)

	req := httptest.NewRequest(http.MethodPost, "/in/missing-slug", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestHandleIngestBodyTooLarge(t *testing.T) {
	store := &mockStore{}
	r := newTestRouter(store)

	oversized := bytes.Repeat([]byte("a"), maxWebhookBodyBytes+1)
	req := httptest.NewRequest(http.MethodPost, "/in/testslug", bytes.NewReader(oversized))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("expected 413, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleIngestInternalErrorNotLeaked(t *testing.T) {
	store := &mockStore{err: errors.New("pgx: secret database topology")}
	r := newTestRouter(store)

	req := httptest.NewRequest(http.MethodPost, "/in/testslug", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret database topology") {
		t.Fatalf("internal error leaked: %s", rec.Body.String())
	}
}
