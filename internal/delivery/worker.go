package delivery

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	defaultNumWorkers     = 50
	defaultMaxAttempts    = 3
	defaultBaseRetryDelay = 5 * time.Second
	defaultMaxRetryDelay  = 1 * time.Hour
	defaultPollInterval   = 5 * time.Second
	defaultHTTPTimeout    = 10 * time.Second
	maxResponseBodyBytes  = 64 << 10 // 64 KiB
)

var hopByHopHeaders = map[string]struct{}{
	"connection":          {},
	"keep-alive":          {},
	"proxy-authenticate":  {},
	"proxy-authorization": {},
	"te":                  {},
	"trailers":            {},
	"transfer-encoding":   {},
	"upgrade":             {},
	"host":                {},
	"content-length":      {},
}

// Store defines the persistence contract required by WorkerPool (Dependency Inversion Principle).
type Store interface {
	ClaimBatch(ctx context.Context, limit int) ([]ClaimedDelivery, error)
	GetDeliveryData(ctx context.Context, eventID, targetID uuid.UUID) (*DeliveryData, error)
	RecordSuccess(ctx context.Context, attempt AttemptRecord) error
	RecordFailure(ctx context.Context, attempt AttemptRecord, update RetryUpdate) error
}

// Notifier wakes the worker pool when new deliveries are committed (e.g. Postgres LISTEN/NOTIFY).
type Notifier interface {
	Notifications() <-chan struct{}
}

// Compile-time checks that concrete implementations satisfy their interfaces.
var (
	_ Store    = (*Repository)(nil)
	_ Notifier = (*PostgresListener)(nil)
)

type Options struct {
	NumWorkers     int
	MaxAttempts    int
	BaseRetryDelay time.Duration
	PollInterval   time.Duration
	HTTPTimeout    time.Duration
	HTTPClient     *http.Client
	Notifier       Notifier
}

type WorkerPool struct {
	store          Store
	notifier       Notifier
	client         *http.Client
	numWorkers     int
	maxAttempts    int
	baseRetryDelay time.Duration
	pollInterval   time.Duration

	wg sync.WaitGroup
}

func NewWorkerPool(store Store, opts Options) *WorkerPool {
	numWorkers := opts.NumWorkers
	if numWorkers <= 0 {
		numWorkers = defaultNumWorkers
	}
	maxAttempts := opts.MaxAttempts
	if maxAttempts <= 0 {
		maxAttempts = defaultMaxAttempts
	}
	baseRetryDelay := opts.BaseRetryDelay
	if baseRetryDelay <= 0 {
		baseRetryDelay = defaultBaseRetryDelay
	}
	pollInterval := opts.PollInterval
	if pollInterval <= 0 {
		pollInterval = defaultPollInterval
	}
	httpTimeout := opts.HTTPTimeout
	if httpTimeout <= 0 {
		httpTimeout = defaultHTTPTimeout
	}

	client := opts.HTTPClient
	if client == nil {
		// TODO(security): Add custom DialContext SSRF guard blocking private, loopback,
		// and link-local IP ranges when deploying beyond local development.
		client = &http.Client{Timeout: httpTimeout}
	}

	return &WorkerPool{
		store:          store,
		notifier:       opts.Notifier,
		client:         client,
		numWorkers:     numWorkers,
		maxAttempts:    maxAttempts,
		baseRetryDelay: baseRetryDelay,
		pollInterval:   pollInterval,
	}
}

// Start launches the poller and N delivery worker goroutines.
// Cancel ctx to initiate graceful shutdown, then call Wait().
func (p *WorkerPool) Start(ctx context.Context) {
	jobs := make(chan ClaimedDelivery, p.numWorkers)

	for range p.numWorkers {
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			for job := range jobs {
				p.processDelivery(ctx, job)
			}
		}()
	}

	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer close(jobs)
		p.pollLoop(ctx, jobs)
	}()

	log.Printf(
		"Delivery worker pool started (%d workers, max attempts: %d, repoll: %v)",
		p.numWorkers,
		p.maxAttempts,
		p.pollInterval,
	)
}

// Wait blocks until the poller and all workers have exited cleanly.
func (p *WorkerPool) Wait() {
	p.wg.Wait()
	log.Println("Delivery worker pool stopped.")
}

func (p *WorkerPool) pollLoop(ctx context.Context, jobs chan<- ClaimedDelivery) {
	var notifyCh <-chan struct{}
	if p.notifier != nil {
		notifyCh = p.notifier.Notifications()
	}

	for {
		if ctx.Err() != nil {
			return
		}

		claimed, err := p.store.ClaimBatch(ctx, p.numWorkers)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			log.Printf("delivery claim batch error: %v", err)
			if !waitForTrigger(ctx, notifyCh, p.pollInterval) {
				return
			}
			continue
		}

		for _, job := range claimed {
			select {
			case jobs <- job:
			case <-ctx.Done():
				return
			}
		}

		// If the batch was smaller than capacity, wait for either a Postgres NOTIFY
		// or the periodic fallback repoll timer (for delayed retries / missed events).
		if len(claimed) < p.numWorkers {
			if !waitForTrigger(ctx, notifyCh, p.pollInterval) {
				return
			}
		}
	}
}

