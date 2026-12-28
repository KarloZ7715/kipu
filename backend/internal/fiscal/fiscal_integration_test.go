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
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/purchasing"
	"github.com/KarloZ7715/kipu/backend/internal/signup"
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

// ownerOf adds an owner to tenant and returns a context authenticated as them.
func ownerOf(ctx context.Context, t *testing.T, db database.Beginner, tenant uuid.UUID) context.Context {
	t.Helper()
	var userID uuid.UUID
	if err := database.WithTenant(ctx, db, tenant, func(tx pgx.Tx) error {
		u, err := store.New(tx).CreateUser(ctx, store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
			TenantID: tenant, FullName: "Owner", Role: auth.RoleOwner, PasswordHash: "not-a-real-hash",
		})
		userID = u.ID
		return err
	}); err != nil {
		t.Fatalf("create user: %v", err)
	}
	return auth.WithPrincipal(ctx, auth.Principal{TenantID: tenant, UserID: userID, Role: auth.RoleOwner})
}

func situation(name string) fiscal.Situation {
	return fiscal.Situation{
		LegalName: name, TaxRegime: "responsable_iva",
		RUTResponsibilities: []string{"48"}, InvoicingObligation: "obligated", IssuanceMode: "internal",
	}
}

func nit(personType, number string) fiscal.Identity {
	dv, _ := fiscal.CheckDigit(number)
	return fiscal.Identity{PersonType: personType, DocumentType: "nit", DocumentNumber: number, VerificationDigit: &dv}
}

// A business created today confirms its data the same day, and purchases dated
// before it joined use the confirmed regime.
func TestConfirmingOnTheFirstDayRevisesTheFirstProfile(t *testing.T) {
	pool := appPool(t)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	today := fiscal.DateOf(time.Now())
	tenant := createTenant(t.Context(), t, tx, today.Time.Format(time.DateOnly))
	ctx := ownerOf(t.Context(), t, tx, tenant)

	before, err := fiscal.ListProfiles(ctx, tx, tenant)
	if err != nil {
		t.Fatalf("ListProfiles() error = %v", err)
	}
	after, err := fiscal.CorrectProfile(ctx, tx, before.Profiles[0].ID, "legal", situation("Confirmed SAS"))
	if err != nil {
		t.Fatalf("CorrectProfile() error = %v", err)
	}
	if len(after.Profiles) != 1 || len(after.Superseded) != 1 || after.Superseded[0].ID != before.Profiles[0].ID {
		t.Fatalf("history = %+v, want one profile and the original superseded", after)
	}
	got := after.Profiles[0]
	if got.Revision != 2 || !got.ValidFrom.Time.Equal(today.Time) || *after.CurrentID != got.ID {
		t.Errorf("profile = %+v, want revision 2 from today and current", got)
	}

	for _, day := range []pgtype.Date{today, date(t, "2020-01-01")} {
		if err := database.WithTenant(ctx, tx, tenant, func(tx pgx.Tx) error {
			p, err := fiscal.ProfileOn(ctx, tx, tenant, day)
			if err == nil && (p.ID != got.ID || p.TaxRegime != "responsable_iva") {
				t.Errorf("ProfileOn(%v) = %+v, want the confirmed revision", day.Time, p)
			}
			return err
		}); err != nil {
			t.Fatalf("ProfileOn() error = %v", err)
		}
	}
}

func TestIdentityIsLockedAfterChoosingDIAN(t *testing.T) {
	pool := appPool(t)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()
	tenant := createTenant(t.Context(), t, tx, "2026-01-01")
	ctx := ownerOf(t.Context(), t, tx, tenant)
	// The API cannot choose dian yet. It stays locked even if a later revision
	// goes back to internal.
	for revision, mode := range map[int]string{2: "dian", 3: "internal"} {
		if err := database.WithTenant(ctx, tx, tenant, func(tx pgx.Tx) error {
			_, err := tx.Exec(ctx, `INSERT INTO tenant_fiscal_profiles
				(tenant_id, valid_from, revision, document_type, document_number, legal_name, tax_regime, invoicing_obligation, issuance_mode)
				VALUES ($1, '2026-01-01', $2, 'nit', '900123456', 'X', 'responsable_iva', 'obligated', $3)`, tenant, revision, mode)
			return err
		}); err != nil {
			t.Fatalf("insert %s revision: %v", mode, err)
		}
	}

	if _, err := fiscal.CorrectIdentity(ctx, tx, nit("legal", "890903938"), "Typo"); !errors.Is(err, fiscal.ErrIdentityLocked) {
		t.Errorf("error = %v, want ErrIdentityLocked", err)
	}
}

