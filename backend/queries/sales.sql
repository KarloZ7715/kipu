-- All sales queries must run inside WithTenant. sales and its child tables are
-- append-only: never add UPDATE or DELETE queries for them.

-- NextSaleNumber takes the next number and locks the counter until the
-- transaction ends. Roll back if the sale is not created, or the number is lost.
-- name: NextSaleNumber :one
INSERT INTO sale_counters (tenant_id, last_number)
VALUES ($1, 1)
ON CONFLICT (tenant_id) DO UPDATE SET last_number = sale_counters.last_number + 1
RETURNING last_number;

-- CreateSale returns no row when client_sale_id was already used in the tenant.
-- Then roll back, load the sale with GetSaleByClientSaleID, and compare
-- request_hash. The names of the cashier and the register are copied for the
-- receipt, because both can change later.
-- name: CreateSale :one
INSERT INTO sales (
    tenant_id, id, client_sale_id, request_hash, sale_number,
    location_id, register_id, session_id, fiscal_profile_id, customer_id,
    buyer_id_type, buyer_id_number, buyer_name, buyer_email,
    subtotal_cents, tax_total_cents, total_cents, discount_cents, cash_rounding_cents,
    occurred_at, created_by, authorized_by, line_count,
    cashier_name, register_code
)
VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22, $23,
    (SELECT u.full_name FROM users AS u WHERE u.tenant_id = $1 AND u.id = $21),
    (SELECT r.code FROM cash_registers AS r WHERE r.tenant_id = $1 AND r.id = $7)
)
ON CONFLICT ON CONSTRAINT sales_client_sale_id_key DO NOTHING
RETURNING *;

-- name: GetSale :one
SELECT * FROM sales
WHERE tenant_id = $1 AND id = $2;

-- ListSales returns a page of the history, newest first. The dates are days in
-- Colombia. created_by narrows it to the sales one user recorded: a cashier gets
-- only their own. A cashier must also not receive total_cents from the list,
-- which would add a shift up at a glance.
-- name: ListSales :many
SELECT id, sale_number, occurred_at, cashier_name, register_code, line_count, total_cents
FROM sales
WHERE tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(created_by)::uuid IS NULL OR created_by = sqlc.narg(created_by)::uuid)
  AND (sqlc.narg(sale_number)::bigint IS NULL OR sale_number = sqlc.narg(sale_number)::bigint)
  AND occurred_at >= COALESCE(sqlc.narg(date_from)::date, '-infinity')::timestamp AT TIME ZONE 'America/Bogota'
  AND occurred_at < (COALESCE(sqlc.narg(date_to)::date, 'infinity') + 1)::timestamp AT TIME ZONE 'America/Bogota'
ORDER BY occurred_at DESC, id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountSales :one
SELECT count(*)
FROM sales
WHERE tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(created_by)::uuid IS NULL OR created_by = sqlc.narg(created_by)::uuid)
  AND (sqlc.narg(sale_number)::bigint IS NULL OR sale_number = sqlc.narg(sale_number)::bigint)
  AND occurred_at >= COALESCE(sqlc.narg(date_from)::date, '-infinity')::timestamp AT TIME ZONE 'America/Bogota'
  AND occurred_at < (COALESCE(sqlc.narg(date_to)::date, 'infinity') + 1)::timestamp AT TIME ZONE 'America/Bogota';

-- ListPresentationsForSale returns what a sale line snapshots from the catalog.
-- name: ListPresentationsForSale :many
SELECT
    pp.id AS presentation_id,
    pp.product_id,
    p.name AS product_name,
    pp.name AS presentation_name,
    pp.conversion_factor,
    pp.sale_price_cents,
    pp.price_includes_tax,
    pp.tax_type,
    pp.tax_rate,
    pp.is_active AS presentation_is_active,
    p.is_active AS product_is_active
FROM product_presentations AS pp
JOIN products AS p ON p.tenant_id = pp.tenant_id AND p.id = pp.product_id
WHERE pp.tenant_id = sqlc.arg(tenant_id)
  AND pp.id = ANY(sqlc.arg(presentation_ids)::uuid[]);

-- name: GetSaleByClientSaleID :one
SELECT * FROM sales
WHERE tenant_id = $1 AND client_sale_id = $2;

-- name: CreateSaleItem :one
INSERT INTO sale_items (
    tenant_id, sale_id, line_number, product_id, presentation_id,
    product_name, presentation_name, conversion_factor, quantity, base_quantity,
    list_price_cents, price_includes_tax, discount_cents, sale_discount_cents,
    tax_type, tax_base_cents, tax_amount_cents, line_total_cents, cogs_cents
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
RETURNING *;

-- ListSaleItems includes cogs_cents, which a cashier must never receive.
-- name: ListSaleItems :many
SELECT * FROM sale_items
WHERE tenant_id = $1 AND sale_id = $2
ORDER BY line_number;

-- name: CreateSaleItemTax :one
INSERT INTO sale_item_taxes (
    tenant_id, sale_item_id, tax_code, base_cents, rate, fixed_amount_cents, amount_cents
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListSaleItemTaxes :many
SELECT t.*
FROM sale_item_taxes AS t
JOIN sale_items AS i ON i.tenant_id = t.tenant_id AND i.id = t.sale_item_id
WHERE t.tenant_id = $1 AND i.sale_id = $2
ORDER BY i.line_number, t.tax_code;

-- name: CreateSaleItemAllocation :one
INSERT INTO sale_item_allocations (
    tenant_id, sale_item_id, product_id, batch_id, movement_id, base_quantity, cogs_cents
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListSaleItemAllocations :many
SELECT a.*
FROM sale_item_allocations AS a
JOIN sale_items AS i ON i.tenant_id = a.tenant_id AND i.id = a.sale_item_id
WHERE a.tenant_id = $1 AND i.sale_id = $2
ORDER BY i.line_number, a.batch_id NULLS FIRST;

-- name: CreateSalePayment :one
INSERT INTO sale_payments (
    tenant_id, sale_id, method, amount_cents, tendered_cents, change_cents, reference_code
)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: ListSalePayments :many
SELECT * FROM sale_payments
WHERE tenant_id = $1 AND sale_id = $2
ORDER BY id;
