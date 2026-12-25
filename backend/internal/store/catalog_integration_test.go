package store_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// sharedBarcode is seeded in every tenant, so the matrix itself proves that
// two tenants may use the same barcode.
const sharedBarcode = "7701234567890"

var zeroQty = numeric("0")

// numeric parses a decimal literal; NUMERIC columns never go through floats.
func numeric(s string) pgtype.Numeric {
	var n pgtype.Numeric
	if err := n.Scan(s); err != nil {
		panic(err)
	}
	return n
}

// requireNumeric compares a NUMERIC value with a decimal literal in Postgres,
// so 10 and 10.000 are equal and no float rounding is involved.
func requireNumeric(ctx context.Context, t *testing.T, tx pgx.Tx, got pgtype.Numeric, want string) {
	t.Helper()

	var equal bool
	if err := tx.QueryRow(ctx, "SELECT $1::numeric = $2::numeric", got, want).Scan(&equal); err != nil {
		t.Fatalf("compare numeric: %v", err)
	}
	if !equal {
		t.Errorf("numeric = %+v, want %s", got, want)
	}
}

// presentationParams returns a valid IVA 19% unit presentation of owner's product.
func presentationParams(owner seededUser, name string, barcode *string) store.CreatePresentationParams {
	return store.CreatePresentationParams{
		TenantID:         owner.tenantID,
		ProductID:        owner.productID,
		Name:             name,
		ConversionFactor: numeric("1"),
		Barcode:          barcode,
		SalePriceCents:   250000,
		PriceIncludesTax: true,
		TaxType:          "iva_19",
		TaxRate:          numeric("19"),
	}
}

// seedCatalog adds one category, one product, and one presentation (with
// sharedBarcode) to owner's tenant and leaves the transaction scoped to it.
func seedCatalog(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	q := store.New(tx)

	category, err := q.CreateCategory(ctx, store.CreateCategoryParams{TenantID: owner.tenantID, Name: "Painkillers"})
	if err != nil {
		t.Fatalf("create category: %v", err)
	}
	owner.categoryID = category.ID

	product, err := q.CreateProduct(ctx, store.CreateProductParams{
		TenantID:   owner.tenantID,
		CategoryID: &category.ID,
		Name:       "Acetaminophen 500 mg",
		BaseUnit:   "unit",
		MinStock:   numeric("20"),
	})
	if err != nil {
		t.Fatalf("create product: %v", err)
	}
	owner.productID = product.ID

	barcode := sharedBarcode
	pres, err := q.CreatePresentation(ctx, presentationParams(owner, "Tablet x1", &barcode))
	if err != nil {
		t.Fatalf("create presentation: %v", err)
	}
	owner.presentationID = pres.ID
	return owner
}

func ptr[T any](v T) *T { return &v }

func TestBarcodeLookupResolvesExactPresentation(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		owner := seedUser(ctx, t, tx, "barcode-"+uuid.NewString()+"@example.com")
		q := store.New(tx)

		product, err := q.CreateProduct(ctx, store.CreateProductParams{
			TenantID: owner.tenantID, Name: "Ibuprofen 400 mg", BaseUnit: "unit", MinStock: zeroQty,
		})
		if err != nil {
			t.Fatalf("create product: %v", err)
		}
		owner.productID = product.ID

		presentations := []struct {
			name    string
			factor  string
			barcode *string
		}{
			{name: "Box x100", factor: "100", barcode: ptr("7700000000100")},
			{name: "Blister x10", factor: "10", barcode: ptr("7700000000010")},
			// Several presentations may have no barcode.
			{name: "Tablet x1", factor: "1"},
			{name: "Half tablet", factor: "0.5"},
		}
		for _, p := range presentations {
			params := presentationParams(owner, p.name, p.barcode)
			params.ConversionFactor = numeric(p.factor)
			if _, err := q.CreatePresentation(ctx, params); err != nil {
				t.Fatalf("create %s: %v", p.name, err)
			}
		}

		got, err := q.GetPresentationByBarcode(ctx, store.GetPresentationByBarcodeParams{
			TenantID: owner.tenantID, Barcode: ptr("7700000000010"),
		})
		if err != nil {
			t.Fatalf("lookup: %v", err)
		}
		if got.ProductID != product.ID || got.PresentationName != "Blister x10" || got.ProductName != "Ibuprofen 400 mg" {
			t.Errorf("lookup = %+v, want the Blister x10 of %s", got, product.ID)
		}
		requireNumeric(ctx, t, tx, got.ConversionFactor, "10")
		requireNumeric(ctx, t, tx, got.TaxRate, "19")

		list, err := q.ListPresentationsByProduct(ctx, store.ListPresentationsByProductParams{
			TenantID: owner.tenantID, ProductID: product.ID,
		})
		if err != nil {
			t.Fatalf("list presentations: %v", err)
		}
		if len(list) != len(presentations) {
			t.Fatalf("presentations = %d, want %d", len(list), len(presentations))
		}
		requireNumeric(ctx, t, tx, list[len(list)-1].ConversionFactor, "0.5")

		_, err = q.GetPresentationByBarcode(ctx, store.GetPresentationByBarcodeParams{
			TenantID: owner.tenantID, Barcode: ptr("0000000000000"),
		})
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("unknown barcode error = %v, want pgx.ErrNoRows", err)
		}
	})
}

