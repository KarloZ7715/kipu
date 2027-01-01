package store_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"sort"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// Cross-tenant leak matrix: tenant A (the attacker) tries to read, change,
// delete, insert, and reference tenant B's rows. The SQL deliberately omits
// the WHERE tenant_id filter that application queries must carry, so these
// tests prove that row-level security alone stops the leak.

const (
	pgForeignKeyViolation = "23503"
	pgNotNullViolation    = "23502"
	pgInvalidTextRepr     = "22P02"
)

type tenantTable struct {
	name string
	// countAll counts every visible row, with no tenant filter.
	countAll string
	// countOf counts the rows that belong to tenant $1.
	countOf string
	// updateOf and deleteOf touch only the rows that belong to tenant $1.
	updateOf string
	deleteOf string
	// moveAll rewrites every visible row's tenant to $1.
	moveAll string
	// insertFor inserts a row that belongs to victim's tenant.
	insertFor func(ctx context.Context, q *store.Queries, victim seededUser) error
}

// tenantTables must list every tenant-scoped table in the public schema
// (everything except goose_db_version and sessions);
// TestEveryTableHasTenantIsolation fails otherwise.
var tenantTables = []tenantTable{
	{
		name:     "tenants",
		countAll: "SELECT count(*) FROM tenants",
		countOf:  "SELECT count(*) FROM tenants WHERE id = $1",
		updateOf: "UPDATE tenants SET status = 'suspended' WHERE id = $1",
		deleteOf: "", // kipu_app cannot delete tenants at all.
		moveAll:  "UPDATE tenants SET id = $1",
		// A tenant row belongs to itself, so any id other than the current
		// tenant is someone else's.
		insertFor: func(ctx context.Context, q *store.Queries, _ seededUser) error {
			_, err := q.CreateTenant(ctx, uuid.New())
			return err
		},
	},
	{
		name:     "tenant_fiscal_profiles",
		countAll: "SELECT count(*) FROM tenant_fiscal_profiles",
		countOf:  "SELECT count(*) FROM tenant_fiscal_profiles WHERE tenant_id = $1",
		// Profiles are append-only, like inventory_movements.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE tenant_fiscal_profiles SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateFiscalProfile(ctx, fiscalProfileParams(victim.tenantID, "2027-01-01"))
			return err
		},
	},
	{
		name:     "locations",
		countAll: "SELECT count(*) FROM locations",
		countOf:  "SELECT count(*) FROM locations WHERE tenant_id = $1",
		updateOf: "UPDATE locations SET name = 'Hijacked' WHERE tenant_id = $1",
		deleteOf: "DELETE FROM locations WHERE tenant_id = $1",
		moveAll:  "UPDATE locations SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateLocation(ctx, store.CreateLocationParams{TenantID: victim.tenantID, Name: "Injected"})
			return err
		},
	},
	{
		name:     "users",
		countAll: "SELECT count(*) FROM users",
		countOf:  "SELECT count(*) FROM users WHERE tenant_id = $1",
		updateOf: "UPDATE users SET full_name = 'Hijacked' WHERE tenant_id = $1",
		deleteOf: "DELETE FROM users WHERE tenant_id = $1",
		moveAll:  "UPDATE users SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateUser(ctx, store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
				TenantID: victim.tenantID, FullName: "Rogue Owner", Role: "owner", PasswordHash: "not-a-real-hash",
			})
			return err
		},
	},
	{
		name:     "auth_identities",
		countAll: "SELECT count(*) FROM auth_identities",
		countOf:  "SELECT count(*) FROM auth_identities WHERE tenant_id = $1",
		updateOf: "UPDATE auth_identities SET created_at = now() WHERE tenant_id = $1",
		deleteOf: "DELETE FROM auth_identities WHERE tenant_id = $1",
		moveAll:  "UPDATE auth_identities SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			return q.CreateAuthIdentity(ctx, store.CreateAuthIdentityParams{
				Email: "rogue-" + uuid.NewString() + "@example.com", TenantID: victim.tenantID, UserID: victim.userID,
			})
		},
	},
	{
		name:     "categories",
		countAll: "SELECT count(*) FROM categories",
		countOf:  "SELECT count(*) FROM categories WHERE tenant_id = $1",
		updateOf: "UPDATE categories SET name = 'Hijacked' WHERE tenant_id = $1",
		deleteOf: "DELETE FROM categories WHERE tenant_id = $1",
		moveAll:  "UPDATE categories SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateCategory(ctx, store.CreateCategoryParams{TenantID: victim.tenantID, Name: "Injected"})
			return err
		},
	},
	{
		name:     "products",
		countAll: "SELECT count(*) FROM products",
		countOf:  "SELECT count(*) FROM products WHERE tenant_id = $1",
		updateOf: "UPDATE products SET name = 'Hijacked' WHERE tenant_id = $1",
		deleteOf: "DELETE FROM products WHERE tenant_id = $1",
		moveAll:  "UPDATE products SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateProduct(ctx, store.CreateProductParams{
				TenantID: victim.tenantID, Name: "Injected", BaseUnit: "unit", MinStock: zeroQty,
			})
			return err
		},
	},
	{
		name:     "product_presentations",
		countAll: "SELECT count(*) FROM product_presentations",
		countOf:  "SELECT count(*) FROM product_presentations WHERE tenant_id = $1",
		updateOf: "UPDATE product_presentations SET sale_price_cents = 1 WHERE tenant_id = $1",
		deleteOf: "DELETE FROM product_presentations WHERE tenant_id = $1",
		moveAll:  "UPDATE product_presentations SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreatePresentation(ctx, presentationParams(victim, "Injected", nil))
			return err
		},
	},
	{
		name:     "inventory_movements",
		countAll: "SELECT count(*) FROM inventory_movements",
		countOf:  "SELECT count(*) FROM inventory_movements WHERE tenant_id = $1",
		// kipu_app cannot update or delete movements at all, so moveAll is
		// rejected by the missing privilege before row-level security.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE inventory_movements SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateMovement(ctx, movementParams(victim, "initial_stock", "5"))
			return err
		},
	},
	{
		name:     "inventory_batches",
		countAll: "SELECT count(*) FROM inventory_batches",
		countOf:  "SELECT count(*) FROM inventory_batches WHERE tenant_id = $1",
		// Lots are immutable, like inventory_movements.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE inventory_batches SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			return q.EnsureInventoryBatch(ctx, batchParams(victim, "INJECTED"))
		},
	},
	{
		name:     "stock_balances",
		countAll: "SELECT count(*) FROM stock_balances",
		countOf:  "SELECT count(*) FROM stock_balances WHERE tenant_id = $1",
		updateOf: "UPDATE stock_balances SET quantity = 999 WHERE tenant_id = $1",
		deleteOf: "DELETE FROM stock_balances WHERE tenant_id = $1",
		moveAll:  "UPDATE stock_balances SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			return q.EnsureStockBalance(ctx, store.EnsureStockBalanceParams{
				TenantID: victim.tenantID, LocationID: victim.locationID, ProductID: victim.productID, BatchID: &victim.batchID,
			})
		},
	},
	{
		name:     "stock_counts",
		countAll: "SELECT count(*) FROM stock_counts",
		countOf:  "SELECT count(*) FROM stock_counts WHERE tenant_id = $1",
		// Counts are append-only, like inventory_movements.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE stock_counts SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateStockCount(ctx, stockCountParams(victim))
			return err
		},
	},
	{
		name:     "suppliers",
		countAll: "SELECT count(*) FROM suppliers",
		countOf:  "SELECT count(*) FROM suppliers WHERE tenant_id = $1",
		updateOf: "UPDATE suppliers SET name = 'Hijacked' WHERE tenant_id = $1",
		deleteOf: "DELETE FROM suppliers WHERE tenant_id = $1",
		moveAll:  "UPDATE suppliers SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateSupplier(ctx, store.CreateSupplierParams{TenantID: victim.tenantID, Name: "Injected Supplier"})
			return err
		},
	},
	{
		name:     "purchases",
		countAll: "SELECT count(*) FROM purchases",
		countOf:  "SELECT count(*) FROM purchases WHERE tenant_id = $1",
		// kipu_app cannot update or delete posted purchases, so moveAll fails
		// with insufficient privilege (42501) before row-level security.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE purchases SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreatePurchase(ctx, store.CreatePurchaseParams{
				TenantID:        victim.tenantID,
				ID:              uuid.New(),
				SupplierID:      victim.supplierID,
				LocationID:      victim.locationID,
				PurchasedOn:     pgtype.Date{Time: samplePurchaseDate, Valid: true},
				FiscalProfileID: victim.fiscalProfileID, SubtotalCents: 100_000, TotalCents: 100_000,
				CreatedBy: victim.userID,
			})
			return err
		},
	},
	{
		name:     "purchase_items",
		countAll: "SELECT count(*) FROM purchase_items",
		countOf:  "SELECT count(*) FROM purchase_items WHERE tenant_id = $1",
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE purchase_items SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreatePurchaseItem(ctx, store.CreatePurchaseItemParams{
				TenantID:         victim.tenantID,
				PurchaseID:       victim.purchaseID,
				LineNumber:       2,
				ProductID:        victim.productID,
				PresentationID:   victim.presentationID,
				MovementID:       victim.movementID,
				Quantity:         numeric("1"),
				ConversionFactor: numeric("1"),
				BaseQuantity:     numeric("1"),
				UnitCostCents:    100_000,
				BaseUnitCost:     numeric("1000"),
				TaxType:          "excluido", TaxRate: numeric("0"), TaxBaseCents: 100_000, LineTotalCents: 100_000,
			})
			return err
		},
	},
	{
		name:     "purchase_reversals",
		countAll: "SELECT count(*) FROM purchase_reversals",
		countOf:  "SELECT count(*) FROM purchase_reversals WHERE tenant_id = $1",
		// Reversals are append-only, like purchases.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE purchase_reversals SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreatePurchaseReversal(ctx, reversalParams(victim))
			return err
		},
	},
	{
		name:     "sales",
		countAll: "SELECT count(*) FROM sales",
		countOf:  "SELECT count(*) FROM sales WHERE tenant_id = $1",
		// Sales are immutable, like inventory_movements.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE sales SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateSale(ctx, saleParams(victim))
			return err
		},
	},
	{
		name:     "sale_items",
		countAll: "SELECT count(*) FROM sale_items",
		countOf:  "SELECT count(*) FROM sale_items WHERE tenant_id = $1",
		// Items are immutable, like inventory_movements.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE sale_items SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			params := saleItemParams(victim, victim.saleID)
			params.LineNumber = 2
			_, err := q.CreateSaleItem(ctx, params)
			return err
		},
	},
	{
		name:     "sale_payments",
		countAll: "SELECT count(*) FROM sale_payments",
		countOf:  "SELECT count(*) FROM sale_payments WHERE tenant_id = $1",
		// Payments are immutable, like inventory_movements.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE sale_payments SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateSalePayment(ctx, paymentParams(victim, victim.saleID, "cash", 1))
			return err
		},
	},
	{
		name:     "sale_item_taxes",
		countAll: "SELECT count(*) FROM sale_item_taxes",
		countOf:  "SELECT count(*) FROM sale_item_taxes WHERE tenant_id = $1",
		// Taxes are immutable, like inventory_movements.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE sale_item_taxes SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateSaleItemTax(ctx, bagTax(1, 7_000).params(victim, victim.saleItemID))
			return err
		},
	},
	{
		name:     "sale_item_allocations",
		countAll: "SELECT count(*) FROM sale_item_allocations",
		countOf:  "SELECT count(*) FROM sale_item_allocations WHERE tenant_id = $1",
		// Allocations are immutable, like inventory_movements.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE sale_item_allocations SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateSaleItemAllocation(ctx, allocationParams(victim))
			return err
		},
	},
	{
		name:     "sale_returns",
		countAll: "SELECT count(*) FROM sale_returns",
		countOf:  "SELECT count(*) FROM sale_returns WHERE tenant_id = $1",
		// Returns are append-only, like sales.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE sale_returns SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			return q.CreateSaleReturn(ctx, saleReturnParams(victim))
		},
	},
	{
		name:     "sale_return_items",
		countAll: "SELECT count(*) FROM sale_return_items",
		countOf:  "SELECT count(*) FROM sale_return_items WHERE tenant_id = $1",
		// Returns are append-only, like sales.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE sale_return_items SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			return q.CreateSaleReturnItem(ctx, saleReturnItemParams(victim))
		},
	},
	{
		name:     "sale_return_refunds",
		countAll: "SELECT count(*) FROM sale_return_refunds",
		countOf:  "SELECT count(*) FROM sale_return_refunds WHERE tenant_id = $1",
		// Returns are append-only, like sales.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE sale_return_refunds SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			return q.CreateSaleReturnRefund(ctx, saleRefundParams(victim))
		},
	},
	{
		name:     "sale_counters",
		countAll: "SELECT count(*) FROM sale_counters",
		countOf:  "SELECT count(*) FROM sale_counters WHERE tenant_id = $1",
		updateOf: "UPDATE sale_counters SET last_number = 999 WHERE tenant_id = $1",
		deleteOf: "", // kipu_app cannot delete counters.
		moveAll:  "UPDATE sale_counters SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.NextSaleNumber(ctx, victim.tenantID)
			return err
		},
	},
	{
		name:     "customers",
		countAll: "SELECT count(*) FROM customers",
		countOf:  "SELECT count(*) FROM customers WHERE tenant_id = $1",
		updateOf: "UPDATE customers SET name = 'Hijacked' WHERE tenant_id = $1",
		deleteOf: "", // kipu_app suppresses customers instead of deleting them.
		moveAll:  "UPDATE customers SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateCustomer(ctx, customerParams(victim, "1098765432"))
			return err
		},
	},
	{
		name:     "sale_buyers",
		countAll: "SELECT count(*) FROM sale_buyers",
		countOf:  "SELECT count(*) FROM sale_buyers WHERE tenant_id = $1",
		// kipu_app cannot update a buyer, and deletes one only when suppressing.
		updateOf: "",
		deleteOf: "DELETE FROM sale_buyers WHERE tenant_id = $1",
		moveAll:  "UPDATE sale_buyers SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			return q.CreateSaleBuyer(ctx, saleBuyerParams(victim, victim.saleID))
		},
	},
	{
		name:     "customer_data_events",
		countAll: "SELECT count(*) FROM customer_data_events",
		countOf:  "SELECT count(*) FROM customer_data_events WHERE tenant_id = $1",
		// The history is append-only.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE customer_data_events SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			return q.CreateCustomerDataEvent(ctx, exportEventParams(victim))
		},
	},
	{
		name:     "user_policy_acceptances",
		countAll: "SELECT count(*) FROM user_policy_acceptances",
		countOf:  "SELECT count(*) FROM user_policy_acceptances WHERE tenant_id = $1",
		// Acceptances are append-only.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE user_policy_acceptances SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			return q.CreatePolicyAcceptance(ctx, store.CreatePolicyAcceptanceParams{
				TenantID: victim.tenantID, UserID: victim.userID, PolicyVersion: "injected",
			})
		},
	},
	{
		name:     "cash_registers",
		countAll: "SELECT count(*) FROM cash_registers",
		countOf:  "SELECT count(*) FROM cash_registers WHERE tenant_id = $1",
		updateOf: "UPDATE cash_registers SET name = 'Hijacked' WHERE tenant_id = $1",
		deleteOf: "", // kipu_app cannot delete registers.
		moveAll:  "UPDATE cash_registers SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateCashRegister(ctx, registerParams(victim, "CAJA-9"))
			return err
		},
	},
	{
		name:     "cash_register_sessions",
		countAll: "SELECT count(*) FROM cash_register_sessions",
		countOf:  "SELECT count(*) FROM cash_register_sessions WHERE tenant_id = $1",
		updateOf: "UPDATE cash_register_sessions SET closed_at = now() WHERE tenant_id = $1",
		deleteOf: "", // kipu_app cannot delete sessions.
		moveAll:  "UPDATE cash_register_sessions SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateCashSession(ctx, sessionParams(victim, victim.registerID))
			return err
		},
	},
	{
		name:     "cash_movements",
		countAll: "SELECT count(*) FROM cash_movements",
		countOf:  "SELECT count(*) FROM cash_movements WHERE tenant_id = $1",
		// Cash movements are append-only, like inventory_movements.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE cash_movements SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateCashMovement(ctx, cashMovementParams(victim))
			return err
		},
	},
	{
		name:     "cash_session_notes",
		countAll: "SELECT count(*) FROM cash_session_notes",
		countOf:  "SELECT count(*) FROM cash_session_notes WHERE tenant_id = $1",
		// Notes are append-only.
		updateOf: "",
		deleteOf: "",
		moveAll:  "UPDATE cash_session_notes SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateCashSessionNote(ctx, cashNoteParams(victim))
			return err
		},
	},
	{
		name:     "trusted_devices",
		countAll: "SELECT count(*) FROM trusted_devices",
		countOf:  "SELECT count(*) FROM trusted_devices WHERE tenant_id = $1",
		updateOf: "UPDATE trusted_devices SET last_used_at = now() WHERE tenant_id = $1",
		deleteOf: "", // kipu_app cannot delete devices.
		moveAll:  "UPDATE trusted_devices SET tenant_id = $1",
		insertFor: func(ctx context.Context, q *store.Queries, victim seededUser) error {
			_, err := q.CreateTrustedDevice(ctx, deviceParams(victim, "Injected", sha256.Sum256([]byte(uuid.NewString()))))
			return err
		},
	},
}

