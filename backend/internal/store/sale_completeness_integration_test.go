package store_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/pos"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// saleDraft is a whole sale before it is inserted, so a test can break one part.
type saleDraft struct {
	owner    seededUser
	sale     store.CreateSaleParams
	lines    []saleLine
	payments []store.CreateSalePaymentParams
}

// saleLine is a line with its taxes and the stock it takes.
type saleLine struct {
	item  store.CreateSaleItemParams
	taxes []lineTax
	stock []stockPick
}

type lineTax struct {
	code   string
	base   *int64
	rate   string // "" is NULL
	fixed  *int64
	amount int64
}

func (l lineTax) params(owner seededUser, itemID uuid.UUID) store.CreateSaleItemTaxParams {
	var rate pgtype.Numeric
	if l.rate != "" {
		rate = numeric(l.rate)
	}
	return store.CreateSaleItemTaxParams{
		TenantID: owner.tenantID, SaleItemID: itemID, TaxCode: l.code,
		BaseCents: l.base, Rate: rate, FixedAmountCents: l.fixed, AmountCents: l.amount,
	}
}

func ivaTax(base int64, rate string, amount int64) lineTax {
	return lineTax{code: "iva", base: &base, rate: rate, amount: amount}
}

// bagTax is the fixed tax of a number of plastic bags.
func bagTax(bags, fixed int64) lineTax {
	return lineTax{code: "inc_bolsas", fixed: &fixed, amount: bags * fixed}
}

// stockPick is one kardex movement and the allocation that points at it. insert
// fills the IDs, unless allocation.MovementID is already set.
type stockPick struct {
	movement   store.CreateMovementParams
	allocation store.CreateSaleItemAllocationParams
}

// pick takes qty base units, at a unit cost in pesos, from a lot or from stock
// without one.
func pick(owner seededUser, batchID *uuid.UUID, qty, unitCost string, cogs int64) stockPick {
	movement := movementParams(owner, "sale_out", "-"+qty)
	movement.BatchID = batchID
	movement.UnitCost = numeric(unitCost)
	movement.SourceID = nil
	return stockPick{
		movement: movement,
		allocation: store.CreateSaleItemAllocationParams{
			TenantID: owner.tenantID, ProductID: owner.productID, BatchID: batchID,
			BaseQuantity: numeric(qty), CogsCents: cogs,
		},
	}
}

// newLine returns a line of one unit at price, taxes included, without a lot.
func newLine(owner seededUser, price int64, taxType string, taxes ...lineTax) saleLine {
	item := saleItemParams(owner, uuid.Nil)
	item.TaxType, item.ListPriceCents, item.LineTotalCents = taxType, price, price
	item.TaxAmountCents = 0
	for _, tax := range taxes {
		item.TaxAmountCents += tax.amount
	}
	item.TaxBaseCents = price - item.TaxAmountCents
	return saleLine{item: item, taxes: taxes, stock: []stockPick{pick(owner, nil, "1", "1250.5", 125050)}}
}

// newSale returns a sale of lines paid in cash.
func newSale(owner seededUser, lines ...saleLine) saleDraft {
	sale := saleParams(owner)
	sale.SubtotalCents, sale.TaxTotalCents, sale.TotalCents = 0, 0, 0
	sale.LineCount = int32(len(lines)) //nolint:gosec // G115: a handful of lines.
	for i := range lines {
		item := &lines[i].item
		item.SaleID, item.LineNumber = sale.ID, int32(i+1) //nolint:gosec // G115: a handful of lines.
		sale.SubtotalCents += item.TaxBaseCents
		sale.TaxTotalCents += item.TaxAmountCents
		sale.TotalCents += item.LineTotalCents
		sale.DiscountCents += item.SaleDiscountCents
	}
	return saleDraft{
		owner: owner, sale: sale, lines: lines,
		payments: []store.CreateSalePaymentParams{paymentParams(owner, sale.ID, "cash", sale.TotalCents)},
	}
}

// basicSale is the one-line sale of saleParams and saleItemParams.
func basicSale(owner seededUser) saleDraft {
	return newSale(owner, newLine(owner, 250000, "iva_19", ivaTax(210084, "19", 39916)))
}

// insert writes the sale with the next number of its tenant.
func (d saleDraft) insert(ctx context.Context, q *store.Queries) (store.Sale, []store.SaleItem, error) {
	var err error
	if d.sale.SaleNumber, err = q.NextSaleNumber(ctx, d.sale.TenantID); err != nil {
		return store.Sale{}, nil, err
	}
	sale, err := q.CreateSale(ctx, d.sale)
	if err != nil {
		return store.Sale{}, nil, err
	}
	items := make([]store.SaleItem, 0, len(d.lines))
	for _, line := range d.lines {
		item, err := q.CreateSaleItem(ctx, line.item)
		if err != nil {
			return store.Sale{}, nil, err
		}
		items = append(items, item)
		for _, tax := range line.taxes {
			if _, err := q.CreateSaleItemTax(ctx, tax.params(d.owner, item.ID)); err != nil {
				return store.Sale{}, nil, err
			}
		}
		if err := insertStock(ctx, q, item, line.stock); err != nil {
			return store.Sale{}, nil, err
		}
	}
	for _, payment := range d.payments {
		if _, err := q.CreateSalePayment(ctx, payment); err != nil {
			return store.Sale{}, nil, err
		}
	}
	return sale, items, nil
}

