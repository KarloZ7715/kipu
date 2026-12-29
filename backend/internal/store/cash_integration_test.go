package store_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/KarloZ7715/kipu/backend/internal/store"
)

const closeSessionSQL = `UPDATE cash_register_sessions
SET expected_cash_cents = 5000000, counted_cash_cents = 4990000, discrepancy_cents = -10000,
    closed_by = opened_by, closed_at = now()
WHERE tenant_id = $1 AND id = $2`

func registerParams(owner seededUser, code string) store.CreateCashRegisterParams {
	return store.CreateCashRegisterParams{
		TenantID: owner.tenantID, LocationID: owner.locationID, Code: code, Name: "Main checkout",
	}
}

func sessionParams(owner seededUser, registerID uuid.UUID) store.CreateCashSessionParams {
	return store.CreateCashSessionParams{
		TenantID: owner.tenantID, RegisterID: registerID, OpeningCashCents: 5_000_000, OpenedBy: owner.userID,
	}
}

func cashMovementParams(owner seededUser) store.CreateCashMovementParams {
	return store.CreateCashMovementParams{
		TenantID: owner.tenantID, ID: uuid.New(), SessionID: owner.sessionID, MovementType: "cash_out",
		AmountCents: 1_000_000, Reason: "Delivery fee", CreatedBy: owner.userID,
	}
}

func cashNoteParams(owner seededUser) store.CreateCashSessionNoteParams {
	return store.CreateCashSessionNoteParams{
		TenantID: owner.tenantID, SessionID: owner.sessionID, Note: "Counted twice", CreatedBy: owner.userID,
	}
}

// seedCash adds one register, its open session, one movement, and one note to
// owner's tenant and leaves the transaction scoped to it.
func seedCash(ctx context.Context, t *testing.T, tx pgx.Tx, owner seededUser) seededUser {
	t.Helper()

	setTenant(ctx, t, tx, owner.tenantID)
	q := store.New(tx)
	register, err := q.CreateCashRegister(ctx, registerParams(owner, "CAJA-1"))
	if err != nil {
		t.Fatalf("create cash register: %v", err)
	}
	owner.registerID = register.ID
	session, err := q.CreateCashSession(ctx, sessionParams(owner, register.ID))
	if err != nil {
		t.Fatalf("create cash session: %v", err)
	}
	owner.sessionID = session.ID
	if _, err := q.CreateCashMovement(ctx, cashMovementParams(owner)); err != nil {
		t.Fatalf("create cash movement: %v", err)
	}
	if _, err := q.CreateCashSessionNote(ctx, cashNoteParams(owner)); err != nil {
		t.Fatalf("create cash session note: %v", err)
	}
	return owner
}

func seedCashOwner(ctx context.Context, t *testing.T, tx pgx.Tx) seededUser {
	t.Helper()

	return seedCash(ctx, t, tx, seedUser(ctx, t, tx, "cash-"+uuid.NewString()+"@example.com"))
}

func TestOneOpenSessionPerRegister(t *testing.T) {
	pool := appPool(t)

	t.Run("a second register has its own session", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedCashOwner(ctx, t, tx)
			q := store.New(tx)
			second, err := q.CreateCashRegister(ctx, registerParams(owner, "CAJA-2"))
			if err != nil {
				t.Fatalf("CreateCashRegister() error = %v", err)
			}
			if _, err := q.CreateCashSession(ctx, sessionParams(owner, second.ID)); err != nil {
				t.Fatalf("CreateCashSession(second register) error = %v", err)
			}
			_, err = q.CreateCashSession(ctx, sessionParams(owner, owner.registerID))
			requirePgError(t, err, pgUniqueViolation)
		})
	})

	t.Run("a register reopens with a new session", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedCashOwner(ctx, t, tx)
			q := store.New(tx)
			if _, err := tx.Exec(ctx, closeSessionSQL, owner.tenantID, owner.sessionID); err != nil {
				t.Fatalf("close session: %v", err)
			}
			next, err := q.CreateCashSession(ctx, sessionParams(owner, owner.registerID))
			if err != nil {
				t.Fatalf("CreateCashSession(after closing) error = %v", err)
			}
			open, err := q.GetOpenCashSession(ctx, store.GetOpenCashSessionParams{
				TenantID: owner.tenantID, RegisterID: owner.registerID,
			})
			if err != nil || open.ID != next.ID {
				t.Fatalf("GetOpenCashSession() = %s, %v; want %s", open.ID, err, next.ID)
			}
		})
	})
}

