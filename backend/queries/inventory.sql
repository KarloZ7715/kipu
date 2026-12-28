-- All inventory queries must run inside WithTenant. inventory_movements is
-- append-only: never add UPDATE or DELETE queries for it.

-- Inventory movements ---------------------------------------------------------

-- name: CreateMovement :one
INSERT INTO inventory_movements (
    tenant_id, location_id, product_id, batch_id, movement_type,
    quantity_delta, unit_cost, created_by,
    source_type, source_id, reason, balance_after, avg_cost_after
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING *;

-- name: BatchCreateMovements :batchexec
INSERT INTO inventory_movements (
    tenant_id, location_id, product_id, batch_id, movement_type,
    quantity_delta, unit_cost, created_by,
    source_type, source_id, reason, balance_after, avg_cost_after
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13);

-- ListProductMovements returns movements for one product ordered by seq DESC so
-- the newest row per balance key always reflects the current stock_balances row.
-- name: ListProductMovements :many
SELECT m.id,
       m.seq,
       m.location_id,
       l.name AS location_name,
       m.product_id,
       m.batch_id,
       m.movement_type,
       m.quantity_delta,
       m.unit_cost,
       m.balance_after,
       m.avg_cost_after,
       m.source_type,
       m.source_id,
       m.reason,
       m.created_by,
       u.full_name AS created_by_name,
       m.created_at,
       p.supplier_invoice_number AS purchase_invoice_number,
       s.name AS purchase_supplier_name
FROM inventory_movements AS m
JOIN locations AS l
    ON l.tenant_id = m.tenant_id AND l.id = m.location_id
JOIN users AS u
    ON u.tenant_id = m.tenant_id AND u.id = m.created_by
LEFT JOIN purchases AS p
    ON m.source_type = 'purchase' AND p.tenant_id = m.tenant_id AND p.id = m.source_id
LEFT JOIN suppliers AS s
    ON s.tenant_id = p.tenant_id AND s.id = p.supplier_id
WHERE m.tenant_id = sqlc.arg(tenant_id)
  AND m.product_id = sqlc.arg(product_id)
  AND (sqlc.narg(location_id)::uuid IS NULL OR m.location_id = sqlc.narg(location_id)::uuid)
  AND (sqlc.narg(batch_id)::uuid IS NULL OR m.batch_id = sqlc.narg(batch_id)::uuid)
  AND (sqlc.narg(movement_type)::text IS NULL OR m.movement_type = sqlc.narg(movement_type)::text)
  AND (sqlc.narg(created_from)::timestamptz IS NULL OR m.created_at >= sqlc.narg(created_from)::timestamptz)
  AND (sqlc.narg(created_to)::timestamptz IS NULL OR m.created_at < sqlc.narg(created_to)::timestamptz)
ORDER BY m.seq DESC
LIMIT sqlc.arg(row_limit)
OFFSET sqlc.arg(row_offset);

-- SummarizeProductMovements returns filtered counts and totals together with
-- opening and closing balances in a single scan over the product's movements.
-- name: SummarizeProductMovements :one
SELECT count(*) FILTER (
           WHERE (sqlc.narg(movement_type)::text IS NULL OR m.movement_type = sqlc.narg(movement_type)::text)
             AND (sqlc.narg(created_from)::timestamptz IS NULL OR m.created_at >= sqlc.narg(created_from)::timestamptz)
             AND (sqlc.narg(created_to)::timestamptz IS NULL OR m.created_at < sqlc.narg(created_to)::timestamptz)
       ) AS total,
       COALESCE(sum(m.quantity_delta) FILTER (
           WHERE m.quantity_delta > 0
             AND (sqlc.narg(movement_type)::text IS NULL OR m.movement_type = sqlc.narg(movement_type)::text)
             AND (sqlc.narg(created_from)::timestamptz IS NULL OR m.created_at >= sqlc.narg(created_from)::timestamptz)
             AND (sqlc.narg(created_to)::timestamptz IS NULL OR m.created_at < sqlc.narg(created_to)::timestamptz)
       ), 0)::numeric(18, 3) AS total_in,
       COALESCE(sum(-m.quantity_delta) FILTER (
           WHERE m.quantity_delta < 0
             AND (sqlc.narg(movement_type)::text IS NULL OR m.movement_type = sqlc.narg(movement_type)::text)
             AND (sqlc.narg(created_from)::timestamptz IS NULL OR m.created_at >= sqlc.narg(created_from)::timestamptz)
             AND (sqlc.narg(created_to)::timestamptz IS NULL OR m.created_at < sqlc.narg(created_to)::timestamptz)
       ), 0)::numeric(18, 3) AS total_out,
       count(*) FILTER (
           WHERE sqlc.narg(created_from)::timestamptz IS NOT NULL
             AND m.created_at < sqlc.narg(created_from)::timestamptz
       ) AS prior_count,
       COALESCE(sum(m.quantity_delta) FILTER (
           WHERE sqlc.narg(created_from)::timestamptz IS NOT NULL
             AND m.created_at < sqlc.narg(created_from)::timestamptz
       ), 0)::numeric(18, 3) AS opening_balance,
       COALESCE(sum(m.quantity_delta) FILTER (
           WHERE sqlc.narg(created_to)::timestamptz IS NULL
              OR m.created_at < sqlc.narg(created_to)::timestamptz
       ), 0)::numeric(18, 3) AS closing_balance
FROM inventory_movements AS m
WHERE m.tenant_id = sqlc.arg(tenant_id)
  AND m.product_id = sqlc.arg(product_id)
  AND (sqlc.narg(location_id)::uuid IS NULL OR m.location_id = sqlc.narg(location_id)::uuid)
  AND (sqlc.narg(batch_id)::uuid IS NULL OR m.batch_id = sqlc.narg(batch_id)::uuid);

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

-- name: ListProductStockBalancesWithLocation :many
SELECT sb.id,
       sb.location_id,
       l.name AS location_name,
       sb.product_id,
       sb.batch_id,
       sb.quantity,
       sb.avg_cost
FROM stock_balances AS sb
JOIN locations AS l
    ON l.tenant_id = sb.tenant_id AND l.id = sb.location_id
WHERE sb.tenant_id = $1 AND sb.product_id = $2
ORDER BY l.name, sb.location_id, sb.batch_id NULLS FIRST;

-- Negative-stock rules --------------------------------------------------------

-- ListNegativeStockRules resolves each product's rule: the product's
-- allow_negative_stock when set, otherwise its tenant's.
-- name: ListNegativeStockRules :many
SELECT p.id AS product_id,
       COALESCE(p.allow_negative_stock, t.allow_negative_stock)::boolean AS allow_negative_stock
FROM products AS p
JOIN tenants AS t ON t.id = p.tenant_id
WHERE p.tenant_id = sqlc.arg(tenant_id) AND p.id = ANY(sqlc.arg(product_ids)::uuid[]);
