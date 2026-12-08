// Package config reads every setting from the environment; it is the only
// package that calls os.Getenv.
package config

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/joho/godotenv"
)

const (
	defaultPort     = "8080"
	defaultLogLevel = "info"
	minSecretLength = 32
)

type Config struct {
	Port        string
	DatabaseURL string
	JWTSecret   string
	LogLevel    string
}

// Load reads settings from the environment, after loading .env if it exists
// (development). Real environment variables win over .env. It returns a clear
// error for a missing or weak setting.
func Load() (Config, error) {
	loadDotEnv()

	cfg := Config{
		Port:        getenv("PORT", defaultPort),
		DatabaseURL: os.Getenv("DATABASE_URL"),
		JWTSecret:   os.Getenv("JWT_SECRET"),
		LogLevel:    strings.ToLower(getenv("LOG_LEVEL", defaultLogLevel)),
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
	return cfg, nil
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
func loadDotEnv() {
	if err := godotenv.Load(); err != nil && !errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintln(os.Stderr, "warning: could not read .env:", err)
	}
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