func TestBarcodeIsUniqueOnlyWithinATenant(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		// Both tenants already hold sharedBarcode.
		attacker, victim := seedTwoTenants(ctx, t, tx)
		q := store.New(tx)

		got, err := q.GetPresentationByBarcode(ctx, store.GetPresentationByBarcodeParams{
			TenantID: attacker.tenantID, Barcode: ptr(sharedBarcode),
		})
		if err != nil {
			t.Fatalf("lookup: %v", err)
		}
		if got.ProductID != attacker.productID {
			t.Errorf("lookup resolved product %s, want the tenant's own %s (victim's is %s)",
				got.ProductID, attacker.productID, victim.productID)
		}

		_, err = q.CreatePresentation(ctx, presentationParams(attacker, "Duplicate", ptr(sharedBarcode)))
		requirePgError(t, err, pgUniqueViolation)
	})
}

func TestCatalogCannotReferenceAnotherTenantsRows(t *testing.T) {
	pool := appPool(t)

	t.Run("product to category", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			attacker, victim := seedTwoTenants(ctx, t, tx)

			_, err := store.New(tx).CreateProduct(ctx, store.CreateProductParams{
				TenantID: attacker.tenantID, CategoryID: &victim.categoryID,
				Name: "Cross ref", BaseUnit: "unit", MinStock: zeroQty,
			})
			requirePgError(t, err, pgForeignKeyViolation)
		})
	})

	t.Run("presentation to product", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			attacker, victim := seedTwoTenants(ctx, t, tx)

			params := presentationParams(attacker, "Cross ref", nil)
			params.ProductID = victim.productID
			_, err := store.New(tx).CreatePresentation(ctx, params)
			requirePgError(t, err, pgForeignKeyViolation)
		})
	})
}

func TestPresentationTaxRateMustMatchTaxType(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		taxType string
		rate    string
		valid   bool
	}{
		{taxType: "excluido", rate: "0", valid: true},
		{taxType: "exento", rate: "0", valid: true},
		{taxType: "iva_5", rate: "5", valid: true},
		{taxType: "iva_19", rate: "19", valid: true},
		{taxType: "inc", rate: "8", valid: true},
		{taxType: "inc", rate: "100", valid: true},
		{taxType: "excluido", rate: "19"},
		{taxType: "exento", rate: "5"},
		{taxType: "iva_5", rate: "19"},
		{taxType: "iva_19", rate: "5"},
		{taxType: "iva_19", rate: "0"},
		{taxType: "inc", rate: "0"},
		{taxType: "inc", rate: "100.01"},
		{taxType: "iva_16", rate: "16"},
	}

	for _, tt := range tests {
		t.Run(tt.taxType+" "+tt.rate, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				_, owner := seedTwoTenants(ctx, t, tx)
				setTenant(ctx, t, tx, owner.tenantID)

				params := presentationParams(owner, "Tax case", nil)
				params.TaxType = tt.taxType
				params.TaxRate = numeric(tt.rate)
				_, err := store.New(tx).CreatePresentation(ctx, params)
				if tt.valid {
					if err != nil {
						t.Fatalf("create: %v", err)
					}
					return
				}
				requirePgError(t, err, pgCheckViolation)
			})
		})
	}
}

