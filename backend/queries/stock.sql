-- All stock count and alert queries must run inside WithTenant. stock_counts is
-- append-only: never add UPDATE or DELETE queries for it.

-- Physical counts -------------------------------------------------------------

-- name: CreateStockCount :one
INSERT INTO stock_counts (
    tenant_id, id, location_id, product_id, batch_id,
    system_quantity, counted_quantity, stock_version, note, created_by
)
VALUES (
    sqlc.arg(tenant_id), sqlc.arg(id), sqlc.arg(location_id), sqlc.arg(product_id), sqlc.narg(batch_id),
    sqlc.arg(system_quantity), sqlc.arg(counted_quantity), sqlc.narg(stock_version), sqlc.narg(note),
    sqlc.arg(created_by)
)
RETURNING *;

-- name: GetStockCount :one
SELECT c.*, m.id AS movement_id
FROM stock_counts AS c
LEFT JOIN inventory_movements AS m
    ON m.tenant_id = c.tenant_id AND m.source_type = 'count' AND m.source_id = c.id
WHERE c.tenant_id = $1 AND c.id = $2;

-- name: ListStockCounts :many
SELECT c.*,
       m.id AS movement_id,
       p.name AS product_name,
       p.base_unit,
       l.name AS location_name,
       b.lot_code,
       u.full_name AS created_by_name
FROM stock_counts AS c
JOIN products AS p
    ON p.tenant_id = c.tenant_id AND p.id = c.product_id
JOIN locations AS l
    ON l.tenant_id = c.tenant_id AND l.id = c.location_id
JOIN users AS u
    ON u.tenant_id = c.tenant_id AND u.id = c.created_by
LEFT JOIN inventory_batches AS b
    ON b.tenant_id = c.tenant_id AND b.id = c.batch_id
LEFT JOIN inventory_movements AS m
    ON m.tenant_id = c.tenant_id AND m.source_type = 'count' AND m.source_id = c.id
WHERE c.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(location_id)::uuid IS NULL OR c.location_id = sqlc.narg(location_id)::uuid)
  AND (NOT sqlc.arg(only_differences)::boolean OR c.counted_quantity <> c.system_quantity)
ORDER BY c.created_at DESC, c.id DESC
LIMIT sqlc.arg(row_limit)
OFFSET sqlc.arg(row_offset);

-- name: CountStockCounts :one
SELECT count(*) FROM stock_counts AS c
WHERE c.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(location_id)::uuid IS NULL OR c.location_id = sqlc.narg(location_id)::uuid)
  AND (NOT sqlc.arg(only_differences)::boolean OR c.counted_quantity <> c.system_quantity);

-- Alerts ----------------------------------------------------------------------

-- ListNegativeStock returns balances below zero, inactive products included.
-- since is when the balance last crossed from zero or more to below zero, and
-- the purchase is the latest one of the product that was not reversed. No index
-- covers quantity < 0: it would stop the HOT updates that sales rely on. Each
-- lateral id is joined back to its table so sqlc types the columns as nullable.
-- name: ListNegativeStock :many
SELECT sb.product_id,
       p.name AS product_name,
       p.base_unit,
       p.is_active,
       sb.location_id,
       l.name AS location_name,
       sb.quantity,
       crossing.created_at AS since,
       purchase.id AS purchase_id,
       purchase.purchased_on,
       supplier.name AS supplier_name
FROM stock_balances AS sb
JOIN products AS p
    ON p.tenant_id = sb.tenant_id AND p.id = sb.product_id
JOIN locations AS l
    ON l.tenant_id = sb.tenant_id AND l.id = sb.location_id
LEFT JOIN LATERAL (
    SELECT m.id
    FROM inventory_movements AS m
    WHERE m.tenant_id = sb.tenant_id
      AND m.product_id = sb.product_id
      AND m.location_id = sb.location_id
      AND m.batch_id IS NOT DISTINCT FROM sb.batch_id
      AND m.balance_after < 0
      AND m.balance_after - m.quantity_delta >= 0
    ORDER BY m.seq DESC
    LIMIT 1
) AS last_crossing ON true
LEFT JOIN inventory_movements AS crossing
    ON crossing.tenant_id = sb.tenant_id AND crossing.id = last_crossing.id