func saleBuyerParams(owner seededUser, saleID uuid.UUID) store.CreateSaleBuyerParams {
	return store.CreateSaleBuyerParams{
		TenantID: owner.tenantID, SaleID: saleID,
		DocumentType: "cc", DocumentNumber: "1012345678", Name: "Test Buyer",
	}
}

func exportEventParams(owner seededUser) store.CreateCustomerDataEventParams {
	return store.CreateCustomerDataEventParams{
		TenantID: owner.tenantID, CustomerID: owner.customerID, Kind: "exported", CreatedBy: owner.userID,
	}
}

// seedPrivacy adds a sale to owner's customer with its buyer, one event of the
// customer's data, and one policy acceptance.
func seedPrivacy(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	q := store.New(tx)
	params := saleParams(owner)
	params.SaleNumber++
	params.CustomerID = &owner.customerID
	sale, err := q.CreateSale(ctx, params)
	if err != nil {
		t.Fatalf("create sale of the customer: %v", err)
	}
	if err := q.CreateSaleBuyer(ctx, saleBuyerParams(owner, sale.ID)); err != nil {
		t.Fatalf("create sale buyer: %v", err)
	}
	if err := q.CreateCustomerDataEvent(ctx, exportEventParams(owner)); err != nil {
		t.Fatalf("create customer data event: %v", err)
	}
	if err := q.CreatePolicyAcceptance(ctx, store.CreatePolicyAcceptanceParams{
		TenantID: owner.tenantID, UserID: owner.userID, PolicyVersion: "2026-12-v1",
	}); err != nil {
		t.Fatalf("create policy acceptance: %v", err)
	}
	return owner
}