func TestCatalogRejectsInvalidValues(t *testing.T) {
	pool := appPool(t)

	presentationCases := []struct {
		name   string
		mutate func(p *store.CreatePresentationParams)
	}{
		{name: "zero conversion factor", mutate: func(p *store.CreatePresentationParams) { p.ConversionFactor = zeroQty }},
		{name: "negative conversion factor", mutate: func(p *store.CreatePresentationParams) { p.ConversionFactor = numeric("-1") }},
		{name: "negative price", mutate: func(p *store.CreatePresentationParams) { p.SalePriceCents = -1 }},
		{name: "empty barcode", mutate: func(p *store.CreatePresentationParams) { p.Barcode = ptr("") }},
		{name: "padded barcode", mutate: func(p *store.CreatePresentationParams) { p.Barcode = ptr(" 7701 ") }},
		{name: "blank name", mutate: func(p *store.CreatePresentationParams) { p.Name = "  " }},
	}
	for _, tt := range presentationCases {
		t.Run("presentation "+tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				_, owner := seedTwoTenants(ctx, t, tx)
				setTenant(ctx, t, tx, owner.tenantID)

				params := presentationParams(owner, "Invalid", nil)
				tt.mutate(&params)
				_, err := store.New(tx).CreatePresentation(ctx, params)
				requirePgError(t, err, pgCheckViolation)
			})
		})
	}

	productCases := []struct {
		name   string
		mutate func(p *store.CreateProductParams)
	}{
		{name: "unknown base unit", mutate: func(p *store.CreateProductParams) { p.BaseUnit = "box" }},
		{name: "negative min stock", mutate: func(p *store.CreateProductParams) { p.MinStock = numeric("-0.001") }},
		{name: "blank name", mutate: func(p *store.CreateProductParams) { p.Name = " " }},
	}
	for _, tt := range productCases {
		t.Run("product "+tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedUser(ctx, t, tx, "invalid-"+uuid.NewString()+"@example.com")

				params := store.CreateProductParams{TenantID: owner.tenantID, Name: "Valid", BaseUnit: "kg", MinStock: zeroQty}
				tt.mutate(&params)
				_, err := store.New(tx).CreateProduct(ctx, params)
				requirePgError(t, err, pgCheckViolation)
			})
		})
	}
}

func TestDeletingCategoryUncategorizesProducts(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		_, owner := seedTwoTenants(ctx, t, tx)
		setTenant(ctx, t, tx, owner.tenantID)
		q := store.New(tx)

		n, err := q.DeleteCategory(ctx, store.DeleteCategoryParams{TenantID: owner.tenantID, ID: owner.categoryID})
		if err != nil || n != 1 {
			t.Fatalf("delete category = %d, %v; want 1, nil", n, err)
		}

		product, err := q.GetProduct(ctx, store.GetProductParams{TenantID: owner.tenantID, ID: owner.productID})
		if err != nil {
			t.Fatalf("get product: %v", err)
		}
		if product.CategoryID != nil || product.TenantID != owner.tenantID {
			t.Errorf("product after category delete: category %v, tenant %s; want nil, %s",
				product.CategoryID, product.TenantID, owner.tenantID)
		}
	})
}

func TestDeletingProductRemovesItsPresentations(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		// Catalog only: a product with stock movements cannot be deleted.
		owner := seedCatalog(ctx, t, tx, seedUser(ctx, t, tx, "delete-"+uuid.NewString()+"@example.com"))

		n, err := store.New(tx).DeleteProduct(ctx, store.DeleteProductParams{TenantID: owner.tenantID, ID: owner.productID})
		if err != nil || n != 1 {
			t.Fatalf("delete product = %d, %v; want 1, nil", n, err)
		}
		if got := countRows(ctx, t, tx, "SELECT count(*) FROM product_presentations WHERE tenant_id = $1", owner.tenantID); got != 0 {
			t.Errorf("presentations after product delete = %d, want 0", got)
		}
	})
}
