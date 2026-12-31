package store_test

import (
	"context"
	"errors"
	"os"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
)

// These tests need a migrated database and connect as the application role
// (kipu_app), because superusers and BYPASSRLS roles skip row-level security.
// They are skipped unless KIPU_TEST_DATABASE_URL is set. Every test runs in a
// transaction that is rolled back, so they leave no data behind.
const testDatabaseURLEnv = "KIPU_TEST_DATABASE_URL"

const (
	pgUniqueViolation    = "23505"
	pgCheckViolation     = "23514"
	pgInsufficientAccess = "42501"
)

func appPool(t *testing.T) *pgxpool.Pool {
	t.Helper()

	url := os.Getenv(testDatabaseURLEnv)
	if url == "" {
		t.Skipf("%s is not set; skipping database integration test", testDatabaseURLEnv)
	}

	pool, err := database.NewPool(t.Context(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	return pool
}

// inTx runs fn in a transaction that is always rolled back.
func inTx(t *testing.T, pool *pgxpool.Pool, fn func(ctx context.Context, tx pgx.Tx)) {
	t.Helper()

	ctx := t.Context()
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = tx.Rollback(context.WithoutCancel(ctx)) }()

	fn(ctx, tx)
}

// setTenant scopes the rest of the transaction to tenantID; uuid.Nil clears it.
func setTenant(ctx context.Context, t *testing.T, tx pgx.Tx, tenantID uuid.UUID) {
	t.Helper()

	value := ""
	if tenantID != uuid.Nil {
		value = tenantID.String()
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('app.current_tenant_id', $1, true)", value); err != nil {
		t.Fatalf("set tenant: %v", err)
	}
}

type seededUser struct {
	tenantID        uuid.UUID
	userID          uuid.UUID
	locationID      uuid.UUID
	fiscalProfileID uuid.UUID
	// categoryID, productID, and presentationID are set after seedCatalog.
	categoryID     uuid.UUID
	productID      uuid.UUID
	presentationID uuid.UUID
	// movementID and batchID are set after seedStock.
	movementID uuid.UUID
	batchID    uuid.UUID
	// supplierID and purchaseID are set after seedPurchase.
	supplierID uuid.UUID
	purchaseID uuid.UUID
	// saleID and saleItemID are set after seedSale.
	saleID     uuid.UUID
	saleItemID uuid.UUID
	// saleReturnID and allocationID are set after seedSaleReturn.
	saleReturnID uuid.UUID
	allocationID uuid.UUID
	// customerID is set after seedCustomer.
	customerID uuid.UUID
	// registerID and sessionID are set after seedCash.
	registerID uuid.UUID
	sessionID  uuid.UUID
	// deviceID and deviceHash are set after seedDevice.
	deviceID   uuid.UUID
	deviceHash [32]byte
}

// seedUser creates a tenant, a location, and an owner with the given email,
// the way signup will, and leaves the transaction scoped to that tenant.
func seedUser(ctx context.Context, t *testing.T, tx pgx.Tx, email string) seededUser {
	t.Helper()

	q := store.New(tx)
	tenantID := uuid.New()
	setTenant(ctx, t, tx, tenantID)

	if _, err := q.CreateTenant(ctx, tenantID); err != nil {
		t.Fatalf("create tenant: %v", err)
	}
	profile, err := q.CreateFiscalProfile(ctx, fiscalProfileParams(tenantID, "2026-01-01"))
	if err != nil {
		t.Fatalf("create fiscal profile: %v", err)
	}

	location, err := q.CreateLocation(ctx, store.CreateLocationParams{TenantID: tenantID, Name: "Main"})
	if err != nil {
		t.Fatalf("create location: %v", err)
	}

	user, err := q.CreateUser(ctx, store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
		TenantID:     tenantID,
		FullName:     "Test Owner",
		Role:         "owner",
		PasswordHash: "not-a-real-hash",
	})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	if err := q.CreateAuthIdentity(ctx, store.CreateAuthIdentityParams{
		Email:    email,
		TenantID: tenantID,
		UserID:   user.ID,
	}); err != nil {
		t.Fatalf("create auth identity: %v", err)
	}

	return seededUser{
		tenantID:        tenantID,
		userID:          user.ID,
		locationID:      location.ID,
		fiscalProfileID: profile.ID,
	}
}

