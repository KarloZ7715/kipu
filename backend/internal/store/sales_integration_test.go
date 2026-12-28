package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// saleParams returns an anonymous sale of $2,500 COP with 19% IVA included.
func saleParams(owner seededUser) store.CreateSaleParams {
	return store.CreateSaleParams{
		TenantID:        owner.tenantID,
		ClientSaleID:    uuid.New(),
		LocationID:      owner.locationID,
		FiscalProfileID: owner.fiscalProfileID,
		SubtotalCents:   210084,
		TaxTotalCents:   39916,
		TotalCents:      250000,
		CreatedBy:       owner.userID,
	}
}

// saleItemParams returns the first line of saleID: one unit of owner's
// presentation, matching the totals of saleParams.
func saleItemParams(owner seededUser, saleID uuid.UUID) store.CreateSaleItemParams {
	return store.CreateSaleItemParams{
		TenantID:         owner.tenantID,
		SaleID:           saleID,
		LineNumber:       1,
		ProductID:        owner.productID,
		PresentationID:   owner.presentationID,
		ProductName:      "Acetaminophen 500 mg",
		PresentationName: "Tablet x1",
		ConversionFactor: numeric("1"),
		Quantity:         numeric("1"),
		UnitPriceCents:   250000,
		PriceIncludesTax: true,
		UnitCost:         numeric("1250.123456"),
		TaxType:          "iva_19",
		TaxRate:          numeric("19"),
		TaxBaseCents:     210084,
		TaxAmountCents:   39916,
		LineTotalCents:   250000,
	}
}

func paymentParams(owner seededUser, saleID uuid.UUID, method string, amount int64) store.CreateSalePaymentParams {
	return store.CreateSalePaymentParams{TenantID: owner.tenantID, SaleID: saleID, Method: method, AmountCents: amount}
}

// seedSale adds one sale with one item and one payment to owner's tenant
// (after seedCatalog) and leaves the transaction scoped to it.
func seedSale(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	q := store.New(tx)

	sale, err := q.CreateSale(ctx, saleParams(owner))
	if err != nil {
		t.Fatalf("create sale: %v", err)
	}
	owner.saleID = sale.ID
	if _, err := q.CreateSaleItem(ctx, saleItemParams(owner, sale.ID)); err != nil {
		t.Fatalf("create sale item: %v", err)
	}
	if _, err := q.CreateSalePayment(ctx, paymentParams(owner, sale.ID, "cash", 250000)); err != nil {
		t.Fatalf("create sale payment: %v", err)
	}
	return owner
}

func seedSaleOwner(ctx context.Context, t *testing.T, tx pgx.Tx) seededUser {
	t.Helper()

	return seedSale(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "sale"))
}

func TestCreateSaleIsIdempotentPerClientSaleID(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		first := seedInventoryOwner(ctx, t, tx, "idempotent-a")
		second := seedInventoryOwner(ctx, t, tx, "idempotent-b")
		q := store.New(tx)

		setTenant(ctx, t, tx, first.tenantID)
		params := saleParams(first)
		created, err := q.CreateSale(ctx, params)
		if err != nil {
			t.Fatalf("CreateSale() error = %v", err)
		}
		if created.FiscalStatus != "not_required" || created.BuyerName != nil || created.CashRoundingCents != 0 {
			t.Errorf("sale defaults = %+v, want an anonymous, not_required sale without rounding", created)
		}

		// A retry inserts nothing and leaves the transaction usable.
		if _, err := q.CreateSale(ctx, params); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("CreateSale(retry) error = %v, want pgx.ErrNoRows", err)
		}
		existing, err := q.GetSaleByClientSaleID(ctx, store.GetSaleByClientSaleIDParams{
			TenantID: first.tenantID, ClientSaleID: params.ClientSaleID,
		})
		if err != nil || existing.ID != created.ID {
			t.Fatalf("GetSaleByClientSaleID() = %s, %v; want %s", existing.ID, err, created.ID)
		}

		// The key is per tenant: another tenant may use the same id.
		setTenant(ctx, t, tx, second.tenantID)
		other := saleParams(second)
		other.ClientSaleID = params.ClientSaleID
		if _, err := q.CreateSale(ctx, other); err != nil {
			t.Fatalf("CreateSale(other tenant, same client_sale_id) error = %v", err)
		}
	})
}