func insertStock(ctx context.Context, q *store.Queries, item store.SaleItem, stock []stockPick) error {
	for _, s := range stock {
		if s.allocation.MovementID == uuid.Nil {
			if *s.movement.SourceType == "sale" && s.movement.SourceID == nil {
				s.movement.SourceID = &item.SaleID
			}
			movement, err := q.CreateMovement(ctx, s.movement)
			if err != nil {
				return err
			}
			s.allocation.MovementID = movement.ID
		}
		s.allocation.SaleItemID = item.ID
		if _, err := q.CreateSaleItemAllocation(ctx, s.allocation); err != nil {
			return err
		}
	}
	return nil
}

// checkComplete runs the checks that a commit would run.
func checkComplete(ctx context.Context, tx pgx.Tx) error {
	_, err := tx.Exec(ctx, "SET CONSTRAINTS ALL IMMEDIATE")
	return err
}

// requireSale inserts d and checks that it is complete when constraint is empty,
// or that the commit checks reject it with that constraint.
func requireSale(ctx context.Context, t *testing.T, tx pgx.Tx, d saleDraft, constraint string) {
	t.Helper()

	if _, _, err := d.insert(ctx, store.New(tx)); err != nil {
		t.Fatalf("insert sale: %v", err)
	}
	err := checkComplete(ctx, tx)
	if constraint != "" {
		requireConstraint(t, err, constraint)
	} else if err != nil {
		t.Fatalf("error = %v, want a complete sale", err)
	}
}

func TestAnonymousSaleIsStored(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedSaleOwner(ctx, t, tx)
		if err := checkComplete(ctx, tx); err != nil {
			t.Fatalf("error = %v, want a complete sale", err)
		}

		sale, err := store.New(tx).GetSale(ctx, store.GetSaleParams{TenantID: owner.tenantID, ID: owner.saleID})
		if err != nil {
			t.Fatalf("GetSale() error = %v", err)
		}
		if sale.CustomerID != nil || sale.BuyerIDType != nil || sale.BuyerIDNumber != nil ||
			sale.BuyerName != nil || sale.BuyerEmail != nil {
			t.Errorf("sale = %+v, want no customer and no buyer", sale)
		}
		if sale.SaleNumber != 1 {
			t.Errorf("sale_number = %d, want 1 for the first sale", sale.SaleNumber)
		}
	})
}

// twoLots returns owner with a sale of 3 units split between two lots, whose
// second cost does not come out to a whole number of cents.
func twoLots(ctx context.Context, t *testing.T, tx pgx.Tx) (seededUser, saleDraft) {
	t.Helper()

	owner := seedCheckout(ctx, t, tx, "lots")
	q := store.New(tx)
	owner.batchID = createBatch(ctx, t, q, owner)
	if err := q.EnsureInventoryBatch(ctx, batchParams(owner, "L-2")); err != nil {
		t.Fatalf("create lot: %v", err)
	}
	second, err := q.GetInventoryBatchByLot(ctx, store.GetInventoryBatchByLotParams{
		TenantID: owner.tenantID, ProductID: owner.productID, LotCode: "L-2",
	})
	if err != nil {
		t.Fatalf("get lot: %v", err)
	}

	line := newLine(owner, 750000, "iva_19", ivaTax(630252, "19", 119748))
	line.item.ListPriceCents = 250000
	line.item.Quantity, line.item.BaseQuantity = numeric("3"), numeric("3")
	line.item.CogsCents = 250100 + 130012
	line.stock = []stockPick{
		pick(owner, &owner.batchID, "2", "1250.5", 250100),
		pick(owner, &second.ID, "1", "1300.123456", 130012), // 130012.3456
	}
	return owner, newSale(owner, line)
}