func TestClosedSessionCannotChange(t *testing.T) {
	pool := appPool(t)

	for _, sql := range []string{
		closeSessionSQL,
		"UPDATE cash_register_sessions SET counted_cash_cents = 5000000, discrepancy_cents = 0 WHERE tenant_id = $1 AND id = $2",
		`UPDATE cash_register_sessions SET expected_cash_cents = NULL, counted_cash_cents = NULL,
		     discrepancy_cents = NULL, closed_by = NULL, closed_at = NULL WHERE tenant_id = $1 AND id = $2`,
		`INSERT INTO cash_movements (tenant_id, session_id, movement_type, amount_cents, reason, created_by)
		     SELECT tenant_id, id, 'cash_in', 1, 'Late', opened_by FROM cash_register_sessions WHERE tenant_id = $1 AND id = $2`,
	} {
		t.Run(sql, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedCashOwner(ctx, t, tx)
				if _, err := tx.Exec(ctx, closeSessionSQL, owner.tenantID, owner.sessionID); err != nil {
					t.Fatalf("close session: %v", err)
				}

				_, err := tx.Exec(ctx, sql, owner.tenantID, owner.sessionID)
				requirePgError(t, err, pgCheckViolation)
			})
		})
	}
}

func TestCashRecordsHaveRestrictedPrivileges(t *testing.T) {
	pool := appPool(t)

	for _, sql := range []string{
		"DELETE FROM cash_registers WHERE tenant_id = $1",
		"UPDATE cash_registers SET location_id = gen_random_uuid() WHERE tenant_id = $1",
		"DELETE FROM cash_register_sessions WHERE tenant_id = $1",
		`INSERT INTO cash_register_sessions (
		     tenant_id, register_id, opening_cash_cents, opened_by,
		     expected_cash_cents, counted_cash_cents, discrepancy_cents, closed_by, closed_at
		 ) SELECT tenant_id, register_id, 0, opened_by, 0, 0, 0, opened_by, now()
		   FROM cash_register_sessions WHERE tenant_id = $1`,
		"UPDATE cash_register_sessions SET opening_cash_cents = 1 WHERE tenant_id = $1",
		"UPDATE cash_register_sessions SET opened_by = gen_random_uuid() WHERE tenant_id = $1",
		"UPDATE cash_register_sessions SET register_id = gen_random_uuid() WHERE tenant_id = $1",
		"DELETE FROM cash_movements WHERE tenant_id = $1",
		"UPDATE cash_movements SET amount_cents = 1 WHERE tenant_id = $1",
		"DELETE FROM cash_session_notes WHERE tenant_id = $1",
		"UPDATE cash_session_notes SET note = 'x' WHERE tenant_id = $1",
	} {
		t.Run(sql, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedCashOwner(ctx, t, tx)

				_, err := tx.Exec(ctx, sql, owner.tenantID)
				requirePgError(t, err, pgInsufficientAccess)
			})
		})
	}

	t.Run("cannot deactivate a register with an open session", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedCashOwner(ctx, t, tx)

			_, err := tx.Exec(ctx, "UPDATE cash_registers SET is_active = false WHERE tenant_id = $1",
				owner.tenantID)
			requirePgError(t, err, pgCheckViolation)
		})
	})

	t.Run("rename and deactivate a register after closing", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedCashOwner(ctx, t, tx)

			if _, err := tx.Exec(ctx, closeSessionSQL, owner.tenantID, owner.sessionID); err != nil {
				t.Fatalf("close session: %v", err)
			}
			if _, err := tx.Exec(ctx, "UPDATE cash_registers SET code = 'C1', name = 'Front', is_active = false WHERE tenant_id = $1",
				owner.tenantID); err != nil {
				t.Fatalf("update register: %v", err)
			}

			_, err := store.New(tx).CreateCashSession(ctx, sessionParams(owner, owner.registerID))
			requirePgError(t, err, pgCheckViolation)
		})
	})
}

