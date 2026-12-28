package signup

import (
	"context"
	"errors"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/fiscal"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func testTx(t *testing.T) pgx.Tx {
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
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	return tx
}

func validInput() Input {
	dv := int16(8)
	return Input{
		Fiscal: fiscal.FirstProfile{
			DocumentType: "nit", DocumentNumber: "900123456", VerificationDigit: &dv,
			LegalName: " Droguería Prueba SAS ", TaxRegime: "no_responsable",
		},
		OwnerName:  " Ana Gómez ",
		OwnerEmail: "owner-" + uuid.NewString() + "@example.com",
	}
}

func TestCreateBusiness(t *testing.T) {
	tx, ctx := testTx(t), t.Context()

	business, err := CreateBusiness(ctx, tx, validInput())
	if err != nil {
		t.Fatalf("CreateBusiness() error = %v", err)
	}
	if left := time.Until(business.Setup.ExpiresAt); left <= 0 || left > auth.PasswordSetupLifetime {
		t.Errorf("access expires in %v, want at most %v", left, auth.PasswordSetupLifetime)
	}

	err = database.WithTenant(ctx, tx, business.TenantID, func(tx pgx.Tx) error {
		q := store.New(tx)

		profiles, err := q.ListFiscalProfiles(ctx, business.TenantID)
		if err != nil {
			return err
		}
		if len(profiles) != 1 {
			t.Fatalf("got %d fiscal profiles, want 1", len(profiles))
		}
		p := profiles[0]
		if p.ValidFrom != fiscal.DateOf(time.Now()) || p.PersonType != nil || p.InvoicingObligation != "unknown" ||
			p.IssuanceMode != "internal" || p.CreatedBy != nil {
			t.Errorf("profile = %+v, want an unconfirmed one from today", p)
		}
		if p.DocumentNumber != "900123456" || p.VerificationDigit == nil || *p.VerificationDigit != 8 ||
			p.LegalName != "Droguería Prueba SAS" || p.TaxRegime != "no_responsable" {
			t.Errorf("profile = %+v, want the signup data", p)
		}

		locations, err := q.ListLocations(ctx, business.TenantID)
		if err != nil {
			return err
		}
		if len(locations) != 1 || locations[0].Name != mainLocationName {
			t.Fatalf("locations = %+v, want only the main one", locations)
		}
		registers, err := q.ListCashRegisters(ctx, store.ListCashRegistersParams{TenantID: business.TenantID})
		if err != nil {
			return err
		}
		if len(registers) != 1 || registers[0].Code != "CAJA-1" || registers[0].LocationID != locations[0].ID {
			t.Errorf("registers = %+v, want CAJA-1 in the main location", registers)
		}

		owner, err := q.GetUser(ctx, store.GetUserParams{TenantID: business.TenantID, ID: business.OwnerID})
		if err != nil {
			return err
		}
		if owner.Role != auth.RoleOwner || owner.FullName != "Ana Gómez" || !owner.IsActive {
			t.Errorf("owner = %+v, want an active owner", owner)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCreateBusinessIsAllOrNothing(t *testing.T) {
	tx, ctx := testTx(t), t.Context()

	first := validInput()
	if _, err := CreateBusiness(ctx, tx, first); err != nil {
		t.Fatalf("CreateBusiness() error = %v", err)
	}

	// The email is written last, after every other row.
	again := validInput()
	again.OwnerEmail = " " + first.OwnerEmail
	tenantID := uuid.New()
	if _, err := createBusiness(ctx, tx, tenantID, again); !errors.Is(err, auth.ErrEmailTaken) {
		t.Fatalf("createBusiness() error = %v, want auth.ErrEmailTaken", err)
	}

	err := database.WithTenant(ctx, tx, tenantID, func(tx pgx.Tx) error {
		for _, table := range []string{
			"tenants WHERE id", "users WHERE tenant_id", "locations WHERE tenant_id",
			"cash_registers WHERE tenant_id", "tenant_fiscal_profiles WHERE tenant_id",
		} {
			var n int
			if err := tx.QueryRow(ctx, "SELECT count(*) FROM "+table+" = $1", tenantID).Scan(&n); err != nil {
				return err
			}
			if n != 0 {
				t.Errorf("%s has %d rows after a failed signup, want 0", table, n)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestCreateBusinessRejectsInvalidData(t *testing.T) {
	tx, ctx := testTx(t), t.Context()

	wrongDigit := int16(7)
	tests := []struct {
		name, field string
		change      func(in *Input)
	}{
		{"check digit of another NIT", "verification_digit", func(in *Input) { in.Fiscal.VerificationDigit = &wrongDigit }},
		{"NIT without check digit", "verification_digit", func(in *Input) { in.Fiscal.VerificationDigit = nil }},
		{"NIT with letters", "document_number", func(in *Input) { in.Fiscal.DocumentNumber = "90012345A" }},
		{"unknown document type", "document_type", func(in *Input) { in.Fiscal.DocumentType = "rut" }},
		{"blank legal name", "legal_name", func(in *Input) { in.Fiscal.LegalName = " " }},
		{"missing tax regime", "tax_regime", func(in *Input) { in.Fiscal.TaxRegime = "" }},
		{"blank owner name", "owner_name", func(in *Input) { in.OwnerName = " " }},
		{"email without domain", "owner_email", func(in *Input) { in.OwnerEmail = "ana" }},
		{"email that browsers reject", "owner_email", func(in *Input) { in.OwnerEmail = "josé@example.com" }},
		{"email without top-level domain", "owner_email", func(in *Input) { in.OwnerEmail = "ana@example" }},
		{"email that the login rejects", "owner_email", func(in *Input) { in.OwnerEmail = "ana..gomez@example.com" }},
		{"email with a name", "owner_email", func(in *Input) { in.OwnerEmail = "Ana <ana@example.com>" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			in := validInput()
			tt.change(&in)
			_, err := CreateBusiness(ctx, tx, in)

			var field string
			var own *ValidationError
			var fiscalErr *fiscal.ValidationError
			switch {
			case errors.As(err, &own):
				field = own.Field
			case errors.As(err, &fiscalErr):
				field = fiscalErr.Field
			}
			if field != tt.field {
				t.Errorf("CreateBusiness() error = %v, want one about %s", err, tt.field)
			}
		})
	}
}

func TestSetModule(t *testing.T) {
	tx, ctx := testTx(t), t.Context()
	business, err := CreateBusiness(ctx, tx, validInput())
	if err != nil {
		t.Fatal(err)
	}

	for _, tt := range []struct {
		enabled bool
		want    []string
	}{{true, []string{"lots"}}, {true, []string{"lots"}}, {false, nil}, {false, nil}} {
		got, err := SetModule(ctx, tx, business.TenantID, "lots", tt.enabled)
		if err != nil || !slices.Equal(got, tt.want) {
			t.Errorf("SetModule(%t) = %v, %v; want %v", tt.enabled, got, err, tt.want)
		}
	}
	if _, err := SetModule(ctx, tx, uuid.New(), "lots", true); !errors.Is(err, ErrBusinessNotFound) {
		t.Errorf("unknown business: error = %v, want ErrBusinessNotFound", err)
	}
	if _, err := SetModule(ctx, tx, business.TenantID, "other", true); !errors.Is(err, ErrUnknownModule) {
		t.Errorf("unknown module: error = %v, want ErrUnknownModule", err)
	}
}
