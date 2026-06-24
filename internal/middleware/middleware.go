package middleware

import (
	"context"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/sujeetsm/llm-gateway/internal/metrics"
	"github.com/sujeetsm/llm-gateway/internal/ratelimit"
	"github.com/sujeetsm/llm-gateway/internal/redact"
	"github.com/sujeetsm/llm-gateway/internal/tenant"
)

type contextKey string

const TenantKey contextKey = "tenant"

// Chain wraps handler h with middlewares applied right-to-left
// so the first middleware in the list is outermost (runs first).
func Chain(h http.Handler, middlewares ...func(http.Handler) http.Handler) http.Handler {
	for i := len(middlewares) - 1; i >= 0; i-- {
		h = middlewares[i](h)
	}
	return h
}

// Authenticate validates the Bearer token and attaches the tenant to context.
func Authenticate(store *tenant.Store) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			apiKey := extractBearerToken(r)
			if apiKey == "" {
				http.Error(w, `{"error":"missing authorization"}`, http.StatusUnauthorized)
				return
			}
			t := store.GetByKey(apiKey)
			if t == nil {
				http.Error(w, `{"error":"invalid api key"}`, http.StatusUnauthorized)
				return
			}
			ctx := context.WithValue(r.Context(), TenantKey, t)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// RateLimit enforces per-tenant request rate limits using token buckets.
func RateLimit(store *tenant.Store) func(http.Handler) http.Handler {
	rlStore := ratelimit.NewStore()
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			t, ok := r.Context().Value(TenantKey).(*tenant.Tenant)
			if !ok || t == nil {
				next.ServeHTTP(w, r)
				return
			}
			rpm := float64(t.RateLimit.RequestsPerMinute)
			if rpm == 0 {
				rpm = 60 // default
			}
			bucket := rlStore.GetOrCreate(t.ID, rpm, rpm)
			if !bucket.Allow(1) {
				w.Header().Set("Retry-After", "10")
				http.Error(w, `{"error":"rate limit exceeded"}`, http.StatusTooManyRequests)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

// RedactPII runs the request body through PII redaction before forwarding.
// Note: body buffering happens in the proxy layer; middleware sets the flag.
func RedactPII() func(http.Handler) http.Handler {
	r := redact.Default()
	_ = r // used by proxy layer via context or direct call
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// PII redaction of the body is handled in proxy.go where the body
			// is buffered and rewritten. This middleware sets a context flag
			// indicating redaction is enabled.
			ctx := context.WithValue(r.Context(), contextKey("redact"), true)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// Logger records latency and basic request metadata for every proxied call.
func Logger(m *metrics.Collector) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			start := time.Now()
			rw := &responseWriter{ResponseWriter: w, status: http.StatusOK}
			next.ServeHTTP(rw, r)
			latency := time.Since(start)

			tenantID := "unknown"
			if t, ok := r.Context().Value(TenantKey).(*tenant.Tenant); ok && t != nil {
				tenantID = t.ID
			}

			log.Printf("[%s] %s %s status=%d latency=%s tenant=%s",
				r.Method, r.URL.Path, r.Proto, rw.status, latency, tenantID)
			m.RecordRequest(tenantID, rw.status, latency)
		})
	}
}

// responseWriter wraps http.ResponseWriter to capture the status code.
type responseWriter struct {
	http.ResponseWriter
	status int
}

func (rw *responseWriter) WriteHeader(code int) {
	rw.status = code
	rw.ResponseWriter.WriteHeader(code)
}

func extractBearerToken(r *http.Request) string {
	auth := r.Header.Get("Authorization")
	if strings.HasPrefix(auth, "Bearer ") {
		return strings.TrimPrefix(auth, "Bearer ")
	}
	// Also accept x-api-key header (Anthropic convention)
	return r.Header.Get("x-api-key")
}
