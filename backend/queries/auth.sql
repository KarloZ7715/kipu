-- name: CreateAuthIdentity :exec
INSERT INTO auth_identities (email_normalized, tenant_id, user_id)
VALUES (lower(btrim(sqlc.arg(email)::text)), sqlc.arg(tenant_id), sqlc.arg(user_id));

-- name: LookupAuthIdentity :one
-- Pre-auth only: resolves one email to its tenant and user via auth_lookup.
-- sqlc cannot infer the columns of a RETURNS TABLE function, hence the casts.
SELECT l.tenant_id::uuid AS tenant_id, l.user_id::uuid AS user_id
FROM auth_lookup(sqlc.arg(email)::text) AS l (tenant_id, user_id);

-- name: GetPrincipal :one
-- Loads the user and its tenant status in one query. Must run inside WithTenant.
SELECT u.tenant_id, u.id AS user_id, u.full_name, u.role, u.password_hash, u.is_active, u.session_version,
       t.status AS tenant_status,
       ARRAY(SELECT jsonb_array_elements_text(t.enabled_modules) ORDER BY 1)::text[] AS enabled_modules
FROM users AS u
JOIN tenants AS t ON t.id = u.tenant_id
WHERE u.tenant_id = $1 AND u.id = $2;