func TestSaleAllocationsMatchTheirLineAndMovements(t *testing.T) {
	pool := appPool(t)

	const (
		sums     = "sale_items_allocations_match"
		movement = "sale_item_allocations_movement_matches"
	)
	tests := []struct {
		name       string
		mutate     func(l *saleLine)
		constraint string
	}{
		{"two lots", func(*saleLine) {}, ""},
		{"no allocations", func(l *saleLine) { l.stock = nil }, sums},
		{"a missing lot", func(l *saleLine) { l.stock = l.stock[:1] }, sums},
		{"too little quantity", func(l *saleLine) { l.stock[0].allocation.BaseQuantity = numeric("1.999") }, sums},
		{"too much quantity", func(l *saleLine) { l.stock[0].allocation.BaseQuantity = numeric("2.001") }, sums},
		{"line cost off by one cent", func(l *saleLine) { l.item.CogsCents++ }, sums},
		{"allocation cost off by one cent", func(l *saleLine) { l.stock[1].allocation.CogsCents-- }, sums},
		{"both costs off by one cent", func(l *saleLine) {
			l.item.CogsCents++
			l.stock[1].allocation.CogsCents++
		}, movement},
		{"a cent moved between lots", func(l *saleLine) {
			l.stock[0].allocation.CogsCents++
			l.stock[1].allocation.CogsCents--
		}, movement},
		{"quantity moved between lots", func(l *saleLine) {
			l.stock[0].allocation.BaseQuantity, l.stock[1].allocation.BaseQuantity = numeric("1"), numeric("2")
		}, movement},
		{"swapped lots", func(l *saleLine) {
			a, b := &l.stock[0].allocation, &l.stock[1].allocation
			a.BatchID, b.BatchID = b.BatchID, a.BatchID
		}, movement},
		{"lot left out", func(l *saleLine) { l.stock[0].allocation.BatchID = nil }, movement},
		{"movement of another sale", func(l *saleLine) { l.stock[0].movement.SourceID = ptr(uuid.New()) }, movement},
		{"movement of another kind", func(l *saleLine) {
			l.stock[0].movement.MovementType = "adjustment_out"
			l.stock[0].movement.Reason = ptr("Not a sale")
		}, movement},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				_, draft := twoLots(ctx, t, tx)
				tt.mutate(&draft.lines[0])
				requireSale(ctx, t, tx, draft, tt.constraint)
			})
		})
	}

	t.Run("movement at another location", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner, draft := twoLots(ctx, t, tx)
			other, err := store.New(tx).CreateLocation(ctx, store.CreateLocationParams{TenantID: owner.tenantID, Name: "Other"})
			if err != nil {
				t.Fatalf("create location: %v", err)
			}
			draft.lines[0].stock[0].movement.LocationID = other.ID
			requireSale(ctx, t, tx, draft, movement)
		})
	})

	t.Run("rows read back in line and lot order", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner, draft := twoLots(ctx, t, tx)
			requireSale(ctx, t, tx, draft, "")

			got, err := store.New(tx).ListSaleItemAllocations(ctx, store.ListSaleItemAllocationsParams{
				TenantID: owner.tenantID, SaleID: draft.sale.ID,
			})
			if err != nil || len(got) != 2 {
				t.Fatalf("ListSaleItemAllocations() = %d rows, %v; want 2", len(got), err)
			}
			cogs := []int64{got[0].CogsCents, got[1].CogsCents}
			slices.Sort(cogs)
			if !slices.Equal(cogs, []int64{130012, 250100}) {
				t.Errorf("cogs = %v, want 130012 and 250100", cogs)
			}
		})
	})
}

// Foreign keys and unique constraints reject these before the commit checks.
func TestSaleAllocationCannotMixProductsOrReuseRows(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name, code, constraint string
		mutate                 func(ctx context.Context, q *store.Queries, owner seededUser, d *saleDraft) error
	}{
		{"lot of another product", pgForeignKeyViolation, "sale_item_allocations_batch_fkey",
			func(ctx context.Context, q *store.Queries, owner seededUser, d *saleDraft) error {
				other, err := otherProduct(ctx, q, owner)
				if err != nil {
					return err
				}
				if err := q.EnsureInventoryBatch(ctx, batchParams(other, "L-1")); err != nil {
					return err
				}
				batch, err := q.GetInventoryBatchByLot(ctx, store.GetInventoryBatchByLotParams{
					TenantID: other.tenantID, ProductID: other.productID, LotCode: "L-1",
				})
				d.lines[0].stock[0].allocation.BatchID = &batch.ID
				return err
			}},
		{"movement of another product", pgForeignKeyViolation, "sale_item_allocations_movement_fkey",
			func(ctx context.Context, q *store.Queries, owner seededUser, d *saleDraft) error {
				other, err := otherProduct(ctx, q, owner)
				d.lines[0].stock[0].movement.ProductID = other.productID
				d.lines[0].stock[0].movement.BatchID = nil
				return err
			}},
		{"allocation of another product", pgForeignKeyViolation, "sale_item_allocations_item_fkey",
			func(ctx context.Context, q *store.Queries, owner seededUser, d *saleDraft) error {
				other, err := otherProduct(ctx, q, owner)
				s := &d.lines[0].stock[0]
				s.movement.ProductID, s.allocation.ProductID = other.productID, other.productID
				s.movement.BatchID, s.allocation.BatchID = nil, nil
				return err
			}},
		{"repeated lot", pgUniqueViolation, "sale_item_allocations_batch_key",
			func(_ context.Context, _ *store.Queries, _ seededUser, d *saleDraft) error {
				d.lines[0].stock[1].allocation.BatchID = d.lines[0].stock[0].allocation.BatchID
				return nil
			}},
		{"repeated stock without a lot", pgUniqueViolation, "sale_item_allocations_batch_key",
			func(_ context.Context, _ *store.Queries, _ seededUser, d *saleDraft) error {
				d.lines[0].stock[0].allocation.BatchID = nil
				d.lines[0].stock[1].allocation.BatchID = nil
				return nil
			}},
		{"repeated movement", pgUniqueViolation, "sale_item_allocations_movement_key",
			func(ctx context.Context, q *store.Queries, _ seededUser, d *saleDraft) error {
				stock := d.lines[0].stock
				stock[0].movement.SourceID = &d.sale.ID
				movement, err := q.CreateMovement(ctx, stock[0].movement)
				stock[0].allocation.MovementID, stock[1].allocation.MovementID = movement.ID, movement.ID
				return err
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner, draft := twoLots(ctx, t, tx)
				q := store.New(tx)
				if err := tt.mutate(ctx, q, owner, &draft); err != nil {
					t.Fatalf("prepare: %v", err)
				}
				_, _, err := draft.insert(ctx, q)
				requirePgErrorOn(t, err, tt.code, tt.constraint)
			})
		})
	}
}

