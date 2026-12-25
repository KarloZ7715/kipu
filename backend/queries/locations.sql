-- name: CreateLocation :one
INSERT INTO locations (tenant_id, name, address)
VALUES ($1, $2, $3)
RETURNING *;

-- name: ListLocations :many
SELECT * FROM locations
WHERE tenant_id = $1
ORDER BY created_at, id;

-- name: GetLocation :one
SELECT * FROM locations
WHERE tenant_id = $1 AND id = $2;
