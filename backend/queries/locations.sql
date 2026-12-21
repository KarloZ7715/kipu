-- name: CreateLocation :one
INSERT INTO locations (tenant_id, name, address)
VALUES ($1, $2, $3)
RETURNING *;