// Writes that start while another one is uncommitted wait for it and then see
// its result. This test commits, so it leaves one test tenant in the database.
func TestSimultaneousWrites(t *testing.T) {
	pool := appPool(t)
	tenant := createTenant(t.Context(), t, pool, "2026-01-01")
	ctx := ownerOf(t.Context(), t, pool, tenant)

	simultaneously := func(t *testing.T, first, second func(db database.Beginner) error) error {
		t.Helper()
		tx, err := pool.Begin(ctx)
		if err != nil {
			t.Fatalf("begin: %v", err)
		}
		defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()
		if err := first(tx); err != nil {
			t.Fatalf("first write: %v", err)
		}
		done := make(chan error, 1)
		go func() { done <- second(pool) }()
		select {
		case err := <-done:
			t.Fatalf("second write finished before the first one committed: %v", err)
		case <-time.After(300 * time.Millisecond):
		}
		if err := tx.Commit(ctx); err != nil {
			t.Fatalf("commit: %v", err)
		}
		return <-done
	}
	history := func(t *testing.T) fiscal.History {
		t.Helper()
		h, err := fiscal.ListProfiles(ctx, pool, tenant)
		if err != nil {
			t.Fatalf("ListProfiles() error = %v", err)
		}
		return h
	}
	correct := func(id uuid.UUID, personType, name string) func(database.Beginner) error {
		return func(db database.Beginner) error {
			_, err := fiscal.CorrectProfile(ctx, db, id, personType, situation(name))
			return err
		}
	}
	identity := func(number string) func(database.Beginner) error {
		return func(db database.Beginner) error {
			_, err := fiscal.CorrectIdentity(ctx, db, nit("natural", number), "Typo")
			return err
		}
	}

	t.Run("a change waits for the confirmation", func(t *testing.T) {
		if err := simultaneously(t, correct(history(t).Profiles[0].ID, "natural", "Confirmed"), func(db database.Beginner) error {
			_, err := fiscal.RegisterChange(ctx, db, "2026-02-01", situation("Change"))
			return err
		}); err != nil {
			t.Fatalf("change error = %v, want it to see the confirmation", err)
		}
	})

	t.Run("identity corrections take consecutive revisions", func(t *testing.T) {
		if err := simultaneously(t, identity("890903938"), identity("800197268")); err != nil {
			t.Fatalf("second correction error = %v", err)
		}
		for _, p := range history(t).Profiles {
			// The first profile already had a second revision: its confirmation.
			want := int32(3)
			if p.ValidFrom.Time.Month() == time.January {
				want = 4
			}
			if p.Revision != want || p.DocumentNumber != "800197268" {
				t.Errorf("profile = %+v, want revision %d with the last document", p, want)
			}
		}
	})

	t.Run("a correction of old data is rejected", func(t *testing.T) {
		id := history(t).Profiles[0].ID
		if err := simultaneously(t, correct(id, "natural", "First"), correct(id, "natural", "Second")); !errors.Is(err, fiscal.ErrProfileSuperseded) {
			t.Fatalf("second correction error = %v, want ErrProfileSuperseded", err)
		}
		if got := history(t).Profiles[0].LegalName; got != "First" {
			t.Errorf("legal name = %s, want the first correction", got)
		}
	})
}

