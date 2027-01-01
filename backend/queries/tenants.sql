-- CreateTenant creates the tenant row only. Callers must also create its first
-- fiscal profile in the same transaction.
-- name: CreateTenant :one
INSERT INTO tenants (id)
VALUES ($1)
RETURNING *;

-- name: GetTenant :one
SELECT * FROM tenants
WHERE id = $1;

-- LockTenant serializes changes to tenant-wide settings. NO KEY UPDATE does
-- not block inserts that reference the tenant, such as sales.
-- name: LockTenant :one
SELECT id FROM tenants
WHERE id = $1
FOR NO KEY UPDATE;

-- name: SetPrivacyContact :exec
UPDATE tenants
SET privacy_contact = sqlc.arg(privacy_contact)::text
WHERE id = sqlc.arg(id);

-- name: SetCashierDiscountPercent :exec
UPDATE tenants
SET cashier_discount_percent = sqlc.arg(percent)
WHERE id = sqlc.arg(id);

-- SetTenantModule adds or removes one module and returns the enabled ones.
-- name: SetTenantModule :one
UPDATE tenants
SET enabled_modules = CASE
    WHEN sqlc.arg(enabled)::boolean
        THEN (enabled_modules - sqlc.arg(module)::text) || jsonb_build_array(sqlc.arg(module)::text)
    ELSE enabled_modules - sqlc.arg(module)::text
END
WHERE id = sqlc.arg(tenant_id)
RETURNING ARRAY(SELECT jsonb_array_elements_text(enabled_modules) ORDER BY 1)::text[] AS enabled_modules;
