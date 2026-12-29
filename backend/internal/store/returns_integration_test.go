package store_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// saleReturnParams returns half of the sale of saleParams, in owner's session.
func saleReturnParams(owner seededUser) store.CreateSaleReturnParams {
	return store.CreateSaleReturnParams{
		TenantID: owner.tenantID, ID: uuid.New(), RequestHash: make([]byte, 32), SaleID: owner.saleID,
		Sequence: 1, Kind: "return", LocationID: owner.locationID, RegisterID: owner.registerID, SessionID: owner.sessionID,
		Reason: "Damaged", SubtotalCents: 105042, TaxTotalCents: 19958, TotalCents: 125000, CreatedBy: owner.userID,
	}
}

func saleReturnItemParams(owner seededUser) store.CreateSaleReturnItemParams {
	return store.CreateSaleReturnItemParams{
		TenantID: owner.tenantID, ReturnID: owner.saleReturnID, SaleItemID: owner.saleItemID, AllocationID: owner.allocationID,
		Destination: "restock", BaseQuantity: numeric("0.5"), TaxBaseCents: 105042, TaxAmountCents: 19958, TotalCents: 125000,
		MovementID: owner.movementID,
	}
}

func saleRefundParams(owner seededUser) store.CreateSaleReturnRefundParams {
	return store.CreateSaleReturnRefundParams{TenantID: owner.tenantID, ReturnID: owner.saleReturnID, Method: "cash", AmountCents: 125000}
}

// seedSaleReturn adds a return of owner's sale (after seedSale and seedStock).
// It would not commit, because its item uses the movement of seedStock.
func seedSaleReturn(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	q := store.New(tx)
	setTenant(ctx, t, tx, owner.tenantID)
	allocations, err := q.ListSaleItemAllocations(ctx, store.ListSaleItemAllocationsParams{TenantID: owner.tenantID, SaleID: owner.saleID})
	if err != nil || len(allocations) == 0 {
		t.Fatalf("list allocations: %v", err)
	}
	params := saleReturnParams(owner)
	owner.allocationID, owner.saleReturnID = allocations[0].ID, params.ID
	if err := q.CreateSaleReturn(ctx, params); err != nil {
		t.Fatalf("create sale return: %v", err)
	}
	if err := q.CreateSaleReturnItem(ctx, saleReturnItemParams(owner)); err != nil {
		t.Fatalf("create sale return item: %v", err)
	}
	if err := q.CreateSaleReturnRefund(ctx, saleRefundParams(owner)); err != nil {
		t.Fatalf("create refund: %v", err)
	}
	return owner
}

func TestSaleReturnsAreAppendOnly(t *testing.T) {
	pool := appPool(t)

	for _, sql := range []string{
		"UPDATE sale_returns SET reason = 'x' WHERE tenant_id = $1",
		"DELETE FROM sale_returns WHERE tenant_id = $1",
		"UPDATE sale_return_items SET cogs_cents = 0 WHERE tenant_id = $1",
		"DELETE FROM sale_return_items WHERE tenant_id = $1",
		"UPDATE sale_return_refunds SET amount_cents = 1 WHERE tenant_id = $1",
		"DELETE FROM sale_return_refunds WHERE tenant_id = $1",
	} {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedSaleOwner(ctx, t, tx)

			_, err := tx.Exec(ctx, sql, owner.tenantID)
			requirePgError(t, err, pgInsufficientAccess)
		})
	}
}

func TestSaleReturnCannotReferenceAnotherTenantsRows(t *testing.T) {
	pool := appPool(t)

	header := func(change func(p *store.CreateSaleReturnParams, v seededUser)) func(context.Context, *store.Queries, seededUser, seededUser) error {
		return func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error {
			params := saleReturnParams(attacker)
			params.Sequence = 2
			change(&params, victim)
			return q.CreateSaleReturn(ctx, params)
		}
	}
	item := func(change func(p *store.CreateSaleReturnItemParams, v seededUser)) func(context.Context, *store.Queries, seededUser, seededUser) error {
		return func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error {
			params := saleReturnItemParams(attacker)
			params.Destination, params.WriteoffMovementID = "writeoff", &attacker.movementID
			params.MovementID = saleMovement(ctx, q, attacker)
			change(&params, victim)
			return q.CreateSaleReturnItem(ctx, params)
		}
	}
	for name, insert := range map[string]func(context.Context, *store.Queries, seededUser, seededUser) error{
		"sale":          header(func(p *store.CreateSaleReturnParams, v seededUser) { p.SaleID = v.saleID }),
		"session":       header(func(p *store.CreateSaleReturnParams, v seededUser) { p.SessionID = v.sessionID }),
		"register":      header(func(p *store.CreateSaleReturnParams, v seededUser) { p.RegisterID = v.registerID }),
		"location":      header(func(p *store.CreateSaleReturnParams, v seededUser) { p.LocationID = v.locationID }),
		"created_by":    header(func(p *store.CreateSaleReturnParams, v seededUser) { p.CreatedBy = v.userID }),
		"authorized_by": header(func(p *store.CreateSaleReturnParams, v seededUser) { p.AuthorizedBy = &v.userID }),
		"item return":   item(func(p *store.CreateSaleReturnItemParams, v seededUser) { p.ReturnID = v.saleReturnID }),
		"sale item":     item(func(p *store.CreateSaleReturnItemParams, v seededUser) { p.SaleItemID = v.saleItemID }),
		"allocation":    item(func(p *store.CreateSaleReturnItemParams, v seededUser) { p.AllocationID = v.allocationID }),
		"movement":      item(func(p *store.CreateSaleReturnItemParams, v seededUser) { p.MovementID = v.movementID }),
		"write-off":     item(func(p *store.CreateSaleReturnItemParams, v seededUser) { p.WriteoffMovementID = &v.movementID }),
		"refund return": func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error {
			params := saleRefundParams(attacker)
			params.ReturnID = victim.saleReturnID
			return q.CreateSaleReturnRefund(ctx, params)
		},
	} {
		t.Run(name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				attacker, victim := seedTwoTenants(ctx, t, tx)

				requirePgError(t, insert(ctx, store.New(tx), attacker, victim), pgForeignKeyViolation)
			})
		})
	}
}

// saleMovement returns the movement of owner's sale, which no return uses yet.
func saleMovement(ctx context.Context, q *store.Queries, owner seededUser) uuid.UUID {
	rows, err := q.ListSaleItemAllocations(ctx, store.ListSaleItemAllocationsParams{TenantID: owner.tenantID, SaleID: owner.saleID})
	if err != nil || len(rows) == 0 {
		return uuid.Nil
	}
	return rows[0].MovementID
}
