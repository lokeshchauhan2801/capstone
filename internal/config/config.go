// Package config reads every setting from the environment once at startup.
package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
)

const minSecretLen = 32

// Config holds every setting the app needs.
type Config struct {
	Port        string
	DatabaseURL string
	JWTSecret   string

	AppEnv   string // development or production
	LogLevel string // debug, info, warn or error

	CORSAllowedOrigins []string
	TrustedProxies     []string

	// Seed admin, created or promoted at startup when both are set.
	AdminEmail    string
	AdminPassword string

	// OpenAI-compatible chat API (Ollama, OpenAI, ...).
	LLMBaseURL string
	LLMAPIKey  string
	LLMModel   string

	TriageWorkers  int
	TriageMaxSteps int
	TriageTimeout  time.Duration
}

// Load reads settings from the environment, loading .env first in
// development. Variables already set in the environment win over .env.
func Load() (Config, error) {
	_ = godotenv.Load() // a missing .env is fine: production sets real env vars

	cfg := Config{
		Port:        getenv("PORT", "8080"),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		JWTSecret:   os.Getenv("JWT_SECRET"),

		AppEnv:   getenv("APP_ENV", "development"),
		LogLevel: getenv("LOG_LEVEL", "info"),

		CORSAllowedOrigins: splitList(os.Getenv("CORS_ALLOWED_ORIGINS")),
		TrustedProxies:     splitList(os.Getenv("TRUSTED_PROXIES")),

		AdminEmail:    os.Getenv("ADMIN_EMAIL"),
		AdminPassword: os.Getenv("ADMIN_PASSWORD"),

		LLMBaseURL: strings.TrimRight(getenv("LLM_BASE_URL", "http://localhost:11434/v1"), "/"),
		LLMAPIKey:  os.Getenv("LLM_API_KEY"),
		LLMModel:   getenv("LLM_MODEL", "llama3.1:8b"),
	}

	var errs []error
	if p, err := strconv.Atoi(cfg.Port); err != nil || p < 1 || p > 65535 {
		errs = append(errs, fmt.Errorf("PORT must be a number between 1 and 65535, got %q", cfg.Port))
	}
	if cfg.DatabaseURL == "" {
		errs = append(errs, errors.New("DATABASE_URL is required"))
	}
	if cfg.JWTSecret == "" {
		errs = append(errs, errors.New("JWT_SECRET is required"))
	} else if len(cfg.JWTSecret) < minSecretLen {
		errs = append(errs, fmt.Errorf("JWT_SECRET must be at least %d characters", minSecretLen))
	}
	if cfg.AppEnv != "development" && cfg.AppEnv != "production" {
		errs = append(errs, fmt.Errorf("APP_ENV must be development or production, got %q", cfg.AppEnv))
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf("LOG_LEVEL must be one of debug, info, warn, error, got %q", cfg.LogLevel))
	}
	if len(cfg.CORSAllowedOrigins) == 0 {
		errs = append(errs, errors.New("CORS_ALLOWED_ORIGINS is required"))
	}
	for _, o := range cfg.CORSAllowedOrigins {
		if o == "*" {
			errs = append(errs, errors.New(`CORS_ALLOWED_ORIGINS must list exact origins, not "*"`))
		}
	}
	if (cfg.AdminEmail == "") != (cfg.AdminPassword == "") {
		errs = append(errs, errors.New("ADMIN_EMAIL and ADMIN_PASSWORD must be set together"))
	}
	if cfg.AdminPassword != "" && len(cfg.AdminPassword) < 8 {
		errs = append(errs, errors.New("ADMIN_PASSWORD must be at least 8 characters"))
	}
	if u, err := url.Parse(cfg.LLMBaseURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		errs = append(errs, fmt.Errorf("LLM_BASE_URL must be an http(s) URL, got %q", cfg.LLMBaseURL))
	}
	if cfg.LLMModel == "" {
		errs = append(errs, errors.New("LLM_MODEL is required"))
	}

	var err error
	if cfg.TriageWorkers, err = intEnv("TRIAGE_WORKERS", 2, 1, 32); err != nil {
		errs = append(errs, err)
	}
	if cfg.TriageMaxSteps, err = intEnv("TRIAGE_MAX_STEPS", 6, 2, 20); err != nil {
		errs = append(errs, err)
	}
	if cfg.TriageTimeout, err = time.ParseDuration(getenv("TRIAGE_TIMEOUT", "90s")); err != nil || cfg.TriageTimeout <= 0 {
		errs = append(errs, fmt.Errorf("TRIAGE_TIMEOUT must be a positive duration such as 90s"))
	}

	if len(errs) > 0 {
		return Config{}, errors.Join(errs...)
	}
	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}

func intEnv(key string, fallback, minV, maxV int) (int, error) {
	v := os.Getenv(key)
	if v == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < minV || n > maxV {
		return 0, fmt.Errorf("%s must be a number between %d and %d, got %q", key, minV, maxV, v)
	}
	return n, nil
}

// splitList splits a comma-separated value, dropping blanks.
func splitList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}
