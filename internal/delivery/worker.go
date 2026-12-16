package delivery

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	defaultNumWorkers     = 50
	defaultMaxAttempts    = 6
	defaultBaseRetryDelay = 6 * time.Second
	defaultMaxRetryDelay  = 5 * time.Minute
	defaultPollInterval   = 5 * time.Second
	defaultHTTPTimeout    = 10 * time.Second
	maxResponseBodyBytes  = 64 << 10 // 64 KiB
)

const (
	SignatureHeader = "X-Hux-Signature"
	TimestampHeader = "X-Hux-Timestamp"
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
	"x-hux-signature":     {},
	"x-hux-timestamp":     {},
}

// SignPayload computes a timestamped HMAC-SHA256 signature header value ("t=<unix>,v1=<hex>")
// over "<timestamp>.<raw_body>" so targets can verify authenticity and prevent replay attacks.
func SignPayload(secret string, timestamp int64, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(strconv.FormatInt(timestamp, 10)))
	mac.Write([]byte("."))
	mac.Write(body)
	return fmt.Sprintf("t=%d,v1=%s", timestamp, hex.EncodeToString(mac.Sum(nil)))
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

// Metrics defines the instrumentation contract for webhook deliveries (DIP).
type Metrics interface {
	IncDelivery(status string)
	ObserveDeliveryDuration(seconds float64)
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
	Metrics        Metrics
}

type WorkerPool struct {
	store          Store
	notifier       Notifier
	metrics        Metrics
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
		metrics:        opts.Metrics,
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

	slog.Info("delivery worker pool started",
		"workers", p.numWorkers,
		"max_attempts", p.maxAttempts,
		"repoll_interval", p.pollInterval.String(),
	)
}

// Wait blocks until the poller and all workers have exited cleanly.
func (p *WorkerPool) Wait() {
	p.wg.Wait()
	slog.Info("delivery worker pool stopped")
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
			slog.Error("delivery claim batch error", "err", err)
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
		slog.Error("delivery load data error", "delivery_id", job.ID.String(), "err", err)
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
			slog.Error("delivery record success error", "delivery_id", job.ID.String(), "err", err)
		} else {
			if p.metrics != nil {
				p.metrics.IncDelivery(StatusDelivered)
			}
			slog.Info("delivery succeeded",
				"delivery_id", job.ID.String(),
				"event_id", job.EventID.String(),
				"target_id", job.TargetID.String(),
				"status_code", *attempt.StatusCode,
				"duration_ms", attempt.DurationMS,
				"attempt", job.AttemptCount+1,
			)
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

	if data.TargetSecret != "" {
		ts := time.Now().UTC().Unix()
		req.Header.Set(TimestampHeader, strconv.FormatInt(ts, 10))
		req.Header.Set(SignatureHeader, SignPayload(data.TargetSecret, ts, data.RawBody))
	}

	start := time.Now()
	resp, err := p.client.Do(req)
	elapsed := time.Since(start)
	durationMS := int(elapsed.Milliseconds())
	if p.metrics != nil {
		p.metrics.ObserveDeliveryDuration(elapsed.Seconds())
	}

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
		slog.Error("delivery record failure error", "delivery_id", job.ID.String(), "err", err)
		return
	}

	metricStatus := "retrying"
	if update.Status == StatusDLQ {
		metricStatus = StatusDLQ
	}
	if p.metrics != nil {
		p.metrics.IncDelivery(metricStatus)
	}
	slog.Warn("delivery failed",
		"delivery_id", job.ID.String(),
		"event_id", job.EventID.String(),
		"target_id", job.TargetID.String(),
		"next_status", update.Status,
		"attempt", newAttemptCount,
		"duration_ms", attempt.DurationMS,
	)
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
