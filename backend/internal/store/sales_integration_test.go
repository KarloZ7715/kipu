package store_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// saleParams returns an anonymous sale of $2,500 COP with 19% IVA included, in
// owner's open session (after seedCash). Its sale_number is out of the way of
// the numbers that NextSaleNumber gives in a test.
func saleParams(owner seededUser) store.CreateSaleParams {
	return store.CreateSaleParams{
		TenantID:        owner.tenantID,
		ID:              uuid.New(),
		ClientSaleID:    uuid.New(),
		RequestHash:     make([]byte, 32),
		SaleNumber:      1_000_000,
		LocationID:      owner.locationID,
		RegisterID:      owner.registerID,
		SessionID:       owner.sessionID,
		FiscalProfileID: owner.fiscalProfileID,
		SubtotalCents:   210084,
		TaxTotalCents:   39916,
		TotalCents:      250000,
		LineCount:       1,
		OccurredAt:      time.Now(),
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
		BaseQuantity:     numeric("1"),
		ListPriceCents:   250000,
		PriceIncludesTax: true,
		TaxType:          "iva_19",
		TaxBaseCents:     210084,
		TaxAmountCents:   39916,
		LineTotalCents:   250000,
		CogsCents:        125050,
	}
}

// allocationParams adds owner's lot and its seedStock movement to the line of
// seedSale, which already has an allocation without a lot.
func allocationParams(owner seededUser) store.CreateSaleItemAllocationParams {
	return store.CreateSaleItemAllocationParams{
		TenantID: owner.tenantID, SaleItemID: owner.saleItemID, ProductID: owner.productID,
		BatchID: &owner.batchID, MovementID: owner.movementID, BaseQuantity: numeric("1"), CogsCents: 125050,
	}
}

// paymentParams returns a payment; one in cash is for the exact amount.
func paymentParams(owner seededUser, saleID uuid.UUID, method string, amount int64) store.CreateSalePaymentParams {
	p := store.CreateSalePaymentParams{TenantID: owner.tenantID, SaleID: saleID, Method: method, AmountCents: amount}
	if method == "cash" {
		p.TenderedCents, p.ChangeCents = &amount, ptr(int64(0))
	}
	return p
}

// seedSale adds one complete sale with one line, tax, allocation, and payment
// to owner's tenant (after seedCatalog and seedCash) and leaves the transaction
// scoped to it.
func seedSale(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	sale, items, err := basicSale(owner).insert(ctx, store.New(tx))
	if err != nil {
		t.Fatalf("create sale: %v", err)
	}
	owner.saleID, owner.saleItemID = sale.ID, items[0].ID
	return owner
}

// seedCheckout returns an owner with a product and an open cash session.
func seedCheckout(ctx context.Context, t *testing.T, tx pgx.Tx, prefix string) seededUser {
	t.Helper()

	return seedCash(ctx, t, tx, seedInventoryOwner(ctx, t, tx, prefix))
}

func seedSaleOwner(ctx context.Context, t *testing.T, tx pgx.Tx) seededUser {
	t.Helper()

	return seedSale(ctx, t, tx, seedCheckout(ctx, t, tx, "sale"))
}

func TestCreateSaleIsIdempotentPerClientSaleID(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		first := seedCheckout(ctx, t, tx, "idempotent-a")
		second := seedCheckout(ctx, t, tx, "idempotent-b")
		q := store.New(tx)

		setTenant(ctx, t, tx, first.tenantID)
		params := saleParams(first)
		created, err := q.CreateSale(ctx, params)
		if err != nil {
			t.Fatalf("CreateSale() error = %v", err)
		}

		// A retry, with its own id and number, inserts nothing and leaves the
		// transaction usable.
		params.ID = uuid.New()
		params.SaleNumber++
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

// A client that lost the response may retry after the shift ended.
func TestCreateSaleRetryWorksAfterItsSessionCloses(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedCheckout(ctx, t, tx, "late-retry")
		q := store.New(tx)
		params := saleParams(owner)
		if _, err := q.CreateSale(ctx, params); err != nil {
			t.Fatalf("CreateSale() error = %v", err)
		}
		if _, err := tx.Exec(ctx, closeSessionSQL, owner.tenantID, owner.sessionID); err != nil {
			t.Fatalf("close session: %v", err)
		}

		params.ID = uuid.New()
		params.SaleNumber++
		if _, err := q.CreateSale(ctx, params); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("CreateSale(retry) error = %v, want pgx.ErrNoRows", err)
		}

		params.ClientSaleID = uuid.New()
		_, err := q.CreateSale(ctx, params)
		requireConstraint(t, err, "cash_register_sessions_closed_is_final")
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
		second.Quantity, second.BaseQuantity = numeric("0.375"), numeric("0.375")
		second.TaxBaseCents, second.TaxAmountCents, second.LineTotalCents = 78782, 14968, 93750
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
			got.ListPriceCents != 250000 || got.TaxType != "iva_19" {
			t.Errorf("item = %+v, want the values at the time of the sale", got)
		}
		requireNumeric(ctx, t, tx, got.ConversionFactor, "1")
		if got.CogsCents != 125050 {
			t.Errorf("cogs_cents = %d, want 125050", got.CogsCents)
		}
		requireNumeric(ctx, t, tx, items[1].Quantity, "0.375")
	})
}