// otherProduct returns owner with a second product.
func otherProduct(ctx context.Context, q *store.Queries, owner seededUser) (seededUser, error) {
	product, err := q.CreateProduct(ctx, store.CreateProductParams{
		TenantID: owner.tenantID, Name: "Ibuprofen 400 mg", BaseUnit: "unit", MinStock: zeroQty,
	})
	owner.productID = product.ID
	return owner, err
}

// bagLine sells two bags of $500 COP that pay a fixed tax each and, for a
// business that collects it, IVA on the rest.
func bagLine(owner seededUser, taxes ...lineTax) saleLine {
	line := newLine(owner, 100000, "iva_19", taxes...)
	line.item.ListPriceCents = 50000
	line.item.Quantity, line.item.BaseQuantity = numeric("2"), numeric("2")
	line.item.CogsCents = 250100
	line.stock = []stockPick{pick(owner, nil, "2", "1250.5", 250100)}
	return line
}

func withRegime(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser, regime string) seededUser {
	t.Helper()

	params := fiscalProfileParams(owner.tenantID, "2026-06-01")
	params.TaxRegime = regime
	profile, err := store.New(tx).CreateFiscalProfile(ctx, params)
	if err != nil {
		t.Fatalf("create fiscal profile: %v", err)
	}
	owner.fiscalProfileID = profile.ID
	return owner
}

const (
	collectsIVA = "responsable_iva"
	noIVA       = "no_responsable"
)

// Exento and excluido both charge nothing, but only exento reports a 0% IVA, so
// a stored sale must keep them apart.
func TestSaleKeepsTheTaxTreatmentOfEachLine(t *testing.T) {
	pool := appPool(t)

	inc := func(base, amount int64) lineTax { return lineTax{code: "inc", base: &base, rate: "8", amount: amount} }
	tests := []struct {
		regime string
		lines  func(o seededUser) []saleLine
	}{
		{collectsIVA, func(o seededUser) []saleLine {
			return []saleLine{
				newLine(o, 100000, "excluido"),
				newLine(o, 100000, "exento", ivaTax(100000, "0", 0)),
				newLine(o, 100000, "iva_5", ivaTax(95238, "5", 4762)),
				newLine(o, 100000, "iva_19", ivaTax(84034, "19", 15966)),
				newLine(o, 100000, "inc", inc(92593, 7407)),
				bagLine(o, bagTax(2, 7000), ivaTax(72269, "19", 13731)),
			}
		}},
		{noIVA, func(o seededUser) []saleLine {
			return []saleLine{
				newLine(o, 100000, "excluido"),
				newLine(o, 100000, "exento"),
				newLine(o, 100000, "iva_5"),
				newLine(o, 100000, "iva_19"),
				newLine(o, 100000, "inc", inc(92593, 7407)),
				bagLine(o, bagTax(2, 7000)),
			}
		}},
	}
	for _, tt := range tests {
		t.Run(tt.regime, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := withRegime(ctx, t, tx, seedCheckout(ctx, t, tx, "taxes"), tt.regime)
				draft := newSale(owner, tt.lines(owner)...)
				requireSale(ctx, t, tx, draft, "")

				q := store.New(tx)
				items, err := q.ListSaleItems(ctx, store.ListSaleItemsParams{TenantID: owner.tenantID, SaleID: draft.sale.ID})
				if err != nil {
					t.Fatalf("ListSaleItems() error = %v", err)
				}
				rows, err := q.ListSaleItemTaxes(ctx, store.ListSaleItemTaxesParams{TenantID: owner.tenantID, SaleID: draft.sale.ID})
				if err != nil {
					t.Fatalf("ListSaleItemTaxes() error = %v", err)
				}
				if len(items) != len(draft.lines) {
					t.Fatalf("items = %d, want %d", len(items), len(draft.lines))
				}
				for i, want := range draft.lines {
					if items[i].TaxType != want.item.TaxType {
						t.Errorf("line %d tax_type = %s, want %s", i+1, items[i].TaxType, want.item.TaxType)
					}
					var got []store.SaleItemTax
					for _, row := range rows {
						if row.SaleItemID == items[i].ID {
							got = append(got, row)
						}
					}
					if len(got) != len(want.taxes) {
						t.Errorf("line %d (%s) has %d taxes, want %d", i+1, want.item.TaxType, len(got), len(want.taxes))
						continue
					}
					// Both sides are in tax_code order.
					for j, tax := range want.taxes {
						if got[j].TaxCode != tax.code || got[j].AmountCents != tax.amount || got[j].Rate.Valid != (tax.rate != "") {
							t.Errorf("line %d tax = %+v, want %+v", i+1, got[j], tax)
						}
						if tax.rate != "" {
							requireNumeric(ctx, t, tx, got[j].Rate, tax.rate)
						}
					}
				}
			})
		})
	}
}

// fractionLine sells 0.375 units with a fixed tax of 333 cents a unit, charged
// as amount.
func fractionLine(amount int64) func(seededUser) saleLine {
	return func(o seededUser) saleLine {
		line := newLine(o, 30000, "excluido", lineTax{code: "inc_bolsas", fixed: ptr(int64(333)), amount: amount})
		line.item.ListPriceCents = 80000
		line.item.Quantity, line.item.BaseQuantity = numeric("0.375"), numeric("0.375")
		line.item.CogsCents = 46894
		line.stock = []stockPick{pick(o, nil, "0.375", "1250.5", 46894)}
		return line
	}
}

