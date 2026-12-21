package database

import (
	"context"
	"testing"
)

func TestNewPoolRejectsInvalidURL(t *testing.T) {
	pool, err := NewPool(context.Background(), "not a valid url://")
	if err == nil {
		pool.Close()
		t.Fatal("NewPool() error = nil, want parse error")
	}
	if pool != nil {
		t.Fatalf("NewPool() pool = %v, want nil", pool)
	}
}
