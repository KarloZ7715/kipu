-- All cash queries must run inside WithTenant. cash_movements is append-only,
-- and a closed session cannot change.

-- Cash registers --------------------------------------------------------------

-- name: CreateCashRegister :one
INSERT INTO cash_registers (tenant_id, location_id, code, name)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- ListCashRegisters returns every register, or only register_id when set, with
-- its open session. It must never select the expected cash: cashiers read it.
-- name: ListCashRegisters :many
SELECT r.id, r.location_id, l.name AS location_name, r.code, r.name, r.is_active,
       r.created_at, r.updated_at,
       s.id AS session_id, s.opened_at, u.full_name AS opened_by_name
FROM cash_registers AS r
JOIN locations AS l ON l.tenant_id = r.tenant_id AND l.id = r.location_id
LEFT JOIN cash_register_sessions AS s
    ON s.tenant_id = r.tenant_id AND s.register_id = r.id AND s.closed_at IS NULL
LEFT JOIN users AS u ON u.tenant_id = s.tenant_id AND u.id = s.opened_by
WHERE r.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(register_id)::uuid IS NULL OR r.id = sqlc.narg(register_id)::uuid)
ORDER BY r.code;

-- name: GetCashRegister :one
SELECT * FROM cash_registers
WHERE tenant_id = $1 AND id = $2;

-- LockCashRegister makes opening a session and deactivating the register wait
-- for each other. NO KEY UPDATE does not block rows that reference it.
-- name: LockCashRegister :one
SELECT * FROM cash_registers
WHERE tenant_id = $1 AND id = $2
FOR NO KEY UPDATE;

-- name: UpdateCashRegister :exec
UPDATE cash_registers
SET code = sqlc.arg(code), name = sqlc.arg(name), is_active = sqlc.arg(is_active)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id);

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

-- LockCashSessionForMovement makes a closing wait for the movement, but not
-- other movements and sales of the session.
-- name: LockCashSessionForMovement :one
SELECT * FROM cash_register_sessions
WHERE tenant_id = $1 AND id = $2
FOR SHARE;

-- Cash movements --------------------------------------------------------------

-- name: CashMovementExists :one
SELECT EXISTS (SELECT 1 FROM cash_movements WHERE tenant_id = $1 AND id = $2);

-- CreateCashMovement takes the ID from the client, so a repeated request fails
-- instead of moving the cash twice.
-- name: CreateCashMovement :one
INSERT INTO cash_movements (
    tenant_id, id, session_id, movement_type, amount_cents, reason, created_by, authorized_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;
