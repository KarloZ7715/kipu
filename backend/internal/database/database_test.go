package database

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestNewPoolRejectsInvalidURL(t *testing.T) {
	pool, err := NewPool(context.Background(), "not a valid url://")
	if !errors.Is(err, ErrInvalidDatabaseURL) {
		if pool != nil {
			pool.Close()
		}
		t.Fatalf("NewPool() error = %v, want %v", err, ErrInvalidDatabaseURL)
	}
	if pool != nil {
		t.Fatalf("NewPool() pool = %v, want nil", pool)
	}
}

func TestNewPoolParseErrorDoesNotLeakPassword(t *testing.T) {
	const password = "sup3r-secret-pw"

	tests := []struct {
		name        string
		databaseURL string
	}{
		{
			name:        "URL with an invalid percent-encoded password",
			databaseURL: "postgres://kipu_app:" + password + "%zz@localhost:5432/kipu",
		},
		{
			// pgx's best-effort redaction misses spaces around "=".
			name:        "keyword/value string with spaces around the password",
			databaseURL: "host=localhost user=kipu_app password = " + password + " sslmode=bogus",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool, err := NewPool(context.Background(), tt.databaseURL)
			if err == nil {
				pool.Close()
				t.Fatal("NewPool() error = nil, want parse error")
			}

			for e := err; e != nil; e = errors.Unwrap(e) {
				if strings.Contains(e.Error(), password) {
					t.Fatalf("NewPool() error chain leaks the password: %v", e)
				}
			}
		})
	}
}
