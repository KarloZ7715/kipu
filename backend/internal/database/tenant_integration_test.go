package database_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// These tests need a migrated database. KIPU_TEST_DATABASE_URL must connect
// as the application role (kipu_app); MIGRATOR_DATABASE_URL, when set, is used
// to check that the migration owner is rejected.

func requireEnv(t *testing.T, name string) string {
	t.Helper()

	value := os.Getenv(name)
	if value == "" {
		t.Skipf("%s is not set; skipping database integration test", name)
	}
	return value
}

// singleConnPool returns a pool with one connection, so consecutive calls are
// guaranteed to reuse the same session.
func singleConnPool(t *testing.T, databaseURL string) *pgxpool.Pool {
	t.Helper()

	cfg, err := pgxpool.ParseConfig(databaseURL)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	cfg.MaxConns = 1

	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool
}

func currentTenantSetting(ctx context.Context, t *testing.T, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
},
) string {
	t.Helper()

	var value *string
	if err := q.QueryRow(ctx, "SELECT current_setting('app.current_tenant_id', true)").Scan(&value); err != nil {
		t.Fatalf("read tenant setting: %v", err)
	}
	if value == nil {
		return ""
	}
	return *value
}

func TestWithTenantRejectsNilTenant(t *testing.T) {
	pool := singleConnPool(t, requireEnv(t, "KIPU_TEST_DATABASE_URL"))

	called := false
	err := database.WithTenant(t.Context(), pool, uuid.Nil, func(pgx.Tx) error {
		called = true
		return nil
	})
	if !errors.Is(err, database.ErrNoTenant) {
		t.Fatalf("WithTenant() error = %v, want %v", err, database.ErrNoTenant)
	}
	if called {
		t.Fatal("WithTenant() ran fn without a tenant")
	}
}

func TestWithTenantScopesTransactionAndDoesNotLeakToPool(t *testing.T) {
	pool := singleConnPool(t, requireEnv(t, "KIPU_TEST_DATABASE_URL"))
	ctx := t.Context()
	tenantID := uuid.New()

	err := database.WithTenant(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if got := currentTenantSetting(ctx, t, tx); got != tenantID.String() {
			t.Errorf("tenant inside WithTenant = %q, want %q", got, tenantID)
		}
		return nil
	})
	if err != nil {
		t.Fatalf("WithTenant() error = %v", err)
	}

	if got := currentTenantSetting(ctx, t, pool); got != "" {
		t.Fatalf("tenant after WithTenant on the same connection = %q, want empty", got)
	}
}

func TestWithTenantRollsBackWhenFnFails(t *testing.T) {
	pool := singleConnPool(t, requireEnv(t, "KIPU_TEST_DATABASE_URL"))
	ctx := t.Context()
	tenantID := uuid.New()
	errBoom := errors.New("boom")

	err := database.WithTenant(ctx, pool, tenantID, func(tx pgx.Tx) error {
		if _, err := store.New(tx).CreateTenant(ctx, store.CreateTenantParams{
			ID:        tenantID,
			Nit:       "900123456",
			LegalName: "Rolled Back SAS",
			TaxRegime: "no_responsable",
		}); err != nil {
			t.Fatalf("create tenant: %v", err)
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("WithTenant() error = %v, want %v", err, errBoom)
	}

	err = database.WithTenant(ctx, pool, tenantID, func(tx pgx.Tx) error {
		_, err := store.New(tx).GetTenant(ctx, tenantID)
		return err
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("GetTenant() after rollback error = %v, want pgx.ErrNoRows", err)
	}
}

func TestRequireRLSRole(t *testing.T) {
	tests := []struct {
		name   string
		envVar string
		want   error
	}{
		{name: "application role is accepted", envVar: "KIPU_TEST_DATABASE_URL", want: nil},
		{name: "migration owner is rejected", envVar: "MIGRATOR_DATABASE_URL", want: database.ErrRoleBypassesRLS},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			pool := singleConnPool(t, requireEnv(t, tt.envVar))

			if err := database.RequireRLSRole(t.Context(), pool); !errors.Is(err, tt.want) {
				t.Fatalf("RequireRLSRole() error = %v, want %v", err, tt.want)
			}
		})
	}
}
