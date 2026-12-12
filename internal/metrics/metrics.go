package metrics

import (
	"net/http"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/collectors"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Metrics holds the Prometheus registry and custom Hux collectors.
type Metrics struct {
	registry                *prometheus.Registry
	EventsIngestedTotal     prometheus.Counter
	DeliveriesTotal         *prometheus.CounterVec
	DeliveryDurationSeconds prometheus.Histogram
}

// New creates an isolated Prometheus registry with Go runtime, process, and Hux metrics.
func New() *Metrics {
	reg := prometheus.NewRegistry()
	reg.MustRegister(
		collectors.NewGoCollector(),
		collectors.NewProcessCollector(collectors.ProcessCollectorOpts{}),
	)

	factory := promauto.With(reg)

	return &Metrics{
		registry: reg,
		EventsIngestedTotal: factory.NewCounter(prometheus.CounterOpts{
			Name: "hux_events_ingested_total",
			Help: "Total number of webhook events ingested.",
		}),
		DeliveriesTotal: factory.NewCounterVec(prometheus.CounterOpts{
			Name: "hux_deliveries_total",
			Help: "Total number of webhook delivery outcomes partitioned by status.",
		}, []string{"status"}),
		DeliveryDurationSeconds: factory.NewHistogram(prometheus.HistogramOpts{
			Name:    "hux_delivery_duration_seconds",
			Help:    "Duration of outbound webhook HTTP delivery attempts in seconds.",
			Buckets: prometheus.DefBuckets,
		}),
	}
}

// Handler returns the HTTP handler serving Prometheus metrics in exposition format.
func (m *Metrics) Handler() http.Handler {
	return promhttp.HandlerFor(m.registry, promhttp.HandlerOpts{})
}

// IncEventsIngested increments hux_events_ingested_total.
func (m *Metrics) IncEventsIngested() {
	m.EventsIngestedTotal.Inc()
}

// IncDelivery increments hux_deliveries_total for the given status label.
func (m *Metrics) IncDelivery(status string) {
	m.DeliveriesTotal.WithLabelValues(status).Inc()
}

// ObserveDeliveryDuration records an outbound webhook delivery attempt duration in seconds.
func (m *Metrics) ObserveDeliveryDuration(seconds float64) {
	m.DeliveryDurationSeconds.Observe(seconds)
}
