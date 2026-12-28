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

var samplePurchaseDate = time.Date(2026, time.December, 25, 0, 0, 0, 0, time.UTC)

// seedPurchase adds one supplier, one posted purchase, and one purchase item
// (reusing owner.movementID so the isolation matrix still sees exactly 1 row
// per table) and leaves the transaction scoped to owner.tenantID.
func seedPurchase(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	q := store.New(tx)

	nit := "900555111"
	sup, err := q.CreateSupplier(ctx, store.CreateSupplierParams{
		TenantID: owner.tenantID,
		Name:     "Distribuidora Andina SAS",
		Nit:      &nit,
	})
	if err != nil {
		t.Fatalf("create supplier: %v", err)
	}
	owner.supplierID = sup.ID

	inv := "FV-1001"
	pur, err := q.CreatePurchase(ctx, store.CreatePurchaseParams{
		TenantID:              owner.tenantID,
		ID:                    uuid.New(),
		SupplierID:            sup.ID,
		LocationID:            owner.locationID,
		SupplierInvoiceNumber: &inv,
		PurchasedOn:           pgtype.Date{Time: samplePurchaseDate, Valid: true},
		FiscalProfileID:       owner.fiscalProfileID, SubtotalCents: 1_250_500, TotalCents: 1_250_500,
		CreatedBy: owner.userID,
	})
	if err != nil {
		t.Fatalf("create purchase: %v", err)
	}
	owner.purchaseID = pur.ID

	if _, err := q.CreatePurchaseItem(ctx, store.CreatePurchaseItemParams{
		TenantID:         owner.tenantID,
		PurchaseID:       pur.ID,
		LineNumber:       1,
		ProductID:        owner.productID,
		PresentationID:   owner.presentationID,
		MovementID:       owner.movementID,
		Quantity:         numeric("10"),
		ConversionFactor: numeric("1"),
		BaseQuantity:     numeric("10"),
		UnitCostCents:    125_050,
		BaseUnitCost:     numeric("1250.5"),
		TaxType:          "excluido", TaxRate: numeric("0"), TaxBaseCents: 1_250_500, LineTotalCents: 1_250_500,
	}); err != nil {
		t.Fatalf("create purchase item: %v", err)
	}

	return owner
}

// seedPurchaseReversal reverses owner's purchase, on paper only, and leaves the
// transaction scoped to owner.tenantID.
func seedPurchaseReversal(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	if _, err := store.New(tx).CreatePurchaseReversal(ctx, reversalParams(owner)); err != nil {
		t.Fatalf("create purchase reversal: %v", err)
	}
	return owner
}

func reversalParams(owner seededUser) store.CreatePurchaseReversalParams {
	return store.CreatePurchaseReversalParams{
		TenantID: owner.tenantID, PurchaseID: owner.purchaseID, Reason: "wrong cost", CreatedBy: owner.userID,
	}
}

func expectPgErrorInSavepoint(ctx context.Context, t *testing.T, tx pgx.Tx, code string, fn func(pgx.Tx) error) {
	t.Helper()

	sp, err := tx.Begin(ctx)
	if err != nil {
		t.Fatalf("begin savepoint: %v", err)
	}
	defer func() { _ = sp.Rollback(ctx) }()
	requirePgError(t, fn(sp), code)
}