func TestSaleKeepsSnapshotsAfterCatalogChanges(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedSaleOwner(ctx, t, tx)
		q := store.New(tx)

		// A second line, inserted out of order, comes back in receipt order.
		third := saleItemParams(owner, owner.saleID)
		third.LineNumber = 3
		second := saleItemParams(owner, owner.saleID)
		second.LineNumber = 2
		second.Quantity = numeric("0.375")
		for _, p := range []store.CreateSaleItemParams{third, second} {
			if _, err := q.CreateSaleItem(ctx, p); err != nil {
				t.Fatalf("create sale item: %v", err)
			}
		}

		for _, sql := range []string{
			"UPDATE products SET name = 'Renamed' WHERE tenant_id = $1",
			"UPDATE product_presentations SET name = 'Renamed', sale_price_cents = 1, conversion_factor = 9, tax_type = 'exento', tax_rate = 0 WHERE tenant_id = $1",
		} {
			if _, err := tx.Exec(ctx, sql, owner.tenantID); err != nil {
				t.Fatalf("%s: %v", sql, err)
			}
		}

		items, err := q.ListSaleItems(ctx, store.ListSaleItemsParams{TenantID: owner.tenantID, SaleID: owner.saleID})
		if err != nil {
			t.Fatalf("ListSaleItems() error = %v", err)
		}
		if len(items) != 3 {
			t.Fatalf("items = %d, want 3", len(items))
		}
		for i, item := range items {
			if int(item.LineNumber) != i+1 {
				t.Errorf("item %d line_number = %d, want %d", i, item.LineNumber, i+1)
			}
		}
		got := items[0]
		if got.ProductName != "Acetaminophen 500 mg" || got.PresentationName != "Tablet x1" ||
			got.UnitPriceCents != 250000 || got.TaxType != "iva_19" {
			t.Errorf("item = %+v, want the values at the time of the sale", got)
		}
		requireNumeric(ctx, t, tx, got.ConversionFactor, "1")
		requireNumeric(ctx, t, tx, got.TaxRate, "19")
		requireNumeric(ctx, t, tx, got.UnitCost, "1250.123456")
		requireNumeric(ctx, t, tx, items[1].Quantity, "0.375")
	})
}

func TestSaleRecordsAreImmutable(t *testing.T) {
	pool := appPool(t)

	for _, sql := range []string{
		"UPDATE sales SET total_cents = 1 WHERE tenant_id = $1",
		"UPDATE sales SET client_sale_id = gen_random_uuid() WHERE tenant_id = $1",
		"UPDATE sales SET fiscal_profile_id = gen_random_uuid() WHERE tenant_id = $1",
		"DELETE FROM sales WHERE tenant_id = $1",
		"UPDATE sale_items SET unit_price_cents = 1 WHERE tenant_id = $1",
		"DELETE FROM sale_items WHERE tenant_id = $1",
		"UPDATE sale_payments SET amount_cents = 1 WHERE tenant_id = $1",
		"DELETE FROM sale_payments WHERE tenant_id = $1",
	} {
		t.Run(sql, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedSaleOwner(ctx, t, tx)

				_, err := tx.Exec(ctx, sql, owner.tenantID)
				requirePgError(t, err, pgInsufficientAccess)
			})
		})
	}
}

