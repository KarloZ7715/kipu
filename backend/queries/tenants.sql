-- CreateTenant creates the tenant row only. Callers must also create its first
-- fiscal profile in the same transaction.
-- name: CreateTenant :one
INSERT INTO tenants (id)
VALUES ($1)
RETURNING *;

-- name: GetTenant :one
SELECT * FROM tenants
WHERE id = $1;
