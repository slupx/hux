package metrics

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMetricsExposition(t *testing.T) {
	m := New()
	m.IncEventsIngested()
	m.IncDelivery("delivered")
	m.IncDelivery("dlq")
	m.ObserveDeliveryDuration(0.125)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, "/metrics", nil)
	m.Handler().ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	body := rec.Body.String()
	for _, want := range []string{
		"hux_events_ingested_total 1",
		`hux_deliveries_total{status="delivered"} 1`,
		`hux_deliveries_total{status="dlq"} 1`,
		"hux_delivery_duration_seconds_count 1",
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("expected metrics output to contain %q\nbody:\n%s", want, body)
		}
	}
}