func TestSaleTaxesMustMatchTheTaxType(t *testing.T) {
	pool := appPool(t)

	const (
		sums   = "sale_items_taxes_match"
		bases  = "sale_items_tax_bases_match"
		byType = "sale_items_taxes_match_type"
	)
	inc := lineTax{code: "inc", base: ptr(int64(92593)), rate: "8", amount: 7407}
	line := func(taxType string, taxes ...lineTax) func(seededUser) saleLine {
		return func(o seededUser) saleLine { return newLine(o, 100000, taxType, taxes...) }
	}
	tests := []struct {
		name, regime string
		line         func(o seededUser) saleLine
		constraint   string
	}{
		{"excluido with IVA at 0%", collectsIVA, line("excluido", ivaTax(100000, "0", 0)), byType},
		{"excluido with INC", collectsIVA, line("excluido", inc), byType},
		{"exento without IVA", collectsIVA, line("exento"), byType},
		{"exento with IVA at 19%", collectsIVA, line("exento", ivaTax(84034, "19", 15966)), byType},
		{"iva_19 without IVA", collectsIVA, line("iva_19"), byType},
		{"iva_19 at 0%", collectsIVA, line("iva_19", ivaTax(100000, "0", 0)), byType},
		{"iva_19 at 5%", collectsIVA, line("iva_19", ivaTax(95238, "5", 4762)), byType},
		{"iva_5 at 19%", collectsIVA, line("iva_5", ivaTax(84034, "19", 15966)), byType},
		{"inc without INC", collectsIVA, line("inc"), byType},
		{"iva_19 collected without being responsible", noIVA, line("iva_19", ivaTax(84034, "19", 15966)), byType},
		{"exento reported without being responsible", noIVA, line("exento", ivaTax(100000, "0", 0)), byType},
		{"iva_19 on a base of zero", collectsIVA, line("iva_19", ivaTax(0, "19", 0)), bases},
		{"iva_19 on a base off by one cent", collectsIVA, func(o seededUser) saleLine {
			l := newLine(o, 100000, "iva_19", ivaTax(84034, "19", 15966))
			*l.taxes[0].base++
			return l
		}, bases},
		{"exento on a base of zero", collectsIVA, line("exento", ivaTax(0, "0", 0)), bases},
		{"exento on another base", collectsIVA, line("exento", ivaTax(99999, "0", 0)), bases},
		{"inc on another base", collectsIVA, func(o seededUser) saleLine {
			l := newLine(o, 100000, "inc", inc)
			l.taxes[0].base = ptr(int64(92592))
			return l
		}, bases},
		{"fixed tax on a fraction, rounded", collectsIVA, fractionLine(125), ""}, // 124.875
		{"fixed tax on a fraction, rounded down", collectsIVA, fractionLine(124), sums},
		{"line tax off by one cent", collectsIVA, func(o seededUser) saleLine {
			l := newLine(o, 100000, "iva_19", ivaTax(84034, "19", 15966))
			l.taxes[0].amount++
			return l
		}, sums},
		{"fixed tax for one bag of two", collectsIVA, func(o seededUser) saleLine {
			return bagLine(o, ivaTax(78151, "19", 14849), bagTax(1, 7000))
		}, sums},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := withRegime(ctx, t, tx, seedCheckout(ctx, t, tx, "taxes"), tt.regime)
				requireSale(ctx, t, tx, newSale(owner, tt.line(owner)), tt.constraint)
			})
		})
	}
}

func TestSaleTotalsMatchItsLinesAndPayments(t *testing.T) {
	pool := appPool(t)

	const (
		items    = "sales_items_match"
		payments = "sales_payments_match"
		credit   = "sales_credit_needs_customer"
	)
	pay := func(d *saleDraft, method string, amount int64) store.CreateSalePaymentParams {
		return paymentParams(d.owner, d.sale.ID, method, amount)
	}
	tests := []struct {
		name       string
		mutate     func(d *saleDraft)
		constraint string
	}{
		{"mixed payment with cash rounding", func(d *saleDraft) {
			d.sale.CashRoundingCents = 1000
			d.payments = []store.CreateSalePaymentParams{pay(d, "nequi", 101000), pay(d, "cash", 150000)}
		}, ""},
		{"no lines", func(d *saleDraft) { d.lines = nil }, items},
		{"fewer lines than declared", func(d *saleDraft) { d.sale.LineCount = 2 }, items},
		{"subtotal and tax off by one cent", func(d *saleDraft) {
			d.sale.SubtotalCents++
			d.sale.TaxTotalCents--
		}, items},
		{"sale discount not split among lines", func(d *saleDraft) { d.sale.DiscountCents = 1 }, items},
		{"no payments", func(d *saleDraft) { d.payments = nil }, payments},
		{"underpaid", func(d *saleDraft) { d.payments[0] = pay(d, "cash", 249999) }, payments},
		{"overpaid", func(d *saleDraft) { d.payments = append(d.payments, pay(d, "nequi", 1)) }, payments},
		{"rounding without cash", func(d *saleDraft) {
			d.sale.CashRoundingCents = 2000
			d.payments[0] = pay(d, "nequi", 252000)
		}, payments},
		{"store_credit without a customer", func(d *saleDraft) { d.payments[0] = pay(d, "store_credit", 250000) }, credit},
		{"on_account without a customer", func(d *saleDraft) { d.payments[0] = pay(d, "on_account", 250000) }, credit},
		{"part on_account without a customer", func(d *saleDraft) {
			d.payments = []store.CreateSalePaymentParams{pay(d, "cash", 200000), pay(d, "on_account", 50000)}
		}, credit},
		{"store_credit with a customer", func(d *saleDraft) {
			d.sale.CustomerID = &d.owner.customerID
			d.payments[0] = pay(d, "store_credit", 250000)
		}, ""},
		{"on_account with a customer", func(d *saleDraft) {
			d.sale.CustomerID = &d.owner.customerID
			d.payments[0] = pay(d, "on_account", 250000)
		}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				draft := basicSale(seedCustomer(ctx, t, tx, seedCheckout(ctx, t, tx, "totals")))
				tt.mutate(&draft)
				requireSale(ctx, t, tx, draft, tt.constraint)
			})
		})
	}

	t.Run("line and sale discounts", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedCheckout(ctx, t, tx, "discounts")
			// $2,500 COP, less $400 on the line and $100 on the sale.
			line := newLine(owner, 200000, "iva_19", ivaTax(168067, "19", 31933))
			line.item.ListPriceCents = 250000
			line.item.DiscountCents, line.item.SaleDiscountCents = 40000, 10000
			requireSale(ctx, t, tx, newSale(owner, line), "")
		})
	})
}

