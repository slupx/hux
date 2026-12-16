package delivery

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
)

type roundTripFunc func(req *http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

type mockNotifier struct {
	ch chan struct{}
}

func newMockNotifier() *mockNotifier {
	return &mockNotifier{ch: make(chan struct{}, 1)}
}

func (n *mockNotifier) Notifications() <-chan struct{} {
	return n.ch
}

func (n *mockNotifier) Trigger() {
	select {
	case n.ch <- struct{}{}:
	default:
	}
}

type mockStore struct {
	mu       sync.Mutex
	queue    []ClaimedDelivery
	dataByID map[uuid.UUID]*DeliveryData

	successes []AttemptRecord
	failures  []struct {
		attempt AttemptRecord
		update  RetryUpdate
	}
	doneCh chan struct{}
}

func newMockStore() *mockStore {
	return &mockStore{
		dataByID: make(map[uuid.UUID]*DeliveryData),
		doneCh:   make(chan struct{}, 16),
	}
}

func (m *mockStore) Enqueue(d ClaimedDelivery) {
	m.mu.Lock()
	m.queue = append(m.queue, d)
	m.mu.Unlock()
}

func (m *mockStore) ClaimBatch(_ context.Context, limit int) ([]ClaimedDelivery, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if len(m.queue) == 0 {
		return nil, nil
	}
	n := min(limit, len(m.queue))
	batch := make([]ClaimedDelivery, n)
	copy(batch, m.queue[:n])
	m.queue = m.queue[n:]
	return batch, nil
}

func (m *mockStore) GetDeliveryData(_ context.Context, eventID, _ uuid.UUID) (*DeliveryData, error) {
	m.mu.Lock()
	defer m.mu.Unlock()

	d, ok := m.dataByID[eventID]
	if !ok {
		return nil, ErrNotFound
	}
	return d, nil
}

func (m *mockStore) RecordSuccess(_ context.Context, attempt AttemptRecord) error {
	m.mu.Lock()
	m.successes = append(m.successes, attempt)
	m.mu.Unlock()
	m.doneCh <- struct{}{}
	return nil
}

func (m *mockStore) RecordFailure(_ context.Context, attempt AttemptRecord, update RetryUpdate) error {
	m.mu.Lock()
	m.failures = append(m.failures, struct {
		attempt AttemptRecord
		update  RetryUpdate
	}{attempt: attempt, update: update})
	m.mu.Unlock()
	m.doneCh <- struct{}{}
	return nil
}

func TestWorkerPoolTriggeredByNotifier(t *testing.T) {
	var (
		mu      sync.Mutex
		gotBody string
	)
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			gotBody = string(b)
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewBufferString("ok")),
				Header:     make(http.Header),
			}, nil
		}),
	}

	store := newMockStore()
	notifier := newMockNotifier()

	// Huge fallback interval ensures delivery is woken by Notifier, not polling.
	pool := NewWorkerPool(store, Options{
		NumWorkers:   2,
		MaxAttempts:  3,
		PollInterval: 10 * time.Minute,
		HTTPClient:   client,
		Notifier:     notifier,
	})

	ctx, cancel := context.WithCancel(context.Background())
	pool.Start(ctx)

	// Give pollLoop a moment to finish its initial empty ClaimBatch and park on select.
	time.Sleep(20 * time.Millisecond)

	eventID := uuid.New()
	deliveryID := uuid.New()
	store.mu.Lock()
	store.dataByID[eventID] = &DeliveryData{
		Method:    http.MethodPost,
		Headers:   http.Header{"Content-Type": {"application/json"}},
		RawBody:   []byte(`{"triggered":"notify"}`),
		TargetURL: "https://example.com/hook",
	}
	store.mu.Unlock()

	store.Enqueue(ClaimedDelivery{
		ID:           deliveryID,
		EventID:      eventID,
		TargetID:     uuid.New(),
		AttemptCount: 0,
	})
	notifier.Trigger()

	select {
	case <-store.doneCh:
	case <-time.After(1 * time.Second):
		t.Fatal("timed out waiting for notify-triggered delivery")
	}

	cancel()
	pool.Wait()

	mu.Lock()
	if gotBody != `{"triggered":"notify"}` {
		t.Fatalf("unexpected body %q", gotBody)
	}
	mu.Unlock()

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.successes) != 1 || store.successes[0].DeliveryID != deliveryID {
		t.Fatalf("expected 1 recorded success, got %+v", store.successes)
	}
}

