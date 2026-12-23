-- All catalog queries must run inside WithTenant.

-- Categories ----------------------------------------------------------------

-- name: CreateCategory :one
INSERT INTO categories (tenant_id, name)
VALUES ($1, $2)
RETURNING *;

-- name: ListCategories :many
SELECT * FROM categories
WHERE tenant_id = $1
ORDER BY name, id;

-- name: UpdateCategory :one
UPDATE categories
SET name = sqlc.arg(name)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: DeleteCategory :execrows
DELETE FROM categories
WHERE tenant_id = $1 AND id = $2;

-- Products ------------------------------------------------------------------

-- name: CreateProduct :one
INSERT INTO products (tenant_id, category_id, name, base_unit, min_stock, allow_negative_stock)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetProduct :one
SELECT * FROM products
WHERE tenant_id = $1 AND id = $2;

-- name: ListProducts :many
SELECT * FROM products
WHERE tenant_id = $1
ORDER BY name, id;

-- name: UpdateProduct :one
UPDATE products
SET category_id          = sqlc.narg(category_id),
    name                 = sqlc.arg(name),
    base_unit            = sqlc.arg(base_unit),
    min_stock            = sqlc.arg(min_stock),
    allow_negative_stock = sqlc.narg(allow_negative_stock),
    is_active            = sqlc.arg(is_active)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: DeleteProduct :execrows
DELETE FROM products
WHERE tenant_id = $1 AND id = $2;

-- Product presentations -----------------------------------------------------

-- name: CreatePresentation :one
INSERT INTO product_presentations (
    tenant_id, product_id, name, conversion_factor, barcode,
    sale_price_cents, price_includes_tax, tax_type, tax_rate
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
RETURNING *;

-- name: ListPresentationsByProduct :many
SELECT * FROM product_presentations
WHERE tenant_id = $1 AND product_id = $2
ORDER BY conversion_factor DESC, name, id;

-- name: UpdatePresentation :one
UPDATE product_presentations
SET name               = sqlc.arg(name),
    conversion_factor  = sqlc.arg(conversion_factor),
    barcode            = sqlc.narg(barcode),
    sale_price_cents   = sqlc.arg(sale_price_cents),
    price_includes_tax = sqlc.arg(price_includes_tax),
    tax_type           = sqlc.arg(tax_type),
    tax_rate           = sqlc.arg(tax_rate),
    is_active          = sqlc.arg(is_active)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: DeletePresentation :execrows
DELETE FROM product_presentations
WHERE tenant_id = $1 AND id = $2;

-- name: GetPresentationByBarcode :one
-- Resolves a scanned barcode to exactly one presentation and its product.
SELECT
    pp.id AS presentation_id,
    pp.product_id,
    p.name AS product_name,
    p.base_unit,
    p.is_active AS product_is_active,
    pp.name AS presentation_name,
    pp.conversion_factor,
    pp.barcode,
    pp.sale_price_cents,
    pp.price_includes_tax,
    pp.tax_type,
    pp.tax_rate,
    pp.is_active AS presentation_is_active
FROM product_presentations AS pp
JOIN products AS p ON p.tenant_id = pp.tenant_id AND p.id = pp.product_id
WHERE pp.tenant_id = $1 AND pp.barcode = $2;