func TestCashRoundingIsToFiftyPesos(t *testing.T) {
	pool := appPool(t)

	const rejected = "sales_payments_match"
	tests := []struct {
		name                     string
		total, nonCash, rounding int64
		constraint               string
	}{
		{"one cent", 1, 0, 4999, ""},
		{"below half of the first step", 2499, 0, 2501, ""},
		{"one cent below the first step", 4999, 0, 1, ""},
		{"first step", 5000, 0, 0, ""},
		{"exact", 250000, 0, 0, ""},
		{"remainder of 1", 250001, 0, -1, ""},
		{"remainder of 2499", 252499, 0, -2499, ""},
		{"remainder of 2500", 252500, 0, 2500, ""},
		{"remainder of 4999", 254999, 0, 1, ""},
		{"only the cash part", 250000, 97501, -2499, ""},
		{"one cent left in cash", 250000, 249999, 4999, ""},
		{"exact total rounded down", 250000, 0, -2499, rejected},
		{"exact total rounded up", 250000, 0, 4999, rejected},
		{"remainder of 2499 not rounded", 252499, 0, 0, rejected},
		{"remainder of 2499 rounded up", 252499, 0, 2501, rejected},
		{"remainder of 2500 rounded down", 252501, 0, -2499, rejected},
		{"one cent of cash with 4999 of rounding", 250000, 254998, 4999, rejected},
		{"cash on top of a paid total", 250000, 250000, 1, rejected},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if want := pos.RoundCash50Delta(tt.total - tt.nonCash); (tt.rounding == want) != (tt.constraint == "") {
				t.Fatalf("pos.RoundCash50Delta() = %d disagrees with this case", want)
			}
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedCheckout(ctx, t, tx, "rounding")
				draft := newSale(owner, newLine(owner, tt.total, "excluido"))
				draft.sale.CashRoundingCents = tt.rounding
				draft.payments = []store.CreateSalePaymentParams{
					paymentParams(owner, draft.sale.ID, "cash", tt.total-tt.nonCash+tt.rounding),
				}
				if tt.nonCash > 0 {
					draft.payments = append(draft.payments, paymentParams(owner, draft.sale.ID, "nequi", tt.nonCash))
				}
				requireSale(ctx, t, tx, draft, tt.constraint)
			})
		})
	}
}

// Stock cannot leave in the name of a sale without being on one of its lines.
func TestSaleMovementsMustBeAllocated(t *testing.T) {
	pool := appPool(t)

	for _, movementType := range []string{"sale_out", "adjustment_out"} {
		t.Run(movementType, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedSaleOwner(ctx, t, tx)
				params := movementParams(owner, movementType, "-1")
				params.SourceType, params.SourceID = ptr("sale"), &owner.saleID
				if _, err := store.New(tx).CreateMovement(ctx, params); err != nil {
					t.Fatalf("create movement: %v", err)
				}
				requireConstraint(t, checkComplete(ctx, tx), "inventory_movements_sale_allocated")
			})
		})
	}
}

