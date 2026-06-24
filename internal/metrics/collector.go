package metrics

import (
	"net/http"
	"time"

	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// Collector wraps Prometheus metrics for the gateway.
// Exposes:
//   - gateway_requests_total{tenant, status}
//   - gateway_request_latency_seconds{tenant}
//   - gateway_pii_redactions_total{tenant, rule}
//   - gateway_tokens_total{tenant, direction} — populated when upstream returns usage
type Collector struct {
	requests    *prometheus.CounterVec
	latency     *prometheus.HistogramVec
	piiHits     *prometheus.CounterVec
	tokens      *prometheus.CounterVec
	registry    *prometheus.Registry
}

func NewCollector() *Collector {
	reg := prometheus.NewRegistry()

	c := &Collector{
		requests: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gateway_requests_total",
			Help: "Total proxied requests by tenant and HTTP status.",
		}, []string{"tenant", "status"}),

		latency: prometheus.NewHistogramVec(prometheus.HistogramOpts{
			Name:    "gateway_request_latency_seconds",
			Help:    "End-to-end latency of proxied requests.",
			Buckets: prometheus.DefBuckets,
		}, []string{"tenant"}),

		piiHits: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gateway_pii_redactions_total",
			Help: "PII redaction events by tenant and rule name.",
		}, []string{"tenant", "rule"}),

		tokens: prometheus.NewCounterVec(prometheus.CounterOpts{
			Name: "gateway_tokens_total",
			Help: "Token usage by tenant and direction (input/output).",
		}, []string{"tenant", "direction"}),

		registry: reg,
	}

	reg.MustRegister(c.requests, c.latency, c.piiHits, c.tokens)
	return c
}

func (c *Collector) RecordRequest(tenantID string, status int, latency time.Duration) {
	statusStr := httpStatusBucket(status)
	c.requests.WithLabelValues(tenantID, statusStr).Inc()
	c.latency.WithLabelValues(tenantID).Observe(latency.Seconds())
}

func (c *Collector) RecordPIIRedaction(tenantID string, rules []string) {
	for _, rule := range rules {
		c.piiHits.WithLabelValues(tenantID, rule).Inc()
	}
}

func (c *Collector) RecordTokens(tenantID string, inputTokens, outputTokens int) {
	c.tokens.WithLabelValues(tenantID, "input").Add(float64(inputTokens))
	c.tokens.WithLabelValues(tenantID, "output").Add(float64(outputTokens))
}

func (c *Collector) Handler() http.Handler {
	return promhttp.HandlerFor(c.registry, promhttp.HandlerOpts{})
}

func httpStatusBucket(status int) string {
	switch {
	case status < 300:
		return "2xx"
	case status < 400:
		return "3xx"
	case status < 500:
		return "4xx"
	default:
		return "5xx"
	}
}