func TestSaleRecordsAreImmutable(t *testing.T) {
	pool := appPool(t)

	for _, sql := range []string{
		"UPDATE sales SET total_cents = 1 WHERE tenant_id = $1",
		"UPDATE sales SET client_sale_id = gen_random_uuid() WHERE tenant_id = $1",
		"UPDATE sales SET fiscal_profile_id = gen_random_uuid() WHERE tenant_id = $1",
		"UPDATE sales SET sale_number = 9 WHERE tenant_id = $1",
		"UPDATE sales SET customer_id = NULL WHERE tenant_id = $1",
		"DELETE FROM sales WHERE tenant_id = $1",
		"UPDATE sale_items SET list_price_cents = 1 WHERE tenant_id = $1",
		"DELETE FROM sale_items WHERE tenant_id = $1",
		"UPDATE sale_payments SET amount_cents = 1 WHERE tenant_id = $1",
		"DELETE FROM sale_payments WHERE tenant_id = $1",
		"UPDATE sale_item_taxes SET amount_cents = 1 WHERE tenant_id = $1",
		"DELETE FROM sale_item_taxes WHERE tenant_id = $1",
		"UPDATE sale_item_allocations SET cogs_cents = 1 WHERE tenant_id = $1",
		"DELETE FROM sale_item_allocations WHERE tenant_id = $1",
		"DELETE FROM sale_counters WHERE tenant_id = $1",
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

// No column of a sale can ever change: a column-level grant would not show up
// in the statements above.
func TestAppRoleCannotUpdateAnySaleColumn(t *testing.T) {
	pool := appPool(t)

	for _, table := range []string{"sales", "sale_items", "sale_item_taxes", "sale_item_allocations", "sale_payments"} {
		var granted bool
		if err := pool.QueryRow(t.Context(), `SELECT has_any_column_privilege($1, 'UPDATE')
			OR has_table_privilege($1, 'DELETE')`, table).Scan(&granted); err != nil {
			t.Fatalf("read privileges: %v", err)
		}
		if granted {
			t.Errorf("%s: kipu_app can update a column or delete rows", table)
		}
	}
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
		{name: "short request hash", mutate: func(p *store.CreateSaleParams) { p.RequestHash = make([]byte, 31) }},
		{name: "zero lines", mutate: func(p *store.CreateSaleParams) { p.LineCount = 0 }},
		{name: "zero sale number", mutate: func(p *store.CreateSaleParams) { p.SaleNumber = 0 }},
		{name: "negative discount", mutate: func(p *store.CreateSaleParams) { p.DiscountCents = -1 }},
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
				owner := seedCheckout(ctx, t, tx, "sale")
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

	tests := []struct {
		name   string
		mutate func(p *store.CreateSaleItemParams)
		ok     bool
	}{
		{name: "line and sale discounts", ok: true, mutate: func(p *store.CreateSaleItemParams) {
			p.DiscountCents, p.SaleDiscountCents = 40000, 10000
			p.TaxBaseCents, p.TaxAmountCents, p.LineTotalCents = 168067, 31933, 200000
		}},
		{name: "price without tax", ok: true, mutate: func(p *store.CreateSaleItemParams) {
			p.PriceIncludesTax = false
			p.TaxBaseCents, p.TaxAmountCents, p.LineTotalCents = 250000, 47500, 297500
		}},
		{name: "conversion factor", ok: true, mutate: func(p *store.CreateSaleItemParams) {
			p.ConversionFactor, p.BaseQuantity = numeric("10"), numeric("10")
		}},
		{name: "unknown tax type", mutate: func(p *store.CreateSaleItemParams) { p.TaxType = "iva_16" }},
		{name: "total does not add up", mutate: func(p *store.CreateSaleItemParams) { p.LineTotalCents++ }},
		{name: "price does not match", mutate: func(p *store.CreateSaleItemParams) { p.ListPriceCents++ }},
		{name: "discount does not match", mutate: func(p *store.CreateSaleItemParams) { p.DiscountCents = 1 }},
		{name: "negative discount", mutate: func(p *store.CreateSaleItemParams) { p.DiscountCents, p.SaleDiscountCents = -1, 1 }},
		{name: "base quantity does not match", mutate: func(p *store.CreateSaleItemParams) { p.BaseQuantity = numeric("1.001") }},
		{name: "zero quantity", mutate: func(p *store.CreateSaleItemParams) { p.Quantity = zeroQty }},
		{name: "zero conversion factor", mutate: func(p *store.CreateSaleItemParams) { p.ConversionFactor = zeroQty }},
		{name: "negative price", mutate: func(p *store.CreateSaleItemParams) { p.ListPriceCents = -1 }},
		{name: "negative cost", mutate: func(p *store.CreateSaleItemParams) { p.CogsCents = -1 }},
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

func TestSaleItemTaxConstraints(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name string
		tax  lineTax
		ok   bool
	}{
		{"iva", ivaTax(100000, "19", 19000), true},
		{"iva at 0%", ivaTax(100000, "0", 0), true},
		{"one cent of rounding", ivaTax(100000, "19", 19001), true},
		{"inc", lineTax{code: "inc", base: ptr(int64(100000)), rate: "8", amount: 8000}, true},
		{"inc_bolsas", bagTax(2, 7000), true},
		{"unknown code", lineTax{code: "ica", base: ptr(int64(1)), rate: "1"}, false},
		{"iva without a rate", lineTax{code: "iva", base: ptr(int64(0))}, false},
		{"iva without a base", lineTax{code: "iva", rate: "0"}, false},
		{"iva with a fixed amount", lineTax{code: "iva", base: ptr(int64(0)), rate: "0", fixed: ptr(int64(1))}, false},
		{"inc at 0%", lineTax{code: "inc", base: ptr(int64(100000)), rate: "0"}, false},
		{"inc_bolsas as a percentage", lineTax{code: "inc_bolsas", base: ptr(int64(100000)), rate: "8", amount: 8000}, false},
		{"rate above 100%", ivaTax(100, "100.001", 100), false},
		{"amount away from the rate", ivaTax(100000, "19", 19002), false},
		{"tax charged at 0%", ivaTax(100000, "0", 1), false},
		{"negative base", ivaTax(-1, "0", 0), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedSaleOwner(ctx, t, tx)
				q := store.New(tx)
				params := saleItemParams(owner, owner.saleID)
				params.LineNumber = 2
				item, err := q.CreateSaleItem(ctx, params)
				if err != nil {
					t.Fatalf("create sale item: %v", err)
				}

				_, err = q.CreateSaleItemTax(ctx, tt.tax.params(owner, item.ID))
				requireAccepted(t, err, tt.ok)
			})
		})
	}

	t.Run("repeated tax", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedSaleOwner(ctx, t, tx)

			_, err := store.New(tx).CreateSaleItemTax(ctx, ivaTax(0, "0", 0).params(owner, owner.saleItemID))
			requirePgError(t, err, pgUniqueViolation)
		})
	})
}