// A free line leaves every total unchanged, so only line_count catches it.
// Each case commits, so it leaves one test tenant in the database.
func TestCommittedSaleAcceptsNoFreeLine(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name         string
		closeSession bool
		free         func(item *store.CreateSaleItemParams)
	}{
		{"zero price", false, func(i *store.CreateSaleItemParams) { i.ListPriceCents = 0 }},
		{"full discount", false, func(i *store.CreateSaleItemParams) { i.ListPriceCents, i.DiscountCents = 250000, 250000 }},
		{"zero price after closing", true, func(i *store.CreateSaleItemParams) { i.ListPriceCents = 0 }},
		{"full discount after closing", true, func(i *store.CreateSaleItemParams) { i.ListPriceCents, i.DiscountCents = 250000, 250000 }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			ctx := t.Context()
			owner := commitCheckout(ctx, t, beginAs(ctx, t, pool, uuid.Nil), "free-line")
			draft := basicSale(owner)
			tx := beginAs(ctx, t, pool, owner.tenantID)
			if _, _, err := draft.insert(ctx, store.New(tx)); err != nil {
				t.Fatalf("insert sale: %v", err)
			}
			if tt.closeSession {
				if _, err := tx.Exec(ctx, closeSessionSQL, owner.tenantID, owner.sessionID); err != nil {
					t.Fatalf("close session: %v", err)
				}
			}
			if err := tx.Commit(ctx); err != nil {
				t.Fatalf("commit: %v", err)
			}

			// The line is complete in itself: tax, allocation, and movement.
			line := newLine(owner, 0, "iva_19", ivaTax(0, "19", 0))
			line.item.SaleID, line.item.LineNumber = draft.sale.ID, 2
			tt.free(&line.item)
			tx = beginAs(ctx, t, pool, owner.tenantID)
			q := store.New(tx)
			item, err := q.CreateSaleItem(ctx, line.item)
			if err != nil {
				t.Fatalf("create sale item: %v", err)
			}
			if _, err := q.CreateSaleItemTax(ctx, line.taxes[0].params(owner, item.ID)); err != nil {
				t.Fatalf("create tax: %v", err)
			}
			if err := insertStock(ctx, q, item, line.stock); err != nil {
				t.Fatalf("insert stock: %v", err)
			}
			requireConstraint(t, tx.Commit(ctx), "sales_items_match")
		})
	}
}

func TestCompletedSaleAcceptsNoMoreRows(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name, constraint string
		insert           func(ctx context.Context, q *store.Queries, owner seededUser) error
	}{
		{"payment", "sales_payments_match", func(ctx context.Context, q *store.Queries, o seededUser) error {
			_, err := q.CreateSalePayment(ctx, paymentParams(o, o.saleID, "nequi", 1))
			return err
		}},
		{"tax", "sale_items_taxes_match", func(ctx context.Context, q *store.Queries, o seededUser) error {
			_, err := q.CreateSaleItemTax(ctx, bagTax(1, 7000).params(o, o.saleItemID))
			return err
		}},
		{"allocation", "sale_items_allocations_match", func(ctx context.Context, q *store.Queries, o seededUser) error {
			o.batchID = createBatch(ctx, t, q, o)
			movement, err := q.CreateMovement(ctx, movementParams(o, "sale_out", "-1"))
			if err != nil {
				return err
			}
			o.movementID = movement.ID
			_, err = q.CreateSaleItemAllocation(ctx, allocationParams(o))
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedSaleOwner(ctx, t, tx)
				if err := checkComplete(ctx, tx); err != nil {
					t.Fatalf("error = %v, want a complete sale", err)
				}
				if _, err := tx.Exec(ctx, "SET CONSTRAINTS ALL DEFERRED"); err != nil {
					t.Fatalf("defer constraints: %v", err)
				}
				if err := tt.insert(ctx, store.New(tx), owner); err != nil {
					t.Fatalf("insert: %v", err)
				}
				requireConstraint(t, checkComplete(ctx, tx), tt.constraint)
			})
		})
	}
}

func TestSaleMustMatchItsOpenSession(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name, code, constraint string
		prepare                func(ctx context.Context, tx pgx.Tx, owner seededUser, p *store.CreateSaleParams) error
	}{
		{"session of another register", pgForeignKeyViolation, "sales_session_fkey",
			func(ctx context.Context, tx pgx.Tx, owner seededUser, p *store.CreateSaleParams) error {
				q := store.New(tx)
				register, err := q.CreateCashRegister(ctx, registerParams(owner, "CAJA-2"))
				if err != nil {
					return err
				}
				session, err := q.CreateCashSession(ctx, sessionParams(owner, register.ID))
				p.SessionID = session.ID
				return err
			}},
		{"register of another location", pgForeignKeyViolation, "sales_register_location_fkey",
			func(ctx context.Context, tx pgx.Tx, owner seededUser, p *store.CreateSaleParams) error {
				location, err := store.New(tx).CreateLocation(ctx, store.CreateLocationParams{TenantID: owner.tenantID, Name: "Other"})
				p.LocationID = location.ID
				return err
			}},
		{"closed session", pgCheckViolation, "cash_register_sessions_closed_is_final",
			func(ctx context.Context, tx pgx.Tx, owner seededUser, _ *store.CreateSaleParams) error {
				_, err := tx.Exec(ctx, closeSessionSQL, owner.tenantID, owner.sessionID)
				return err
			}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedCheckout(ctx, t, tx, "session")
				params := saleParams(owner)
				if err := tt.prepare(ctx, tx, owner, &params); err != nil {
					t.Fatalf("prepare: %v", err)
				}
				_, err := store.New(tx).CreateSale(ctx, params)
				requirePgErrorOn(t, err, tt.code, tt.constraint)
			})
		})
	}

	t.Run("session of another tenant", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			attacker, victim := seedTwoTenants(ctx, t, tx)
			params := saleParams(attacker)
			params.SessionID = victim.sessionID
			_, err := store.New(tx).CreateSale(ctx, params)
			requirePgErrorOn(t, err, pgForeignKeyViolation, "sales_session_fkey")
		})
	})
}

// commitCheckout commits a tenant that is ready to sell.
func commitCheckout(ctx context.Context, t *testing.T, tx pgx.Tx, prefix string) seededUser {
	t.Helper()

	owner := seedCheckout(ctx, t, tx, prefix)
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return owner
}

