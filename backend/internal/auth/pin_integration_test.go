package auth_test

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/auth"
	"github.com/KarloZ7715/kipu/backend/internal/database"
	"github.com/KarloZ7715/kipu/backend/internal/store"
	"github.com/KarloZ7715/kipu/backend/internal/users"
)

const (
	testPIN  = "482159"
	wrongPIN = "000000"
)

// pinTenant is a committed tenant: a lockout and a revoked approval need several
// transactions, so each test leaves its tenants in the database.
type pinTenant struct {
	pool  *pgxpool.Pool
	id    uuid.UUID
	owner uuid.UUID
}

func newPINTenant(t *testing.T) pinTenant {
	t.Helper()

	url := os.Getenv("KIPU_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("KIPU_TEST_DATABASE_URL is not set; skipping database integration test")
	}
	pool, err := database.NewPool(t.Context(), url)
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	t.Cleanup(pool.Close)

	tenant := pinTenant{pool: pool, id: uuid.New()}
	tenant.do(t, func(tx pgx.Tx) error {
		_, err := store.New(tx).CreateTenant(t.Context(), tenant.id)
		return err
	})
	tenant.owner = tenant.user(t, auth.RoleOwner, testPIN)
	return tenant
}

func (p pinTenant) do(t *testing.T, fn func(tx pgx.Tx) error) {
	t.Helper()
	if err := database.WithTenant(t.Context(), p.pool, p.id, fn); err != nil {
		t.Fatal(err)
	}
}

// user adds an active user; an empty pin leaves them without one.
func (p pinTenant) user(t *testing.T, role, pin string) uuid.UUID {
	t.Helper()

	var id uuid.UUID
	p.do(t, func(tx pgx.Tx) error {
		q := store.New(tx)
		user, err := q.CreateUser(t.Context(), store.CreateUserParams{ //nolint:gosec // G101: fixture value, not a credential.
			TenantID: p.id, FullName: role, Role: role, PasswordHash: "not-a-real-hash",
		})
		if err != nil {
			return err
		}
		id = user.ID
		if err := q.CreateAuthIdentity(t.Context(), store.CreateAuthIdentityParams{
			Email: "pin-" + uuid.NewString() + "@example.com", TenantID: p.id, UserID: id,
		}); err != nil {
			return err
		}
		if pin == "" {
			return nil
		}
		hash, err := auth.HashPassword(pin)
		if err != nil {
			return err
		}
		return q.SetUserPIN(t.Context(), store.SetUserPINParams{PinHash: &hash, TenantID: p.id, ID: id})
	})
	return id
}

// change updates a user as the owner does from the users screen.
func (p pinTenant) change(ctx context.Context, db database.Beginner, id uuid.UUID, change users.Change) error {
	ctx = auth.WithPrincipal(ctx, auth.Principal{TenantID: p.id, UserID: p.owner, Role: auth.RoleOwner})
	_, err := users.Update(ctx, db, id, change)
	return err
}

func (p pinTenant) confirm(t *testing.T, approval auth.Approval) (uuid.UUID, error) {
	t.Helper()

	var id uuid.UUID
	err := database.WithTenant(t.Context(), p.pool, p.id, func(tx pgx.Tx) error {
		var err error
		id, err = approval.Confirm(t.Context(), tx)
		return err
	})
	return id, err
}

func TestApproveByPIN(t *testing.T) {
	tenant := newPINTenant(t)
	other := newPINTenant(t)
	inactive := tenant.user(t, auth.RoleAdmin, testPIN)
	if err := tenant.change(t.Context(), tenant.pool, inactive, users.Change{IsActive: new(bool)}); err != nil {
		t.Fatal(err)
	}

	for name, id := range map[string]uuid.UUID{"owner": tenant.owner, "admin": tenant.user(t, auth.RoleAdmin, testPIN)} {
		approval, err := auth.ApproveByPIN(t.Context(), tenant.pool, tenant.id, id, testPIN)
		if err != nil {
			t.Fatalf("%s: ApproveByPIN() error = %v", name, err)
		}
		if got, err := tenant.confirm(t, approval); err != nil || got != id {
			t.Errorf("%s: Confirm() = %s, %v; want %s", name, got, err, id)
		}
		if _, err := other.confirm(t, approval); !errors.Is(err, auth.ErrInvalidPIN) {
			t.Errorf("%s: Confirm() in another tenant error = %v, want ErrInvalidPIN", name, err)
		}
	}
	if _, err := tenant.confirm(t, auth.Approval{}); !errors.Is(err, auth.ErrInvalidPIN) {
		t.Errorf("zero Approval: Confirm() error = %v, want ErrInvalidPIN", err)
	}

	for _, tt := range []struct {
		name string
		id   uuid.UUID
		pin  string
	}{
		{"wrong PIN", tenant.owner, wrongPIN},
		{"malformed PIN", tenant.owner, "48215a"},
		{"owner of another tenant", other.owner, testPIN},
		{"cashier", tenant.user(t, auth.RoleCashier, testPIN), testPIN},
		{"warehouse", tenant.user(t, auth.RoleWarehouse, testPIN), testPIN},
		{"admin without a PIN", tenant.user(t, auth.RoleAdmin, ""), testPIN},
		{"inactive admin", inactive, testPIN},
		{"unknown user", uuid.New(), testPIN},
	} {
		// The error must be the same one, not only wrap it.
		if _, err := auth.ApproveByPIN(t.Context(), tenant.pool, tenant.id, tt.id, tt.pin); err != auth.ErrInvalidPIN { //nolint:errorlint // See above.
			t.Errorf("%s: ApproveByPIN() error = %v, want exactly ErrInvalidPIN", tt.name, err)
		}
	}

	// A supervisor PIN approves, but never takes over the session.
	if _, err := auth.SwitchByPIN(t.Context(), tenant.pool, tenant.id, tenant.owner, testPIN); !errors.Is(err, auth.ErrInvalidPIN) {
		t.Errorf("SwitchByPIN(owner) error = %v, want ErrInvalidPIN", err)
	}
}

