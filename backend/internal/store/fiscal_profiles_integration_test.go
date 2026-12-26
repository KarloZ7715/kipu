package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

func date(s string) pgtype.Date {
	d, err := time.Parse(time.DateOnly, s)
	if err != nil {
		panic(err)
	}
	return pgtype.Date{Time: d, Valid: true}
}

// fiscalProfileParams returns an unconfirmed profile, as signup creates it.
func fiscalProfileParams(tenantID uuid.UUID, validFrom string) store.CreateFiscalProfileParams {
	return store.CreateFiscalProfileParams{
		TenantID:            tenantID,
		ValidFrom:           date(validFrom),
		DocumentType:        "nit",
		DocumentNumber:      "900123456",
		LegalName:           "Test Store SAS",
		TaxRegime:           "responsable_iva",
		RutResponsibilities: []string{},
		InvoicingObligation: "unknown",
		IssuanceMode:        "internal",
	}
}

func TestFiscalProfilesAreAppendOnly(t *testing.T) {
	pool := appPool(t)

	for _, sql := range []string{
		"UPDATE tenant_fiscal_profiles SET tax_regime = 'no_responsable' WHERE tenant_id = $1",
		"DELETE FROM tenant_fiscal_profiles WHERE tenant_id = $1",
	} {
		t.Run(sql, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedUser(ctx, t, tx, "fiscal-"+uuid.NewString()+"@example.com")

				_, err := tx.Exec(ctx, sql, owner.tenantID)
				requirePgError(t, err, pgInsufficientAccess)
			})
		})
	}
}

func TestFiscalProfileValidFromIsUniquePerTenant(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		// Two tenants already share 2026-01-01.
		seedUser(ctx, t, tx, "fiscal-a-"+uuid.NewString()+"@example.com")
		owner := seedUser(ctx, t, tx, "fiscal-b-"+uuid.NewString()+"@example.com")

		_, err := store.New(tx).CreateFiscalProfile(ctx, fiscalProfileParams(owner.tenantID, "2026-01-01"))
		requirePgError(t, err, pgUniqueViolation)
	})
}

func TestFiscalProfileConstraints(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name   string
		mutate func(p *store.CreateFiscalProfileParams)
		ok     bool
	}{
		{name: "confirmed company", ok: true, mutate: func(p *store.CreateFiscalProfileParams) {
			p.PersonType, p.VerificationDigit = ptr("legal"), ptr(int16(7))
			p.RutResponsibilities = []string{"O-13", "O-48"}
			p.InvoicingObligation, p.IssuanceMode = "obligated", "dian"
		}},
		{name: "natural person with cc", ok: true, mutate: func(p *store.CreateFiscalProfileParams) {
			p.PersonType, p.DocumentType, p.IsSimpleRegime = ptr("natural"), "cc", true
			p.InvoicingObligation = "not_obligated"
		}},
		{name: "external mode while unknown", ok: true, mutate: func(p *store.CreateFiscalProfileParams) { p.IssuanceMode = "external" }},
		{name: "dian mode while unknown", mutate: func(p *store.CreateFiscalProfileParams) { p.IssuanceMode = "dian" }},
		{name: "check digit without nit", mutate: func(p *store.CreateFiscalProfileParams) {
			p.DocumentType, p.VerificationDigit = "cc", ptr(int16(7))
		}},
		{name: "two-digit check digit", mutate: func(p *store.CreateFiscalProfileParams) { p.VerificationDigit = ptr(int16(10)) }},
		{name: "unknown person type", mutate: func(p *store.CreateFiscalProfileParams) { p.PersonType = ptr("other") }},
		{name: "unknown document type", mutate: func(p *store.CreateFiscalProfileParams) { p.DocumentType = "dni" }},
		{name: "blank document", mutate: func(p *store.CreateFiscalProfileParams) { p.DocumentNumber = " " }},
		{name: "blank legal name", mutate: func(p *store.CreateFiscalProfileParams) { p.LegalName = " " }},
		{name: "unknown regime", mutate: func(p *store.CreateFiscalProfileParams) { p.TaxRegime = "simple" }},
		{name: "unknown obligation", mutate: func(p *store.CreateFiscalProfileParams) { p.InvoicingObligation = "maybe" }},
		{name: "unknown mode", mutate: func(p *store.CreateFiscalProfileParams) { p.IssuanceMode = "paper" }},
		{name: "empty responsibility", mutate: func(p *store.CreateFiscalProfileParams) { p.RutResponsibilities = []string{"O-13", ""} }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedUser(ctx, t, tx, "fiscal-"+uuid.NewString()+"@example.com")
				params := fiscalProfileParams(owner.tenantID, "2027-01-01")
				params.CreatedBy = &owner.userID
				tt.mutate(&params)

				_, err := store.New(tx).CreateFiscalProfile(ctx, params)
				requireAccepted(t, err, tt.ok)
			})
		})
	}
}

func TestFiscalProfileCannotReferenceAnotherTenantsUser(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		attacker, victim := seedTwoTenants(ctx, t, tx)
		params := fiscalProfileParams(attacker.tenantID, "2027-01-01")
		params.CreatedBy = &victim.userID

		_, err := store.New(tx).CreateFiscalProfile(ctx, params)
		requirePgError(t, err, pgForeignKeyViolation)
	})
}