func deviceParams(owner seededUser, name string, hash [32]byte) store.CreateTrustedDeviceParams {
	return store.CreateTrustedDeviceParams{
		TenantID: owner.tenantID, Name: name, TokenHash: hash[:], CreatedBy: owner.userID, LifetimeSeconds: 3600,
	}
}

// seedDevice adds one trusted device to owner's tenant.
func seedDevice(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	owner.deviceHash = sha256.Sum256([]byte(uuid.NewString()))
	id, err := store.New(tx).CreateTrustedDevice(ctx, deviceParams(owner, "Front counter", owner.deviceHash))
	if err != nil {
		t.Fatalf("create trusted device: %v", err)
	}
	owner.deviceID = id
	return owner
}

// seedTwoTenants seeds a victim and an attacker and leaves the transaction
// scoped to the attacker.
func seedTwoTenants(ctx context.Context, t *testing.T, tx pgx.Tx) (attacker, victim seededUser) {
	t.Helper()

	seed := func(prefix string) seededUser {
		owner := seedStock(ctx, t, tx, seedInventoryOwner(ctx, t, tx, prefix))
		// A sale needs an open cash session.
		owner = seedCash(ctx, t, tx, seedPurchaseReversal(ctx, t, tx, seedPurchase(ctx, t, tx, owner)))
		owner = seedDevice(ctx, t, tx, owner)
		owner = seedPrivacy(ctx, t, tx, seedCustomer(ctx, t, tx, seedSaleReturn(ctx, t, tx, seedSale(ctx, t, tx, owner))))
		return seedStockCount(ctx, t, tx, owner)
	}
	victim = seed("victim")
	attacker = seed("attacker")
	return attacker, victim
}

