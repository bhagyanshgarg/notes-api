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
	t.Setenv("CORS_ALLOWED_ORIGINS", "")
	t.Setenv("TRUSTED_PROXIES", "")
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
		{"cors wildcard", "CORS_ALLOWED_ORIGINS", "*", "CORS_ALLOWED_ORIGINS"},
		{"cors without scheme", "CORS_ALLOWED_ORIGINS", "app.example.com", "CORS_ALLOWED_ORIGINS"},
		{"cors with a path", "CORS_ALLOWED_ORIGINS", "https://app.example.com/app", "CORS_ALLOWED_ORIGINS"},
		{"cors one bad in a list", "CORS_ALLOWED_ORIGINS", "http://localhost:3000, nope", "CORS_ALLOWED_ORIGINS"},
		{"bad trusted proxy", "TRUSTED_PROXIES", "not-an-ip", "TRUSTED_PROXIES"},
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

func TestLoadLists(t *testing.T) {
	setValid(t)
	t.Setenv("CORS_ALLOWED_ORIGINS", " http://localhost:3000 , https://app.example.com ,")
	t.Setenv("TRUSTED_PROXIES", "10.0.0.1, 172.16.0.0/12")
	cfg, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.CORSAllowedOrigins) != 2 || cfg.CORSAllowedOrigins[0] != "http://localhost:3000" || cfg.CORSAllowedOrigins[1] != "https://app.example.com" {
		t.Errorf("origins = %v", cfg.CORSAllowedOrigins)
	}
	if len(cfg.TrustedProxies) != 2 {
		t.Errorf("proxies = %v", cfg.TrustedProxies)
	}
}

func TestListsDefaultToEmpty(t *testing.T) {
	setValid(t)
	cfg, err := Load()
	if err != nil || len(cfg.CORSAllowedOrigins) != 0 || len(cfg.TrustedProxies) != 0 {
		t.Errorf("cfg = %+v, err = %v", cfg, err)
	}
}

func TestAppEnv(t *testing.T) {
	for _, tc := range []struct {
		env, want string
		wantErr   bool
	}{
		{"", "production", false},
		{"development", "development", false},
		{"PRODUCTION", "production", false},
		{"staging", "", true},
	} {
		t.Run(tc.env, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "x")
			t.Setenv("JWT_SECRET", strings.Repeat("s", 32))
			t.Setenv("APP_ENV", tc.env)
			cfg, err := Load()
			if (err != nil) != tc.wantErr || (err == nil && cfg.AppEnv != tc.want) {
				t.Fatalf("AppEnv = %q, err = %v; want %q (err %v)", cfg.AppEnv, err, tc.want, tc.wantErr)
			}
		})
	}
}