func TestFiscalColumnsCanBeUpdated(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedSaleOwner(ctx, t, tx)

		if _, err := tx.Exec(ctx,
			"UPDATE sales SET fiscal_status = 'accepted', cude = 'abc123', qr_url = 'https://example.com/qr' WHERE tenant_id = $1 AND id = $2",
			owner.tenantID, owner.saleID); err != nil {
			t.Fatalf("update fiscal columns: %v", err)
		}
		sale, err := store.New(tx).GetSale(ctx, store.GetSaleParams{TenantID: owner.tenantID, ID: owner.saleID})
		if err != nil {
			t.Fatalf("GetSale() error = %v", err)
		}
		if sale.FiscalStatus != "accepted" || sale.Cude == nil || *sale.Cude != "abc123" || sale.QrUrl == nil {
			t.Errorf("sale = %+v, want the accepted document's data", sale)
		}

		// An accepted document always has a CUDE.
		_, err = tx.Exec(ctx, "UPDATE sales SET cude = NULL WHERE tenant_id = $1", owner.tenantID)
		requirePgError(t, err, pgCheckViolation)
	})
}

func TestSaleConstraints(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name   string
		mutate func(p *store.CreateSaleParams)
		ok     bool
	}{
		{name: "identified buyer without email", ok: true, mutate: func(p *store.CreateSaleParams) {
			p.BuyerIDType, p.BuyerIDNumber, p.BuyerName = ptr("nit"), ptr("900123456"), ptr("Buyer SAS")
		}},
		{name: "lowest rounding", ok: true, mutate: func(p *store.CreateSaleParams) { p.CashRoundingCents = -2499 }},
		{name: "highest rounding", ok: true, mutate: func(p *store.CreateSaleParams) { p.CashRoundingCents = 4999 }},
		{name: "free sale", ok: true, mutate: func(p *store.CreateSaleParams) {
			p.SubtotalCents, p.TaxTotalCents, p.TotalCents = 0, 0, 0
		}},
		{name: "rounding below range", mutate: func(p *store.CreateSaleParams) { p.CashRoundingCents = -2500 }},
		{name: "rounding above range", mutate: func(p *store.CreateSaleParams) { p.CashRoundingCents = 5000 }},
		{name: "total does not add up", mutate: func(p *store.CreateSaleParams) { p.TotalCents++ }},
		{name: "negative subtotal", mutate: func(p *store.CreateSaleParams) { p.SubtotalCents, p.TotalCents = -1, 39915 }},
		{name: "negative tax", mutate: func(p *store.CreateSaleParams) { p.TaxTotalCents, p.TotalCents = -1, 210083 }},
		{name: "buyer without document", mutate: func(p *store.CreateSaleParams) { p.BuyerName = ptr("Buyer SAS") }},
		{name: "email without buyer", mutate: func(p *store.CreateSaleParams) { p.BuyerEmail = ptr("buyer@example.com") }},
		{name: "unknown document type", mutate: func(p *store.CreateSaleParams) {
			p.BuyerIDType, p.BuyerIDNumber, p.BuyerName = ptr("dni"), ptr("1"), ptr("Buyer")
		}},
		{name: "blank buyer name", mutate: func(p *store.CreateSaleParams) {
			p.BuyerIDType, p.BuyerIDNumber, p.BuyerName = ptr("cc"), ptr("1"), ptr(" ")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedInventoryOwner(ctx, t, tx, "sale")
				params := saleParams(owner)
				tt.mutate(&params)

				_, err := store.New(tx).CreateSale(ctx, params)
				requireAccepted(t, err, tt.ok)
			})
		})
	}
}