func TestWorkerPoolRetriesWithBackoffAndMovesToDLQ(t *testing.T) {
	client := &http.Client{
		Transport: roundTripFunc(func(_ *http.Request) (*http.Response, error) {
			return &http.Response{
				StatusCode: http.StatusInternalServerError,
				Body:       io.NopCloser(bytes.NewBufferString("boom")),
				Header:     make(http.Header),
			}, nil
		}),
	}

	store := newMockStore()
	eventID := uuid.New()
	targetID := uuid.New()
	store.dataByID[eventID] = &DeliveryData{
		Method:    http.MethodPost,
		Headers:   http.Header{},
		RawBody:   []byte(`{}`),
		TargetURL: "https://example.com/hook",
	}

	baseDelay := 10 * time.Second
	pool := NewWorkerPool(store, Options{
		NumWorkers:     1,
		MaxAttempts:    3,
		BaseRetryDelay: baseDelay,
		PollInterval:   10 * time.Millisecond,
		HTTPClient:     client,
	})

	store.queue = []ClaimedDelivery{
		{ID: uuid.New(), EventID: eventID, TargetID: targetID, AttemptCount: 0},
		{ID: uuid.New(), EventID: eventID, TargetID: targetID, AttemptCount: 1},
		{ID: uuid.New(), EventID: eventID, TargetID: targetID, AttemptCount: 2},
	}

	before := time.Now().UTC()
	ctx, cancel := context.WithCancel(context.Background())
	pool.Start(ctx)

	for range 3 {
		select {
		case <-store.doneCh:
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for failed deliveries")
		}
	}

	cancel()
	pool.Wait()

	store.mu.Lock()
	defer store.mu.Unlock()
	if len(store.failures) != 3 {
		t.Fatalf("expected 3 failures, got %d", len(store.failures))
	}

	if store.failures[0].update.Status != StatusPending {
		t.Fatalf("attempt 1: expected pending, got %q", store.failures[0].update.Status)
	}
	if d := store.failures[0].update.NextRetryAt.Sub(before); d < baseDelay-time.Second || d > baseDelay+2*time.Second {
		t.Fatalf("attempt 1: expected ~%v backoff, got %v", baseDelay, d)
	}

	if store.failures[1].update.Status != StatusPending {
		t.Fatalf("attempt 2: expected pending, got %q", store.failures[1].update.Status)
	}
	if d := store.failures[1].update.NextRetryAt.Sub(before); d < 2*baseDelay-time.Second || d > 2*baseDelay+2*time.Second {
		t.Fatalf("attempt 2: expected ~%v backoff, got %v", 2*baseDelay, d)
	}

	if store.failures[2].update.Status != StatusDLQ {
		t.Fatalf("attempt 3: expected dlq, got %q", store.failures[2].update.Status)
	}
}

func TestWorkerPoolSignsPayloadWithHMAC(t *testing.T) {
	var (
		mu          sync.Mutex
		gotSig      string
		gotTS       string
		gotBody     []byte
		callCounter int
	)
	client := &http.Client{
		Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			mu.Lock()
			callCounter++
			gotSig = r.Header.Get(SignatureHeader)
			gotTS = r.Header.Get(TimestampHeader)
			gotBody = b
			mu.Unlock()
			return &http.Response{
				StatusCode: http.StatusOK,
				Body:       io.NopCloser(bytes.NewBufferString("ok")),
				Header:     make(http.Header),
			}, nil
		}),
	}

	store := newMockStore()
	payload := []byte(`{"event":"invoice.paid"}`)
	secret := "whsec_supersecret"

	// 1. Target with secret -> signed with timestamped HMAC-SHA256
	signedEventID := uuid.New()
	store.dataByID[signedEventID] = &DeliveryData{
		Method:       http.MethodPost,
		Headers:      http.Header{"Content-Type": {"application/json"}, SignatureHeader: {"spoofed"}},
		RawBody:      payload,
		TargetURL:    "https://example.com/signed",
		TargetSecret: secret,
	}
	store.Enqueue(ClaimedDelivery{ID: uuid.New(), EventID: signedEventID, TargetID: uuid.New()})

	pool := NewWorkerPool(store, Options{
		NumWorkers:   1,
		MaxAttempts:  3,
		PollInterval: 10 * time.Millisecond,
		HTTPClient:   client,
	})

	ctx, cancel := context.WithCancel(context.Background())
	pool.Start(ctx)

	select {
	case <-store.doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for signed delivery")
	}

	mu.Lock()
	ts, err := strconv.ParseInt(gotTS, 10, 64)
	if err != nil || ts == 0 {
		t.Fatalf("expected valid unix timestamp header, got %q (err=%v)", gotTS, err)
	}
	expectedSig := SignPayload(secret, ts, gotBody)
	if gotSig != expectedSig {
		t.Fatalf("expected signature %q, got %q", expectedSig, gotSig)
	}
	mu.Unlock()

	// 2. Target without secret -> no signature headers (and spoofed header stripped)
	unsignedEventID := uuid.New()
	store.mu.Lock()
	store.dataByID[unsignedEventID] = &DeliveryData{
		Method:       http.MethodPost,
		Headers:      http.Header{"Content-Type": {"application/json"}, SignatureHeader: {"spoofed"}},
		RawBody:      payload,
		TargetURL:    "https://example.com/unsigned",
		TargetSecret: "",
	}
	store.mu.Unlock()
	store.Enqueue(ClaimedDelivery{ID: uuid.New(), EventID: unsignedEventID, TargetID: uuid.New()})

	select {
	case <-store.doneCh:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for unsigned delivery")
	}

	cancel()
	pool.Wait()

	mu.Lock()
	defer mu.Unlock()
	if gotSig != "" || gotTS != "" {
		t.Fatalf("expected empty signature/timestamp headers for unsigned target, got sig=%q ts=%q", gotSig, gotTS)
	}
}
