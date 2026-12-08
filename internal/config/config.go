// Package config reads every setting from the environment; it is the only
// package that calls os.Getenv.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

const (
	defaultPort     = "8080"
	defaultLogLevel = "info"
	defaultAppEnv   = "production"
	minSecretLength = 32
)

type Config struct {
	Port        string
	DatabaseURL string
	JWTSecret   string
	LogLevel    string
	// AppEnv is "production" (JSON logs, the default) or "development" (readable logs).
	AppEnv string
	// Warnings are problems found while loading (before the logger exists); main logs them.
	Warnings []string
	// CORSAllowedOrigins are the browser origins (scheme://host[:port]) allowed to call the API; empty means none.
	CORSAllowedOrigins []string
	// TrustedProxies are the IPs/CIDRs whose X-Forwarded-For header is believed; empty means none.
	TrustedProxies []string
}

// Load reads settings from the environment, after loading .env if it exists
// (development). Real environment variables win over .env. It returns a clear
// error for a missing or weak setting.
func Load() (Config, error) {
	warnings := loadDotEnv()

	cfg := Config{
		Warnings:    warnings,
		Port:        getenv("PORT", defaultPort),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		JWTSecret:   os.Getenv("JWT_SECRET"),
		LogLevel:    strings.ToLower(getenv("LOG_LEVEL", defaultLogLevel)),
		AppEnv:      strings.ToLower(getenv("APP_ENV", defaultAppEnv)),

		CORSAllowedOrigins: splitList(os.Getenv("CORS_ALLOWED_ORIGINS")),
		TrustedProxies:     splitList(os.Getenv("TRUSTED_PROXIES")),
	}

	if cfg.DatabaseURL == "" {
		return Config{}, errors.New("DATABASE_URL is required")
	}
	if cfg.JWTSecret == "" {
		return Config{}, errors.New("JWT_SECRET is required")
	}
	if len(cfg.JWTSecret) < minSecretLength {
		return Config{}, fmt.Errorf("JWT_SECRET is too weak: use at least %d characters", minSecretLength)
	}
	if n, err := strconv.Atoi(cfg.Port); err != nil || n < 1 || n > 65535 {
		return Config{}, fmt.Errorf("PORT must be a number from 1 to 65535, got %q", cfg.Port)
	}
	switch cfg.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return Config{}, fmt.Errorf("LOG_LEVEL must be debug, info, warn or error, got %q", cfg.LogLevel)
	}
	switch cfg.AppEnv {
	case "development", "production":
	default:
		return Config{}, fmt.Errorf("APP_ENV must be development or production, got %q", cfg.AppEnv)
	}
	for _, o := range cfg.CORSAllowedOrigins {
		if err := validOrigin(o); err != nil {
			return Config{}, fmt.Errorf("CORS_ALLOWED_ORIGINS: %w", err)
		}
	}
	for _, p := range cfg.TrustedProxies {
		if net.ParseIP(p) == nil {
			if _, _, err := net.ParseCIDR(p); err != nil {
				return Config{}, fmt.Errorf("TRUSTED_PROXIES: %q is not an IP address or CIDR range", p)
			}
		}
	}
	return cfg, nil
}

// validOrigin accepts only scheme://host[:port]. A wildcard is refused: with
// credentials allowed it would let any website call the API as the user.
func validOrigin(o string) error {
	u, err := url.Parse(o)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.User != nil {
		return fmt.Errorf("%q must look like https://app.example.com (scheme, host, optional port; no path, no *)", o)
	}
	return nil
}

// splitList splits a comma-separated setting, dropping blanks.
func splitList(v string) []string {
	var out []string
	for _, part := range strings.Split(v, ",") {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// TestDatabaseURL returns the database that integration tests may wipe, or ""
// to skip them. It is separate from DATABASE_URL so tests never touch dev data.
func TestDatabaseURL() string {
	// Tests run inside their package folder, so look for .env in parent folders too.
	if dir, err := os.Getwd(); err == nil {
		for {
			if err := godotenv.Load(filepath.Join(dir, ".env")); err == nil || filepath.Dir(dir) == dir {
				break
			}
			dir = filepath.Dir(dir)
		}
	}
	return os.Getenv("TEST_DATABASE_URL")
}

// loadDotEnv loads .env when present; a missing file is normal (production).
// An unreadable one is returned as a warning for main to log.
func loadDotEnv() []string {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return []string{"could not read .env: " + err.Error()}
	}
	return nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