// This test commits, so it leaves one test tenant in the database.
func TestIncompleteSaleCannotCommit(t *testing.T) {
	pool := appPool(t)
	ctx := t.Context()
	owner := commitCheckout(ctx, t, beginAs(ctx, t, pool, uuid.Nil), "incomplete")

	draft := basicSale(owner)
	draft.lines[0].stock = nil
	tx := beginAs(ctx, t, pool, owner.tenantID)
	if _, _, err := draft.insert(ctx, store.New(tx)); err != nil {
		t.Fatalf("insert sale: %v", err)
	}
	requireConstraint(t, tx.Commit(ctx), "sale_items_allocations_match")

	tx = beginAs(ctx, t, pool, owner.tenantID)
	if n := countRows(ctx, t, tx, "SELECT count(*) FROM sales"); n != 0 {
		t.Errorf("sales = %d, want 0", n)
	}
}

// This test commits, so it leaves one test tenant in the database.
func TestConcurrentSaleNumbersHaveNoGapsOrRepeats(t *testing.T) {
	pool := appPool(t)
	ctx := t.Context()
	owner := commitCheckout(ctx, t, beginAs(ctx, t, pool, uuid.Nil), "numbers")

	first := basicSale(owner)
	tx := beginAs(ctx, t, pool, owner.tenantID)
	if _, _, err := first.insert(ctx, store.New(tx)); err != nil {
		t.Fatalf("insert sale: %v", err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	const perKind = 10
	errRollback := errors.New("roll back")
	errs := make(chan error, 3*perKind)
	start := make(chan struct{})
	var wg sync.WaitGroup
	// sell inserts d and commits it, unless after is an error to roll back with.
	sell := func(d saleDraft, after, want error) {
		wg.Go(func() {
			<-start
			err := database.WithTenant(ctx, pool, owner.tenantID, func(tx pgx.Tx) error {
				if _, _, err := d.insert(ctx, store.New(tx)); err != nil {
					return err
				}
				return after
			})
			if !errors.Is(err, want) {
				errs <- fmt.Errorf("error = %w, want %w", err, want)
			}
		})
	}
	for range perKind {
		sell(basicSale(owner), nil, nil)
		sell(basicSale(owner), errRollback, errRollback)
		// A retry of the first sale takes a number and gives it back.
		retry := basicSale(owner)
		retry.sale.ClientSaleID = first.sale.ClientSaleID
		sell(retry, nil, pgx.ErrNoRows)
	}
	close(start)
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Errorf("concurrent sale: %v", err)
	}

	tx = beginAs(ctx, t, pool, owner.tenantID)
	rows, err := tx.Query(ctx, "SELECT sale_number FROM sales WHERE tenant_id = $1 ORDER BY sale_number", owner.tenantID)
	if err != nil {
		t.Fatalf("list sale numbers: %v", err)
	}
	got, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		t.Fatalf("list sale numbers: %v", err)
	}
	want := make([]int64, 1+perKind)
	for i := range want {
		want[i] = int64(i + 1)
	}
	if !slices.Equal(got, want) {
		t.Errorf("sale numbers = %v, want %v", got, want)
	}
	next, err := store.New(tx).NextSaleNumber(ctx, owner.tenantID)
	if err != nil || next != int64(len(want)+1) {
		t.Errorf("NextSaleNumber() = %d, %v; want %d", next, err, len(want)+1)
	}
}

// This test commits, so it leaves one test tenant in the database.
func TestSaleAndSessionClosingWaitForEachOther(t *testing.T) {
	pool := appPool(t)
	ctx := t.Context()
	owner := commitCheckout(ctx, t, beginAs(ctx, t, pool, uuid.Nil), "closing")

	// A closing waits for a sale in progress and then sees its cash.
	selling, closing := beginAs(ctx, t, pool, owner.tenantID), beginAs(ctx, t, pool, owner.tenantID)
	if _, _, err := basicSale(owner).insert(ctx, store.New(selling)); err != nil {
		t.Fatalf("insert sale: %v", err)
	}
	if err := waitsForCommit(ctx, t, selling, func() error {
		if _, err := store.New(closing).LockCashSession(ctx, store.LockCashSessionParams{
			TenantID: owner.tenantID, ID: owner.sessionID,
		}); err != nil {
			return err
		}
		var cash int64
		if err := closing.QueryRow(ctx, `SELECT COALESCE(sum(p.amount_cents), 0)
			FROM sale_payments AS p
			JOIN sales AS s ON s.tenant_id = p.tenant_id AND s.id = p.sale_id
			WHERE s.tenant_id = $1 AND s.session_id = $2 AND p.method = 'cash'`,
			owner.tenantID, owner.sessionID).Scan(&cash); err != nil {
			return err
		}
		if cash != 250000 {
			t.Errorf("cash sales at closing = %d, want 250000", cash)
		}
		_, err := closing.Exec(ctx, closeSessionSQL, owner.tenantID, owner.sessionID)
		return err
	}); err != nil {
		t.Fatalf("close session: %v", err)
	}

	// A sale that arrives during the closing waits and is rejected.
	late := beginAs(ctx, t, pool, owner.tenantID)
	err := waitsForCommit(ctx, t, closing, func() error {
		_, _, err := basicSale(owner).insert(ctx, store.New(late))
		return err
	})
	requireConstraint(t, err, "cash_register_sessions_closed_is_final")
}