func TestSaleItemConstraints(t *testing.T) {
	pool := appPool(t)

	// tax sets the type and rate, and a matching breakdown of 250000.
	tax := func(taxType, rate string, amount int64) func(p *store.CreateSaleItemParams) {
		return func(p *store.CreateSaleItemParams) {
			p.TaxType, p.TaxRate, p.TaxAmountCents, p.TaxBaseCents = taxType, numeric(rate), amount, 250000-amount
		}
	}

	tests := []struct {
		name   string
		mutate func(p *store.CreateSaleItemParams)
		ok     bool
	}{
		{name: "excluido", ok: true, mutate: tax("excluido", "0", 0)},
		{name: "exento", ok: true, mutate: tax("exento", "0", 0)},
		{name: "iva_5", ok: true, mutate: tax("iva_5", "5", 11905)},
		{name: "iva_5 not collected", ok: true, mutate: tax("iva_5", "0", 0)},
		{name: "iva_19 not collected", ok: true, mutate: tax("iva_19", "0", 0)},
		{name: "inc", ok: true, mutate: tax("inc", "8", 18519)},
		{name: "iva_19 at another rate", mutate: tax("iva_19", "5", 11905)},
		{name: "iva_5 at another rate", mutate: tax("iva_5", "19", 39916)},
		{name: "exento with a rate", mutate: tax("exento", "19", 39916)},
		{name: "excluido with a rate", mutate: tax("excluido", "19", 39916)},
		{name: "inc without a rate", mutate: tax("inc", "0", 0)},
		{name: "unknown tax type", mutate: tax("iva_16", "16", 0)},
		{name: "tax charged at 0%", mutate: tax("iva_19", "0", 39916)},
		{name: "total does not add up", mutate: func(p *store.CreateSaleItemParams) { p.LineTotalCents++ }},
		{name: "zero quantity", mutate: func(p *store.CreateSaleItemParams) { p.Quantity = zeroQty }},
		{name: "zero conversion factor", mutate: func(p *store.CreateSaleItemParams) { p.ConversionFactor = zeroQty }},
		{name: "negative price", mutate: func(p *store.CreateSaleItemParams) { p.UnitPriceCents = -1 }},
		{name: "negative cost", mutate: func(p *store.CreateSaleItemParams) { p.UnitCost = numeric("-1") }},
		{name: "zero line number", mutate: func(p *store.CreateSaleItemParams) { p.LineNumber = 0 }},
		{name: "blank product name", mutate: func(p *store.CreateSaleItemParams) { p.ProductName = " " }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedSaleOwner(ctx, t, tx)
				params := saleItemParams(owner, owner.saleID)
				params.LineNumber = 2
				tt.mutate(&params)

				_, err := store.New(tx).CreateSaleItem(ctx, params)
				requireAccepted(t, err, tt.ok)
			})
		})
	}

	t.Run("repeated line number", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedSaleOwner(ctx, t, tx)

			_, err := store.New(tx).CreateSaleItem(ctx, saleItemParams(owner, owner.saleID))
			requirePgError(t, err, pgUniqueViolation)
		})
	})
}

func TestSalePaymentConstraints(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name      string
		method    string
		amount    int64
		reference *string
		ok        bool
	}{
		{name: "cash", method: "cash", amount: 1, ok: true},
		{name: "nequi", method: "nequi", amount: 1, reference: ptr("M123"), ok: true},
		{name: "daviplata", method: "daviplata", amount: 1, ok: true},
		{name: "bre_b", method: "bre_b", amount: 1, ok: true},
		{name: "bank_transfer", method: "bank_transfer", amount: 1, ok: true},
		{name: "debit_card", method: "debit_card", amount: 1, ok: true},
		{name: "credit_card", method: "credit_card", amount: 1, ok: true},
		{name: "unknown method", method: "card", amount: 1},
		{name: "zero amount", method: "cash", amount: 0},
		{name: "blank reference", method: "nequi", amount: 1, reference: ptr(" ")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedSaleOwner(ctx, t, tx)
				params := paymentParams(owner, owner.saleID, tt.method, tt.amount)
				params.ReferenceCode = tt.reference
				q := store.New(tx)

				_, err := q.CreateSalePayment(ctx, params)
				requireAccepted(t, err, tt.ok)
				if !tt.ok {
					return
				}
				payments, err := q.ListSalePayments(ctx, store.ListSalePaymentsParams{TenantID: owner.tenantID, SaleID: owner.saleID})
				if err != nil || len(payments) != 2 {
					t.Fatalf("ListSalePayments() = %d payments, %v; want 2", len(payments), err)
				}
			})
		})
	}
}

