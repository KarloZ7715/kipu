-- name: CreateUser :one
INSERT INTO users (tenant_id, full_name, role, password_hash)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users
WHERE tenant_id = $1 AND id = $2;

-- ListUsers returns the users of the business, or only user_id when it is set.
-- It never returns hashes.
-- name: ListUsers :many
SELECT u.id, u.full_name, u.role, u.is_active, a.email_normalized AS email,
       (u.pin_hash IS NOT NULL)::boolean AS has_pin,
       (u.password_setup_hash IS NOT NULL)::boolean AS awaiting_password,
       EXISTS (
           SELECT 1 FROM user_policy_acceptances AS p
           WHERE p.tenant_id = u.tenant_id AND p.user_id = u.id
             AND p.policy_version = sqlc.arg(policy_version)
       ) AS policy_accepted
FROM users AS u
LEFT JOIN auth_identities AS a ON a.tenant_id = u.tenant_id AND a.user_id = u.id
WHERE u.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(user_id)::uuid IS NULL OR u.id = sqlc.narg(user_id)::uuid)
ORDER BY u.is_active DESC, lower(u.full_name), u.id;

-- UpdateUser depends on CountActiveUsers, so run both while holding LockTenant.
-- end_sessions closes every session of the user.
-- name: UpdateUser :exec
UPDATE users
SET full_name = sqlc.arg(full_name), role = sqlc.arg(role), is_active = sqlc.arg(is_active),
    session_version = session_version + sqlc.arg(end_sessions)::boolean::integer
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id);

-- CountActiveUsers counts the users that use up admin_user_limit, and the
-- owners who can enter: those who already set a password.
-- name: CountActiveUsers :one
SELECT count(*) FILTER (WHERE role <> 'cashier') AS admin_users,
       count(*) FILTER (WHERE role = 'owner' AND password_setup_hash IS NULL) AS owners
FROM users
WHERE tenant_id = $1 AND is_active;
