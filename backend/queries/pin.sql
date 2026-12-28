-- All PIN queries must run inside WithTenant.

-- name: ListPINUsers :many
-- Cashiers the POS can switch to: active and with a PIN set.
SELECT id AS user_id, full_name
FROM users
WHERE tenant_id = $1 AND role = 'cashier' AND is_active AND pin_hash IS NOT NULL
ORDER BY full_name, id;

-- name: GetPINCandidateForUpdate :one
-- Locks the row so concurrent attempts on the same user are counted one at a
-- time and cannot overshoot the lockout threshold.
SELECT id AS user_id, full_name, role, is_active, session_version, pin_hash, pin_failed_attempts, pin_locked_until
FROM users
WHERE tenant_id = $1 AND id = $2
FOR UPDATE;

-- name: SetPINAttempts :exec
UPDATE users
SET pin_failed_attempts = sqlc.arg(failed_attempts), pin_locked_until = sqlc.narg(locked_until)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id);

-- name: SetUserPIN :exec
UPDATE users
SET pin_hash = sqlc.arg(pin_hash), pin_failed_attempts = 0, pin_locked_until = NULL
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id);
