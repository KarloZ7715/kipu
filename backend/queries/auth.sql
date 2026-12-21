-- name: CreateAuthIdentity :exec
INSERT INTO auth_identities (email_normalized, tenant_id, user_id)
VALUES (lower(btrim(sqlc.arg(email)::text)), sqlc.arg(tenant_id), sqlc.arg(user_id));

-- name: LookupAuthIdentity :one
-- Pre-auth only: resolves one email to its tenant and user via auth_lookup.
-- sqlc cannot infer the columns of a RETURNS TABLE function, hence the casts.
SELECT l.tenant_id::uuid AS tenant_id, l.user_id::uuid AS user_id
FROM auth_lookup(sqlc.arg(email)::text) AS l (tenant_id, user_id);