func countRows(ctx context.Context, t *testing.T, tx pgx.Tx, sql string, args ...any) int {
	t.Helper()

	var n int
	if err := tx.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
	return n
}

// countSeededRows counts owner's rows in the current tenant, and fails when
// there are none, because then the matrix would prove nothing. Some tables have
// more than one: a sale adds its own kardex movement to the one of seedStock.
func countSeededRows(ctx context.Context, t *testing.T, tx pgx.Tx, tt tenantTable, owner seededUser) int {
	t.Helper()

	n := countRows(ctx, t, tx, tt.countOf, owner.tenantID)
	if n == 0 {
		t.Fatalf("%s: seedTwoTenants left no rows", tt.name)
	}
	return n
}

func TestTenantCannotReadAnotherTenantsRows(t *testing.T) {
	pool := appPool(t)

	for _, tt := range tenantTables {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				attacker, victim := seedTwoTenants(ctx, t, tx)

				if got := countRows(ctx, t, tx, tt.countOf, victim.tenantID); got != 0 {
					t.Errorf("victim rows visible = %d, want 0", got)
				}
				own := countSeededRows(ctx, t, tx, tt, attacker)
				if got := countRows(ctx, t, tx, tt.countAll); got != own {
					t.Errorf("rows visible without a tenant filter = %d, want only the attacker's %d", got, own)
				}
			})
		})
	}
}

