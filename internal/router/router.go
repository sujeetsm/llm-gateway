package router

import (
	"github.com/sujeetsm/llm-gateway/internal/tenant"
)

// Provider represents an upstream LLM provider.
type Provider string

const (
	ProviderAnthropic Provider = "anthropic"
	ProviderOpenAI    Provider = "openai"
)

// Route holds the resolved routing decision for a request.
type Route struct {
	Provider    Provider
	Model       string
	UpstreamURL string
}

// Router resolves which upstream to send a request to based on tenant policy.
type Router struct {
	anthropicURL string
	openaiURL    string
}

func New(anthropicURL, openaiURL string) *Router {
	return &Router{
		anthropicURL: anthropicURL,
		openaiURL:    openaiURL,
	}
}

// Resolve returns the upstream route for a given tenant and requested model.
// Decision logic:
//   - "fixed": always use preferred_model
//   - "cost_optimized": use cheaper model unless request is tagged "complex"
//   - "latency_optimized": use fastest available model
//   - default: pass through the requested model to Anthropic
func (r *Router) Resolve(t *tenant.Tenant, requestedModel string, tags []string) Route {
	if t == nil {
		return Route{Provider: ProviderAnthropic, Model: requestedModel, UpstreamURL: r.anthropicURL}
	}

	switch t.ModelPolicy.Strategy {
	case "fixed":
		model := t.ModelPolicy.PreferredModel
		if model == "" {
			model = requestedModel
		}
		return Route{Provider: providerForModel(model), Model: model, UpstreamURL: r.urlForModel(model)}

	case "cost_optimized":
		// Use fallback (cheaper) model unless request is tagged "complex"
		model := t.ModelPolicy.FallbackModel
		for _, tag := range tags {
			if tag == "complex" {
				model = t.ModelPolicy.PreferredModel
				break
			}
		}
		if model == "" {
			model = requestedModel
		}
		return Route{Provider: providerForModel(model), Model: model, UpstreamURL: r.urlForModel(model)}

	default:
		// Pass through: use whatever model the client requested
		return Route{Provider: providerForModel(requestedModel), Model: requestedModel, UpstreamURL: r.urlForModel(requestedModel)}
	}
}

func providerForModel(model string) Provider {
	switch {
	case len(model) > 5 && model[:6] == "claude":
		return ProviderAnthropic
	case len(model) > 2 && model[:3] == "gpt":
		return ProviderOpenAI
	default:
		return ProviderAnthropic
	}
}

func (r *Router) urlForModel(model string) string {
	switch providerForModel(model) {
	case ProviderOpenAI:
		return r.openaiURL
	default:
		return r.anthropicURL
	}
}