func TestCashPaymentRecordsTenderedAndChange(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name             string
		method           string
		tendered, change *int64
		ok               bool
	}{
		{"cash with change", "cash", ptr(int64(300)), ptr(int64(200)), true},
		{"cash without tendered or change", "cash", nil, nil, false},
		{"cash without change", "cash", ptr(int64(100)), nil, false},
		{"change does not add up", "cash", ptr(int64(300)), ptr(int64(199)), false},
		{"tendered less than the amount", "cash", ptr(int64(99)), ptr(int64(-1)), false},
		{"nequi with tendered", "nequi", ptr(int64(100)), ptr(int64(0)), false},
		{"on_account with change", "on_account", nil, ptr(int64(0)), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedSaleOwner(ctx, t, tx)
				params := paymentParams(owner, owner.saleID, tt.method, 100)
				params.TenderedCents, params.ChangeCents = tt.tendered, tt.change

				_, err := store.New(tx).CreateSalePayment(ctx, params)
				requireAccepted(t, err, tt.ok)
			})
		})
	}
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
		{name: "store_credit", method: "store_credit", amount: 1, ok: true},
		{name: "on_account", method: "on_account", amount: 1, ok: true},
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

	allocation := func(mutate func(p *store.CreateSaleItemAllocationParams, v seededUser)) func(context.Context, *store.Queries, seededUser, seededUser) error {
		return func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error {
			params := allocationParams(attacker)
			mutate(&params, victim)
			_, err := q.CreateSaleItemAllocation(ctx, params)
			return err
		}
	}

	tests := []struct {
		name   string
		insert func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error
	}{
		{"sale session", sale(func(p *store.CreateSaleParams, v seededUser) { p.SessionID = v.sessionID })},
		{"sale customer", sale(func(p *store.CreateSaleParams, v seededUser) { p.CustomerID = &v.customerID })},
		{"sale authorized_by", sale(func(p *store.CreateSaleParams, v seededUser) { p.AuthorizedBy = &v.userID })},
		{"tax item", func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error {
			_, err := q.CreateSaleItemTax(ctx, bagTax(1, 7000).params(attacker, victim.saleItemID))
			return err
		}},
		{"allocation item", allocation(func(p *store.CreateSaleItemAllocationParams, v seededUser) { p.SaleItemID = v.saleItemID })},
		{"allocation product", allocation(func(p *store.CreateSaleItemAllocationParams, v seededUser) { p.ProductID = v.productID })},
		{"allocation batch", allocation(func(p *store.CreateSaleItemAllocationParams, v seededUser) { p.BatchID = &v.batchID })},
		{"allocation movement", allocation(func(p *store.CreateSaleItemAllocationParams, v seededUser) { p.MovementID = v.movementID })},
		{"sale location", sale(func(p *store.CreateSaleParams, v seededUser) { p.LocationID = v.locationID })},
		{"sale fiscal_profile", sale(func(p *store.CreateSaleParams, v seededUser) { p.FiscalProfileID = v.fiscalProfileID })},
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

	// CreateSale copies the cashier and register names, and finds none in another
	// tenant, so NOT NULL would hide these foreign keys. Copying a valid sale
	// keeps its names and reaches them.
	for _, tt := range []struct {
		name, column string
		value        func(v seededUser) uuid.UUID
		constraints  []string
	}{
		{
			"sale register", "register_id",
			func(v seededUser) uuid.UUID { return v.registerID },
			// Both include the register; either may be checked first.
			[]string{"sales_register_location_fkey", "sales_session_fkey"},
		},
		{
			"sale created_by", "created_by",
			func(v seededUser) uuid.UUID { return v.userID },
			[]string{"sales_tenant_id_created_by_fkey"},
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				attacker, victim := seedTwoTenants(ctx, t, tx)
				value := tt.value(victim)
				if value == uuid.Nil {
					t.Fatalf("the victim has no %s", tt.column)
				}

				_, err := tx.Exec(ctx, `
					INSERT INTO sales
					SELECT (jsonb_populate_record(s, jsonb_build_object(
						'id', $3::uuid, 'client_sale_id', $4::uuid, 'sale_number', s.sale_number + 1,
						$5::text, $6::uuid))).*
					FROM sales AS s
					WHERE s.tenant_id = $1 AND s.id = $2`,
					attacker.tenantID, attacker.saleID, uuid.New(), uuid.New(), tt.column, value)

				var pgErr *pgconn.PgError
				if !errors.As(err, &pgErr) || pgErr.Code != pgForeignKeyViolation || !slices.Contains(tt.constraints, pgErr.ConstraintName) {
					t.Fatalf("error = %v, want a violation of one of %v", err, tt.constraints)
				}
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