func TestTenantCannotUpdateOrDeleteAnotherTenantsRows(t *testing.T) {
	pool := appPool(t)

	for _, tt := range tenantTables {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				attacker, victim := seedTwoTenants(ctx, t, tx)
				setTenant(ctx, t, tx, victim.tenantID)
				before := countSeededRows(ctx, t, tx, tt, victim)
				setTenant(ctx, t, tx, attacker.tenantID)

				for _, sql := range []string{tt.updateOf, tt.deleteOf} {
					if sql == "" {
						continue
					}
					tag, err := tx.Exec(ctx, sql, victim.tenantID)
					if err != nil {
						t.Fatalf("%s: %v", sql, err)
					}
					if tag.RowsAffected() != 0 {
						t.Errorf("%s affected %d victim rows, want 0", sql, tag.RowsAffected())
					}
				}

				setTenant(ctx, t, tx, victim.tenantID)
				if got := countRows(ctx, t, tx, tt.countOf, victim.tenantID); got != before {
					t.Errorf("victim rows after the attack = %d, want %d", got, before)
				}
			})
		})
	}
}

func TestTenantCannotMoveRowsIntoAnotherTenant(t *testing.T) {
	pool := appPool(t)

	for _, tt := range tenantTables {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				_, victim := seedTwoTenants(ctx, t, tx)

				_, err := tx.Exec(ctx, tt.moveAll, victim.tenantID)
				requirePgError(t, err, pgInsufficientAccess)
			})
		})
	}
}