// TestProfileChangesDoNotAlterPastSalesOrPurchases proves that a newly created
// business in unknown/internal mode can post purchases and internal sales, and
// that later profile corrections, identity corrections, regime changes, or
// switching to DIAN never alter earlier sales or purchases.
func TestProfileChangesDoNotAlterPastSalesOrPurchases(t *testing.T) {
	pool := appPool(t)
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) }()

	dv, _ := fiscal.CheckDigit("900123456")
	biz, err := signup.CreateBusiness(t.Context(), tx, signup.Input{
		Fiscal: fiscal.FirstProfile{
			DocumentType:      "nit",
			DocumentNumber:    "900123456",
			VerificationDigit: &dv,
			LegalName:         "Drogueria Piloto",
			TaxRegime:         "no_responsable",
		},
		OwnerName:  "Owner Piloto",
		OwnerEmail: "piloto-" + uuid.NewString() + "@example.com",
	})
	if err != nil {
		t.Fatalf("CreateBusiness() error = %v", err)
	}
	ctx := auth.WithPrincipal(t.Context(), auth.Principal{
		TenantID: biz.TenantID, UserID: biz.OwnerID, Role: auth.RoleOwner,
	})

	today := fiscal.DateOf(time.Now())
	todayStr := today.Time.Format(time.DateOnly)

	// Seed one supplier and one IVA-19 product inside the new business.
	var (
		locationID     uuid.UUID
		supplierID     uuid.UUID
		productID      uuid.UUID
		presentationID uuid.UUID
	)
	if err := database.WithTenant(ctx, tx, biz.TenantID, func(inner pgx.Tx) error {
		q := store.New(inner)
		locs, err := q.ListLocations(ctx, biz.TenantID)
		if err != nil || len(locs) == 0 {
			return errors.New("missing main location")
		}
		locationID = locs[0].ID

		sup, err := q.CreateSupplier(ctx, store.CreateSupplierParams{
			TenantID: biz.TenantID, Name: "Mayorista Norte",
		})
		if err != nil {
			return err
		}
		supplierID = sup.ID

		var zero, one, rate19 pgtype.Numeric
		_ = zero.Scan("0")
		_ = one.Scan("1")
		_ = rate19.Scan("19")
		prod, err := q.CreateProduct(ctx, store.CreateProductParams{
			TenantID: biz.TenantID, Name: "Acetaminofen 500 mg", BaseUnit: "unit", MinStock: zero,
		})
		if err != nil {
			return err
		}
		productID = prod.ID

		pres, err := q.CreatePresentation(ctx, store.CreatePresentationParams{
			TenantID: biz.TenantID, ProductID: prod.ID, Name: "Caja x10",
			ConversionFactor: one, SalePriceCents: 250_000, PriceIncludesTax: true,
			TaxType: "iva_19", TaxRate: rate19,
		})
		if err != nil {
			return err
		}
		presentationID = pres.ID
		return nil
	}); err != nil {
		t.Fatalf("seed catalog: %v", err)
	}

	// 1. Register a purchase while the business is still in unknown/internal.
	if _, err := purchasing.ReceivePurchase(ctx, tx, purchasing.PurchaseInput{
		SupplierID:  supplierID,
		LocationID:  &locationID,
		PurchasedOn: todayStr,
		Items: []purchasing.PurchaseItemInput{
			{PresentationID: presentationID, Quantity: "10", UnitCostCents: 120_000},
		},
	}); err != nil {
		t.Fatalf("ReceivePurchase() error = %v", err)
	}

	// 2. Price and record an internal sale using the initial profile on today.
	saleLines := []pos.LineInput{{
		QtyMilli:         pos.QtyScale,
		UnitPriceCents:   250_000,
		TaxType:          pos.TaxIVA19,
		TaxRateBps:       1900,
		PriceIncludesTax: true,
	}}
	var (
		initialProfile store.TenantFiscalProfile
		saleID         uuid.UUID
	)
	if err := database.WithTenant(ctx, tx, biz.TenantID, func(inner pgx.Tx) error {
		var err error
		initialProfile, err = fiscal.ProfileOn(ctx, inner, biz.TenantID, today)
		if err != nil {
			return err
		}
		if initialProfile.InvoicingObligation != "unknown" || initialProfile.IssuanceMode != "internal" || initialProfile.TaxRegime != "no_responsable" || initialProfile.Revision != 1 {
			t.Fatalf("initial profile = %+v, want rev 1 unknown/internal/no_responsable", initialProfile)
		}

		totals, err := pos.CalculateSale(pos.TaxRegime(initialProfile.TaxRegime), saleLines)
		if err != nil {
			return err
		}
		if totals.TaxTotalCents != 0 || totals.SubtotalCents != 250_000 || totals.TotalCents != 250_000 {
			t.Fatalf("no_responsable totals = %+v, want 0 tax and 250000 total", totals)
		}

		q := store.New(inner)
		registers, err := q.ListCashRegisters(ctx, store.ListCashRegistersParams{TenantID: biz.TenantID})
		if err != nil || len(registers) == 0 {
			return errors.Join(errors.New("missing main register"), err)
		}
		session, err := q.CreateCashSession(ctx, store.CreateCashSessionParams{
			TenantID: biz.TenantID, RegisterID: registers[0].ID, OpenedBy: biz.OwnerID,
		})
		if err != nil {
			return err
		}
		number, err := q.NextSaleNumber(ctx, biz.TenantID)
		if err != nil {
			return err
		}
		sale, err := q.CreateSale(ctx, store.CreateSaleParams{
			TenantID:        biz.TenantID,
			ID:              uuid.New(),
			ClientSaleID:    uuid.New(),
			RequestHash:     make([]byte, 32),
			SaleNumber:      number,
			LocationID:      locationID,
			RegisterID:      session.RegisterID,
			SessionID:       session.ID,
			FiscalProfileID: initialProfile.ID,
			SubtotalCents:   totals.SubtotalCents,
			TaxTotalCents:   totals.TaxTotalCents,
			TotalCents:      totals.TotalCents,
			LineCount:       1,
			OccurredAt:      time.Now(),
			CreatedBy:       biz.OwnerID,
		})
		if err != nil {
			return err
		}
		saleID = sale.ID

		sold, err := inventory.SellStock(ctx, inner, sale.ID, []inventory.SaleLine{
			{LocationID: locationID, ProductID: productID, QtyMilli: pos.QtyScale},
		})
		if err != nil {
			return err
		}
		var one pgtype.Numeric
		_ = one.Scan("1")
		lt := totals.Lines[0]
		item, err := q.CreateSaleItem(ctx, store.CreateSaleItemParams{
			TenantID:         biz.TenantID,
			SaleID:           sale.ID,
			LineNumber:       1,
			ProductID:        productID,
			PresentationID:   presentationID,
			ProductName:      "Acetaminofen 500 mg",
			PresentationName: "Caja x10",
			ConversionFactor: one,
			Quantity:         one,
			BaseQuantity:     one,
			ListPriceCents:   250_000,
			PriceIncludesTax: true,
			TaxType:          string(lt.TaxType),
			TaxBaseCents:     lt.TaxBaseCents,
			TaxAmountCents:   lt.TaxAmountCents,
			LineTotalCents:   lt.LineTotalCents,
			CogsCents:        120_000,
		})
		if err != nil {
			return err
		}
		if _, err := q.CreateSaleItemAllocation(ctx, store.CreateSaleItemAllocationParams{
			TenantID: biz.TenantID, SaleItemID: item.ID, ProductID: productID,
			MovementID: sold[0].MovementID, BaseQuantity: one, CogsCents: 120_000,
		}); err != nil {
			return err
		}
		var noChange int64
		if _, err := q.CreateSalePayment(ctx, store.CreateSalePaymentParams{
			TenantID: biz.TenantID, SaleID: sale.ID, Method: "cash",
			AmountCents: totals.TotalCents, TenderedCents: &totals.TotalCents, ChangeCents: &noChange,
		}); err != nil {
			return err
		}
		// The test never commits, so check the whole sale here.
		_, err = inner.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
		return err
	}); err != nil {
		t.Fatalf("create initial sale: %v", err)
	}

	// Snapshot full rows of every historical sale, purchase, and movement table.
	tables := []string{"sales", "sale_items", "sale_item_allocations", "sale_payments", "purchases", "purchase_items", "inventory_movements"}
	snapshot := func() map[string][]string {
		out := make(map[string][]string, len(tables))
		if err := database.WithTenant(ctx, tx, biz.TenantID, func(inner pgx.Tx) error {
			for _, tbl := range tables {
				rows, err := inner.Query(ctx, "SELECT to_jsonb(t)::text FROM "+tbl+" AS t WHERE tenant_id = $1 ORDER BY id", biz.TenantID)
				if err != nil {
					return err
				}
				var list []string
				for rows.Next() {
					var s string
					if err := rows.Scan(&s); err != nil {
						rows.Close()
						return err
					}
					list = append(list, s)
				}
				rows.Close()
				if err := rows.Err(); err != nil {
					return err
				}
				out[tbl] = list
			}
			return nil
		}); err != nil {
			t.Fatalf("snapshot: %v", err)
		}
		return out
	}

	before := snapshot()
	for _, tbl := range tables {
		if len(before[tbl]) == 0 {
			t.Fatalf("snapshot[%s] is empty before mutations", tbl)
		}
	}

	// 3. Mutate the fiscal profile via confirmation/correction, identity
	// correction, future change, and switching to DIAN issuance mode.
	if _, err := fiscal.CorrectProfile(ctx, tx, initialProfile.ID, "legal", situation("Drogueria Piloto SAS")); err != nil {
		t.Fatalf("CorrectProfile() error = %v", err)
	}
	if _, err := fiscal.CorrectIdentity(ctx, tx, nit("legal", "890903938"), "NIT typo"); err != nil {
		t.Fatalf("CorrectIdentity() error = %v", err)
	}
	tomorrow := today.Time.AddDate(0, 0, 1).Format(time.DateOnly)
	if _, err := fiscal.RegisterChange(ctx, tx, tomorrow, situation("Drogueria Piloto SAS")); err != nil {
		t.Fatalf("RegisterChange() error = %v", err)
	}
	dv2, _ := fiscal.CheckDigit("890903938")
	if err := database.WithTenant(ctx, tx, biz.TenantID, func(inner pgx.Tx) error {
		_, err := inner.Exec(ctx, `INSERT INTO tenant_fiscal_profiles
			(tenant_id, valid_from, revision, person_type, document_type, document_number, verification_digit,
			 legal_name, tax_regime, invoicing_obligation, issuance_mode)
			VALUES ($1, $2, 4, 'legal', 'nit', '890903938', $3, 'Drogueria Piloto SAS', 'responsable_iva', 'obligated', 'dian')`,
			biz.TenantID, today, dv2)
		return err
	}); err != nil {
		t.Fatalf("insert dian profile: %v", err)
	}

	// 4. Every past sale and purchase row stays byte-for-byte identical, and
	// the sale still references revision 1.
	after := snapshot()
	for _, tbl := range tables {
		if len(before[tbl]) != len(after[tbl]) {
			t.Fatalf("%s row count changed: %d -> %d", tbl, len(before[tbl]), len(after[tbl]))
		}
		for i := range before[tbl] {
			if before[tbl][i] != after[tbl][i] {
				t.Errorf("%s[%d] changed after fiscal mutations:\nbefore: %s\nafter:  %s", tbl, i, before[tbl][i], after[tbl][i])
			}
		}
	}

	// 5. Prove the profile change actually took effect for new operations on
	// the same date, and that kipu_app cannot rewrite sales.fiscal_profile_id.
	if err := database.WithTenant(ctx, tx, biz.TenantID, func(inner pgx.Tx) error {
		current, err := fiscal.ProfileOn(ctx, inner, biz.TenantID, today)
		if err != nil {
			return err
		}
		if current.ID == initialProfile.ID || current.Revision != 4 || current.IssuanceMode != "dian" || current.TaxRegime != "responsable_iva" {
			t.Fatalf("ProfileOn(today) after mutations = %+v, want rev 4 dian/responsable_iva", current)
		}

		newTotals, err := pos.CalculateSale(pos.TaxRegime(current.TaxRegime), saleLines)
		if err != nil {
			return err
		}
		if newTotals.TaxTotalCents != 39_916 || newTotals.SubtotalCents != 210_084 {
			t.Fatalf("responsable_iva totals = %+v, want tax=39916 subtotal=210084", newTotals)
		}

		storedSale, err := store.New(inner).GetSale(ctx, store.GetSaleParams{TenantID: biz.TenantID, ID: saleID})
		if err != nil {
			return err
		}
		if storedSale.FiscalProfileID != initialProfile.ID {
			t.Fatalf("stored sale fiscal_profile_id = %s, want initial rev 1 (%s)", storedSale.FiscalProfileID, initialProfile.ID)
		}
		return nil
	}); err != nil {
		t.Fatalf("verify post-mutation behavior: %v", err)
	}
}
