package database

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// ErrNoTenant is returned by WithTenant when called without a tenant.
var ErrNoTenant = errors.New("database: tenant ID is required")

// ErrRoleBypassesRLS is returned by RequireRLSRole when the connected role
// would skip row-level security.
var ErrRoleBypassesRLS = errors.New("database: connected role bypasses row-level security; connect as the application role")

// Beginner is satisfied by *pgxpool.Pool, *pgx.Conn, and pgx.Tx (via
// savepoints), matching pgx.BeginFunc so integration tests can wrap tenant
// operations in an outer rolled-back transaction.
type Beginner interface {
	Begin(ctx context.Context) (pgx.Tx, error)
}

// WithTenant runs fn in a transaction scoped to tenantID. Row-level security
// policies read the tenant from app.current_tenant_id, which is set with
// is_local = true so it ends with the transaction and never leaks to the next
// user of a pooled connection. The transaction commits when fn returns nil and
// rolls back when fn returns an error or panics.
//
// Every tenant-scoped business query must run through WithTenant and still
// filter by tenant_id explicitly; RLS is the safety net, not the filter.
func WithTenant(ctx context.Context, db Beginner, tenantID uuid.UUID, fn func(tx pgx.Tx) error) error {
	if tenantID == uuid.Nil {
		return ErrNoTenant
	}

	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT set_config('app.current_tenant_id', $1, true)", tenantID.String()); err != nil {
			return fmt.Errorf("database: set tenant: %w", err)
		}
		return fn(tx)
	})
}

// RequireRLSRole fails when the connected role is a superuser, has BYPASSRLS,
// or owns a table with row-level security enabled. Owners skip policies on
// tables without FORCE ROW LEVEL SECURITY, so any of these would silently turn
// tenant isolation off.
func RequireRLSRole(ctx context.Context, pool *pgxpool.Pool) error {
	const query = `
SELECT r.rolsuper
    OR r.rolbypassrls
    OR EXISTS (SELECT 1 FROM pg_class AS c WHERE c.relowner = r.oid AND c.relrowsecurity)
FROM pg_roles AS r
WHERE r.rolname = current_user`

	var bypasses bool
	if err := pool.QueryRow(ctx, query).Scan(&bypasses); err != nil {
		return fmt.Errorf("database: check role: %w", err)
	}
	if bypasses {
		return ErrRoleBypassesRLS
	}

	return nil
}