LEFT JOIN LATERAL (
    SELECT pu.id
    FROM purchase_items AS pi
    JOIN purchases AS pu
        ON pu.tenant_id = pi.tenant_id AND pu.id = pi.purchase_id
    WHERE pi.tenant_id = sb.tenant_id
      AND pi.product_id = sb.product_id
      AND NOT EXISTS (
          SELECT 1 FROM purchase_reversals AS r
          WHERE r.tenant_id = pu.tenant_id AND r.purchase_id = pu.id
      )
    ORDER BY pu.purchased_on DESC, pu.created_at DESC, pu.id DESC
    LIMIT 1
) AS last_purchase ON true
LEFT JOIN purchases AS purchase
    ON purchase.tenant_id = sb.tenant_id AND purchase.id = last_purchase.id
LEFT JOIN suppliers AS supplier
    ON supplier.tenant_id = sb.tenant_id AND supplier.id = purchase.supplier_id
WHERE sb.tenant_id = sqlc.arg(tenant_id)
  AND sb.quantity < 0
  AND (sqlc.narg(location_id)::uuid IS NULL OR sb.location_id = sqlc.narg(location_id)::uuid)
ORDER BY crossing.created_at ASC NULLS LAST, p.name, sb.id
LIMIT sqlc.arg(row_limit)
OFFSET sqlc.arg(row_offset);

-- name: CountNegativeStock :one
SELECT count(*) FROM stock_balances AS sb
WHERE sb.tenant_id = sqlc.arg(tenant_id)
  AND sb.quantity < 0
  AND (sqlc.narg(location_id)::uuid IS NULL OR sb.location_id = sqlc.narg(location_id)::uuid);

-- ListLowStock returns active products with a minimum whose unexpired stock,
-- over every location, is between zero and that minimum. A product below zero
-- is in ListNegativeStock instead. CountLowStock must keep the same predicate.
-- name: ListLowStock :many
SELECT p.id AS product_id,
       p.name AS product_name,
       p.base_unit,
       p.min_stock,
       s.sellable,
       s.expired
FROM products AS p
CROSS JOIN LATERAL (
    SELECT COALESCE(sum(sb.quantity) FILTER (
               WHERE b.id IS NULL OR b.expires_on >= business_date(now())
           ), 0)::numeric(14, 3) AS sellable,
           COALESCE(sum(sb.quantity) FILTER (
               WHERE b.expires_on < business_date(now())
           ), 0)::numeric(14, 3) AS expired
    FROM stock_balances AS sb
    LEFT JOIN inventory_batches AS b
        ON b.tenant_id = sb.tenant_id AND b.id = sb.batch_id
    WHERE sb.tenant_id = p.tenant_id AND sb.product_id = p.id
) AS s
WHERE p.tenant_id = sqlc.arg(tenant_id)
  AND p.is_active
  AND p.min_stock > 0
  AND s.sellable >= 0
  AND s.sellable <= p.min_stock
ORDER BY s.sellable / p.min_stock, p.name, p.id
LIMIT sqlc.arg(row_limit)
OFFSET sqlc.arg(row_offset);

-- name: CountLowStock :one
SELECT count(*)
FROM products AS p
CROSS JOIN LATERAL (
    SELECT COALESCE(sum(sb.quantity) FILTER (
               WHERE b.id IS NULL OR b.expires_on >= business_date(now())
           ), 0) AS sellable
    FROM stock_balances AS sb
    LEFT JOIN inventory_batches AS b
        ON b.tenant_id = sb.tenant_id AND b.id = sb.batch_id
    WHERE sb.tenant_id = p.tenant_id AND sb.product_id = p.id
) AS s
WHERE p.tenant_id = sqlc.arg(tenant_id)
  AND p.is_active
  AND p.min_stock > 0
  AND s.sellable >= 0
  AND s.sellable <= p.min_stock;

-- name: CountProductsWithMinStock :one
SELECT count(*) FROM products
WHERE tenant_id = $1 AND is_active AND min_stock > 0;
