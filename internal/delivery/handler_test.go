package delivery

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
)

type mockAPIStore struct {
	lastFilter ListFilter
	listResp   *DeliveryListResponse
	detail     *DeliveryDetail
	requeued   int64
	err        error
	retriedID  uuid.UUID
}

func (m *mockAPIStore) ListDeliveries(_ context.Context, filter ListFilter) (*DeliveryListResponse, error) {
	m.lastFilter = filter
	if m.err != nil {
		return nil, m.err
	}
	return m.listResp, nil
}

func (m *mockAPIStore) GetDeliveryDetail(_ context.Context, _ uuid.UUID) (*DeliveryDetail, error) {
	if m.err != nil {
		return nil, m.err
	}
	return m.detail, nil
}

func (m *mockAPIStore) RetryDelivery(_ context.Context, id uuid.UUID) error {
	m.retriedID = id
	return m.err
}

func (m *mockAPIStore) RetryAllDLQ(_ context.Context, filter ListFilter) (int64, error) {
	m.lastFilter = filter
	if m.err != nil {
		return 0, m.err
	}
	return m.requeued, nil
}

func newDeliveryTestRouter(store APIStore) chi.Router {
	r := chi.NewRouter()
	h := NewHandler(store)
	r.Route("/api/v1/deliveries", func(r chi.Router) {
		r.Get("/", h.ListDeliveries)
		r.Post("/retry-dlq", h.RetryAllDLQ)
		r.Get("/{id}", h.GetDelivery)
		r.Post("/{id}/retry", h.RetryDelivery)
	})
	return r
}

func TestDeliveryHandlerListAndFilters(t *testing.T) {
	pipeID := uuid.New()
	targetID := uuid.New()
	cursorID := uuid.New()
	nextCursor := uuid.New().String()

	store := &mockAPIStore{
		listResp: &DeliveryListResponse{
			Items:      []DeliveryListItem{{ID: uuid.New(), Status: StatusDLQ}},
			NextCursor: &nextCursor,
			HasMore:    true,
		},
	}
	r := newDeliveryTestRouter(store)

	url := "/api/v1/deliveries?limit=25&status=dlq&pipe_id=" + pipeID.String() + "&target_id=" + targetID.String() + "&cursor=" + cursorID.String() + "&search=timeout"
	req := httptest.NewRequest(http.MethodGet, url, nil)
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if store.lastFilter.Limit != 25 || store.lastFilter.Status != StatusDLQ || store.lastFilter.Search != "timeout" {
		t.Fatalf("unexpected parsed filter: %+v", store.lastFilter)
	}
	if store.lastFilter.PipeID == nil || *store.lastFilter.PipeID != pipeID {
		t.Fatalf("expected pipe_id %s", pipeID)
	}

	var resp DeliveryListResponse
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if !resp.HasMore || resp.NextCursor == nil || *resp.NextCursor != nextCursor {
		t.Fatalf("unexpected pagination response: %+v", resp)
	}
}

func TestDeliveryHandlerDetailAndRetry(t *testing.T) {
	id := uuid.New()
	statusCode := 500
	store := &mockAPIStore{
		detail: &DeliveryDetail{
			DeliveryListItem: DeliveryListItem{ID: id, Status: StatusDLQ},
			Event: EventDetail{
				ID:         uuid.New(),
				Method:     http.MethodPost,
				Headers:    http.Header{"Content-Type": {"application/json"}},
				RawBody:    `{"ok":false}`,
				ReceivedAt: time.Now().UTC(),
			},
			Attempts: []AttemptDetail{{ID: uuid.New(), StatusCode: &statusCode, DurationMS: 42}},
		},
		requeued: 4,
	}
	r := newDeliveryTestRouter(store)

	// Get detail
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/deliveries/"+id.String(), nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	// Retry single
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/deliveries/"+id.String()+"/retry", nil))
	if rec.Code != http.StatusOK || store.retriedID != id {
		t.Fatalf("expected 200 and retried id %s, got %d / %s", id, rec.Code, store.retriedID)
	}

	// Retry all DLQ with filter
	pipeID := uuid.New()
	body := bytes.NewBufferString(`{"pipe_id":"` + pipeID.String() + `","search":"500"}`)
	rec = httptest.NewRecorder()
	r.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/api/v1/deliveries/retry-dlq", body))
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	if store.lastFilter.PipeID == nil || *store.lastFilter.PipeID != pipeID || store.lastFilter.Search != "500" {
		t.Fatalf("unexpected retry-dlq filter: %+v", store.lastFilter)
	}
}
