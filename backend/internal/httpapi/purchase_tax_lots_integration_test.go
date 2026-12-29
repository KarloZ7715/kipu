package httpapi

import (
	"maps"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/catalog"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// purchaseEnv is a tenant that was no_responsable until 2026-12-01 and is
// responsable_iva since then.
type purchaseEnv struct {
	*catalogTestEnv
	owner    *http.Cookie
	supplier uuid.UUID
}

const (
	beforeIVA = "2026-11-20"
	underIVA  = "2026-12-20"
)

func setupPurchaseEnv(t *testing.T) *purchaseEnv {
	t.Helper()
	env, cookies, _ := setupCatalogTest(t)
	seedDefaultLocation(t, env.tx, env.tenantA)
	e := &purchaseEnv{catalogTestEnv: env, owner: cookies[auth.RoleOwner]}
	var supplier SupplierBody
	e.cash(t, http.MethodPost, "/suppliers", map[string]any{"name": "Mayorista"}, e.owner, http.StatusCreated, &supplier)
	e.supplier = supplier.ID
	e.addProfile(t, time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), "responsable_iva")
	return e
}

func (e *purchaseEnv) addProfile(t *testing.T, from time.Time, regime string) {
	t.Helper()
	if err := database.WithTenant(e.ctx, e.tx, e.tenantA, func(tx pgx.Tx) error {
		_, err := store.New(tx).CreateFiscalProfile(e.ctx, store.CreateFiscalProfileParams{
			TenantID: e.tenantA, ValidFrom: pgtype.Date{Time: from, Valid: true},
			DocumentType: "nit", DocumentNumber: "890903938", LegalName: "Tienda",
			TaxRegime: regime, RutResponsibilities: []string{},
			InvoicingObligation: "unknown", IssuanceMode: "internal",
		})
		return err
	}); err != nil {
		t.Fatalf("add fiscal profile: %v", err)
	}
}

// product creates a product sold by the unit and returns its presentation.
func (e *purchaseEnv) product(t *testing.T, name string, requiresLot bool) (product, presentation uuid.UUID) {
	t.Helper()
	p, err := catalog.CreateProduct(e.ctx, e.tx, e.tenantA, catalog.ProductInput{
		Name: name, BaseUnit: "unit", IsActive: true,
	}, []catalog.PresentationInput{
		{Name: "Unidad", ConversionFactor: "1", SalePriceCents: 100, PriceIncludesTax: true, TaxType: "excluido", TaxRate: "0", IsActive: true},
	})
	if err != nil {
		t.Fatalf("seed product: %v", err)
	}
	if requiresLot {
		if err := database.WithTenant(e.ctx, e.tx, e.tenantA, func(tx pgx.Tx) error {
			_, err := tx.Exec(e.ctx, "UPDATE products SET requires_lot = true WHERE tenant_id = $1 AND id = $2", e.tenantA, p.ID)
			return err
		}); err != nil {
			t.Fatalf("track lots: %v", err)
		}
	}
	return p.ID, p.Presentations[0].ID
}

func (e *purchaseEnv) purchaseBody(on string, items ...map[string]any) map[string]any {
	return map[string]any{"supplier_id": e.supplier, "purchased_on": on, "items": items}
}

func (e *purchaseEnv) receive(t *testing.T, body map[string]any) PurchaseDetailBody {
	t.Helper()
	var detail PurchaseDetailBody
	e.cash(t, http.MethodPost, "/purchases", body, e.owner, http.StatusCreated, &detail)
	return detail
}

// reject posts a purchase that must fail at location, and returns that error.
func (e *purchaseEnv) reject(t *testing.T, body map[string]any, status int, location string) huma.ErrorDetail {
	t.Helper()
	var problem huma.ErrorModel
	raw := e.cash(t, http.MethodPost, "/purchases", body, e.owner, status, &problem)
	for _, d := range problem.Errors {
		if d.Location == location {
			return *d
		}
	}
	t.Fatalf("no error at %s: %s", location, raw)
	return huma.ErrorDetail{}
}

func (e *purchaseEnv) count(t *testing.T, table string) (n int) {
	t.Helper()
	if err := database.WithTenant(e.ctx, e.tx, e.tenantA, func(tx pgx.Tx) error {
		return tx.QueryRow(e.ctx, "SELECT count(*) FROM "+pgx.Identifier{table}.Sanitize()).Scan(&n)
	}); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}

func line(presentation uuid.UUID, cents int64, fields ...any) map[string]any {
	m := map[string]any{"presentation_id": presentation, "quantity": "1", "unit_cost_cents": cents}
	for i := 1; i < len(fields); i += 2 {
		m[fields[i-1].(string)] = fields[i]
	}
	return m
}

func requireTotals(t *testing.T, d PurchaseDetailBody) {
	t.Helper()
	var base, tax int64
	for _, it := range d.Items {
		base += it.TaxBaseCents
		tax += it.TaxAmountCents
		if it.LineTotalCents != it.TaxBaseCents+it.TaxAmountCents {
			t.Errorf("line %d total = %d, want base + tax", it.LineNumber, it.LineTotalCents)
		}
	}
	if d.SubtotalCents != base || d.TaxTotalCents != tax || d.TotalCents != base+tax {
		t.Errorf("header = (%d, %d, %d), want (%d, %d, %d)", d.SubtotalCents, d.TaxTotalCents, d.TotalCents, base, tax, base+tax)
	}
}