// requireAccepted checks that err is nil when ok, or a check violation.
func requireAccepted(t *testing.T, err error, ok bool) {
	t.Helper()

	if !ok {
		requirePgError(t, err, pgCheckViolation)
		return
	}
	if err != nil {
		t.Fatalf("error = %v, want the row to be accepted", err)
	}
}

func TestSalesCannotReferenceAnotherTenantsRows(t *testing.T) {
	pool := appPool(t)

	item := func(mutate func(p *store.CreateSaleItemParams, v seededUser)) func(context.Context, *store.Queries, seededUser, seededUser) error {
		return func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error {
			params := saleItemParams(attacker, attacker.saleID)
			params.LineNumber = 2
			mutate(&params, victim)
			_, err := q.CreateSaleItem(ctx, params)
			return err
		}
	}
	sale := func(mutate func(p *store.CreateSaleParams, v seededUser)) func(context.Context, *store.Queries, seededUser, seededUser) error {
		return func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error {
			params := saleParams(attacker)
			mutate(&params, victim)
			_, err := q.CreateSale(ctx, params)
			return err
		}
	}

	tests := []struct {
		name   string
		insert func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error
	}{
		{"sale location", sale(func(p *store.CreateSaleParams, v seededUser) { p.LocationID = v.locationID })},
		{"sale fiscal_profile", sale(func(p *store.CreateSaleParams, v seededUser) { p.FiscalProfileID = v.fiscalProfileID })},
		{"sale created_by", sale(func(p *store.CreateSaleParams, v seededUser) { p.CreatedBy = v.userID })},
		{"item sale", item(func(p *store.CreateSaleItemParams, v seededUser) { p.SaleID = v.saleID })},
		{"item product", item(func(p *store.CreateSaleItemParams, v seededUser) { p.ProductID = v.productID })},
		{"item presentation", item(func(p *store.CreateSaleItemParams, v seededUser) { p.PresentationID = v.presentationID })},
		{"payment sale", func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error {
			_, err := q.CreateSalePayment(ctx, paymentParams(attacker, victim.saleID, "cash", 1))
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				attacker, victim := seedTwoTenants(ctx, t, tx)

				requirePgError(t, tt.insert(ctx, store.New(tx), attacker, victim), pgForeignKeyViolation)
			})
		})
	}
}

// Sold products and presentations are deactivated, never deleted.
func TestSoldCatalogRowsCannotBeDeleted(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name string
		del  func(ctx context.Context, q *store.Queries, owner seededUser) error
	}{
		{"product", func(ctx context.Context, q *store.Queries, owner seededUser) error {
			_, err := q.DeleteProduct(ctx, store.DeleteProductParams{TenantID: owner.tenantID, ID: owner.productID})
			return err
		}},
		{"presentation", func(ctx context.Context, q *store.Queries, owner seededUser) error {
			_, err := q.DeletePresentation(ctx, store.DeletePresentationParams{TenantID: owner.tenantID, ID: owner.presentationID})
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedSaleOwner(ctx, t, tx)

				requirePgError(t, tt.del(ctx, store.New(tx), owner), pgForeignKeyViolation)
			})
		})
	}
}

// The composite foreign key ties a line's presentation to its product, so a
// sale cannot take stock from one product at another one's price.
func TestSaleItemPresentationMustBelongToProduct(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedSaleOwner(ctx, t, tx)
		q := store.New(tx)
		other, err := q.CreateProduct(ctx, store.CreateProductParams{
			TenantID: owner.tenantID, Name: "Ibuprofen 400 mg", BaseUnit: "unit", MinStock: zeroQty,
		})
		if err != nil {
			t.Fatalf("create product: %v", err)
		}

		params := saleItemParams(owner, owner.saleID)
		params.LineNumber = 2
		params.ProductID = other.ID
		_, err = q.CreateSaleItem(ctx, params)
		requirePgError(t, err, pgForeignKeyViolation)
	})
}