func TestCashConstraints(t *testing.T) {
	pool := appPool(t)

	closing := func(set string) string {
		return "UPDATE cash_register_sessions SET " + set + " WHERE tenant_id = $1"
	}
	register := func(code, name string) string {
		return "INSERT INTO cash_registers (tenant_id, location_id, code, name) SELECT tenant_id, id, '" +
			code + "', '" + name + "' FROM locations WHERE tenant_id = $1"
	}
	movement := func(movementType, amount, reason string) string {
		return "INSERT INTO cash_movements (tenant_id, session_id, movement_type, amount_cents, reason, created_by) SELECT tenant_id, id, '" +
			movementType + "', " + amount + ", '" + reason + "', opened_by FROM cash_register_sessions WHERE tenant_id = $1"
	}

	tests := []struct {
		name, sql, code string
	}{
		{"cash in", movement("cash_in", "1", "Change"), ""},
		{"unknown movement type", movement("transfer", "1", "X"), pgCheckViolation},
		{"zero amount", movement("cash_in", "0", "X"), pgCheckViolation},
		{"blank reason", movement("cash_in", "1", " "), pgCheckViolation},
		{"repeated register code", register("CAJA-1", "Other"), pgUniqueViolation},
		{"lowercase register code", register("caja-2", "Other"), pgCheckViolation},
		{"blank register name", register("CAJA-2", " "), pgCheckViolation},
		{"closing without a count", closing("closed_by = opened_by, closed_at = now()"), pgCheckViolation},
		{"count without closing", closing("counted_cash_cents = 1"), pgCheckViolation},
		{"wrong discrepancy", closing("expected_cash_cents = 10, counted_cash_cents = 8, discrepancy_cents = 2, closed_by = opened_by, closed_at = now()"), pgCheckViolation},
		{"negative count", closing("expected_cash_cents = 0, counted_cash_cents = -1, discrepancy_cents = -1, closed_by = opened_by, closed_at = now()"), pgCheckViolation},
		{"closed before opened", closing("expected_cash_cents = 0, counted_cash_cents = 0, discrepancy_cents = 0, closed_by = opened_by, closed_at = opened_at - interval '1 second'"), pgCheckViolation},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				owner := seedCashOwner(ctx, t, tx)

				_, err := tx.Exec(ctx, tt.sql, owner.tenantID)
				if tt.code != "" {
					requirePgError(t, err, tt.code)
				} else if err != nil {
					t.Fatalf("error = %v, want the row to be accepted", err)
				}
			})
		})
	}

	t.Run("negative opening cash", func(t *testing.T) {
		inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
			owner := seedCashOwner(ctx, t, tx)
			params := sessionParams(owner, owner.registerID)
			params.OpeningCashCents = -1

			_, err := store.New(tx).CreateCashSession(ctx, params)
			requirePgError(t, err, pgCheckViolation)
		})
	})
}

