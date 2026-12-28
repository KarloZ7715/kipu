-- All sales queries must run inside WithTenant. Sales, items, and payments are
-- historical: kipu_app can only update the fiscal columns of sales.

-- CreateSale returns no row when client_sale_id was already used in the
-- tenant; load the existing sale with GetSaleByClientSaleID. A concurrent
-- insert of the same client_sale_id waits here until the first one commits or
-- rolls back, so call it before changing stock.
-- name: CreateSale :one
INSERT INTO sales (
    tenant_id, client_sale_id, location_id, fiscal_profile_id,
    buyer_id_type, buyer_id_number, buyer_name, buyer_email,
    subtotal_cents, tax_total_cents, total_cents, cash_rounding_cents, created_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
ON CONFLICT ON CONSTRAINT sales_client_sale_id_key DO NOTHING
RETURNING *;

-- name: GetSale :one
SELECT * FROM sales
WHERE tenant_id = $1 AND id = $2;

-- name: GetSaleByClientSaleID :one
SELECT * FROM sales
WHERE tenant_id = $1 AND client_sale_id = $2;

-- name: CreateSaleItem :one
INSERT INTO sale_items (
    tenant_id, sale_id, line_number, product_id, presentation_id,
    product_name, presentation_name, conversion_factor, quantity,
    unit_price_cents, price_includes_tax, unit_cost,
    tax_type, tax_rate, tax_base_cents, tax_amount_cents, line_total_cents
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17)
RETURNING *;

-- name: ListSaleItems :many
SELECT * FROM sale_items
WHERE tenant_id = $1 AND sale_id = $2
ORDER BY line_number;

-- name: CreateSalePayment :one
INSERT INTO sale_payments (tenant_id, sale_id, method, amount_cents, reference_code)
VALUES ($1, $2, $3, $4, $5)
RETURNING *;

-- name: ListSalePayments :many
SELECT * FROM sale_payments
WHERE tenant_id = $1 AND sale_id = $2
ORDER BY id;