func TestPurchasingImmutabilityAndCrossTenantFKs(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		attacker, victim := seedTwoTenants(ctx, t, tx)

		// kipu_app cannot UPDATE or DELETE posted purchases, their items, or reversals.
		for _, sql := range []string{
			"UPDATE purchases SET total_cents = 0 WHERE tenant_id = $1",
			"DELETE FROM purchases WHERE tenant_id = $1",
			"UPDATE purchase_items SET line_total_cents = 0 WHERE tenant_id = $1",
			"DELETE FROM purchase_items WHERE tenant_id = $1",
			"UPDATE purchase_reversals SET reason = 'edited' WHERE tenant_id = $1",
			"DELETE FROM purchase_reversals WHERE tenant_id = $1",
		} {
			expectPgErrorInSavepoint(ctx, t, tx, pgInsufficientAccess, func(sp pgx.Tx) error {
				_, err := sp.Exec(ctx, sql, attacker.tenantID)
				return err
			})
		}

		// A purchase has at most one reversal, and only in its own tenant.
		expectPgErrorInSavepoint(ctx, t, tx, pgUniqueViolation, func(sp pgx.Tx) error {
			_, err := store.New(sp).CreatePurchaseReversal(ctx, reversalParams(attacker))
			return err
		})
		expectPgErrorInSavepoint(ctx, t, tx, pgForeignKeyViolation, func(sp pgx.Tx) error {
			params := reversalParams(attacker)
			params.PurchaseID = victim.purchaseID
			_, err := store.New(sp).CreatePurchaseReversal(ctx, params)
			return err
		})

		// Cross-tenant FK references fail with 23503.
		expectPgErrorInSavepoint(ctx, t, tx, pgForeignKeyViolation, func(sp pgx.Tx) error {
			_, err := store.New(sp).CreatePurchase(ctx, store.CreatePurchaseParams{
				TenantID:        attacker.tenantID,
				ID:              uuid.New(),
				SupplierID:      victim.supplierID,
				LocationID:      attacker.locationID,
				PurchasedOn:     pgtype.Date{Time: samplePurchaseDate, Valid: true},
				FiscalProfileID: attacker.fiscalProfileID, SubtotalCents: 0, TotalCents: 0,
				CreatedBy: attacker.userID,
			})
			return err
		})

		expectPgErrorInSavepoint(ctx, t, tx, pgForeignKeyViolation, func(sp pgx.Tx) error {
			_, err := store.New(sp).CreatePurchase(ctx, store.CreatePurchaseParams{
				TenantID:        attacker.tenantID,
				ID:              uuid.New(),
				SupplierID:      attacker.supplierID,
				LocationID:      victim.locationID,
				PurchasedOn:     pgtype.Date{Time: samplePurchaseDate, Valid: true},
				FiscalProfileID: attacker.fiscalProfileID, SubtotalCents: 0, TotalCents: 0,
				CreatedBy: attacker.userID,
			})
			return err
		})

		// Deleting a presentation that was referenced by a purchase_item fails.
		expectPgErrorInSavepoint(ctx, t, tx, pgForeignKeyViolation, func(sp pgx.Tx) error {
			_, err := store.New(sp).DeletePresentation(ctx, store.DeletePresentationParams{
				TenantID: attacker.tenantID,
				ID:       attacker.presentationID,
			})
			return err
		})
	})
}

