package delivery

import (
	"context"
	"log/slog"
	"sync"
	"time"
)

const (
	defaultRetentionDays       = 14
	defaultPrecreateDaysAhead  = 3
	defaultMaintenanceInterval = 24 * time.Hour
)

// PartitionStore defines the persistence contract required by RetentionManager (DIP).
type PartitionStore interface {
	EnsureAttemptPartitions(ctx context.Context, startDay time.Time, daysAhead int) error
	DropExpiredAttemptPartitions(ctx context.Context, cutoff time.Time) ([]string, error)
}

var _ PartitionStore = (*Repository)(nil)

type RetentionOptions struct {
	RetentionDays int
	DaysAhead     int
	Interval      time.Duration
	Now           func() time.Time
}

// RetentionManager ensures upcoming daily delivery_attempts partitions exist
// and periodically drops partitions older than the configured retention window.
type RetentionManager struct {
	store         PartitionStore
	retentionDays int
	daysAhead     int
	interval      time.Duration
	now           func() time.Time

	wg sync.WaitGroup
}

func NewRetentionManager(store PartitionStore, opts RetentionOptions) *RetentionManager {
	retentionDays := opts.RetentionDays
	if retentionDays <= 0 {
		retentionDays = defaultRetentionDays
	}
	daysAhead := opts.DaysAhead
	if daysAhead <= 0 {
		daysAhead = defaultPrecreateDaysAhead
	}
	interval := opts.Interval
	if interval <= 0 {
		interval = defaultMaintenanceInterval
	}
	nowFn := opts.Now
	if nowFn == nil {
		nowFn = func() time.Time { return time.Now().UTC() }
	}

	return &RetentionManager{
		store:         store,
		retentionDays: retentionDays,
		daysAhead:     daysAhead,
		interval:      interval,
		now:           nowFn,
	}
}

// RunOnce ensures upcoming partitions exist and drops expired partitions.
func (m *RetentionManager) RunOnce(ctx context.Context) error {
	today := m.now().UTC().Truncate(24 * time.Hour)

	if err := m.store.EnsureAttemptPartitions(ctx, today, m.daysAhead); err != nil {
		return err
	}

	cutoff := today.AddDate(0, 0, -m.retentionDays)
	dropped, err := m.store.DropExpiredAttemptPartitions(ctx, cutoff)
	if err != nil {
		return err
	}
	if len(dropped) > 0 {
		slog.Info("dropped expired delivery_attempts partitions",
			"count", len(dropped),
			"partitions", dropped,
			"retention_days", m.retentionDays,
		)
	}
	return nil
}

// Start launches the daily background maintenance loop.
// Call RunOnce(ctx) before Start(ctx) to guarantee today's partition exists prior to worker startup.
func (m *RetentionManager) Start(ctx context.Context) {
	m.wg.Add(1)
	go func() {
		defer m.wg.Done()
		ticker := time.NewTicker(m.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := m.RunOnce(ctx); err != nil && ctx.Err() == nil {
					slog.Error("delivery_attempts partition maintenance failed", "err", err)
				}
			}
		}
	}()

	slog.Info("delivery_attempts retention manager started",
		"retention_days", m.retentionDays,
		"interval", m.interval.String(),
	)
}

// Wait blocks until the background retention goroutine exits cleanly.
func (m *RetentionManager) Wait() {
	m.wg.Wait()
	slog.Info("delivery_attempts retention manager stopped")
}
