package config

import (
	"os"
	"strconv"
)

type Config struct {
	ListenAddr   string
	TenantsFile  string
	DefaultModel string
	// Upstream LLM provider base URLs
	AnthropicURL string
	OpenAIURL    string
}

func Load() *Config {
	return &Config{
		ListenAddr:   getEnv("GATEWAY_ADDR", ":8080"),
		TenantsFile:  getEnv("TENANTS_FILE", "config/tenants.yaml"),
		DefaultModel: getEnv("DEFAULT_MODEL", "claude-sonnet-4-6"),
		AnthropicURL: getEnv("ANTHROPIC_URL", "https://api.anthropic.com"),
		OpenAIURL:    getEnv("OPENAI_URL", "https://api.openai.com"),
	}
}

func getEnv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func getEnvInt(key string, fallback int) int {
	if v := os.Getenv(key); v != "" {
		if i, err := strconv.Atoi(v); err == nil {
			return i
		}
	}
	return fallback
}
