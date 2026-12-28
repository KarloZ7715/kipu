-- All PIN queries must run inside WithTenant.

-- name: ListPINUsers :many
-- Active users with a PIN in any of the given roles.
SELECT id AS user_id, full_name
FROM users
WHERE tenant_id = sqlc.arg(tenant_id) AND role = ANY(sqlc.arg(roles)::text[]) AND is_active AND pin_hash IS NOT NULL
ORDER BY full_name, id;

-- name: GetPINCandidateForUpdate :one
-- Locks the row so concurrent attempts on the same user are counted one at a
-- time and cannot overshoot the lockout threshold. NO KEY UPDATE does not block
-- rows that reference the user, such as sales, while the PIN is hashed.
SELECT id AS user_id, full_name, role, is_active, session_version, password_hash,
       pin_hash, pin_failed_attempts, pin_locked_until
FROM users
WHERE tenant_id = $1 AND id = $2
FOR NO KEY UPDATE;

-- name: LockApprovingSupervisor :one
-- Returns no row when the supervisor can no longer approve. The lock keeps
-- them from being demoted or deactivated until the transaction ends.
SELECT id FROM users
WHERE tenant_id = $1 AND id = $2 AND session_version = $3
  AND role IN ('owner', 'admin') AND is_active
FOR SHARE;

-- name: SetPINAttempts :exec
UPDATE users
SET pin_failed_attempts = sqlc.arg(failed_attempts), pin_locked_until = sqlc.narg(locked_until)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id);

-- name: SetUserPIN :exec
UPDATE users
SET pin_hash = sqlc.arg(pin_hash), pin_failed_attempts = 0, pin_locked_until = NULL
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id);
