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

// createTenant adds a tenant with one profile per start date, named after it.
func createTenant(ctx context.Context, t *testing.T, tx pgx.Tx, starts ...string) uuid.UUID {
	t.Helper()
	id := uuid.New()
	err := database.WithTenant(ctx, tx, id, func(tx pgx.Tx) error {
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
