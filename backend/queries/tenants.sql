-- name: CreateTenant :one
INSERT INTO tenants (id, nit, legal_name, tax_regime)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetTenant :one
SELECT * FROM tenants
WHERE id = $1;
