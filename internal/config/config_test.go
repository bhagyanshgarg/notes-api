package config

import (
	"strings"
	"testing"
)

const goodSecret = "0123456789abcdef0123456789abcdef"

func setValid(t *testing.T) {
	t.Helper()
	t.Setenv("PORT", "")
	t.Setenv("LOG_LEVEL", "")
	t.Setenv("DATABASE_URL", "host=localhost dbname=x")
	t.Setenv("JWT_SECRET", goodSecret)
}

func TestLoadDefaults(t *testing.T) {
	setValid(t)
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Port != "8080" || cfg.LogLevel != "info" || cfg.DatabaseURL != "host=localhost dbname=x" || cfg.JWTSecret != goodSecret {
		t.Errorf("cfg = %+v", cfg)
	}
}

func TestLoadOverrides(t *testing.T) {
	setValid(t)
	t.Setenv("PORT", "9090")
	t.Setenv("LOG_LEVEL", "DEBUG")
	cfg, err := Load()
	if err != nil || cfg.Port != "9090" || cfg.LogLevel != "debug" {
		t.Errorf("cfg = %+v, err = %v", cfg, err)
	}
}

func TestLoadErrors(t *testing.T) {
	tests := []struct{ name, key, value, want string }{
		{"missing database url", "DATABASE_URL", "", "DATABASE_URL is required"},
		{"missing secret", "JWT_SECRET", "", "JWT_SECRET is required"},
		{"weak secret", "JWT_SECRET", "short", "too weak"},
		{"port not a number", "PORT", "abc", "PORT must be"},
		{"port out of range", "PORT", "70000", "PORT must be"},
		{"bad log level", "LOG_LEVEL", "loud", "LOG_LEVEL must be"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			setValid(t)
			t.Setenv(tc.key, tc.value)
			if _, err := Load(); err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want it to contain %q", err, tc.want)
			}
		})
	}
}
