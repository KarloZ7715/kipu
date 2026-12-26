package fiscal_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func date(t *testing.T, s string) pgtype.Date {
	t.Helper()
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		t.Fatal(err)
	}
	return pgtype.Date{Time: d, Valid: true}
}

func appPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	url := os.Getenv("KIPU_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KIPU_TEST_DATABASE_URL is not set; skipping database integration test")
	}
	pool, err := database.NewPool(t.Context(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// createTenant adds a tenant with one profile per start date, named after it.
func createTenant(ctx context.Context, t *testing.T, db database.Beginner, starts ...string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	err := database.WithTenant(ctx, db, id, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.CreateTenant(ctx, id); err != nil {
			return err
		}
		for _, start := range starts {
			if _, err := q.CreateFiscalProfile(ctx, store.CreateFiscalProfileParams{
				TenantID: id, ValidFrom: date(t, start), DocumentType: "nit", DocumentNumber: "900123456",
				LegalName: start, TaxRegime: "no_responsable", RutResponsibilities: []string{},
				InvoicingObligation: "unknown", IssuanceMode: "internal",
			}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	return id
}

func TestProfileOn(t *testing.T) {
	ctx := t.Context()
	pool := appPool(t)
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	// Inserted out of order, next to another tenant with a closer date.
	tenant := createTenant(ctx, t, tx, "2027-01-01", "2026-03-01", "2026-06-01")
	createTenant(ctx, t, tx, "2026-07-15")
	empty := createTenant(ctx, t, tx)

	profileOn := func(tenantID uuid.UUID, day string) (store.TenantFiscalProfile, error) {
		var p store.TenantFiscalProfile
		err := database.WithTenant(ctx, tx, tenantID, func(tx pgx.Tx) error {
			var err error
			p, err = fiscal.ProfileOn(ctx, tx, tenantID, date(t, day))
			return err
		})
		return p, err
	}

	tests := []struct{ name, day, want string }{
		{"before the first profile", "2025-01-01", "2026-03-01"},
		{"first day", "2026-03-01", "2026-03-01"},
		{"day before a change", "2026-05-31", "2026-03-01"},
		{"day of a change", "2026-06-01", "2026-06-01"},
		{"future profile does not apply yet, even when closer", "2026-12-31", "2026-06-01"},
		{"future profile applies from its date", "2027-01-01", "2027-01-01"},
		{"after the last profile", "2030-01-01", "2027-01-01"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := profileOn(tenant, tt.day)
			if err != nil {
				t.Fatalf("ProfileOn(%s) error = %v", tt.day, err)
			}
			if got.LegalName != tt.want {
				t.Errorf("ProfileOn(%s) = profile from %s, want %s", tt.day, got.LegalName, tt.want)
			}
		})
	}

	t.Run("no profile", func(t *testing.T) {
		if _, err := profileOn(empty, "2026-06-01"); !errors.Is(err, fiscal.ErrNoProfile) {
			t.Errorf("error = %v, want ErrNoProfile", err)
		}
	})
}

// A change that starts while another one is still uncommitted must wait for it
// and then see its person type. This test commits, so it leaves one test
// tenant in the database.
func TestSimultaneousChangesConfirmOnePersonType(t *testing.T) {
	ctx := t.Context()
	pool := appPool(t)
	tenant := createTenant(ctx, t, pool, "2026-01-01")
	var userID uuid.UUID
	if err := database.WithTenant(ctx, pool, tenant, func(tx pgx.Tx) error {
		u, err := store.New(tx).CreateUser(ctx, store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
			TenantID: tenant, FullName: "Owner", Role: auth.RoleOwner, PasswordHash: "not-a-real-hash",
		})
		userID = u.ID
		return err
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}
	ctx = auth.WithPrincipal(ctx, auth.Principal{TenantID: tenant, UserID: userID, Role: auth.RoleOwner})

	change := func(validFrom, personType string) fiscal.Change {
		return fiscal.Change{
			ValidFrom: validFrom, PersonType: personType, LegalName: "Simultaneous",
			TaxRegime: "no_responsable", InvoicingObligation: "unknown", IssuanceMode: "internal",
		}
	}

	first, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = first.Rollback(context.WithoutCancel(ctx)) }()
	if _, err := fiscal.RegisterChange(ctx, first, change("2026-02-01", "natural")); err != nil {
		t.Fatalf("first change: %v", err)
	}

	second := make(chan error, 1)
	go func() {
		_, err := fiscal.RegisterChange(ctx, pool, change("2026-03-01", "legal"))
		second <- err
	}()
	select {
	case err := <-second:
		t.Fatalf("second change finished before the first one committed: %v", err)
	case <-time.After(500 * time.Millisecond):
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	var ve *fiscal.ValidationError
	if err := <-second; !errors.As(err, &ve) || ve.Field != "person_type" {
		t.Fatalf("second change error = %v, want a person_type validation error", err)
	}
}
