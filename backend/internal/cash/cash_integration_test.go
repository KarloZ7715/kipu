package cash_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/cash"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// simultaneously runs second while first is uncommitted, checks that it waits,
// commits first, and returns second's error.
func simultaneously(ctx context.Context, t *testing.T, pool *pgxpool.Pool, first func(tx pgx.Tx) error, second func() error) error {
	t.Helper()

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
	if err := first(tx); err != nil {
		t.Fatalf("first operation: %v", err)
	}
	done := make(chan error, 1)
	go func() { done <- second() }()
	select {
	case err := <-done:
		t.Fatalf("second operation did not wait for the first one: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return <-done
}

// This test commits, so it leaves one test tenant in the database.
func TestSimultaneousRegisterOperations(t *testing.T) {
	url := os.Getenv("KIPU_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KIPU_TEST_DATABASE_URL is not set; skipping database integration test")
	}
	ctx := t.Context()
	pool, err := database.NewPool(ctx, url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	tenantID := uuid.New()
	var userID uuid.UUID
	var first store.CashRegister
	if err := database.WithTenant(ctx, pool, tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.CreateTenant(ctx, tenantID); err != nil {
			return err
		}
		user, err := q.CreateUser(ctx, store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
			TenantID: tenantID, FullName: "Owner", Role: auth.RoleOwner, PasswordHash: "not-a-real-hash",
		})
		if err != nil {
			return err
		}
		userID = user.ID
		location, err := q.CreateLocation(ctx, store.CreateLocationParams{TenantID: tenantID, Name: "Main"})
		if err != nil {
			return err
		}
		first, err = cash.CreateFirstRegister(ctx, tx, tenantID, location.ID)
		return err
	}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	if first.Code != "CAJA-1" || !first.IsActive {
		t.Fatalf("first register = %+v, want an active CAJA-1", first)
	}
	ctx = auth.WithPrincipal(ctx, auth.Principal{TenantID: tenantID, UserID: userID, Role: auth.RoleOwner})

	open := func(db database.Beginner, id uuid.UUID) error {
		_, err := cash.OpenSession(ctx, db, id, 0)
		return err
	}
	deactivate := func(db database.Beginner, id uuid.UUID, code string) error {
		_, err := cash.UpdateRegister(ctx, db, tenantID, id, cash.RegisterInput{Code: code, Name: "Closed"})
		return err
	}

	t.Run("two openings", func(t *testing.T) {
		err := simultaneously(ctx, t, pool,
			func(tx pgx.Tx) error { return open(tx, first.ID) },
			func() error { return open(pool, first.ID) })
		if !errors.Is(err, cash.ErrSessionOpen) {
			t.Fatalf("second opening error = %v, want ErrSessionOpen", err)
		}
	})

	newRegister := func(t *testing.T, code string) uuid.UUID {
		t.Helper()
		r, err := cash.CreateRegister(ctx, pool, tenantID, nil, code, "Test")
		if err != nil {
			t.Fatalf("CreateRegister() error = %v", err)
		}
		return r.ID
	}

	t.Run("deactivation during an opening", func(t *testing.T) {
		id := newRegister(t, "CAJA-2")
		err := simultaneously(ctx, t, pool,
			func(tx pgx.Tx) error { return open(tx, id) },
			func() error { return deactivate(pool, id, "CAJA-2") })
		if !errors.Is(err, cash.ErrSessionOpen) {
			t.Fatalf("deactivation error = %v, want ErrSessionOpen", err)
		}
	})

	t.Run("opening during a deactivation", func(t *testing.T) {
		id := newRegister(t, "CAJA-3")
		err := simultaneously(ctx, t, pool,
			func(tx pgx.Tx) error { return deactivate(tx, id, "CAJA-3") },
			func() error { return open(pool, id) })
		if !errors.Is(err, cash.ErrRegisterInactive) {
			t.Fatalf("opening error = %v, want ErrRegisterInactive", err)
		}
	})
}
