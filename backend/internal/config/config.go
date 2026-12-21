// Package config loads the API runtime configuration from environment variables.
package config

import "errors"

const defaultHTTPAddr = ":8080"

// ErrMissingDatabaseURL is returned when DATABASE_URL is not set.
var ErrMissingDatabaseURL = errors.New("config: DATABASE_URL is required")

// Config holds the settings the API server needs to start.
type Config struct {
	// HTTPAddr is the TCP address the HTTP server listens on (HTTP_ADDR).
	HTTPAddr string
	// DatabaseURL is the PostgreSQL connection string for the application role (DATABASE_URL).
	DatabaseURL string
}

// Load builds a Config from the variables returned by getenv, applying defaults
// for optional values. Pass os.Getenv in production code.
func Load(getenv func(string) string) (Config, error) {
	cfg := Config{
		HTTPAddr:    getenv("HTTP_ADDR"),
		DatabaseURL: getenv("DATABASE_URL"),
	}

	if cfg.HTTPAddr == "" {
		cfg.HTTPAddr = defaultHTTPAddr
	}

	if cfg.DatabaseURL == "" {
		return Config{}, ErrMissingDatabaseURL
	}

	return cfg, nil
}
