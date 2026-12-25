-- All inventory queries must run inside WithTenant. inventory_movements is
-- append-only: never add UPDATE or DELETE queries for it.

-- Inventory movements ---------------------------------------------------------

-- name: CreateMovement :one
INSERT INTO inventory_movements (
    tenant_id, location_id, product_id, batch_id, movement_type, quantity_delta, unit_cost, created_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: BatchCreateMovements :batchexec
INSERT INTO inventory_movements (
    tenant_id, location_id, product_id, batch_id, movement_type, quantity_delta, unit_cost, created_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: ListProductMovements :many
SELECT * FROM inventory_movements
WHERE tenant_id = sqlc.arg(tenant_id) AND product_id = sqlc.arg(product_id)
ORDER BY created_at DESC, id DESC
LIMIT sqlc.arg(row_limit);

-- name: SumMovementQuantity :one
SELECT COALESCE(sum(quantity_delta), 0)::numeric(14, 3) AS quantity
FROM inventory_movements
WHERE tenant_id = sqlc.arg(tenant_id)
  AND location_id = sqlc.arg(location_id)
  AND product_id = sqlc.arg(product_id)
  AND batch_id IS NOT DISTINCT FROM sqlc.narg(batch_id);

-- Stock balances --------------------------------------------------------------

-- name: EnsureStockBalance :exec
INSERT INTO stock_balances (tenant_id, location_id, product_id, batch_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT ON CONSTRAINT stock_balances_key DO NOTHING;

-- name: BatchCreateStockBalances :batchexec
INSERT INTO stock_balances (tenant_id, location_id, product_id, batch_id, quantity, avg_cost)
VALUES ($1, $2, $3, $4, $5, $6);

-- LockStockBalance locks one balance until the transaction ends. Callers that
-- lock several must go in (product_id, batch_id) ascending order.
-- name: LockStockBalance :one
SELECT * FROM stock_balances
WHERE tenant_id = sqlc.arg(tenant_id)
  AND location_id = sqlc.arg(location_id)
  AND product_id = sqlc.arg(product_id)
  AND batch_id IS NOT DISTINCT FROM sqlc.narg(batch_id)
FOR UPDATE;

-- name: UpdateStockBalance :one
UPDATE stock_balances
SET quantity = sqlc.arg(quantity), avg_cost = sqlc.arg(avg_cost)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: ListProductStockBalances :many
SELECT * FROM stock_balances
WHERE tenant_id = $1 AND product_id = $2
ORDER BY location_id, batch_id NULLS FIRST;

-- Negative-stock rules --------------------------------------------------------

-- ListNegativeStockRules resolves each product's rule: the product's
-- allow_negative_stock when set, otherwise its tenant's.
-- name: ListNegativeStockRules :many
SELECT p.id AS product_id,
       COALESCE(p.allow_negative_stock, t.allow_negative_stock)::boolean AS allow_negative_stock
FROM products AS p
JOIN tenants AS t ON t.id = p.tenant_id
WHERE p.tenant_id = sqlc.arg(tenant_id) AND p.id = ANY(sqlc.arg(product_ids)::uuid[]);