func TestPurchaseTaxAndInventoryCost(t *testing.T) {
	e := setupPurchaseEnv(t)

	// $10,000 before 19% IVA, whichever way the invoice quotes it.
	tests := []struct {
		name           string
		on             string
		cents          int64
		fields         []any
		base, tax      int64
		cost           string
		wantDeductible bool
	}{
		{"responsable deducts IVA", underIVA, 1_000_000, []any{"tax_type", "iva_19"}, 1_000_000, 190_000, "10000.000000", true},
		{"no_responsable pays IVA as cost", beforeIVA, 1_000_000, []any{"tax_type", "iva_19", "tax_deductible", true}, 1_000_000, 190_000, "11900.000000", false},
		{"responsable without deduction", underIVA, 1_000_000, []any{"tax_type", "iva_19", "tax_deductible", false}, 1_000_000, 190_000, "11900.000000", false},
		{"cost includes tax", underIVA, 1_190_000, []any{"tax_type", "iva_19", "tax_rate", "19.00", "cost_includes_tax", true}, 1_000_000, 190_000, "10000.000000", true},
		{"inc is always cost", underIVA, 1_000_000, []any{"tax_type", "inc", "tax_rate", "8"}, 1_000_000, 80_000, "10800.000000", false},
		{"iva 5 rounds half up", underIVA, 1_000_010, []any{"tax_type", "iva_5"}, 1_000_010, 50_001, "10000.100000", true},
		{"exento", underIVA, 1_000_000, []any{"tax_type", "exento"}, 1_000_000, 0, "10000.000000", false},
		{"excluido by default", underIVA, 1_000_000, nil, 1_000_000, 0, "10000.000000", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			product, presentation := e.product(t, tt.name, false)
			d := e.receive(t, e.purchaseBody(tt.on, line(presentation, tt.cents, tt.fields...)))
			requireTotals(t, d)
			it := d.Items[0]
			if it.TaxBaseCents != tt.base || it.TaxAmountCents != tt.tax || it.BaseUnitCost != tt.cost || it.TaxDeductible != tt.wantDeductible {
				t.Errorf("line = base %d, tax %d, cost %s, deductible %t", it.TaxBaseCents, it.TaxAmountCents, it.BaseUnitCost, it.TaxDeductible)
			}
			var avg string
			if err := database.WithTenant(e.ctx, e.tx, e.tenantA, func(tx pgx.Tx) error {
				return tx.QueryRow(e.ctx, "SELECT avg_cost::text FROM stock_balances WHERE product_id = $1", product).Scan(&avg)
			}); err != nil {
				t.Fatal(err)
			}
			if avg != tt.cost {
				t.Errorf("avg_cost = %s, want %s", avg, tt.cost)
			}
		})
	}

	_, presentation := e.product(t, "several lines", false)
	requireTotals(t, e.receive(t, e.purchaseBody(underIVA,
		line(presentation, 333, "tax_type", "iva_19", "cost_includes_tax", true),
		line(presentation, 333, "tax_type", "iva_5", "quantity", "0.333"),
		line(presentation, 1_000, "tax_type", "inc", "tax_rate", "4.5"),
	)))
}

func TestPurchaseCostSurvivesFiscalProfileChange(t *testing.T) {
	e := setupPurchaseEnv(t)
	_, presentation := e.product(t, "Jabón", false)
	before := e.receive(t, e.purchaseBody(underIVA, line(presentation, 1_000_000, "tax_type", "iva_19")))

	e.addProfile(t, time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC), "no_responsable")

	var after PurchaseDetailBody
	e.cash(t, http.MethodGet, "/purchases/"+before.ID.String(), nil, e.owner, http.StatusOK, &after)
	if after.FiscalProfileID != before.FiscalProfileID || after.Items[0].BaseUnitCost != "10000.000000" || !after.Items[0].TaxDeductible {
		t.Fatalf("purchase changed with the profile: %+v", after)
	}
	later := e.receive(t, e.purchaseBody(underIVA, line(presentation, 1_000_000, "tax_type", "iva_19")))
	if later.FiscalProfileID == before.FiscalProfileID || later.Items[0].BaseUnitCost != "11900.000000" {
		t.Fatalf("new purchase ignored the new profile: %+v", later)
	}
}

