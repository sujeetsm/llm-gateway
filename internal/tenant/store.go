package tenant

import (
	"fmt"
	"os"
	"sync"

	"gopkg.in/yaml.v3"
)

// Tenant represents a single API consumer with its policy config.
type Tenant struct {
	ID             string        `yaml:"id"`
	Name           string        `yaml:"name"`
	APIKey         string        `yaml:"api_key"`
	RateLimit      RateLimitConf `yaml:"rate_limit"`
	ModelPolicy    ModelPolicy   `yaml:"model_policy"`
	AllowedModels  []string      `yaml:"allowed_models"`
}

type RateLimitConf struct {
	RequestsPerMinute int `yaml:"requests_per_minute"`
	TokensPerMinute   int `yaml:"tokens_per_minute"`
}

// ModelPolicy controls how requests are routed to upstream providers.
// Strategy options: "fixed", "cost_optimized", "latency_optimized"
type ModelPolicy struct {
	Strategy     string `yaml:"strategy"`
	PreferredModel string `yaml:"preferred_model"`
	FallbackModel  string `yaml:"fallback_model"`
}

type Store struct {
	mu      sync.RWMutex
	byKey   map[string]*Tenant // API key → tenant
	byID    map[string]*Tenant // tenant ID → tenant
}

func NewStore(path string) *Store {
	s := &Store{
		byKey: make(map[string]*Tenant),
		byID:  make(map[string]*Tenant),
	}
	if err := s.load(path); err != nil {
		// Non-fatal: start with empty store, useful in tests
		fmt.Printf("warn: could not load tenants from %s: %v\n", path, err)
	}
	return s
}

func (s *Store) load(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}

	var tenants []Tenant
	if err := yaml.Unmarshal(data, &tenants); err != nil {
		return err
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range tenants {
		t := &tenants[i]
		s.byKey[t.APIKey] = t
		s.byID[t.ID] = t
	}
	return nil
}

// GetByKey looks up a tenant by their API key. Returns nil if not found.
func (s *Store) GetByKey(apiKey string) *Tenant {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.byKey[apiKey]
}

// GetByID looks up a tenant by their ID.
func (s *Store) GetByID(id string) *Tenant {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.byID[id]
}