func TestCashCannotReferenceAnotherTenantsRows(t *testing.T) {
	pool := appPool(t)

	tests := []struct {
		name   string
		insert func(ctx context.Context, q *store.Queries, attacker, victim seededUser) error
	}{
		{"register location", func(ctx context.Context, q *store.Queries, a, v seededUser) error {
			p := registerParams(a, "CAJA-2")
			p.LocationID = v.locationID
			_, err := q.CreateCashRegister(ctx, p)
			return err
		}},
		{"session register", func(ctx context.Context, q *store.Queries, a, v seededUser) error {
			_, err := q.CreateCashSession(ctx, sessionParams(a, v.registerID))
			return err
		}},
		{"session opened_by", func(ctx context.Context, q *store.Queries, a, v seededUser) error {
			second, err := q.CreateCashRegister(ctx, registerParams(a, "CAJA-2"))
			if err != nil {
				return err
			}
			p := sessionParams(a, second.ID)
			p.OpenedBy = v.userID
			_, err = q.CreateCashSession(ctx, p)
			return err
		}},
		{"movement session", func(ctx context.Context, q *store.Queries, a, v seededUser) error {
			p := cashMovementParams(a)
			p.SessionID = v.sessionID
			_, err := q.CreateCashMovement(ctx, p)
			return err
		}},
		{"movement created_by", func(ctx context.Context, q *store.Queries, a, v seededUser) error {
			p := cashMovementParams(a)
			p.CreatedBy = v.userID
			_, err := q.CreateCashMovement(ctx, p)
			return err
		}},
		{"movement authorized_by", func(ctx context.Context, q *store.Queries, a, v seededUser) error {
			p := cashMovementParams(a)
			p.AuthorizedBy = &v.userID
			_, err := q.CreateCashMovement(ctx, p)
			return err
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			inTx(t, pool, func(ctx context.Context, tx pgx.Tx) {
				attacker, victim := seedTwoTenants(ctx, t, tx)

				requirePgError(t, tt.insert(ctx, store.New(tx), attacker, victim), pgForeignKeyViolation)
			})
		})
	}
}

// beginAs opens a transaction scoped to tenantID that rolls back at the end
// unless the test commits it.
func beginAs(ctx context.Context, t *testing.T, pool *pgxpool.Pool, tenantID uuid.UUID) pgx.Tx {
	t.Helper()

	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	setTenant(ctx, t, tx, tenantID)
	return tx
}

