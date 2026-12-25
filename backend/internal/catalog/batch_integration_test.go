package catalog_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/catalog"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const testDatabaseURLEnv = "KIPU_TEST_DATABASE_URL"

func rolledBackCatalogTx(t *testing.T) pgx.Tx {
	t.Helper()

	url := os.Getenv(testDatabaseURLEnv)
	if url == "" {
		t.Skipf("%s is not set; skipping database integration test", testDatabaseURLEnv)
	}
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) })
	return tx
}

func seedTenant(t *testing.T, db database.Beginner) uuid.UUID {
	t.Helper()

	tenantID := uuid.New()
	err := database.WithTenant(t.Context(), db, tenantID, func(tx pgx.Tx) error {
		_, err := store.New(tx).CreateTenant(t.Context(), store.CreateTenantParams{
			ID: tenantID, Nit: "900123456", LegalName: "Batch Test SAS", TaxRegime: "responsable_iva",
		})
		return err
	})
	if err != nil {
		t.Fatalf("seed tenant: %v", err)
	}
	return tenantID
}

func strPtr(s string) *string { return &s }

func TestBatchCreatePersistsCategoriesProductsAndPresentations(t *testing.T) {
	tx := rolledBackCatalogTx(t)
	tenantID := seedTenant(t, tx)

	catID := uuid.New()
	prodID := uuid.New()
	presUnitID := uuid.New()
	presBoxID := uuid.New()

	err := database.WithTenant(t.Context(), tx, tenantID, func(inner pgx.Tx) error {
		return catalog.BatchCreate(
			t.Context(),
			inner,
			tenantID,
			[]catalog.BatchCategoryInput{{ID: catID, Name: "Bebidas"}},
			[]catalog.BatchProductInput{{
				ID: prodID,
				Input: catalog.ProductInput{
					CategoryID: &catID,
					Name:       "Agua 600 ml",
					BaseUnit:   "unit",
					MinStock:   "0",
					IsActive:   true,
				},
			}},
			[]catalog.BatchPresentationInput{
				{
					ID:        presUnitID,
					ProductID: prodID,
					Input: catalog.PresentationInput{
						Name:             "Unidad",
						ConversionFactor: "1",
						Barcode:          strPtr("7701234567890"),
						SalePriceCents:   250_000,
						PriceIncludesTax: true,
						TaxType:          "excluido",
						TaxRate:          "0",
						IsActive:         true,
					},
				},
				{
					ID:        presBoxID,
					ProductID: prodID,
					Input: catalog.PresentationInput{
						Name:             "Paca x24",
						ConversionFactor: "24",
						Barcode:          strPtr("7701234567891"),
						SalePriceCents:   5_400_000,
						PriceIncludesTax: true,
						TaxType:          "excluido",
						TaxRate:          "0",
						IsActive:         true,
					},
				},
			},
		)
	})
	if err != nil {
		t.Fatalf("BatchCreate: %v", err)
	}

	detail, err := catalog.GetProduct(t.Context(), tx, tenantID, prodID)
	if err != nil {
		t.Fatalf("GetProduct: %v", err)
	}
	if detail.CategoryID == nil || *detail.CategoryID != catID {
		t.Fatalf("CategoryID = %v, want %s", detail.CategoryID, catID)
	}
	if len(detail.Presentations) != 2 {
		t.Fatalf("got %d presentations, want 2", len(detail.Presentations))
	}
}

func TestBatchCreateReportsConflictIndexOnDuplicateBarcode(t *testing.T) {
	tx := rolledBackCatalogTx(t)
	tenantID := seedTenant(t, tx)

	_, err := catalog.CreateProduct(t.Context(), tx, tenantID, catalog.ProductInput{
		Name:     "Existing",
		BaseUnit: "unit",
		IsActive: true,
	}, []catalog.PresentationInput{{
		Name:             "Unidad",
		ConversionFactor: "1",
		Barcode:          strPtr("7700000000001"),
		SalePriceCents:   100_000,
		PriceIncludesTax: true,
		TaxType:          "excluido",
		TaxRate:          "0",
		IsActive:         true,
	}})
	if err != nil {
		t.Fatalf("seed existing: %v", err)
	}

	prodID := uuid.New()
	err = database.WithTenant(t.Context(), tx, tenantID, func(inner pgx.Tx) error {
		return catalog.BatchCreate(
			t.Context(),
			inner,
			tenantID,
			nil,
			[]catalog.BatchProductInput{{
				ID:    prodID,
				Input: catalog.ProductInput{Name: "New", BaseUnit: "unit", IsActive: true},
			}},
			[]catalog.BatchPresentationInput{
				{
					ID:        uuid.New(),
					ProductID: prodID,
					Input: catalog.PresentationInput{
						Name:             "Unidad",
						ConversionFactor: "1",
						Barcode:          strPtr("7700000000002"),
						SalePriceCents:   100_000,
						PriceIncludesTax: true,
						TaxType:          "excluido",
						TaxRate:          "0",
						IsActive:         true,
					},
				},
				{
					ID:        uuid.New(),
					ProductID: prodID,
					Input: catalog.PresentationInput{
						Name:             "Caja",
						ConversionFactor: "12",
						Barcode:          strPtr("7700000000001"),
						SalePriceCents:   1_100_000,
						PriceIncludesTax: true,
						TaxType:          "excluido",
						TaxRate:          "0",
						IsActive:         true,
					},
				},
			},
		)
	})

	var conflict *catalog.BatchConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("err = %v, want *BatchConflictError", err)
	}
	if conflict.Kind != "presentation" || conflict.Index != 1 || !errors.Is(conflict, catalog.ErrDuplicateBarcode) {
		t.Fatalf("conflict = %+v, want presentation[1] ErrDuplicateBarcode", conflict)
	}
}
