# LLM Gateway — System Design

## Problem
Teams building on LLMs need enterprise controls: rate limiting, PII protection,
cost visibility, and the ability to swap models without changing application code.
Without a gateway, each team manages its own API keys, has no cost attribution,
and PII can leak directly into LLM providers' logs.

## Architecture

```
Client (threat-hunter-agent, SOC UI, etc.)
    │  Bearer token (tenant API key)
    ▼
┌─────────────────────────────────────┐
│           LLM Gateway (Go)          │
│                                     │
│  Authenticate → RateLimit →         │
│  RedactPII → Router → Proxy         │
│                                     │
│  /metrics  (Prometheus)             │
│  /health                            │
└──────────┬──────────────────────────┘
           │ resolves route per tenant policy
    ┌──────┴──────┐
    ▼             ▼
Anthropic API   OpenAI API
```

## Key Design Decisions

### 1. Middleware chain (not a plugin system)
Each concern (auth, rate limit, redaction, logging) is a standalone `func(http.Handler) http.Handler`.
They compose via `Chain()` — order matters and is explicit in `main.go`.
**Why not a plugin system?** Overkill for this problem. The chain is readable, testable, and order is obvious.
**Trade-off:** Adding a new middleware requires a code change + deploy. A plugin system would allow runtime extension but adds complexity.

### 2. Token bucket rate limiting (in-memory)
Token bucket chosen over leaky bucket because it allows controlled bursting — a tenant
can absorb a short spike (e.g. agent calling 3 tools in 1 second) without being immediately throttled.
**Current limitation:** State is in-process. Horizontal scaling requires Redis-backed buckets.
**Next step:** Extract `TokenBucket` interface; swap to Redis implementation without changing callers.

### 3. PII redaction via regex (not LLM-assisted)
Regex redaction is fast (~microseconds), deterministic, and auditable.
LLM-assisted redaction is more accurate for unstructured text but adds latency and cost.
**Current approach:** Regex for MVP. The redactor is injected as a dependency — swap to LLM-assisted
without changing the middleware interface.
**Known gap:** Regex won't catch "John Smith's salary" — proper NER would. Acceptable for MVP.

### 4. Model routing (not load balancing)
Routing is per-tenant policy, not health-based load balancing.
The distinction matters: we're choosing *which model* to call, not *which instance* of a model.
`cost_optimized` strategy uses a cheap fallback model by default and upgrades to expensive model
only when the request is tagged `complex`.

### 5. Reverse proxy via `net/http/httputil`
Standard library ReverseProxy handles connection pooling, header forwarding, and streaming.
No external dependency needed. We customize via `Director` (header rewriting) and `ErrorHandler`.

## What I'd Do Next (Production Readiness)

| Area | Current | Production |
|------|---------|------------|
| Rate limiting | In-memory token bucket | Redis-backed, shared across instances |
| Secrets | Hardcoded in config | Vault / AWS Secrets Manager per tenant |
| PII redaction | Regex only | Presidio (NER) or Claude-assisted |
| Token counting | Response parsing | Stream interception for real-time tracking |
| Auth | API key lookup | mTLS + short-lived tokens |
| Model routing | Static policy | Dynamic routing based on real-time cost/latency signals |
| Observability | Prometheus counters | Distributed tracing (OpenTelemetry) + cost dashboards |

## Interview Talking Points

**"Why Go for the gateway?"**
Go's `net/http` is production-grade, goroutine per connection is efficient for proxy workloads,
and the standard library reverse proxy handles streaming transparently.
Python's async frameworks work but Go's concurrency model is simpler to reason about for a network proxy.

**"How do you scale this horizontally?"**
Stateless except for rate limiter state. Move token buckets to Redis (same interface, different backend).
Deploy behind a load balancer. Each instance is identical.

**"What happens if Anthropic is down?"**
Current: 502 from the error handler.
Next: Circuit breaker per upstream + fallback to secondary provider (e.g. route Anthropic tenant to OpenAI temporarily).

**"How do you handle streaming responses?"**
`httputil.ReverseProxy` streams by default — it does not buffer the full response.
For token counting on streams, we'd wrap the response writer to intercept SSE chunks and parse usage.