func (p *WorkerPool) processDelivery(ctx context.Context, job ClaimedDelivery) {
	data, err := p.store.GetDeliveryData(ctx, job.EventID, job.TargetID)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			errMsg := "event or target no longer exists"
			p.persistFailure(ctx, job, AttemptRecord{
				DeliveryID:   job.ID,
				DurationMS:   0,
				ErrorMessage: &errMsg,
			}, true)
			return
		}
		log.Printf("delivery %s load data error: %v", job.ID, err)
		errMsg := "failed to load delivery data"
		p.persistFailure(ctx, job, AttemptRecord{
			DeliveryID:   job.ID,
			DurationMS:   0,
			ErrorMessage: &errMsg,
		}, false)
		return
	}

	attempt, succeeded := p.executeHTTP(ctx, job.ID, data)
	if succeeded {
		persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer cancel()
		if err := p.store.RecordSuccess(persistCtx, attempt); err != nil {
			log.Printf("delivery %s record success error: %v", job.ID, err)
		}
		return
	}

	p.persistFailure(ctx, job, attempt, false)
}

func (p *WorkerPool) executeHTTP(ctx context.Context, deliveryID uuid.UUID, data *DeliveryData) (AttemptRecord, bool) {
	method := data.Method
	if method == "" {
		method = http.MethodPost
	}

	req, err := http.NewRequestWithContext(ctx, method, data.TargetURL, bytes.NewReader(data.RawBody))
	if err != nil {
		errMsg := fmt.Sprintf("build request: %v", err)
		return AttemptRecord{
			DeliveryID:   deliveryID,
			DurationMS:   0,
			ErrorMessage: &errMsg,
		}, false
	}

	for key, values := range data.Headers {
		if _, skip := hopByHopHeaders[strings.ToLower(key)]; skip {
			continue
		}
		for _, v := range values {
			req.Header.Add(key, v)
		}
	}

	start := time.Now()
	resp, err := p.client.Do(req)
	durationMS := int(time.Since(start).Milliseconds())

	if err != nil {
		errMsg := err.Error()
		return AttemptRecord{
			DeliveryID:   deliveryID,
			DurationMS:   durationMS,
			ErrorMessage: &errMsg,
		}, false
	}
	defer resp.Body.Close()

	bodyBytes, readErr := io.ReadAll(io.LimitReader(resp.Body, maxResponseBodyBytes))
	bodyStr := string(bodyBytes)
	statusCode := resp.StatusCode

	attempt := AttemptRecord{
		DeliveryID:   deliveryID,
		StatusCode:   &statusCode,
		ResponseBody: &bodyStr,
		DurationMS:   durationMS,
	}

	if readErr != nil {
		errMsg := fmt.Sprintf("read response body: %v", readErr)
		attempt.ErrorMessage = &errMsg
		return attempt, false
	}

	if statusCode >= http.StatusOK && statusCode < http.StatusMultipleChoices {
		return attempt, true
	}

	errMsg := fmt.Sprintf("unexpected HTTP status %d", statusCode)
	attempt.ErrorMessage = &errMsg
	return attempt, false
}

func (p *WorkerPool) persistFailure(ctx context.Context, job ClaimedDelivery, attempt AttemptRecord, forceDLQ bool) {
	newAttemptCount := job.AttemptCount + 1
	update := RetryUpdate{
		Status:      StatusPending,
		NextRetryAt: time.Now().UTC(),
	}

	if forceDLQ || newAttemptCount >= p.maxAttempts {
		update.Status = StatusDLQ
	} else {
		update.NextRetryAt = time.Now().UTC().Add(p.nextBackoff(newAttemptCount))
	}

	persistCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := p.store.RecordFailure(persistCtx, attempt, update); err != nil {
		log.Printf("delivery %s record failure error: %v", job.ID, err)
	}
}

func (p *WorkerPool) nextBackoff(attempt int) time.Duration {
	if attempt <= 1 {
		return p.baseRetryDelay
	}
	shift := attempt - 1
	if shift > 12 {
		shift = 12
	}
	delay := p.baseRetryDelay * (1 << shift)
	if delay > defaultMaxRetryDelay {
		return defaultMaxRetryDelay
	}
	return delay
}

func waitForTrigger(ctx context.Context, notifyCh <-chan struct{}, fallback time.Duration) bool {
	timer := time.NewTimer(fallback)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return false
	case <-notifyCh:
		return true
	case <-timer.C:
		return true
	}
}

func sleepWithContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