func TestPurchaseLineValidation(t *testing.T) {
	e := setupPurchaseEnv(t)
	_, plain := e.product(t, "Jabón", false)
	_, tracked := e.product(t, "Dolex", true)
	next := e.businessDay(t, 30)

	tests := []struct {
		name  string
		line  map[string]any
		field string
	}{
		{"lot missing", line(tracked, 100, "expires_on", next), "lot_code"},
		{"blank lot", line(tracked, 100, "lot_code", " ", "expires_on", next), "lot_code"},
		{"invalid lot", line(tracked, 100, "lot_code", "#1", "expires_on", next), "lot_code"},
		{"expiry missing", line(tracked, 100, "lot_code", "A"), "expires_on"},
		{"impossible expiry", line(tracked, 100, "lot_code", "A", "expires_on", "2027-02-30"), "expires_on"},
		{"expiry out of range", line(tracked, 100, "lot_code", "A", "expires_on", "2101-01-01"), "expires_on"},
		{"expired", line(tracked, 100, "lot_code", "A", "expires_on", e.businessDay(t, -1)), "expires_on"},
		{"lot not tracked", line(plain, 100, "lot_code", "A"), "lot_code"},
		{"expiry not tracked", line(plain, 100, "expires_on", next), "expires_on"},
		{"excluido deductible", line(plain, 100, "tax_deductible", true), "tax_deductible"},
		{"inc deductible", line(plain, 100, "tax_type", "inc", "tax_rate", "8", "tax_deductible", true), "tax_deductible"},
		{"inc without rate", line(plain, 100, "tax_type", "inc"), "tax_rate"},
		{"inc at zero", line(plain, 100, "tax_type", "inc", "tax_rate", "0"), "tax_rate"},
		{"wrong fixed rate", line(plain, 100, "tax_type", "iva_19", "tax_rate", "5"), "tax_rate"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			message := e.reject(t, e.purchaseBody(underIVA, tt.line), http.StatusUnprocessableEntity, "body.items[0]."+tt.field).Message
			if tt.name == "expired" && !strings.Contains(message, "expired") {
				t.Errorf("message = %q", message)
			}
		})
	}
	if n := e.count(t, "purchases") + e.count(t, "inventory_batches"); n != 0 {
		t.Fatalf("rejected purchases left %d rows", n)
	}

	// A lot is valid through its expiry date.
	today := e.businessDay(t, 0)
	d := e.receive(t, e.purchaseBody(underIVA, line(tracked, 100, "lot_code", " ab  1 ", "expires_on", today)))
	it := d.Items[0]
	if it.BatchID == nil || it.LotCode == nil || *it.LotCode != "AB 1" || it.ExpiresOn == nil || *it.ExpiresOn != today {
		t.Fatalf("lot = %+v", it)
	}
}

// requireExpiryConflict checks the message and the structured value of a lot
// that is registered with another expiry date.
func requireExpiryConflict(t *testing.T, d huma.ErrorDetail, lotCode, registered string) {
	t.Helper()
	if want := "lot " + lotCode + " is already registered with expiry date " + registered; d.Message != want {
		t.Errorf("message = %q, want %q", d.Message, want)
	}
	want := map[string]any{"lot_code": lotCode, "expires_on": registered}
	if got, ok := d.Value.(map[string]any); !ok || !maps.Equal(got, want) {
		t.Errorf("value = %v, want %v", d.Value, want)
	}
}

func TestPurchaseLotExpiryConflictAndRetries(t *testing.T) {
	e := setupPurchaseEnv(t)
	_, tracked := e.product(t, "Dolex", true)
	_, other := e.product(t, "Advil", true)
	first, second := e.businessDay(t, 30), e.businessDay(t, 60)
	lot := func(code, day string) map[string]any { return line(tracked, 100, "lot_code", code, "expires_on", day) }

	id := uuid.New()
	body := e.purchaseBody(underIVA, lot("L1", first))
	body["id"], body["supplier_invoice_number"] = id, "FV-1"
	posted := e.receive(t, body)

	// The same lot and date is reused.
	again := e.receive(t, e.purchaseBody(underIVA, lot("l1", first)))
	if *again.Items[0].BatchID != *posted.Items[0].BatchID {
		t.Fatal("lot was not reused")
	}
	purchases := e.count(t, "purchases")

	conflict := e.reject(t, e.purchaseBody(underIVA, lot("l1", second)), http.StatusConflict, "body.items[0].expires_on")
	requireExpiryConflict(t, conflict, "L1", first)
	// Within one request, the first line registers the date.
	conflict = e.reject(t, e.purchaseBody(underIVA,
		line(other, 100, "lot_code", "Z", "expires_on", first), lot("L2", first), lot("l2", second),
	), http.StatusConflict, "body.items[2].expires_on")
	requireExpiryConflict(t, conflict, "L2", first)

	// Neither a retried ID nor a repeated invoice leaves a lot behind.
	body = e.purchaseBody(underIVA, lot("NEW-1", first))
	body["id"] = id
	e.reject(t, body, http.StatusConflict, "body.id")
	body = e.purchaseBody(underIVA, lot("NEW-2", first))
	body["supplier_invoice_number"] = "fv-1"
	e.reject(t, body, http.StatusConflict, "body.supplier_invoice_number")

	got := []int{e.count(t, "purchases"), e.count(t, "inventory_batches"), e.count(t, "inventory_movements")}
	if want := []int{purchases, 1, 2}; !slices.Equal(got, want) {
		t.Fatalf("purchases, lots, movements = %v, want %v", got, want)
	}
}
