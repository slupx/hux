package stream

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestHubPublishAndUnsubscribe(t *testing.T) {
	hub := NewHub()
	pipeA := uuid.New()
	pipeB := uuid.New()

	chA1, unsubA1 := hub.Subscribe(pipeA)
	chA2, unsubA2 := hub.Subscribe(pipeA)
	chB, unsubB := hub.Subscribe(pipeB)
	defer unsubA1()
	defer unsubA2()
	defer unsubB()

	ev := StreamEvent{
		ID:         uuid.New(),
		PipeID:     pipeA,
		Method:     http.MethodPost,
		Headers:    http.Header{"Content-Type": {"application/json"}},
		RawBody:    []byte(`{"hello":"stream"}`),
		ReceivedAt: time.Now().UTC(),
	}

	hub.Publish(ev)

	for _, ch := range []<-chan StreamEvent{chA1, chA2} {
		select {
		case got := <-ch:
			if got.ID != ev.ID || string(got.RawBody) != `{"hello":"stream"}` {
				t.Fatalf("unexpected event: %+v", got)
			}
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for published event")
		}
	}

	select {
	case unexpected := <-chB:
		t.Fatalf("pipeB should not receive pipeA event, got %+v", unexpected)
	default:
	}

	// Idempotent unsubscribe closes channel cleanly.
	unsubA1()
	unsubA1()
	if _, ok := <-chA1; ok {
		t.Fatal("expected unsubscribed channel to be closed")
	}
}
