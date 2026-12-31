-- Device queries run inside WithTenant, except LookupTrustedDevice.

-- name: LookupTrustedDevice :one
-- Pre-auth only: resolves one token hash to its tenant and device via
-- trusted_device_lookup. sqlc cannot infer the columns of a RETURNS TABLE
-- function, hence the casts.
SELECT l.tenant_id::uuid AS tenant_id, l.device_id::uuid AS device_id
FROM trusted_device_lookup(sqlc.arg(token_hash)::bytea) AS l (tenant_id, device_id);

-- name: CreateTrustedDevice :one
INSERT INTO trusted_devices (tenant_id, name, cash_register_id, token_hash, created_by, expires_at)
VALUES (
    sqlc.arg(tenant_id), sqlc.arg(name), sqlc.narg(cash_register_id), sqlc.arg(token_hash), sqlc.arg(created_by),
    now() + sqlc.arg(lifetime_seconds)::bigint * interval '1 second'
)
RETURNING id;

-- name: GetTrustedDevice :one
-- register_id is NULL when the device has no register or it is inactive.
SELECT d.id, d.name, r.id AS register_id,
       (d.revoked_at IS NOT NULL)::boolean AS revoked,
       (d.expires_at <= now())::boolean AS expired,
       t.status AS tenant_status
FROM trusted_devices AS d
JOIN tenants AS t ON t.id = d.tenant_id
LEFT JOIN cash_registers AS r
    ON r.tenant_id = d.tenant_id AND r.id = d.cash_register_id AND r.is_active
WHERE d.tenant_id = sqlc.arg(tenant_id) AND d.id = sqlc.arg(id);

-- name: TouchTrustedDevice :one
-- Slides the expiry of a device that is still trusted. No row means it is not.
UPDATE trusted_devices
SET last_used_at = now(),
    expires_at = now() + sqlc.arg(lifetime_seconds)::bigint * interval '1 second'
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
  AND revoked_at IS NULL AND expires_at > now()
RETURNING id;

-- name: RevokeTrustedDevice :execrows
UPDATE trusted_devices
SET revoked_at = now(), revoked_by = sqlc.arg(revoked_by)::uuid
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id) AND revoked_at IS NULL;

-- name: RevokeExpiredDevicesNamed :exec
-- An expired device keeps its name until it is revoked.
UPDATE trusted_devices
SET revoked_at = now(), revoked_by = sqlc.arg(revoked_by)::uuid
WHERE tenant_id = sqlc.arg(tenant_id) AND lower(name) = lower(sqlc.arg(name)::text)
  AND revoked_at IS NULL AND expires_at <= now();

-- name: ListTrustedDevices :many
SELECT d.id, d.name,
       r.id AS register_id, r.code AS register_code, r.name AS register_name,
       c.full_name AS created_by_name, d.created_at, d.last_used_at, d.expires_at, d.revoked_at,
       v.full_name AS revoked_by_name,
       (CASE
            WHEN d.revoked_at IS NOT NULL THEN 'revoked'
            WHEN d.expires_at <= now() THEN 'expired'
            ELSE 'active'
        END)::text AS status,
       (d.id IS NOT DISTINCT FROM sqlc.narg(current_id)::uuid)::boolean AS is_current
FROM trusted_devices AS d
JOIN users AS c ON c.tenant_id = d.tenant_id AND c.id = d.created_by
LEFT JOIN users AS v ON v.tenant_id = d.tenant_id AND v.id = d.revoked_by
LEFT JOIN cash_registers AS r ON r.tenant_id = d.tenant_id AND r.id = d.cash_register_id
WHERE d.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(device_id)::uuid IS NULL OR d.id = sqlc.narg(device_id)::uuid)
ORDER BY d.created_at DESC, d.id;