// requireConstraint checks that err is a check violation of constraint.
func requireConstraint(t *testing.T, err error, constraint string) {
	t.Helper()

	requirePgErrorOn(t, err, pgCheckViolation, constraint)
}

func requirePgErrorOn(t *testing.T, err error, code, constraint string) {
	t.Helper()

	requirePgError(t, err, code)
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr); pgErr.ConstraintName != constraint {
		t.Fatalf("violated constraint = %q (%v), want %q", pgErr.ConstraintName, err, constraint)
	}
}

func requirePgError(t *testing.T, err error, code string) {
	t.Helper()

	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != code {
		t.Fatalf("error = %v, want PostgreSQL error %s", err, code)
	}
}

func TestLookupAuthIdentityResolvesNormalizedEmailWithoutTenant(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		seeded := seedUser(ctx, t, tx, "  Ana@Example.COM ")
		setTenant(ctx, t, tx, uuid.Nil)

		got, err := store.New(tx).LookupAuthIdentity(ctx, "ana@example.com")
		if err != nil {
			t.Fatalf("LookupAuthIdentity() error = %v", err)
		}
		if got.TenantID != seeded.tenantID || got.UserID != seeded.userID {
			t.Fatalf("LookupAuthIdentity() = %+v, want tenant %s user %s", got, seeded.tenantID, seeded.userID)
		}
	})
}

func TestLookupAuthIdentityUnknownEmailReturnsNoRows(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		_, err := store.New(tx).LookupAuthIdentity(ctx, "nobody-"+uuid.NewString()+"@example.com")
		if !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("LookupAuthIdentity() error = %v, want pgx.ErrNoRows", err)
		}
	})
}

func TestAuthIdentityEmailIsGloballyUnique(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		email := "dup-" + uuid.NewString() + "@example.com"
		seedUser(ctx, t, tx, email)

		other := seedUser(ctx, t, tx, "other-"+uuid.NewString()+"@example.com")
		err := store.New(tx).CreateAuthIdentity(ctx, store.CreateAuthIdentityParams{
			Email:    " " + email + " ",
			TenantID: other.tenantID,
			UserID:   other.userID,
		})
		requirePgError(t, err, pgUniqueViolation)
	})
}

func TestDeletingUserRemovesAuthIdentity(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		email := "cascade-" + uuid.NewString() + "@example.com"
		seeded := seedUser(ctx, t, tx, email)
		q := store.New(tx)

		if _, err := q.LookupAuthIdentity(ctx, email); err != nil {
			t.Fatalf("LookupAuthIdentity() before delete error = %v, want the seeded identity", err)
		}

		if _, err := tx.Exec(ctx, "DELETE FROM users WHERE tenant_id = $1 AND id = $2", seeded.tenantID, seeded.userID); err != nil {
			t.Fatalf("delete user: %v", err)
		}

		setTenant(ctx, t, tx, uuid.Nil)
		if _, err := q.LookupAuthIdentity(ctx, email); !errors.Is(err, pgx.ErrNoRows) {
			t.Fatalf("LookupAuthIdentity() after delete error = %v, want pgx.ErrNoRows", err)
		}
	})
}

func TestAppRoleCannotDeleteTenantsOrReadMigrationState(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name string
		sql  string
	}{
		{name: "delete tenants", sql: "DELETE FROM tenants"},
		{name: "read goose_db_version", sql: "SELECT count(*) FROM goose_db_version"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				_, err := tx.Exec(ctx, tt.sql)
				requirePgError(t, err, pgInsufficientAccess)
			})
		})
	}
}

func TestUserPasswordHashCannotBeBlank(t *testing.T) {
	pool := appPool(t)

	inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
		seeded := seedUser(ctx, t, tx, "blank-"+uuid.NewString()+"@example.com")

		_, err := store.New(tx).CreateUser(ctx, store.CreateUserParams{
			TenantID:     seeded.tenantID,
			FullName:     "Blank Hash",
			Role:         "cashier",
			PasswordHash: "  ",
		})
		requirePgError(t, err, pgCheckViolation)
	})
}
