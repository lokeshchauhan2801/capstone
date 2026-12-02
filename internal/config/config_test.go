package config

import (
	"strings"
	"testing"
	"time"
)

func setValid(t *testing.T) {
	t.Helper()
	for k, v := range map[string]string{
		"PORT":                 "",
		"DATABASE_URL":         "postgres://u:p@localhost:5432/db?sslmode=disable",
		"JWT_SECRET":           "test-secret-that-is-at-least-32-chars",
		"APP_ENV":              "",
		"LOG_LEVEL":            "",
		"CORS_ALLOWED_ORIGINS": " http://localhost:3000 , ,http://localhost:5173",
		"TRUSTED_PROXIES":      "",
		"ADMIN_EMAIL":          "",
		"ADMIN_PASSWORD":       "",
		"LLM_BASE_URL":         "",
		"LLM_API_KEY":          "",
		"LLM_MODEL":            "",
		"TRIAGE_WORKERS":       "",
		"TRIAGE_MAX_STEPS":     "",
		"TRIAGE_TIMEOUT":       "",
	} {
		t.Setenv(k, v)
	}
}

func TestLoadDefaults(t *testing.T) {
	setValid(t)
	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.Port != "8080" || cfg.AppEnv != "development" || cfg.LogLevel != "info" {
		t.Errorf("defaults = %q %q %q", cfg.Port, cfg.AppEnv, cfg.LogLevel)
	}
	if got := strings.Join(cfg.CORSAllowedOrigins, "|"); got != "http://localhost:3000|http://localhost:5173" {
		t.Errorf("CORSAllowedOrigins = %q", got)
	}
	if cfg.LLMBaseURL != "http://localhost:11434/v1" || cfg.LLMModel != "llama3.1:8b" {
		t.Errorf("LLM defaults = %q %q", cfg.LLMBaseURL, cfg.LLMModel)
	}
	if cfg.TriageWorkers != 2 || cfg.TriageMaxSteps != 6 || cfg.TriageTimeout != 90*time.Second {
		t.Errorf("triage defaults = %d %d %v", cfg.TriageWorkers, cfg.TriageMaxSteps, cfg.TriageTimeout)
	}
}

func TestLoadOverrides(t *testing.T) {
	setValid(t)
	t.Setenv("LLM_BASE_URL", "https://api.example.com/v1/")
	t.Setenv("ADMIN_EMAIL", "admin@example.com")
	t.Setenv("ADMIN_PASSWORD", "admin-password")
	t.Setenv("TRIAGE_WORKERS", "4")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LLMBaseURL != "https://api.example.com/v1" || cfg.TriageWorkers != 4 || cfg.AdminEmail != "admin@example.com" {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct {
		key, value, wantErr string
	}{
		{"DATABASE_URL", "", "DATABASE_URL is required"},
		{"JWT_SECRET", "", "JWT_SECRET is required"},
		{"JWT_SECRET", "short", "JWT_SECRET must be at least 32 characters"},
		{"PORT", "abc", "PORT must be a number"},
		{"APP_ENV", "staging", "APP_ENV must be"},
		{"LOG_LEVEL", "loud", "LOG_LEVEL must be one of"},
		{"CORS_ALLOWED_ORIGINS", "", "CORS_ALLOWED_ORIGINS is required"},
		{"CORS_ALLOWED_ORIGINS", "*", `not "*"`},
		{"ADMIN_EMAIL", "admin@example.com", "must be set together"},
		{"LLM_BASE_URL", "ftp://x", "LLM_BASE_URL must be an http(s) URL"},
		{"TRIAGE_WORKERS", "0", "TRIAGE_WORKERS must be a number between 1 and 32"},
		{"TRIAGE_MAX_STEPS", "x", "TRIAGE_MAX_STEPS must be"},
		{"TRIAGE_TIMEOUT", "-1s", "TRIAGE_TIMEOUT must be"},
	}
	for _, tt := range tests {
		t.Run(tt.key+"="+tt.value, func(t *testing.T) {
			setValid(t)
			t.Setenv(tt.key, tt.value)
			_, err := Load()
			if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
				t.Fatalf("Load() error = %v, want it to contain %q", err, tt.wantErr)
			}
		})
	}

	t.Run("short admin password", func(t *testing.T) {
		setValid(t)
		t.Setenv("ADMIN_EMAIL", "a@example.com")
		t.Setenv("ADMIN_PASSWORD", "short")
		if _, err := Load(); err == nil || !strings.Contains(err.Error(), "ADMIN_PASSWORD must be at least 8") {
			t.Errorf("error = %v", err)
		}
	})
}