func TestTenantCannotInsertRowsForAnotherTenant(t *testing.T) {
	pool := appPool(t)

	for _, tt := range tenantTables {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				_, victim := seedTwoTenants(ctx, t, tx)

				err := tt.insertFor(ctx, store.New(tx), victim)
				requirePgError(t, err, pgInsufficientAccess)
			})
		})
	}
}

func TestTenantCannotReferenceAnotherTenantsUser(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		attacker, victim := seedTwoTenants(ctx, t, tx)

		// The composite foreign key requires the user to belong to the same
		// tenant as the identity, so the attacker's tenant cannot point at the
		// victim's user.
		err := store.New(tx).CreateAuthIdentity(ctx, store.CreateAuthIdentityParams{
			Email:    "crossref-" + uuid.NewString() + "@example.com",
			TenantID: attacker.tenantID,
			UserID:   victim.userID,
		})
		requirePgError(t, err, pgForeignKeyViolation)
	})
}

// TestEmptyTenantSeesNoRowsWithoutError checks that existing rows are hidden
// when app.current_tenant_id is the empty string, which is what a pooled
// session holds after a tenant transaction ends.
func TestEmptyTenantSeesNoRowsWithoutError(t *testing.T) {
	pool := appPool(t)

	for _, tt := range tenantTables {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				seedTwoTenants(ctx, t, tx)
				setTenant(ctx, t, tx, uuid.Nil)

				if got := countRows(ctx, t, tx, tt.countAll); got != 0 {
					t.Errorf("rows visible with an empty tenant = %d, want 0", got)
				}
			})
		})
	}
}

