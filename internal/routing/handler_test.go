package routing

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
)

type mockStore struct {
	targets     map[uuid.UUID]Target
	pipes       map[uuid.UUID]Pipe
	connections map[uuid.UUID]Connection
	forceErr    error
}

func newMockStore() *mockStore {
	return &mockStore{
		targets:     make(map[uuid.UUID]Target),
		pipes:       make(map[uuid.UUID]Pipe),
		connections: make(map[uuid.UUID]Connection),
	}
}

func (m *mockStore) CreateTarget(_ context.Context, name, targetURL, secret string) (*Target, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	now := time.Now().UTC()
	t := Target{ID: uuid.New(), Name: name, URL: targetURL, Secret: secret, CreatedAt: now, UpdatedAt: now}
	m.targets[t.ID] = t
	return &t, nil
}

func (m *mockStore) GetTarget(_ context.Context, id uuid.UUID) (*Target, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	t, ok := m.targets[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &t, nil
}

func (m *mockStore) ListTargets(_ context.Context) ([]Target, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	res := make([]Target, 0, len(m.targets))
	for _, t := range m.targets {
		res = append(res, t)
	}
	return res, nil
}

func (m *mockStore) UpdateTarget(_ context.Context, id uuid.UUID, name, targetURL, secret string) (*Target, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	t, ok := m.targets[id]
	if !ok {
		return nil, ErrNotFound
	}
	t.Name = name
	t.URL = targetURL
	t.Secret = secret
	t.UpdatedAt = time.Now().UTC()
	m.targets[id] = t
	return &t, nil
}

func (m *mockStore) DeleteTarget(_ context.Context, id uuid.UUID) error {
	if m.forceErr != nil {
		return m.forceErr
	}
	if _, ok := m.targets[id]; !ok {
		return ErrNotFound
	}
	delete(m.targets, id)
	return nil
}

func (m *mockStore) CreatePipe(_ context.Context, name, slug string) (*Pipe, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	for _, p := range m.pipes {
		if p.Slug == slug {
			return nil, ErrConflict
		}
	}
	now := time.Now().UTC()
	p := Pipe{ID: uuid.New(), Name: name, Slug: slug, CreatedAt: now, UpdatedAt: now}
	m.pipes[p.ID] = p
	return &p, nil
}

func (m *mockStore) GetPipe(_ context.Context, id uuid.UUID) (*Pipe, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	p, ok := m.pipes[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &p, nil
}

func (m *mockStore) ListPipes(_ context.Context) ([]Pipe, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	res := make([]Pipe, 0, len(m.pipes))
	for _, p := range m.pipes {
		res = append(res, p)
	}
	return res, nil
}

func (m *mockStore) UpdatePipe(_ context.Context, id uuid.UUID, name string) (*Pipe, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	p, ok := m.pipes[id]
	if !ok {
		return nil, ErrNotFound
	}
	p.Name = name
	p.UpdatedAt = time.Now().UTC()
	m.pipes[id] = p
	return &p, nil
}

func (m *mockStore) DeletePipe(_ context.Context, id uuid.UUID) error {
	if m.forceErr != nil {
		return m.forceErr
	}
	if _, ok := m.pipes[id]; !ok {
		return ErrNotFound
	}
	delete(m.pipes, id)
	return nil
}

func (m *mockStore) CreateConnection(_ context.Context, pipeID, targetID uuid.UUID) (*Connection, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	if _, ok := m.pipes[pipeID]; !ok {
		return nil, ErrInvalidReference
	}
	if _, ok := m.targets[targetID]; !ok {
		return nil, ErrInvalidReference
	}
	for _, c := range m.connections {
		if c.PipeID == pipeID && c.TargetID == targetID {
			return nil, ErrConflict
		}
	}
	c := Connection{ID: uuid.New(), PipeID: pipeID, TargetID: targetID}
	m.connections[c.ID] = c
	return &c, nil
}

func (m *mockStore) GetConnection(_ context.Context, id uuid.UUID) (*Connection, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	c, ok := m.connections[id]
	if !ok {
		return nil, ErrNotFound
	}
	return &c, nil
}

func (m *mockStore) ListConnections(_ context.Context) ([]Connection, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	res := make([]Connection, 0, len(m.connections))
	for _, c := range m.connections {
		res = append(res, c)
	}
	return res, nil
}

func (m *mockStore) ListConnectionsByPipe(_ context.Context, pipeID uuid.UUID) ([]Connection, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	res := make([]Connection, 0)
	for _, c := range m.connections {
		if c.PipeID == pipeID {
			res = append(res, c)
		}
	}
	return res, nil
}

func (m *mockStore) UpdateConnection(_ context.Context, id, pipeID, targetID uuid.UUID) (*Connection, error) {
	if m.forceErr != nil {
		return nil, m.forceErr
	}
	c, ok := m.connections[id]
	if !ok {
		return nil, ErrNotFound
	}
	if _, ok := m.pipes[pipeID]; !ok {
		return nil, ErrInvalidReference
	}
	if _, ok := m.targets[targetID]; !ok {
		return nil, ErrInvalidReference
	}
	c.PipeID = pipeID
	c.TargetID = targetID
	m.connections[id] = c
	return &c, nil
}

func (m *mockStore) DeleteConnection(_ context.Context, id uuid.UUID) error {
	if m.forceErr != nil {
		return m.forceErr
	}
	if _, ok := m.connections[id]; !ok {
		return ErrNotFound
	}
	delete(m.connections, id)
	return nil
}

func newTestRouter(store Store) chi.Router {
	r := chi.NewRouter()
	h := NewHandler(store)

	r.Route("/targets", func(r chi.Router) {
		r.Post("/", h.CreateTarget)
		r.Get("/", h.ListTargets)
		r.Get("/{id}", h.GetTarget)
		r.Put("/{id}", h.UpdateTarget)
		r.Delete("/{id}", h.DeleteTarget)
	})
	r.Route("/pipes", func(r chi.Router) {
		r.Post("/", h.CreatePipe)
		r.Get("/", h.ListPipes)
		r.Get("/{id}", h.GetPipe)
		r.Put("/{id}", h.UpdatePipe)
		r.Delete("/{id}", h.DeletePipe)
		r.Get("/{id}/connections", h.ListPipeConnections)
	})
	r.Route("/connections", func(r chi.Router) {
		r.Post("/", h.CreateConnection)
		r.Get("/", h.ListConnections)
		r.Get("/{id}", h.GetConnection)
		r.Put("/{id}", h.UpdateConnection)
		r.Delete("/{id}", h.DeleteConnection)
	})

	return r
}

func doRequest(r chi.Router, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func TestTargetCRUD(t *testing.T) {
	store := newMockStore()
	r := newTestRouter(store)

	// Create with optional secret
	rec := doRequest(r, http.MethodPost, "/targets", `{"name":"Billing","url":"https://example.com/hook","secret":"whsec_test123"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if got := rec.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("expected nosniff header, got %q", got)
	}

	var created Target
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode target: %v", err)
	}
	if created.Name != "Billing" || created.URL != "https://example.com/hook" || created.Secret != "whsec_test123" {
		t.Fatalf("unexpected target: %+v", created)
	}

	// Get
	rec = doRequest(r, http.MethodGet, "/targets/"+created.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// List
	rec = doRequest(r, http.MethodGet, "/targets", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}
	var list []Target
	if err := json.NewDecoder(rec.Body).Decode(&list); err != nil || len(list) != 1 {
		t.Fatalf("expected 1 target, got %d (err=%v)", len(list), err)
	}

	// Update
	rec = doRequest(r, http.MethodPut, "/targets/"+created.ID.String(), `{"name":"Billing v2","url":"https://example.com/v2"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Delete
	rec = doRequest(r, http.MethodDelete, "/targets/"+created.ID.String(), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", rec.Code)
	}

	// Get after delete -> 404
	rec = doRequest(r, http.MethodGet, "/targets/"+created.ID.String(), "")
	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404, got %d", rec.Code)
	}
}

func TestTargetValidation(t *testing.T) {
	r := newTestRouter(newMockStore())

	cases := []struct {
		name string
		body string
	}{
		{"empty name", `{"name":"","url":"https://example.com"}`},
		{"bad scheme", `{"name":"XSS","url":"javascript:alert(1)"}`},
		{"unknown field", `{"name":"A","url":"https://example.com","extra":true}`},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := doRequest(r, http.MethodPost, "/targets", tc.body)
			if rec.Code != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d: %s", rec.Code, rec.Body.String())
			}
		})
	}
}

func TestPipeCRUD(t *testing.T) {
	store := newMockStore()
	r := newTestRouter(store)

	// Create (backend generates slug)
	rec := doRequest(r, http.MethodPost, "/pipes", `{"name":"Stripe"}`)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created Pipe
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode pipe: %v", err)
	}
	if created.Name != "Stripe" || created.Slug == "" {
		t.Fatalf("expected name and generated slug, got %+v", created)
	}

	// Empty name -> 400
	rec = doRequest(r, http.MethodPost, "/pipes", `{"name":""}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}

	// Client supplying slug -> 400 (unknown field)
	rec = doRequest(r, http.MethodPost, "/pipes", `{"name":"Stripe","slug":"custom"}`)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}

	// Update preserves generated slug
	rec = doRequest(r, http.MethodPut, "/pipes/"+created.ID.String(), `{"name":"Stripe Updated"}`)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var updated Pipe
	if err := json.NewDecoder(rec.Body).Decode(&updated); err != nil {
		t.Fatalf("decode updated pipe: %v", err)
	}
	if updated.Name != "Stripe Updated" || updated.Slug != created.Slug {
		t.Fatalf("expected updated name with preserved slug %q, got %+v", created.Slug, updated)
	}

	// Delete
	rec = doRequest(r, http.MethodDelete, "/pipes/"+created.ID.String(), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", rec.Code)
	}
}

func TestConnectionCRUD(t *testing.T) {
	store := newMockStore()
	r := newTestRouter(store)

	pipe, _ := store.CreatePipe(context.Background(), "GitHub", "github")
	target1, _ := store.CreateTarget(context.Background(), "Worker 1", "https://example.com/1", "")
	target2, _ := store.CreateTarget(context.Background(), "Worker 2", "https://example.com/2", "")

	// Create
	body, _ := json.Marshal(connectionRequest{PipeID: pipe.ID, TargetID: target1.ID})
	rec := doRequest(r, http.MethodPost, "/connections", string(body))
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var created Connection
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatalf("decode connection: %v", err)
	}

	// Duplicate connection -> 409
	rec = doRequest(r, http.MethodPost, "/connections", string(body))
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409, got %d", rec.Code)
	}

	// Invalid foreign key -> 400
	badBody, _ := json.Marshal(connectionRequest{PipeID: uuid.New(), TargetID: target1.ID})
	rec = doRequest(r, http.MethodPost, "/connections", string(badBody))
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400, got %d", rec.Code)
	}

	// List by pipe route
	rec = doRequest(r, http.MethodGet, "/pipes/"+pipe.ID.String()+"/connections", "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// List with query filter
	rec = doRequest(r, http.MethodGet, "/connections?pipe_id="+pipe.ID.String(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// Update
	updBody, _ := json.Marshal(connectionRequest{PipeID: pipe.ID, TargetID: target2.ID})
	rec = doRequest(r, http.MethodPut, "/connections/"+created.ID.String(), string(updBody))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	// Delete
	rec = doRequest(r, http.MethodDelete, "/connections/"+created.ID.String(), "")
	if rec.Code != http.StatusNoContent {
		t.Fatalf("expected 204, got %d", rec.Code)
	}
}

func TestInternalErrorNotLeaked(t *testing.T) {
	store := newMockStore()
	store.forceErr = errors.New("pq: secret internal db connection string")
	r := newTestRouter(store)

	rec := doRequest(r, http.MethodGet, "/targets", "")
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("expected 500, got %d", rec.Code)
	}
	if strings.Contains(rec.Body.String(), "secret internal db") {
		t.Fatalf("internal database error leaked in response: %s", rec.Body.String())
	}
}
