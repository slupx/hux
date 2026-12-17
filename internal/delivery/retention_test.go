package delivery

import (
	"context"
	"sync"
	"testing"
	"time"
)

type mockPartitionStore struct {
	mu           sync.Mutex
	ensureCalls  int
	dropCalls    int
	lastStartDay time.Time
	lastAhead    int
	lastCutoff   time.Time
	droppedNames []string
	tickCh       chan struct{}
}

func (m *mockPartitionStore) EnsureAttemptPartitions(_ context.Context, startDay time.Time, daysAhead int) error {
	m.mu.Lock()
	m.ensureCalls++
	m.lastStartDay = startDay
	m.lastAhead = daysAhead
	m.mu.Unlock()
	return nil
}

func (m *mockPartitionStore) DropExpiredAttemptPartitions(_ context.Context, cutoff time.Time) ([]string, error) {
	m.mu.Lock()
	m.dropCalls++
	m.lastCutoff = cutoff
	dropped := m.droppedNames
	m.mu.Unlock()
	if m.tickCh != nil {
		select {
		case m.tickCh <- struct{}{}:
		default:
		}
	}
	return dropped, nil
}

func TestRetentionManagerRunOnce(t *testing.T) {
	store := &mockPartitionStore{
		droppedNames: []string{"delivery_attempts_2026_12_01"},
	}
	fixedNow := time.Date(2026, 12, 17, 15, 42, 10, 0, time.UTC)

	mgr := NewRetentionManager(store, RetentionOptions{
		RetentionDays: 14,
		DaysAhead:     3,
		Now:           func() time.Time { return fixedNow },
	})

	if err := mgr.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce error: %v", err)
	}

	wantToday := time.Date(2026, 12, 17, 0, 0, 0, 0, time.UTC)
	wantCutoff := time.Date(2026, 12, 3, 0, 0, 0, 0, time.UTC)

	if !store.lastStartDay.Equal(wantToday) || store.lastAhead != 3 {
		t.Fatalf("unexpected ensure args: start=%v ahead=%d", store.lastStartDay, store.lastAhead)
	}
	if !store.lastCutoff.Equal(wantCutoff) {
		t.Fatalf("expected cutoff %v, got %v", wantCutoff, store.lastCutoff)
	}
}

func TestRetentionManagerPeriodicAndShutdown(t *testing.T) {
	store := &mockPartitionStore{tickCh: make(chan struct{}, 4)}
	mgr := NewRetentionManager(store, RetentionOptions{
		RetentionDays: 7,
		Interval:      15 * time.Millisecond,
	})

	ctx, cancel := context.WithCancel(context.Background())
	mgr.Start(ctx)

	select {
	case <-store.tickCh:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for periodic retention tick")
	}

	cancel()
	mgr.Wait()

	store.mu.Lock()
	defer store.mu.Unlock()
	if store.ensureCalls < 1 || store.dropCalls < 1 {
		t.Fatalf("expected at least 1 ensure and drop call, got ensure=%d drop=%d", store.ensureCalls, store.dropCalls)
	}
}
