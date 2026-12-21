-- name: CreateUser :one
INSERT INTO users (tenant_id, full_name, role, password_hash)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetUser :one
SELECT * FROM users
WHERE tenant_id = $1 AND id = $2;