func TestParallelWrongPINsLockTheSupervisor(t *testing.T) {
	tenant := newPINTenant(t)

	const attempts = 3 * auth.PINMaxAttempts
	results := make(chan error, attempts)
	for range attempts {
		go func() {
			// A check that finds no free slot is not counted: try again.
			for {
				_, err := auth.ApproveByPIN(t.Context(), tenant.pool, tenant.id, tenant.owner, wrongPIN)
				if !errors.Is(err, auth.ErrLoginBusy) {
					results <- err
					return
				}
			}
		}()
	}
	var invalid, locked int
	for range attempts {
		switch err := <-results; {
		case errors.Is(err, auth.ErrInvalidPIN):
			invalid++
		case errors.Is(err, auth.ErrPINLocked):
			locked++
		default:
			t.Errorf("ApproveByPIN() error = %v", err)
		}
	}
	if invalid != auth.PINMaxAttempts || locked != attempts-auth.PINMaxAttempts {
		t.Errorf("%d PINs were checked and %d refused, want %d and %d",
			invalid, locked, auth.PINMaxAttempts, attempts-auth.PINMaxAttempts)
	}
	if _, err := auth.ApproveByPIN(t.Context(), tenant.pool, tenant.id, tenant.owner, testPIN); !errors.Is(err, auth.ErrPINLocked) {
		t.Errorf("correct PIN while locked error = %v, want ErrPINLocked", err)
	}
}

func TestConfirmRejectsASupervisorWhoChanged(t *testing.T) {
	tenant := newPINTenant(t)
	warehouse, cashier, admin, active, pin := auth.RoleWarehouse, auth.RoleCashier, auth.RoleAdmin, true, "4821"

	for name, changes := range map[string][]users.Change{
		"moved to warehouse":          {{Role: &warehouse}},
		"demoted to cashier":          {{Role: &cashier, PIN: &pin}},
		"demoted and promoted again":  {{Role: &cashier, PIN: &pin}, {Role: &admin}},
		"deactivated":                 {{IsActive: new(bool)}},
		"deactivated and reactivated": {{IsActive: new(bool)}, {IsActive: &active}},
	} {
		t.Run(name, func(t *testing.T) {
			id := tenant.user(t, auth.RoleAdmin, testPIN)
			approval, err := auth.ApproveByPIN(t.Context(), tenant.pool, tenant.id, id, testPIN)
			if err != nil {
				t.Fatalf("ApproveByPIN() error = %v", err)
			}
			for _, c := range changes {
				if err := tenant.change(t.Context(), tenant.pool, id, c); err != nil {
					t.Fatalf("change: %v", err)
				}
			}
			if _, err := tenant.confirm(t, approval); !errors.Is(err, auth.ErrInvalidPIN) {
				t.Errorf("Confirm() error = %v, want ErrInvalidPIN", err)
			}
		})
	}
}

func TestConfirmHoldsTheSupervisor(t *testing.T) {
	tenant := newPINTenant(t)
	id := tenant.user(t, auth.RoleAdmin, testPIN)
	approval, err := auth.ApproveByPIN(t.Context(), tenant.pool, tenant.id, id, testPIN)
	if err != nil {
		t.Fatalf("ApproveByPIN() error = %v", err)
	}

	done := make(chan error, 1)
	tenant.do(t, func(tx pgx.Tx) error {
		if _, err := approval.Confirm(t.Context(), tx); err != nil {
			return err
		}
		go func() { done <- tenant.change(t.Context(), tenant.pool, id, users.Change{IsActive: new(bool)}) }()
		select {
		case err := <-done:
			t.Errorf("the deactivation did not wait for the approved operation: %v", err)
			done <- err
		case <-time.After(300 * time.Millisecond):
		}
		return nil
	})
	if err := <-done; err != nil {
		t.Errorf("deactivation after the operation error = %v", err)
	}
}

func TestPINCheckDoesNotBlockReferences(t *testing.T) {
	tenant := newPINTenant(t)
	tenant.do(t, func(checking pgx.Tx) error {
		if _, err := store.New(checking).GetPINCandidateForUpdate(t.Context(), store.GetPINCandidateForUpdateParams{
			TenantID: tenant.id, ID: tenant.owner,
		}); err != nil {
			return err
		}
		// Foreign keys take this lock, for example when the supervisor sells.
		tenant.do(t, func(tx pgx.Tx) error {
			_, err := tx.Exec(t.Context(), "SELECT 1 FROM users WHERE tenant_id = $1 AND id = $2 FOR KEY SHARE NOWAIT", tenant.id, tenant.owner)
			return err
		})
		return nil
	})
}