// TestUnsetTenantIsMissingOK checks the policies' current_setting(..., true)
// (missing_ok) on a session that never set app.current_tenant_id: reads
// return no error, and writes are rejected because the policy's WITH CHECK
// evaluates to NULL. Hiding real rows is covered by
// TestEmptyTenantSeesNoRowsWithoutError, since seeding needs a tenant.
func TestUnsetTenantIsMissingOK(t *testing.T) {
	pool := appPool(t)

	for _, tt := range tenantTables {
		t.Run(tt.name+" read", func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				countRows(ctx, t, tx, tt.countAll)
			})
		})
	}

	t.Run("tenants write", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			_, err := store.New(tx).CreateTenant(ctx, uuid.New())
			requirePgError(t, err, pgInsufficientAccess)
		})
	})
}

func TestMalformedTenantFailsClosed(t *testing.T) {
	pool := appPool(t)

	for _, tt := range tenantTables {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				seedTwoTenants(ctx, t, tx)
				if _, err := tx.Exec(ctx, "SELECT set_config('app.current_tenant_id', 'not-a-uuid', true)"); err != nil {
					t.Fatalf("set tenant: %v", err)
				}

				_, err := tx.Exec(ctx, tt.countAll)
				requirePgError(t, err, pgInvalidTextRepr)
			})
		})
	}
}

// TestEveryTableHasTenantIsolation guards future migrations: every table in
// the public schema must be in tenantTables, enable and force row-level
// security, and carry a policy whose writes have an explicit WITH CHECK.
// auth_identities is the one documented exception to FORCE (see AGENTS.md).
// goose_db_version (migration state) and sessions (pre-auth opaque tokens for
// scs/pgxstore) carry no tenant_id and are excluded explicitly.
func TestEveryTableHasTenantIsolation(t *testing.T) {
	pool := appPool(t)

	// WITH CHECK only applies to ALL ('*'), INSERT ('a'), and UPDATE ('w')
	// policies; Postgres rejects it on SELECT and DELETE policies.
	const query = `
SELECT c.relname,
       c.relrowsecurity,
       c.relforcerowsecurity,
       EXISTS (SELECT 1 FROM pg_policy AS p WHERE p.polrelid = c.oid),
       NOT EXISTS (
           SELECT 1 FROM pg_policy AS p
           WHERE p.polrelid = c.oid AND p.polcmd IN ('*', 'a', 'w') AND p.polwithcheck IS NULL
       )
FROM pg_class AS c
JOIN pg_namespace AS n ON n.oid = c.relnamespace
WHERE n.nspname = 'public'
  AND c.relkind IN ('r', 'p')
  AND c.relname NOT IN ('goose_db_version', 'sessions')
ORDER BY c.relname`

	notForced := map[string]bool{"auth_identities": true}

	inMatrix := make(map[string]bool, len(tenantTables))
	for _, tt := range tenantTables {
		inMatrix[tt.name] = true
	}

	rows, err := pool.Query(t.Context(), query)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			name                                     string
			enabled, forced, hasPolicy, allWithCheck bool
		)
		if err := rows.Scan(&name, &enabled, &forced, &hasPolicy, &allWithCheck); err != nil {
			t.Fatalf("scan: %v", err)
		}

		if !inMatrix[name] {
			t.Errorf("%s: missing from tenantTables; add it to the cross-tenant leak matrix", name)
		}
		delete(inMatrix, name)

		if !enabled {
			t.Errorf("%s: row-level security is not enabled", name)
		}
		if forced == notForced[name] {
			t.Errorf("%s: FORCE ROW LEVEL SECURITY = %t, want %t", name, forced, !notForced[name])
		}
		if !hasPolicy {
			t.Errorf("%s: has no row-level security policy", name)
		}
		if !allWithCheck {
			t.Errorf("%s: a write policy has no explicit WITH CHECK", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}

	stale := make([]string, 0, len(inMatrix))
	for name := range inMatrix {
		stale = append(stale, name)
	}
	sort.Strings(stale)
	for _, name := range stale {
		t.Errorf("%s: in tenantTables but not a table in public; remove the stale entry", name)
	}
}

