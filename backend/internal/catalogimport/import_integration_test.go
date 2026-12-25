package catalogimport_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/catalog"
	"github.com/KarloZ7715/kipu/backend/internal/catalogimport"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const testDatabaseURLEnv = "KIPU_TEST_DATABASE_URL"

func appPool(t *testing.T, maxConns int32) *pgxpool.Pool {
	t.Helper()

	url := os.Getenv(testDatabaseURLEnv)
	if url == "" {
		t.Skipf("%s is not set; skipping database integration test", testDatabaseURLEnv)
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatalf("parse config: %v", err)
	}
	if maxConns > 0 {
		cfg.MaxConns = maxConns
	}
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func rolledBack(t *testing.T, pool *pgxpool.Pool) pgx.Tx {
	t.Helper()

	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.WithoutCancel(t.Context())) })
	return tx
}

type tenantFixture struct {
	tenantID   uuid.UUID
	userID     uuid.UUID
	locationID uuid.UUID
}

func seedTenant(t *testing.T, db database.Beginner) tenantFixture {
	t.Helper()

	ctx := t.Context()
	f := tenantFixture{tenantID: uuid.New()}
	err := database.WithTenant(ctx, db, f.tenantID, func(tx pgx.Tx) error {
		q := store.New(tx)
		if _, err := q.CreateTenant(ctx, store.CreateTenantParams{
			ID: f.tenantID, Nit: "900123456", LegalName: "Import Test SAS", TaxRegime: "responsable_iva",
		}); err != nil {
			return err
		}
		loc, err := q.CreateLocation(ctx, store.CreateLocationParams{
			TenantID: f.tenantID, Name: "Sede Principal",
		})
		if err != nil {
			return err
		}
		f.locationID = loc.ID
		user, err := q.CreateUser(ctx, store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
			TenantID: f.tenantID, FullName: "Owner", Role: "owner", PasswordHash: "not-a-hash",
		})
		if err != nil {
			return err
		}
		f.userID = user.ID
		return nil
	})
	if err != nil {
		t.Fatalf("seedTenant: %v", err)
	}
	return f
}

func (f tenantFixture) ctx(t *testing.T) context.Context {
	return auth.WithPrincipal(t.Context(), auth.Principal{
		TenantID: f.tenantID,
		UserID:   f.userID,
		Role:     "owner",
	})
}

func TestValidateAndCommitMultiPresentationWithInitialStock(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seedTenant(t, tx)

	// Product "Agua 600 ml" has 2 rows:
	//   Row 2: Paca x24, stock=2 pacas (48 units), cost=$24.000/paca ($1.000/unit)
	//   Row 3: Unidad (inherits category & base_unit), stock=12 units, cost=$1.200/unit
	// Weighted avg_cost = (48*1000 + 12*1200) / 60 = 62400 / 60 = $1.040/unit = 1_040_000_000 micros.
	// Also verifies "Piña" and "Pina" remain distinct products.
	csvData := []byte(
		"Nombre;Categoría;Unidad base;Presentación;Factor;Código de barras;Precio venta;IVA;Costo inicial;Stock inicial\n" +
			"Agua 600 ml;Bebidas;unit;Paca x24;24;7701234567891;48.000;Excluido;24.000;2\n" +
			"Agua 600 ml;;;Unidad;1;7701234567890;2.500;Excluido;1.200;12\n" +
			"Piña;Frutas;kg;;;7701234567892;4.500;Exento;2.500;10\n" +
			"Pina;Frutas;unit;;;7701234567893;3.000;19%;1.500;0\n",
	)

	report, err := catalogimport.Validate(f.ctx(t), tx, f.tenantID, csvData)
	if err != nil {
		t.Fatalf("Validate: %v", err)
	}
	if !report.Valid || report.ErrorCount != 0 {
		t.Fatalf("report invalid: %+v", report.Errors)
	}
	if report.Summary.Products != 3 || report.Summary.Presentations != 4 || len(report.Summary.NewCategories) != 2 || report.Summary.ProductsWithStock != 2 {
		t.Fatalf("unexpected summary: %+v", report.Summary)
	}

	res, err := catalogimport.Commit(f.ctx(t), tx, f.tenantID, csvData)
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if res.CategoriesCreated != 2 || res.ProductsCreated != 3 || res.PresentationsCreated != 4 || res.MovementsCreated != 3 || res.BalancesCreated != 3 {
		t.Fatalf("unexpected commit result: %+v", res)
	}

	// Verify Agua 600 ml balance and weighted average cost in Postgres.
	var qtyMilli, avgCostMicros int64
	var movCount int
	err = database.WithTenant(f.ctx(t), tx, f.tenantID, func(inner pgx.Tx) error {
		if err := inner.QueryRow(f.ctx(t), `
SELECT (sb.quantity * 1000)::bigint, (sb.avg_cost * 1000000)::bigint
FROM stock_balances sb
JOIN products p ON p.tenant_id = sb.tenant_id AND p.id = sb.product_id
WHERE sb.tenant_id = $1 AND p.name = 'Agua 600 ml'`, f.tenantID).Scan(&qtyMilli, &avgCostMicros); err != nil {
			return err
		}
		return inner.QueryRow(f.ctx(t), `
SELECT count(*)
FROM inventory_movements im
JOIN products p ON p.tenant_id = im.tenant_id AND p.id = im.product_id
WHERE im.tenant_id = $1 AND p.name = 'Agua 600 ml' AND im.movement_type = 'initial_stock' AND im.created_by = $2`,
			f.tenantID, f.userID).Scan(&movCount)
	})
	if err != nil {
		t.Fatalf("verify Agua balance: %v", err)
	}
	if qtyMilli != 60_000 || avgCostMicros != 1_040_000_000 || movCount != 2 {
		t.Fatalf("Agua stock = (qty=%d, avg=%d, movs=%d), want (60000, 1040000000, 2)", qtyMilli, avgCostMicros, movCount)
	}
}

