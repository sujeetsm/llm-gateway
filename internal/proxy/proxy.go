package proxy

import (
	"bytes"
	"io"
	"log"
	"net/http"
	"net/http/httputil"
	"net/url"

	"github.com/sujeetsm/llm-gateway/config"
	"github.com/sujeetsm/llm-gateway/internal/metrics"
	"github.com/sujeetsm/llm-gateway/internal/middleware"
	"github.com/sujeetsm/llm-gateway/internal/redact"
	"github.com/sujeetsm/llm-gateway/internal/router"
	"github.com/sujeetsm/llm-gateway/internal/tenant"
)

// Proxy is the core reverse proxy handler. It:
//  1. Resolves the upstream route based on tenant policy
//  2. Redacts PII from the request body
//  3. Forwards the request to the upstream LLM provider
//  4. Streams the response back to the client
type Proxy struct {
	cfg      *config.Config
	tenants  *tenant.Store
	metrics  *metrics.Collector
	router   *router.Router
	redactor *redact.Redactor
}

func New(cfg *config.Config, tenants *tenant.Store, m *metrics.Collector) *Proxy {
	return &Proxy{
		cfg:      cfg,
		tenants:  tenants,
		metrics:  m,
		router:   router.New(cfg.AnthropicURL, cfg.OpenAIURL),
		redactor: redact.Default(),
	}
}

func (p *Proxy) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	t, _ := r.Context().Value(middleware.TenantKey).(*tenant.Tenant)

	// 1. Buffer and redact the request body
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, `{"error":"failed to read body"}`, http.StatusBadRequest)
		return
	}
	r.Body.Close()

	redacted, fired := p.redactor.Redact(string(body))
	if len(fired) > 0 {
		log.Printf("pii redacted: %v", fired)
		p.metrics.RecordPIIRedaction(tenantID(t), fired)
	}

	// 2. Resolve upstream route
	requestedModel := p.cfg.DefaultModel
	route := p.router.Resolve(t, requestedModel, nil)

	// 3. Build the upstream request
	upstreamURL, err := url.Parse(route.UpstreamURL)
	if err != nil {
		http.Error(w, `{"error":"invalid upstream url"}`, http.StatusInternalServerError)
		return
	}

	// Replace the gateway API key with the real upstream key
	// In production: fetch from secrets manager per tenant
	r.Header.Set("x-api-key", p.cfg.AnthropicURL) // TODO: real key management
	r.Header.Del("Authorization")
	r.Body = io.NopCloser(bytes.NewBufferString(redacted))
	r.ContentLength = int64(len(redacted))

	// 4. Reverse proxy to upstream
	rp := &httputil.ReverseProxy{
		Director: func(req *http.Request) {
			req.URL.Scheme = upstreamURL.Scheme
			req.URL.Host = upstreamURL.Host
			req.Host = upstreamURL.Host
		},
		ErrorHandler: func(w http.ResponseWriter, r *http.Request, err error) {
			log.Printf("upstream error: %v", err)
			http.Error(w, `{"error":"upstream unavailable"}`, http.StatusBadGateway)
		},
	}
	rp.ServeHTTP(w, r)
}

func tenantID(t *tenant.Tenant) string {
	if t == nil {
		return "unknown"
	}
	return t.ID
}
