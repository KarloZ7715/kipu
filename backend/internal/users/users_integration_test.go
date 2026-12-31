package users_test

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/signup"
	"github.com/KarloZ7715/kipu/backend/internal/users"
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
	case <-time.After(500 * time.Millisecond):
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return <-done
}

func email() *string {
	e := "user-" + uuid.NewString() + "@example.com"
	return &e
}

// This test commits, so it leaves one test tenant in the database.
func TestSimultaneousUserChanges(t *testing.T) {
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

	dv := int16(8)
	ownerEmail := *email()
	business, err := signup.CreateBusiness(ctx, pool, signup.Input{
		Fiscal: fiscal.FirstProfile{
			DocumentType: "nit", DocumentNumber: "900123456", VerificationDigit: &dv,
			LegalName: "Users Test", TaxRegime: "no_responsable",
		},
		OwnerName: "First", OwnerEmail: ownerEmail,
	})
	if err != nil {
		t.Fatalf("CreateBusiness() error = %v", err)
	}
	setPassword := func(t *testing.T, email string, setup auth.PasswordSetup) {
		t.Helper()
		if err := auth.CompletePasswordSetup(ctx, pool, auth.NewPasswordGate(0, 0, nil), email, setup.Token, "a-long-new-password"); err != nil {
			t.Fatalf("CompletePasswordSetup() error = %v", err)
		}
	}
	setPassword(t, ownerEmail, business.Setup)
	ctx = auth.WithPrincipal(ctx, auth.Principal{TenantID: business.TenantID, UserID: business.OwnerID, Role: auth.RoleOwner})

	t.Run("a deactivated admin undoes it", func(t *testing.T) {
		admin, err := users.Create(ctx, pool, users.Input{FullName: "Admin", Role: auth.RoleAdmin, Email: email()})
		if err != nil {
			t.Fatal(err)
		}
		// The request was authenticated while the admin was still active.
		asAdmin := auth.WithPrincipal(ctx, auth.Principal{TenantID: business.TenantID, UserID: admin.User.ID, Role: auth.RoleAdmin})
		active := true
		err = simultaneously(ctx, t, pool,
			func(tx pgx.Tx) error {
				_, err := users.Update(ctx, tx, admin.User.ID, users.Change{IsActive: new(bool)})
				return err
			},
			func() error {
				_, err := users.Update(asAdmin, pool, admin.User.ID, users.Change{IsActive: &active})
				return err
			})
		if !errors.Is(err, users.ErrNotAllowed) {
			t.Fatalf("admin reactivating themselves error = %v, want ErrNotAllowed", err)
		}
	})

	t.Run("a demoted owner adds another one", func(t *testing.T) {
		second, err := users.Create(ctx, pool, users.Input{FullName: "Demoted", Role: auth.RoleOwner, Email: email()})
		if err != nil {
			t.Fatal(err)
		}
		asSecond := auth.WithPrincipal(ctx, auth.Principal{TenantID: business.TenantID, UserID: second.User.ID, Role: auth.RoleOwner})
		admin := auth.RoleAdmin
		err = simultaneously(ctx, t, pool,
			func(tx pgx.Tx) error {
				_, err := users.Update(ctx, tx, second.User.ID, users.Change{Role: &admin})
				return err
			},
			func() error {
				_, err := users.Create(asSecond, pool, users.Input{FullName: "Third", Role: auth.RoleOwner, Email: email()})
				return err
			})
		if !errors.Is(err, users.ErrOwnerOnly) {
			t.Fatalf("creation by a demoted owner error = %v, want ErrOwnerOnly", err)
		}
		if _, err := users.Update(ctx, pool, second.User.ID, users.Change{IsActive: new(bool)}); err != nil {
			t.Fatal(err)
		}
	})

	t.Run("two users for the last place", func(t *testing.T) {
		if err := database.WithTenant(ctx, pool, business.TenantID, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, "UPDATE tenants SET admin_user_limit = 2 WHERE id = $1", business.TenantID)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		create := func(db database.Beginner) error {
			_, err := users.Create(ctx, db, users.Input{FullName: "Second", Role: auth.RoleOwner, Email: email()})
			return err
		}
		err := simultaneously(ctx, t, pool, func(tx pgx.Tx) error { return create(tx) }, func() error { return create(pool) })
		if !errors.Is(err, users.ErrAdminLimit) {
			t.Fatalf("second creation error = %v, want ErrAdminLimit", err)
		}
	})

	t.Run("both owners leave", func(t *testing.T) {
		team, err := users.List(ctx, pool, business.TenantID)
		if err != nil {
			t.Fatal(err)
		}
		owners := slices.DeleteFunc(team.Users, func(u users.User) bool { return u.Role != auth.RoleOwner })
		if len(owners) != 2 || owners[0].ID == owners[1].ID {
			t.Fatalf("got %d owners, want 2", len(owners))
		}
		if owners[0].ID == business.OwnerID {
			// The one who leaves first cannot make the second change.
			slices.Reverse(owners)
		}
		renewed, err := users.RenewAccess(ctx, pool, owners[0].ID)
		if err != nil {
			t.Fatal(err)
		}
		setPassword(t, *owners[0].Email, *renewed.Access)
		leave := func(db database.Beginner, u users.User) error {
			_, err := users.Update(ctx, db, u.ID, users.Change{IsActive: new(bool)})
			return err
		}
		err = simultaneously(ctx, t, pool,
			func(tx pgx.Tx) error { return leave(tx, owners[0]) },
			func() error { return leave(pool, owners[1]) })
		if !errors.Is(err, users.ErrLastOwner) {
			t.Fatalf("second owner leaving error = %v, want ErrLastOwner", err)
		}
	})
}