func TestCommitRollsBackAtomicallyOnInvalidRows(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seedTenant(t, tx)

	// Seed one existing product + barcode to verify DB duplicate checks.
	bc := "7709999999999"
	if _, err := catalog.CreateProduct(f.ctx(t), tx, f.tenantID, catalog.ProductInput{
		Name: "Existente", BaseUnit: "unit", IsActive: true,
	}, []catalog.PresentationInput{{
		Name: "Unidad", ConversionFactor: "1", Barcode: &bc,
		SalePriceCents: 100_000, PriceIncludesTax: true, TaxType: "excluido", TaxRate: "0", IsActive: true,
	}}); err != nil {
		t.Fatalf("seed existing: %v", err)
	}

	// Row 2 is valid; rows 3-6 have distinct errors.
	csvData := []byte(
		"Nombre;Categoría;Unidad base;Presentación;Factor;Código de barras;Precio venta;IVA;Costo inicial;Stock inicial\n" +
			"Valido;NuevaCat;unit;;;7701111111111;2.000;Excluido;1.000;5\n" +
			"DupBarcodeFile;NuevaCat;unit;;;7701111111111;2.000;Excluido;1.000;5\n" +
			"DupBarcodeDB;NuevaCat;unit;;;7709999999999;-500;0;1.000;5\n" +
			"Existente;NuevaCat;unit;;;;2.000;Excluido;;5\n",
	)

	_, err := catalogimport.Commit(f.ctx(t), tx, f.tenantID, csvData)
	var conflict *catalogimport.ConflictError
	if !errors.As(err, &conflict) {
		t.Fatalf("err = %v, want *ConflictError", err)
	}
	if conflict.Report.Valid || conflict.Report.ErrorCount < 5 {
		t.Fatalf("expected >=5 errors, got %+v", conflict.Report.Errors)
	}

	// Verify nothing from row 2 ("Valido" or "NuevaCat") was persisted.
	cats, err := catalog.ListCategories(f.ctx(t), tx, f.tenantID)
	if err != nil {
		t.Fatalf("ListCategories: %v", err)
	}
	if len(cats) != 0 {
		t.Fatalf("expected 0 categories after rollback, got %d", len(cats))
	}
}

func TestConcurrentDoubleCommitSerializesCleanly(t *testing.T) {
	pool := appPool(t, 4)
	f := seedTenant(t, pool)

	csvData := []byte(
		"Nombre;Categoría;Unidad base;Presentación;Factor;Código de barras;Precio venta;IVA;Costo inicial;Stock inicial\n" +
			"Cafe Doble Click;Despensa;unit;;;7708888888888;12.000;5%;8.000;10\n",
	)

	start := make(chan struct{})
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			_, err := catalogimport.Commit(f.ctx(t), pool, f.tenantID, csvData)
			errs <- err
		}()
	}
	close(start)
	wg.Wait()
	close(errs)

	var okCount, conflictCount int
	for err := range errs {
		switch {
		case err == nil:
			okCount++
		case errors.As(err, new(*catalogimport.ConflictError)):
			conflictCount++
		default:
			t.Fatalf("unexpected error: %v", err)
		}
	}
	if okCount != 1 || conflictCount != 1 {
		t.Fatalf("got ok=%d conflict=%d, want 1 and 1", okCount, conflictCount)
	}
}

func TestCommit1000ProductsFromXLSXUnder10Seconds(t *testing.T) {
	tx := rolledBack(t, appPool(t, 0))
	f := seedTenant(t, tx)

	// Build a realistic 1,000-product XLSX file from the generated template.
	tpl, err := catalogimport.GenerateXLSX()
	if err != nil {
		t.Fatalf("GenerateXLSX: %v", err)
	}
	wb, err := excelize.OpenReader(bytes.NewReader(tpl))
	if err != nil {
		t.Fatalf("OpenReader: %v", err)
	}
	for i := range 1000 {
		cell := fmt.Sprintf("A%d", i+2)
		cat := fmt.Sprintf("Categoria %d", i%10)
		barcode := fmt.Sprintf("7701000%06d", i)
		if err := wb.SetSheetRow(catalogimport.SheetDataName, cell, &[]any{
			fmt.Sprintf("Item %04d", i),
			cat,
			"unit",
			"Unidad",
			1,
			barcode,
			2500 + i*10,
			"19%",
			1500 + i*5,
			10 + (i % 50),
		}); err != nil {
			t.Fatalf("SetSheetRow %d: %v", i, err)
		}
	}
	var buf bytes.Buffer
	if err := wb.Write(&buf); err != nil {
		t.Fatalf("Write XLSX: %v", err)
	}
	_ = wb.Close()

	start := time.Now()
	res, err := catalogimport.Commit(f.ctx(t), tx, f.tenantID, buf.Bytes())
	elapsed := time.Since(start)
	if err != nil {
		t.Fatalf("Commit 1000 products: %v", err)
	}
	if res.ProductsCreated != 1000 || res.PresentationsCreated != 1000 || res.MovementsCreated != 1000 || res.BalancesCreated != 1000 || res.CategoriesCreated != 10 {
		t.Fatalf("unexpected commit result: %+v", res)
	}
	t.Logf("1,000 products XLSX commit completed in %v", elapsed)
	if elapsed >= 10*time.Second {
		t.Fatalf("import took %v, exceeds 10s acceptance criterion", elapsed)
	}
}
