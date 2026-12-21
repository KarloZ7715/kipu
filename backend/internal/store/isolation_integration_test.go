package store_test

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// Cross-tenant leak matrix: tenant A (the attacker) tries to read, change,
// delete, insert, and reference tenant B's rows. The SQL deliberately omits
// the WHERE tenant_id filter that application queries must carry, so these
// tests prove that row-level security alone stops the leak.

const (
	pgForeignKeyViolation = "23503"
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
}

var tenantTables = []tenantTable{
	{
		name:     "tenants",
		countAll: "SELECT count(*) FROM tenants",
		countOf:  "SELECT count(*) FROM tenants WHERE id = $1",
		updateOf: "UPDATE tenants SET legal_name = 'Hijacked' WHERE id = $1",
		deleteOf: "", // kipu_app cannot delete tenants at all.
		moveAll:  "UPDATE tenants SET id = $1",
	},
	{
		name:     "locations",
		countAll: "SELECT count(*) FROM locations",
		countOf:  "SELECT count(*) FROM locations WHERE tenant_id = $1",
		updateOf: "UPDATE locations SET name = 'Hijacked' WHERE tenant_id = $1",
		deleteOf: "DELETE FROM locations WHERE tenant_id = $1",
		moveAll:  "UPDATE locations SET tenant_id = $1",
	},
	{
		name:     "users",
		countAll: "SELECT count(*) FROM users",
		countOf:  "SELECT count(*) FROM users WHERE tenant_id = $1",
		updateOf: "UPDATE users SET role = 'owner' WHERE tenant_id = $1",
		deleteOf: "DELETE FROM users WHERE tenant_id = $1",
		moveAll:  "UPDATE users SET tenant_id = $1",
	},
	{
		name:     "auth_identities",
		countAll: "SELECT count(*) FROM auth_identities",
		countOf:  "SELECT count(*) FROM auth_identities WHERE tenant_id = $1",
		updateOf: "UPDATE auth_identities SET created_at = now() WHERE tenant_id = $1",
		deleteOf: "DELETE FROM auth_identities WHERE tenant_id = $1",
		moveAll:  "UPDATE auth_identities SET tenant_id = $1",
	},
}

// seedTwoTenants seeds a victim and an attacker and leaves the transaction
// scoped to the attacker.
func seedTwoTenants(ctx context.Context, t *testing.T, tx pgx.Tx) (attacker, victim seededUser) {
	t.Helper()

	victim = seedUser(ctx, t, tx, "victim-"+uuid.NewString()+"@example.com")
	attacker = seedUser(ctx, t, tx, "attacker-"+uuid.NewString()+"@example.com")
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

func TestTenantCannotReadAnotherTenantsRows(t *testing.T) {
	pool := appPool(t)

	for _, tt := range tenantTables {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				_, victim := seedTwoTenants(ctx, t, tx)

				if got := countRows(ctx, t, tx, tt.countOf, victim.tenantID); got != 0 {
					t.Errorf("victim rows visible = %d, want 0", got)
				}
				if got := countRows(ctx, t, tx, tt.countAll); got != 1 {
					t.Errorf("rows visible without a tenant filter = %d, want only the attacker's 1", got)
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
				_, victim := seedTwoTenants(ctx, t, tx)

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
				if got := countRows(ctx, t, tx, tt.countOf, victim.tenantID); got != 1 {
					t.Errorf("victim rows after the attack = %d, want 1", got)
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

	tests := []struct {
		name   string
		insert func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error
	}{
		{
			name: "tenants",
			insert: func(ctx context.Context, q *store.Queries, _, _ seededUser) error {
				_, err := q.CreateTenant(ctx, store.CreateTenantParams{
					ID: uuid.New(), Nit: "900999999", LegalName: "Rogue SAS", TaxRegime: "no_responsable",
				})
				return err
			},
		},
		{
			name: "locations",
			insert: func(ctx context.Context, q *store.Queries, _, victim seededUser) error {
				_, err := q.CreateLocation(ctx, store.CreateLocationParams{TenantID: victim.tenantID, Name: "Injected"})
				return err
			},
		},
		{
			name: "users",
			insert: func(ctx context.Context, q *store.Queries, _, victim seededUser) error {
				_, err := q.CreateUser(ctx, store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
					TenantID: victim.tenantID, FullName: "Rogue Owner", Role: "owner", PasswordHash: "not-a-real-hash",
				})
				return err
			},
		},
		{
			name: "auth_identities",
			insert: func(ctx context.Context, q *store.Queries, _, victim seededUser) error {
				return q.CreateAuthIdentity(ctx, store.CreateAuthIdentityParams{
					Email: "rogue-" + uuid.NewString() + "@example.com", TenantID: victim.tenantID, UserID: victim.userID,
				})
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				attacker, victim := seedTwoTenants(ctx, t, tx)

				err := tt.insert(ctx, store.New(tx), attacker, victim)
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

func TestUnsetTenantSeesNoRowsWithoutError(t *testing.T) {
	pool := appPool(t)

	for _, tt := range tenantTables {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				if got := countRows(ctx, t, tx, tt.countAll); got != 0 {
					t.Errorf("rows visible with no tenant set = %d, want 0", got)
				}
			})
		})
	}
}

func TestMalformedTenantFailsClosed(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.current_tenant_id', 'not-a-uuid', true)"); err != nil {
			t.Fatalf("set tenant: %v", err)
		}

		_, err := tx.Exec(ctx, "SELECT count(*) FROM users")
		requirePgError(t, err, pgInvalidTextRepr)
	})
}

// TestEveryTableHasTenantIsolation guards future migrations: every table in
// the public schema must enable and force row-level security and carry a
// policy with an explicit WITH CHECK. auth_identities is the one documented
// exception to FORCE (see AGENTS.md), and goose_db_version is not app data.
func TestEveryTableHasTenantIsolation(t *testing.T) {
	pool := appPool(t)

	const query = `
SELECT c.relname,
       c.relrowsecurity,
       c.relforcerowsecurity,
       EXISTS (SELECT 1 FROM pg_policy AS p WHERE p.polrelid = c.oid),
       NOT EXISTS (SELECT 1 FROM pg_policy AS p WHERE p.polrelid = c.oid AND p.polwithcheck IS NULL)
FROM pg_class AS c
JOIN pg_namespace AS n ON n.oid = c.relnamespace
WHERE n.nspname = 'public'
  AND c.relkind IN ('r', 'p')
  AND c.relname <> 'goose_db_version'
ORDER BY c.relname`

	notForced := map[string]bool{"auth_identities": true}

	rows, err := pool.Query(t.Context(), query)
	if err != nil {
		t.Fatalf("list tables: %v", err)
	}
	defer rows.Close()

	seen := 0
	for rows.Next() {
		var (
			name                                     string
			enabled, forced, hasPolicy, allWithCheck bool
		)
		if err := rows.Scan(&name, &enabled, &forced, &hasPolicy, &allWithCheck); err != nil {
			t.Fatalf("scan: %v", err)
		}
		seen++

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
			t.Errorf("%s: a policy has no explicit WITH CHECK", name)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatalf("rows: %v", err)
	}
	if seen < len(tenantTables) {
		t.Fatalf("found %d tables in public, want at least %d", seen, len(tenantTables))
	}
}