func TestPurchaseItemConstraintsAndInvoiceUniqueness(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedPurchase(ctx, t, tx, seedStock(ctx, t, tx, seedCatalog(ctx, t, tx, seedUser(ctx, t, tx, "owner-"+uuid.NewString()+"@example.com"))))
		q := store.New(tx)

		// Create a second product + presentation in the same tenant to test
		// presentation-belongs-to-product FK enforcement.
		otherProd, err := q.CreateProduct(ctx, store.CreateProductParams{
			TenantID: owner.tenantID, Name: "Other Product", BaseUnit: "unit", MinStock: zeroQty,
		})
		if err != nil {
			t.Fatalf("create other product: %v", err)
		}
		otherPres, err := q.CreatePresentation(ctx, store.CreatePresentationParams{
			TenantID: owner.tenantID, ProductID: otherProd.ID, Name: "Unidad",
			ConversionFactor: numeric("1"), SalePriceCents: 100_000, PriceIncludesTax: true,
			TaxType: "excluido", TaxRate: numeric("0"),
		})
		if err != nil {
			t.Fatalf("create other presentation: %v", err)
		}

		// Create a fresh movement for testing purchase_items constraints.
		mov, err := q.CreateMovement(ctx, movementParams(owner, "purchase_in", "12"))
		if err != nil {
			t.Fatalf("create movement: %v", err)
		}

		// Presentation from another product in the same tenant fails with 23503.
		expectPgErrorInSavepoint(ctx, t, tx, pgForeignKeyViolation, func(sp pgx.Tx) error {
			_, err := store.New(sp).CreatePurchaseItem(ctx, store.CreatePurchaseItemParams{
				TenantID: owner.tenantID, PurchaseID: owner.purchaseID, LineNumber: 2,
				ProductID: owner.productID, PresentationID: otherPres.ID, MovementID: mov.ID,
				Quantity: numeric("1"), ConversionFactor: numeric("1"), BaseQuantity: numeric("1"),
				UnitCostCents: 100_000, BaseUnitCost: numeric("1000"), TaxType: "excluido", TaxRate: numeric("0"), TaxBaseCents: 100_000, LineTotalCents: 100_000,
			})
			return err
		})

		// Inexact base_quantity (quantity * conversion_factor != base_quantity) fails with 23514.
		expectPgErrorInSavepoint(ctx, t, tx, pgCheckViolation, func(sp pgx.Tx) error {
			_, err := store.New(sp).CreatePurchaseItem(ctx, store.CreatePurchaseItemParams{
				TenantID: owner.tenantID, PurchaseID: owner.purchaseID, LineNumber: 2,
				ProductID: owner.productID, PresentationID: owner.presentationID, MovementID: mov.ID,
				Quantity: numeric("2"), ConversionFactor: numeric("6"), BaseQuantity: numeric("11"),
				UnitCostCents: 100_000, BaseUnitCost: numeric("166.666667"), TaxType: "excluido", TaxRate: numeric("0"), TaxBaseCents: 200_000, LineTotalCents: 200_000,
			})
			return err
		})

		// Mismatched line_total_cents fails with 23514.
		expectPgErrorInSavepoint(ctx, t, tx, pgCheckViolation, func(sp pgx.Tx) error {
			_, err := store.New(sp).CreatePurchaseItem(ctx, store.CreatePurchaseItemParams{
				TenantID: owner.tenantID, PurchaseID: owner.purchaseID, LineNumber: 2,
				ProductID: owner.productID, PresentationID: owner.presentationID, MovementID: mov.ID,
				Quantity: numeric("2"), ConversionFactor: numeric("6"), BaseQuantity: numeric("12"),
				UnitCostCents: 100_000, BaseUnitCost: numeric("166.666667"), TaxType: "excluido", TaxRate: numeric("0"), TaxBaseCents: 199_999, LineTotalCents: 199_999,
			})
			return err
		})

		// Tax columns must agree with each other.
		valid := store.CreatePurchaseItemParams{
			TenantID: owner.tenantID, PurchaseID: owner.purchaseID, LineNumber: 2,
			ProductID: owner.productID, PresentationID: owner.presentationID, MovementID: mov.ID,
			Quantity: numeric("1"), ConversionFactor: numeric("1"), BaseQuantity: numeric("1"),
			UnitCostCents: 100_000, BaseUnitCost: numeric("1000"),
			TaxType: "iva_19", TaxRate: numeric("19"), TaxBaseCents: 100_000, TaxAmountCents: 19_000, LineTotalCents: 119_000,
		}
		for name, edit := range map[string]func(*store.CreatePurchaseItemParams){
			"rate of another type": func(p *store.CreatePurchaseItemParams) { p.TaxRate = numeric("5") },
			"unknown type":         func(p *store.CreatePurchaseItemParams) { p.TaxType = "iva_16" },
			"total":                func(p *store.CreatePurchaseItemParams) { p.LineTotalCents++ },
			"gross includes tax":   func(p *store.CreatePurchaseItemParams) { p.CostIncludesTax = true },
			"tax without rate": func(p *store.CreatePurchaseItemParams) {
				p.TaxType, p.TaxRate = "excluido", numeric("0")
			},
			"deductible inc": func(p *store.CreatePurchaseItemParams) {
				p.TaxType, p.TaxDeductible = "inc", true
			},
		} {
			t.Run(name, func(t *testing.T) {
				params := valid
				edit(&params)
				expectPgErrorInSavepoint(ctx, t, tx, pgCheckViolation, func(sp pgx.Tx) error {
					_, err := store.New(sp).CreatePurchaseItem(ctx, params)
					return err
				})
			})
		}
		expectPgErrorInSavepoint(ctx, t, tx, pgCheckViolation, func(sp pgx.Tx) error {
			_, err := store.New(sp).CreatePurchase(ctx, store.CreatePurchaseParams{
				TenantID: owner.tenantID, ID: uuid.New(), SupplierID: owner.supplierID, LocationID: owner.locationID,
				PurchasedOn: pgtype.Date{Time: samplePurchaseDate, Valid: true}, FiscalProfileID: owner.fiscalProfileID,
				SubtotalCents: 100, TaxTotalCents: 19, TotalCents: 100, CreatedBy: owner.userID,
			})
			return err
		})

		// Duplicate supplier invoice (case-insensitive) fails with 23505.
		dupInv := "fv-1001"
		expectPgErrorInSavepoint(ctx, t, tx, pgUniqueViolation, func(sp pgx.Tx) error {
			_, err := store.New(sp).CreatePurchase(ctx, store.CreatePurchaseParams{
				TenantID: owner.tenantID, ID: uuid.New(), SupplierID: owner.supplierID, LocationID: owner.locationID,
				SupplierInvoiceNumber: &dupInv,
				PurchasedOn:           pgtype.Date{Time: samplePurchaseDate, Valid: true},
				FiscalProfileID:       owner.fiscalProfileID, SubtotalCents: 0, TotalCents: 0, CreatedBy: owner.userID,
			})
			return err
		})

		// NULL invoice number is allowed multiple times for the same supplier.
		for range 2 {
			if _, err := q.CreatePurchase(ctx, store.CreatePurchaseParams{
				TenantID: owner.tenantID, ID: uuid.New(), SupplierID: owner.supplierID, LocationID: owner.locationID,
				PurchasedOn:     pgtype.Date{Time: samplePurchaseDate, Valid: true},
				FiscalProfileID: owner.fiscalProfileID, SubtotalCents: 0, TotalCents: 0, CreatedBy: owner.userID,
			}); err != nil {
				t.Fatalf("null invoice purchase failed: %v", err)
			}
		}

		// Same invoice number for a different supplier in the same tenant succeeds.
		sup2, err := q.CreateSupplier(ctx, store.CreateSupplierParams{
			TenantID: owner.tenantID, Name: "Proveedor Dos SAS",
		})
		if err != nil {
			t.Fatalf("create supplier 2: %v", err)
		}
		if _, err := q.CreatePurchase(ctx, store.CreatePurchaseParams{
			TenantID: owner.tenantID, ID: uuid.New(), SupplierID: sup2.ID, LocationID: owner.locationID,
			SupplierInvoiceNumber: &dupInv,
			PurchasedOn:           pgtype.Date{Time: samplePurchaseDate, Valid: true},
			FiscalProfileID:       owner.fiscalProfileID, SubtotalCents: 0, TotalCents: 0, CreatedBy: owner.userID,
		}); err != nil {
			t.Fatalf("same invoice on second supplier failed: %v", err)
		}

		// Movement from another product in the same tenant fails with 23503.
		otherMovParams := movementParams(owner, "purchase_in", "1")
		otherMovParams.ProductID = otherProd.ID
		otherMov, err := q.CreateMovement(ctx, otherMovParams)
		if err != nil {
			t.Fatalf("create other movement: %v", err)
		}
		expectPgErrorInSavepoint(ctx, t, tx, pgForeignKeyViolation, func(sp pgx.Tx) error {
			_, err := store.New(sp).CreatePurchaseItem(ctx, store.CreatePurchaseItemParams{
				TenantID: owner.tenantID, PurchaseID: owner.purchaseID, LineNumber: 2,
				ProductID: owner.productID, PresentationID: owner.presentationID, MovementID: otherMov.ID,
				Quantity: numeric("1"), ConversionFactor: numeric("1"), BaseQuantity: numeric("1"),
				UnitCostCents: 100_000, BaseUnitCost: numeric("1000"), TaxType: "excluido", TaxRate: numeric("0"), TaxBaseCents: 100_000, LineTotalCents: 100_000,
			})
			return err
		})

		// Verify GetPurchase, ListPurchasesFiltered, CountPurchasesFiltered, ListPurchaseItems,
		// GetSupplier, UpdateSupplier, ListSuppliersFiltered, CountSuppliersFiltered, and GetLocation.
		gotPur, err := q.GetPurchase(ctx, store.GetPurchaseParams{TenantID: owner.tenantID, ID: owner.purchaseID})
		if err != nil {
			t.Fatalf("GetPurchase: %v", err)
		}
		if gotPur.SupplierName != "Distribuidora Andina SAS" || gotPur.LocationName != "Main" || gotPur.CreatedByName != "Test Owner" {
			t.Fatalf("unexpected purchase joins: %+v", gotPur)
		}

		fromDate := pgtype.Date{Time: samplePurchaseDate, Valid: true}
		toDate := pgtype.Date{Time: samplePurchaseDate, Valid: true}
		listedPurs, err := q.ListPurchasesFiltered(ctx, store.ListPurchasesFilteredParams{
			TenantID: owner.tenantID, SupplierID: &owner.supplierID, LocationID: &owner.locationID,
			DateFrom: fromDate, DateTo: toDate, PageLimit: 10, PageOffset: 0,
		})
		if err != nil || len(listedPurs) != 3 {
			t.Fatalf("ListPurchasesFiltered = (%d rows, %v), want 3", len(listedPurs), err)
		}
		purCount, err := q.CountPurchasesFiltered(ctx, store.CountPurchasesFilteredParams{
			TenantID: owner.tenantID, SupplierID: &owner.supplierID, LocationID: &owner.locationID,
			DateFrom: fromDate, DateTo: toDate,
		})
		if err != nil || purCount != 3 {
			t.Fatalf("CountPurchasesFiltered = (%d, %v), want 3", purCount, err)
		}

		items, err := q.ListPurchaseItems(ctx, store.ListPurchaseItemsParams{TenantID: owner.tenantID, PurchaseID: owner.purchaseID})
		if err != nil || len(items) != 1 || items[0].ProductName != "Acetaminophen 500 mg" || items[0].PresentationName != "Tablet x1" {
			t.Fatalf("ListPurchaseItems = (%+v, %v)", items, err)
		}

		gotSup, err := q.GetSupplier(ctx, store.GetSupplierParams{TenantID: owner.tenantID, ID: owner.supplierID})
		if err != nil || gotSup.Name != "Distribuidora Andina SAS" {
			t.Fatalf("GetSupplier = (%+v, %v)", gotSup, err)
		}
		updatedSup, err := q.UpdateSupplier(ctx, store.UpdateSupplierParams{
			TenantID: owner.tenantID, ID: owner.supplierID, Name: "Distribuidora Andina Actualizada",
			Nit: gotSup.Nit, IsActive: false,
		})
		if err != nil || updatedSup.IsActive || updatedSup.Name != "Distribuidora Andina Actualizada" {
			t.Fatalf("UpdateSupplier = (%+v, %v)", updatedSup, err)
		}

		sups, err := q.ListSuppliersFiltered(ctx, store.ListSuppliersFilteredParams{
			TenantID: owner.tenantID, IsActive: ptr(false), QPatterns: []string{"%900555111%"}, PageLimit: 10, PageOffset: 0,
		})
		if err != nil || len(sups) != 1 || sups[0].ID != owner.supplierID {
			t.Fatalf("ListSuppliersFiltered = (%+v, %v)", sups, err)
		}
		supCount, err := q.CountSuppliersFiltered(ctx, store.CountSuppliersFilteredParams{
			TenantID: owner.tenantID, IsActive: ptr(false), QPatterns: []string{"%900555111%"},
		})
		if err != nil || supCount != 1 {
			t.Fatalf("CountSuppliersFiltered = (%d, %v), want 1", supCount, err)
		}

		loc, err := q.GetLocation(ctx, store.GetLocationParams{TenantID: owner.tenantID, ID: owner.locationID})
		if err != nil || loc.Name != "Main" {
			t.Fatalf("GetLocation = (%+v, %v)", loc, err)
		}
	})
}
