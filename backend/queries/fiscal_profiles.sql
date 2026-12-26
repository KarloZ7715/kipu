-- Fiscal profiles are append-only: never add UPDATE or DELETE queries for them.

-- name: CreateFiscalProfile :one
INSERT INTO tenant_fiscal_profiles (
    tenant_id, valid_from, person_type, document_type, document_number, verification_digit,
    legal_name, tax_regime, is_simple_regime, rut_responsibilities,
    invoicing_obligation, issuance_mode, created_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING *;

-- GetFiscalProfileOn returns the profile in force on a date: the latest one
-- that started by then. Dates before the first profile get the first one,
-- because a purchase may be dated before the tenant joined Kipu. Use it
-- through fiscal.ProfileOn.
-- name: GetFiscalProfileOn :one
SELECT * FROM tenant_fiscal_profiles
WHERE tenant_id = sqlc.arg(tenant_id)
ORDER BY valid_from <= sqlc.arg(on_date)::date DESC, abs(valid_from - sqlc.arg(on_date)::date)
LIMIT 1;

-- name: ListFiscalProfiles :many
SELECT p.*, u.full_name AS created_by_name
FROM tenant_fiscal_profiles AS p
LEFT JOIN users AS u ON u.tenant_id = p.tenant_id AND u.id = p.created_by
WHERE p.tenant_id = $1
ORDER BY p.valid_from DESC;
