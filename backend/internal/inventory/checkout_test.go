package inventory_test

import (
	"context"
	"fmt"
	"math/big"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/inventory"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// checkout is what a fixture needs to commit whole sales: the database rejects
// at commit stock that left for a sale without being on one of its lines.
type checkout struct {
	fixture
	registerID, sessionID, fiscalProfileID uuid.UUID
	presentations                          map[uuid.UUID]uuid.UUID // by product
}

func milli(v int64) pgtype.Numeric {
	return pgtype.Numeric{Int: big.NewInt(v), Exp: -3, Valid: true}
}

func (f fixture) openCheckout(t *testing.T, db database.Beginner) checkout {
	t.Helper()
	c := checkout{fixture: f, presentations: make(map[uuid.UUID]uuid.UUID, len(f.products))}
	f.must(t, db, func(ctx context.Context, tx pgx.Tx) error {
		q := store.New(tx)
		profile, err := q.CreateFiscalProfile(ctx, store.CreateFiscalProfileParams{
			TenantID:     f.tenantID,
			ValidFrom:    pgtype.Date{Time: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC), Valid: true},
			DocumentType: "nit", DocumentNumber: "900123456", LegalName: "Test Store SAS",
			TaxRegime: "responsable_iva", RutResponsibilities: []string{}, //nolint:misspell // Colombian DIAN enum value
			InvoicingObligation: "unknown", IssuanceMode: "internal",
		})
		if err != nil {
			return fmt.Errorf("create fiscal profile: %w", err)
		}
		register, err := q.CreateCashRegister(ctx, store.CreateCashRegisterParams{
			TenantID: f.tenantID, LocationID: f.locationID, Code: "CAJA-1", Name: "Main",
		})
		if err != nil {
			return fmt.Errorf("create cash register: %w", err)
		}
		session, err := q.CreateCashSession(ctx, store.CreateCashSessionParams{
			TenantID: f.tenantID, RegisterID: register.ID, OpenedBy: f.userID,
		})
		if err != nil {
			return fmt.Errorf("open cash session: %w", err)
		}
		c.fiscalProfileID, c.registerID, c.sessionID = profile.ID, register.ID, session.ID
		for _, productID := range f.products {
			presentation, err := q.CreatePresentation(ctx, store.CreatePresentationParams{
				TenantID: f.tenantID, ProductID: productID, Name: "Unit",
				ConversionFactor: milli(1_000), TaxType: "excluido", TaxRate: milli(0),
			})
			if err != nil {
				return fmt.Errorf("create presentation: %w", err)
			}
			c.presentations[productID] = presentation.ID
		}
		return nil
	})
	return c
}

// sell commits a free sale of lines. It takes the stock first, so concurrent
// sales meet at the stock locks and not at the sale counter.
func (c checkout) sell(t *testing.T, db database.Beginner, lines ...inventory.SaleLine) error {
	t.Helper()
	return c.do(t, db, func(ctx context.Context, tx pgx.Tx) error {
		saleID := uuid.New()
		allocations, err := inventory.SellStock(ctx, tx, saleID, lines)
		if err != nil {
			return err
		}
		q := store.New(tx)
		number, err := q.NextSaleNumber(ctx, c.tenantID)
		if err != nil {
			return fmt.Errorf("take sale number: %w", err)
		}
		if _, err := q.CreateSale(ctx, store.CreateSaleParams{
			TenantID: c.tenantID, ID: saleID, ClientSaleID: uuid.New(), RequestHash: make([]byte, 32),
			SaleNumber: number, LineCount: int32(len(lines)), //nolint:gosec // G115: a handful of lines.
			LocationID: c.locationID, RegisterID: c.registerID, SessionID: c.sessionID,
			FiscalProfileID: c.fiscalProfileID, OccurredAt: time.Now(), CreatedBy: c.userID,
		}); err != nil {
			return fmt.Errorf("create sale: %w", err)
		}
		for i, line := range lines {
			if err := c.createLine(ctx, q, saleID, i, line, allocations); err != nil {
				return fmt.Errorf("line %d: %w", i, err)
			}
		}
		return nil
	})
}

func (c checkout) createLine(ctx context.Context, q *store.Queries, saleID uuid.UUID, index int, line inventory.SaleLine, sold []inventory.SaleAllocation) error {
	var allocations []store.CreateSaleItemAllocationParams
	var cogs int64
	for _, s := range sold {
		if s.Line != index {
			continue
		}
		// Thousandths times millionths of a peso, to cents.
		cents := (s.QtyMilli*s.UnitCostMicros + 5_000_000) / 10_000_000
		cogs += cents
		allocations = append(allocations, store.CreateSaleItemAllocationParams{
			TenantID: c.tenantID, ProductID: line.ProductID, BatchID: s.BatchID, MovementID: s.MovementID,
			BaseQuantity: milli(s.QtyMilli), CogsCents: cents,
		})
	}
	item, err := q.CreateSaleItem(ctx, store.CreateSaleItemParams{
		TenantID: c.tenantID, SaleID: saleID, LineNumber: int32(index + 1), //nolint:gosec // G115: a handful of lines.
		ProductID: line.ProductID, PresentationID: c.presentations[line.ProductID],
		ProductName: "Product", PresentationName: "Unit",
		ConversionFactor: milli(1_000), Quantity: milli(line.QtyMilli), BaseQuantity: milli(line.QtyMilli),
		TaxType: "excluido", CogsCents: cogs,
	})
	if err != nil {
		return err
	}
	for _, allocation := range allocations {
		allocation.SaleItemID = item.ID
		if _, err := q.CreateSaleItemAllocation(ctx, allocation); err != nil {
			return err
		}
	}
	return nil
}
