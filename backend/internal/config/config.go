// Package config loads the API runtime configuration from environment variables.
package config

import (
	"errors"
	"strconv"
)

const defaultHTTPAddr = ":8080"

var (
	// ErrMissingDatabaseURL is returned when DATABASE_URL is not set.
	ErrMissingDatabaseURL = errors.New("config: DATABASE_URL is required")
	// ErrInvalidCookieSecure is returned when COOKIE_SECURE is not a valid boolean.
	ErrInvalidCookieSecure = errors.New("config: COOKIE_SECURE must be a boolean")
)

// Config holds the settings the API server needs to start.
type Config struct {
	// HTTPAddr is the TCP address the HTTP server listens on (HTTP_ADDR).
	HTTPAddr string
	// DatabaseURL is the PostgreSQL connection string for the application role (DATABASE_URL).
	DatabaseURL string
	// CookieSecure sets the Secure attribute on session cookies (COOKIE_SECURE, default true).
	CookieSecure bool
}

// Load builds a Config from the variables returned by getenv, applying defaults
// for optional values. Pass os.Getenv in production code.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:     getenv("HTTP_ADDR"),
		DatabaseURL:  getenv("DATABASE_URL"),
		CookieSecure: true,
	}

	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = defaultHTTPAddr
	}

	if cfg.DatabaseURL == "" {
		return Config{}, ErrMissingDatabaseURL
	}

	if raw := getenv("COOKIE_SECURE"); raw != "" {
		v, err := strconv.ParseBool(raw)
		if err != nil {
			return Config{}, ErrInvalidCookieSecure
		}
		cfg.CookieSecure = v
	}

	return cfg, nil
}