// waitsForCommit runs second while first is uncommitted, checks that it waits,
// commits first, and returns second's error.
func waitsForCommit(ctx context.Context, t *testing.T, first pgx.Tx, second func() error) error {
	t.Helper()

	done := make(chan error, 1)
	go func() { done <- second() }()
	select {
	case err := <-done:
		t.Fatalf("second operation did not wait for the first one: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}
	return <-done
}

// This test commits, so it leaves one test tenant in the database.
func TestSimultaneousCashOperations(t *testing.T) {
	pool := appPool(t)
	ctx := t.Context()

	setup, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	defer func() { _ = setup.Rollback(context.WithoutCancel(ctx)) }()
	owner := seedUser(ctx, t, setup, "cash-race-"+uuid.NewString()+"@example.com")
	register, err := store.New(setup).CreateCashRegister(ctx, registerParams(owner, "CAJA-1"))
	if err != nil {
		t.Fatalf("create cash register: %v", err)
	}
	if err := setup.Commit(ctx); err != nil {
		t.Fatalf("commit: %v", err)
	}

	// Two openings of the same register: only the first one wins.
	first, second := beginAs(ctx, t, pool, owner.tenantID), beginAs(ctx, t, pool, owner.tenantID)
	session, err := store.New(first).CreateCashSession(ctx, sessionParams(owner, register.ID))
	if err != nil {
		t.Fatalf("CreateCashSession() error = %v", err)
	}
	owner.sessionID = session.ID
	err = waitsForCommit(ctx, t, first, func() error {
		_, err := store.New(second).CreateCashSession(ctx, sessionParams(owner, register.ID))
		return err
	})
	requirePgError(t, err, pgUniqueViolation)
	_ = second.Rollback(ctx)

	// A closing locks the session first (waiting for in-flight movements), then
	// sums movements in a subsequent query so the expected total never misses one.
	first, second = beginAs(ctx, t, pool, owner.tenantID), beginAs(ctx, t, pool, owner.tenantID)
	if _, err := store.New(first).CreateCashMovement(ctx, cashMovementParams(owner)); err != nil {
		t.Fatalf("CreateCashMovement() error = %v", err)
	}
	if err := waitsForCommit(ctx, t, first, func() error {
		locked, err := store.New(second).LockCashSession(ctx, store.LockCashSessionParams{
			TenantID: owner.tenantID, ID: owner.sessionID,
		})
		if err != nil {
			return err
		}
		var delta int64
		if err := second.QueryRow(ctx, `
			SELECT COALESCE(SUM(CASE WHEN movement_type = 'cash_in' THEN amount_cents ELSE -amount_cents END), 0)
			FROM cash_movements WHERE tenant_id = $1 AND session_id = $2`,
			owner.tenantID, owner.sessionID).Scan(&delta); err != nil {
			return err
		}
		expected := locked.OpeningCashCents + delta
		if expected != 4_000_000 {
			t.Errorf("expected cash = %d, want 4000000 (including concurrent cash_out)", expected)
		}
		_, err = second.Exec(ctx, `UPDATE cash_register_sessions
			SET expected_cash_cents = $3, counted_cash_cents = $3, discrepancy_cents = 0,
			    closed_by = opened_by, closed_at = now()
			WHERE tenant_id = $1 AND id = $2`,
			owner.tenantID, owner.sessionID, expected)
		return err
	}); err != nil {
		t.Fatalf("close session: %v", err)
	}

	// A movement that arrives during that closing waits and is rejected.
	third := beginAs(ctx, t, pool, owner.tenantID)
	err = waitsForCommit(ctx, t, second, func() error {
		_, err := store.New(third).CreateCashMovement(ctx, cashMovementParams(owner))
		return err
	})
	requirePgError(t, err, pgCheckViolation)
	_ = third.Rollback(ctx)

	// Deactivating a register while a session is opening waits and is rejected.
	first, second = beginAs(ctx, t, pool, owner.tenantID), beginAs(ctx, t, pool, owner.tenantID)
	if _, err := store.New(first).CreateCashSession(ctx, sessionParams(owner, register.ID)); err != nil {
		t.Fatalf("CreateCashSession() error = %v", err)
	}
	err = waitsForCommit(ctx, t, first, func() error {
		_, err := second.Exec(ctx, "UPDATE cash_registers SET is_active = false WHERE tenant_id = $1 AND id = $2",
			owner.tenantID, register.ID)
		return err
	})
	requirePgError(t, err, pgCheckViolation)
	_ = second.Rollback(ctx)

	// Opening a session while a register is being deactivated waits and is rejected.
	regTx := beginAs(ctx, t, pool, owner.tenantID)
	secondReg, err := store.New(regTx).CreateCashRegister(ctx, registerParams(owner, "CAJA-2"))
	if err != nil {
		t.Fatalf("CreateCashRegister(CAJA-2) error = %v", err)
	}
	if err := regTx.Commit(ctx); err != nil {
		t.Fatalf("commit second register: %v", err)
	}
	first, second = beginAs(ctx, t, pool, owner.tenantID), beginAs(ctx, t, pool, owner.tenantID)
	if _, err := first.Exec(ctx, "UPDATE cash_registers SET is_active = false WHERE tenant_id = $1 AND id = $2",
		owner.tenantID, secondReg.ID); err != nil {
		t.Fatalf("deactivate CAJA-2: %v", err)
	}
	err = waitsForCommit(ctx, t, first, func() error {
		_, err := store.New(second).CreateCashSession(ctx, sessionParams(owner, secondReg.ID))
		return err
	})
	requirePgError(t, err, pgCheckViolation)
	_ = second.Rollback(ctx)
}
