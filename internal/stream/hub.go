package stream

import (
	"sync"

	"github.com/google/uuid"
)

const subscriberBufferSize = 64

// Hub manages active WebSocket subscribers partitioned by pipe ID.
type Hub struct {
	mu          sync.RWMutex
	subscribers map[uuid.UUID]map[chan StreamEvent]struct{}
}

func NewHub() *Hub {
	return &Hub{
		subscribers: make(map[uuid.UUID]map[chan StreamEvent]struct{}),
	}
}

// Subscribe registers a listener channel for a pipe and returns an idempotent unsubscribe func.
func (h *Hub) Subscribe(pipeID uuid.UUID) (<-chan StreamEvent, func()) {
	ch := make(chan StreamEvent, subscriberBufferSize)

	h.mu.Lock()
	if h.subscribers[pipeID] == nil {
		h.subscribers[pipeID] = make(map[chan StreamEvent]struct{})
	}
	h.subscribers[pipeID][ch] = struct{}{}
	h.mu.Unlock()

	var once sync.Once
	unsubscribe := func() {
		once.Do(func() {
			h.mu.Lock()
			if subs, ok := h.subscribers[pipeID]; ok {
				delete(subs, ch)
				if len(subs) == 0 {
					delete(h.subscribers, pipeID)
				}
			}
			close(ch)
			h.mu.Unlock()
		})
	}

	return ch, unsubscribe
}

// Publish broadcasts an ingested event to all active listeners for event.PipeID.
// Slow subscribers whose buffers are full have events dropped so ingestion never blocks.
func (h *Hub) Publish(event StreamEvent) {
	h.mu.RLock()
	defer h.mu.RUnlock()

	subs := h.subscribers[event.PipeID]
	for ch := range subs {
		select {
		case ch <- event:
		default:
		}
	}
}
