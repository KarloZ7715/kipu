-- All cash queries must run inside WithTenant. cash_movements is append-only,
-- and a closed session cannot change.

-- Cash registers --------------------------------------------------------------

-- name: CreateCashRegister :one
INSERT INTO cash_registers (tenant_id, location_id, code, name)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- Cash register sessions ------------------------------------------------------

-- name: CreateCashSession :one
INSERT INTO cash_register_sessions (tenant_id, register_id, opening_cash_cents, opened_by)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetOpenCashSession :one
SELECT * FROM cash_register_sessions
WHERE tenant_id = $1 AND register_id = $2 AND closed_at IS NULL;

-- name: LockCashSession :one
SELECT * FROM cash_register_sessions
WHERE tenant_id = $1 AND id = $2
FOR UPDATE;

-- Cash movements --------------------------------------------------------------

-- name: CreateCashMovement :one
INSERT INTO cash_movements (
    tenant_id, session_id, movement_type, amount_cents, reason, created_by, authorized_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;
