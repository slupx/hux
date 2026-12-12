package delivery

import (
	"context"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	NotifyChannel        = "new_delivery"
	defaultReconnectWait = 2 * time.Second
)

// PostgresListener holds a single dedicated Postgres connection subscribed via
// LISTEN and signals workers whenever a NOTIFY arrives on the channel.
type PostgresListener struct {
	pool          *pgxpool.Pool
	channel       string
	reconnectWait time.Duration
	notifyCh      chan struct{}
	wg            sync.WaitGroup
}

func NewPostgresListener(pool *pgxpool.Pool, channel string) *PostgresListener {
	if channel == "" {
		channel = NotifyChannel
	}
	return &PostgresListener{
		pool:          pool,
		channel:       channel,
		reconnectWait: defaultReconnectWait,
		notifyCh:      make(chan struct{}, 1),
	}
}

// Notifications returns a coalescing channel that receives a signal on every Postgres NOTIFY.
func (l *PostgresListener) Notifications() <-chan struct{} {
	return l.notifyCh
}

// Start begins listening on a single Postgres connection in a background goroutine.
// Cancel ctx to stop cleanly, then call Wait().
func (l *PostgresListener) Start(ctx context.Context) {
	l.wg.Add(1)
	go func() {
		defer l.wg.Done()
		l.run(ctx)
	}()
}

// Wait blocks until the listener goroutine has released its connection and exited.
func (l *PostgresListener) Wait() {
	l.wg.Wait()
	slog.Info("delivery postgres listener stopped")
}

func (l *PostgresListener) run(ctx context.Context) {
	for {
		if ctx.Err() != nil {
			return
		}

		if err := l.listenOnce(ctx); err != nil && ctx.Err() == nil {
			slog.Warn("delivery listener error, reconnecting",
				"channel", l.channel,
				"reconnect_wait", l.reconnectWait.String(),
				"err", err,
			)
			if !sleepWithContext(ctx, l.reconnectWait) {
				return
			}
		}
	}
}

func (l *PostgresListener) listenOnce(ctx context.Context) error {
	conn, err := l.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire listener connection: %w", err)
	}
	defer func() {
		// Unlisten cleanly before returning the connection to the pool.
		unlistenCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = conn.Exec(unlistenCtx, "UNLISTEN "+pgx.Identifier{l.channel}.Sanitize())
		cancel()
		conn.Release()
	}()

	listenSQL := "LISTEN " + pgx.Identifier{l.channel}.Sanitize()
	if _, err := conn.Exec(ctx, listenSQL); err != nil {
		return fmt.Errorf("execute %s: %w", listenSQL, err)
	}

	slog.Info("delivery postgres listener subscribed", "channel", l.channel)

	// Trigger an initial wake-up after (re)subscribing so any deliveries committed
	// before LISTEN became active or during a reconnect are picked up immediately.
	l.signal()

	for {
		_, err := conn.Conn().WaitForNotification(ctx)
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("wait for notification: %w", err)
		}
		l.signal()
	}
}

func (l *PostgresListener) signal() {
	select {
	case l.notifyCh <- struct{}{}:
	default:
		// A wake-up is already pending; coalesce bursts into one signal.
	}
}