// TestDeviceLookupNeedsTheTokenHash checks that without a tenant the
// application role sees no device, and only trusted_device_lookup resolves one,
// from a hash the caller already has.
func TestDeviceLookupNeedsTheTokenHash(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		attacker, victim := seedTwoTenants(ctx, t, tx)
		setTenant(ctx, t, tx, uuid.Nil)

		if got := countRows(ctx, t, tx, "SELECT count(*) FROM trusted_devices"); got != 0 {
			t.Errorf("devices visible without a tenant = %d, want 0", got)
		}
		q := store.New(tx)
		for _, owner := range []seededUser{victim, attacker} {
			got, err := q.LookupTrustedDevice(ctx, owner.deviceHash[:])
			if err != nil {
				t.Fatalf("LookupTrustedDevice() error = %v", err)
			}
			if got.TenantID != owner.tenantID || got.DeviceID != owner.deviceID {
				t.Errorf("LookupTrustedDevice() = %+v, want tenant %s device %s", got, owner.tenantID, owner.deviceID)
			}
		}
		unknown := sha256.Sum256([]byte("unknown"))
		if _, err := q.LookupTrustedDevice(ctx, unknown[:]); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("LookupTrustedDevice(unknown) error = %v, want pgx.ErrNoRows", err)
		}
	})
}

// TestRevokedDeviceIsFinal checks that the application role can neither trust a
// revoked device again nor change anything else in it.
func TestRevokedDeviceIsFinal(t *testing.T) {
	pool := appPool(t)

	for name, sql := range map[string]string{
		"un-revoke":     "UPDATE trusted_devices SET revoked_at = NULL, revoked_by = NULL WHERE id = $1",
		"extend":        "UPDATE trusted_devices SET expires_at = now() + interval '1 year' WHERE id = $1",
		"mark as used":  "UPDATE trusted_devices SET last_used_at = now() WHERE id = $1",
		"revoke afresh": "UPDATE trusted_devices SET revoked_at = now() WHERE id = $1",
	} {
		t.Run(name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedDevice(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "revoked"))
				revoked, err := store.New(tx).RevokeTrustedDevice(ctx, store.RevokeTrustedDeviceParams{
					RevokedBy: owner.userID, TenantID: owner.tenantID, ID: owner.deviceID,
				})
				if err != nil || revoked != 1 {
					t.Fatalf("RevokeTrustedDevice() = %d, %v", revoked, err)
				}

				_, err = tx.Exec(ctx, sql, owner.deviceID)
				requirePgErrorOn(t, err, pgCheckViolation, "trusted_devices_revoked_is_final")
			})
		})
	}
}

// TestDeviceIdentityCannotChange checks the column privileges of kipu_app: it
// can only slide the expiry of a device and revoke it.
func TestDeviceIdentityCannotChange(t *testing.T) {
	pool := appPool(t)

	for name, sql := range map[string]string{
		"token":      "UPDATE trusted_devices SET token_hash = sha256('stolen') WHERE id = $1",
		"name":       "UPDATE trusted_devices SET name = 'Renamed' WHERE id = $1",
		"register":   "UPDATE trusted_devices SET cash_register_id = NULL WHERE id = $1",
		"created by": "UPDATE trusted_devices SET created_by = created_by WHERE id = $1",
		"delete":     "DELETE FROM trusted_devices WHERE id = $1",
	} {
		t.Run(name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedDevice(ctx, t, tx, seedInventoryOwner(ctx, t, tx, "columns"))

				_, err := tx.Exec(ctx, sql, owner.deviceID)
				requirePgError(t, err, pgInsufficientAccess)
			})
		})
	}
}
