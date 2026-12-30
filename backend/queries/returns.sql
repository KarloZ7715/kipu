-- Returns must run inside WithTenant. sale_returns and its child tables are
-- append-only, like sales: never add UPDATE or DELETE queries for them.

-- LockSaleReturns makes the returns of a sale wait for each other until the
-- transaction ends. kipu_app cannot lock rows of sales, which are immutable.
-- Read earlier returns in a later statement.
-- name: LockSaleReturns :exec
SELECT pg_advisory_xact_lock(hashtextextended('sale_return:' || sqlc.arg(sale_id)::uuid::text, 0));

-- name: GetSaleReturn :one
SELECT * FROM sale_returns
WHERE tenant_id = $1 AND id = $2;

-- name: CreateSaleReturn :exec
INSERT INTO sale_returns (
    tenant_id, id, request_hash, sale_id, sequence, kind, location_id, register_id, session_id,
    reason, subtotal_cents, tax_total_cents, total_cents, rounding_cents, created_by, authorized_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16);

-- name: CreateSaleReturnItem :exec
INSERT INTO sale_return_items (
    tenant_id, return_id, sale_item_id, allocation_id, destination, base_quantity,
    tax_base_cents, tax_amount_cents, total_cents, cogs_cents, movement_id, writeoff_movement_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12);

-- name: CreateSaleReturnRefund :exec
INSERT INTO sale_return_refunds (tenant_id, return_id, method, amount_cents, reference_code)
VALUES ($1, $2, $3, $4, $5);

-- ListReturnableStock returns what each line of a sale took from each lot, at
-- what cost, and how much of it came back.
-- name: ListReturnableStock :many
SELECT a.id AS allocation_id, i.id AS sale_item_id, i.line_number, i.product_id,
       i.product_name, i.presentation_name, i.conversion_factor,
       a.batch_id, b.lot_code, b.expires_on,
       COALESCE(b.expires_on < business_date(now()), false)::boolean AS is_expired,
       a.base_quantity AS sold_quantity, a.cogs_cents, m.unit_cost,
       COALESCE(r.base_quantity, 0)::numeric(14, 3) AS returned_quantity,
       COALESCE(r.cogs_cents, 0)::bigint AS returned_cogs_cents
FROM sale_items AS i
JOIN sale_item_allocations AS a ON a.tenant_id = i.tenant_id AND a.sale_item_id = i.id
JOIN inventory_movements AS m ON m.tenant_id = a.tenant_id AND m.id = a.movement_id
LEFT JOIN inventory_batches AS b ON b.tenant_id = a.tenant_id AND b.id = a.batch_id
LEFT JOIN LATERAL (
    SELECT sum(ri.base_quantity) AS base_quantity, sum(ri.cogs_cents) AS cogs_cents
    FROM sale_return_items AS ri
    WHERE ri.tenant_id = a.tenant_id AND ri.allocation_id = a.id
) AS r ON true
WHERE i.tenant_id = $1 AND i.sale_id = $2
ORDER BY i.line_number, b.expires_on, a.id;

-- name: ListSaleReturns :many
SELECT r.*, u.full_name AS created_by_name, s.full_name AS authorized_by_name
FROM sale_returns AS r
JOIN users AS u ON u.tenant_id = r.tenant_id AND u.id = r.created_by
LEFT JOIN users AS s ON s.tenant_id = r.tenant_id AND s.id = r.authorized_by
WHERE r.tenant_id = $1 AND r.sale_id = $2
ORDER BY r.sequence;

-- ListSaleReturnItems includes cogs_cents, which a cashier must never receive.
-- name: ListSaleReturnItems :many
SELECT ri.*
FROM sale_return_items AS ri
JOIN sale_returns AS r ON r.tenant_id = ri.tenant_id AND r.id = ri.return_id
JOIN sale_items AS i ON i.tenant_id = ri.tenant_id AND i.id = ri.sale_item_id
WHERE ri.tenant_id = $1 AND r.sale_id = $2
ORDER BY r.sequence, i.line_number, ri.allocation_id, ri.destination;

-- name: ListSaleReturnRefunds :many
SELECT f.*
FROM sale_return_refunds AS f
JOIN sale_returns AS r ON r.tenant_id = f.tenant_id AND r.id = f.return_id
WHERE f.tenant_id = $1 AND r.sale_id = $2
ORDER BY r.sequence, f.method;
