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

	t.Run("two withdrawals", func(t *testing.T) {
		register, err := cash.OpenSession(ctx, pool, newRegister(t, "CAJA-6"), 0)
		if err != nil {
			t.Fatal(err)
		}
		repeated := uuid.New()
		withdraw := func(ctx context.Context, db database.Beginner, id uuid.UUID) error {
			_, err := cash.Withdraw(ctx, db, *register.SessionID, cash.Withdrawal{ID: id, AmountCents: 1, Reason: "Bank"})
			return err
		}
		err = simultaneously(ctx, t, pool,
			func(tx pgx.Tx) error {
				if err := withdraw(ctx, tx, repeated); err != nil {
					return err
				}
				// A different one does not wait for the first to commit.
				ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
				defer cancel()
				return withdraw(ctx, pool, uuid.New())
			},
			func() error { return withdraw(ctx, pool, repeated) })
		if !errors.Is(err, cash.ErrDuplicateMovement) {
			t.Fatalf("repeated withdrawal error = %v, want ErrDuplicateMovement", err)
		}
	})

	t.Run("withdrawal during a closing", func(t *testing.T) {
		register, err := cash.OpenSession(ctx, pool, newRegister(t, "CAJA-4"), 0)
		if err != nil {
			t.Fatal(err)
		}
		session := *register.SessionID
		err = simultaneously(ctx, t, pool,
			func(tx pgx.Tx) error {
				return database.WithTenant(ctx, tx, tenantID, func(tx pgx.Tx) error {
					if _, err := store.New(tx).LockCashSession(ctx, store.LockCashSessionParams{TenantID: tenantID, ID: session}); err != nil {
						return err
					}
					_, err := tx.Exec(ctx, `UPDATE cash_register_sessions SET expected_cash_cents = 0, counted_cash_cents = 0,
						discrepancy_cents = 0, closed_by = opened_by, closed_at = now() WHERE tenant_id = $1 AND id = $2`, tenantID, session)
					return err
				})
			},
			func() error {
				_, err := cash.Withdraw(ctx, pool, session, cash.Withdrawal{ID: uuid.New(), AmountCents: 1, Reason: "Late"})
				return err
			})
		if !errors.Is(err, cash.ErrSessionClosed) {
			t.Fatalf("withdrawal error = %v, want ErrSessionClosed", err)
		}
	})

	t.Run("supervisor demoted while a withdrawal waits", func(t *testing.T) {
		const pin = "482159"
		register, err := cash.OpenSession(ctx, pool, newRegister(t, "CAJA-5"), 0)
		if err != nil {
			t.Fatal(err)
		}
		session := *register.SessionID
		if err := database.WithTenant(ctx, pool, tenantID, func(tx pgx.Tx) error {
			return auth.AssignPIN(ctx, tx, tenantID, userID, auth.RoleOwner, pin)
		}); err != nil {
			t.Fatal(err)
		}
		asCashier := auth.WithPrincipal(ctx, auth.Principal{TenantID: tenantID, UserID: userID, Role: auth.RoleCashier})
		in := cash.Withdrawal{ID: uuid.New(), AmountCents: 1, Reason: "Bank", Approval: &cash.SupervisorPIN{UserID: userID, PIN: pin}}

		// The PIN is accepted, and the withdrawal then waits for the session.
		err = simultaneously(ctx, t, pool,
			func(tx pgx.Tx) error {
				return database.WithTenant(ctx, tx, tenantID, func(tx pgx.Tx) error {
					_, err := store.New(tx).LockCashSession(ctx, store.LockCashSessionParams{TenantID: tenantID, ID: session})
					return err
				})
			},
			func() error {
				done := make(chan error, 1)
				go func() {
					_, err := cash.Withdraw(asCashier, pool, session, in)
					done <- err
				}()
				time.Sleep(200 * time.Millisecond)
				if err := database.WithTenant(ctx, pool, tenantID, func(tx pgx.Tx) error {
					_, err := tx.Exec(ctx, "UPDATE users SET role = 'warehouse' WHERE tenant_id = $1 AND id = $2", tenantID, userID)
					return err
				}); err != nil {
					return err
				}
				return <-done
			})
		if !errors.Is(err, auth.ErrInvalidPIN) {
			t.Fatalf("withdrawal error = %v, want ErrInvalidPIN", err)
		}
	})
}
