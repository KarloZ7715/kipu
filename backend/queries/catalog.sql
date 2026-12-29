-- All catalog queries must run inside WithTenant.

-- Categories ----------------------------------------------------------------

-- name: CreateCategory :one
INSERT INTO categories (tenant_id, name)
VALUES ($1, $2)
RETURNING *;

-- name: BatchCreateCategories :batchexec
INSERT INTO categories (tenant_id, id, name)
VALUES ($1, $2, $3);

-- name: ListCategoryNames :many
SELECT id, name FROM categories
WHERE tenant_id = $1
ORDER BY name, id;

-- name: GetCategory :one
SELECT c.tenant_id, c.id, c.name, c.created_at, c.updated_at,
       COUNT(p.id)::bigint AS product_count
FROM categories AS c
LEFT JOIN products AS p
       ON p.tenant_id = c.tenant_id AND p.category_id = c.id
WHERE c.tenant_id = $1 AND c.id = $2
GROUP BY c.tenant_id, c.id, c.name, c.created_at, c.updated_at;

-- name: ListCategories :many
SELECT c.tenant_id, c.id, c.name, c.created_at, c.updated_at,
       COUNT(p.id)::bigint AS product_count
FROM categories AS c
LEFT JOIN products AS p
       ON p.tenant_id = c.tenant_id AND p.category_id = c.id
WHERE c.tenant_id = $1
GROUP BY c.tenant_id, c.id, c.name, c.created_at, c.updated_at
ORDER BY c.name, c.id;

-- name: UpdateCategory :one
UPDATE categories
SET name = sqlc.arg(name)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: CountProductsByCategory :one
SELECT COUNT(*)::bigint FROM products
WHERE tenant_id = $1 AND category_id = $2;

-- name: DeleteCategory :execrows
DELETE FROM categories
WHERE tenant_id = $1 AND id = $2;

-- Products ------------------------------------------------------------------

-- name: CreateProduct :one
INSERT INTO products (tenant_id, category_id, name, base_unit, min_stock, allow_negative_stock, requires_lot, is_medicine)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: BatchCreateProducts :batchexec
INSERT INTO products (tenant_id, id, category_id, name, base_unit, min_stock, allow_negative_stock, requires_lot, is_medicine)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListProductNames :many
SELECT id, name FROM products
WHERE tenant_id = $1;

-- name: GetProduct :one
SELECT * FROM products
WHERE tenant_id = $1 AND id = $2;

-- name: GetProductBaseUnitForUpdate :one
SELECT base_unit FROM products
WHERE tenant_id = $1 AND id = $2
FOR UPDATE;

-- name: ProductHasBaseUnitDependencies :one
SELECT (
    EXISTS (
        SELECT 1 FROM product_presentations AS pp
        WHERE pp.tenant_id = sqlc.arg(tenant_id) AND pp.product_id = sqlc.arg(product_id)
    )
    OR EXISTS (
        SELECT 1 FROM inventory_movements AS im
        WHERE im.tenant_id = sqlc.arg(tenant_id) AND im.product_id = sqlc.arg(product_id)
    )
    OR EXISTS (
        SELECT 1 FROM stock_balances AS sb
        WHERE sb.tenant_id = sqlc.arg(tenant_id) AND sb.product_id = sqlc.arg(product_id)
    )
)::boolean AS has_dependencies;

-- name: ListProducts :many
SELECT * FROM products
WHERE tenant_id = $1
ORDER BY name, id;

-- name: ListProductsFiltered :many
SELECT p.* FROM products AS p
WHERE p.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(category_id)::uuid IS NULL OR p.category_id = sqlc.narg(category_id)::uuid)
  AND (sqlc.narg(is_active)::boolean IS NULL OR p.is_active = sqlc.narg(is_active)::boolean)
  AND (
      cardinality(sqlc.arg(q_patterns)::text[]) = 0
      OR NOT EXISTS (
          SELECT 1
          FROM unnest(sqlc.arg(q_patterns)::text[]) AS tok(pat)
          WHERE public.f_unaccent(p.name) NOT ILIKE public.f_unaccent(tok.pat) ESCAPE '\'
      )
      OR EXISTS (
          SELECT 1 FROM product_presentations AS pp
          WHERE pp.tenant_id = p.tenant_id
            AND pp.product_id = p.id
            AND pp.barcode = sqlc.narg(q_exact)::text
      )
  )
ORDER BY
    CASE WHEN sqlc.arg(sort_by)::text = 'name_asc' THEN p.name END ASC,
    CASE WHEN sqlc.arg(sort_by)::text = 'name_desc' THEN p.name END DESC,
    CASE WHEN sqlc.arg(sort_by)::text = 'created_desc' THEN p.created_at END DESC,
    CASE WHEN sqlc.arg(sort_by)::text = 'created_asc' THEN p.created_at END ASC,
    CASE WHEN sqlc.arg(sort_by)::text = 'updated_desc' THEN p.updated_at END DESC,
    CASE WHEN sqlc.arg(sort_by)::text IN ('name_desc', 'created_desc', 'updated_desc') THEN p.id END DESC,
    p.id ASC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountProductsFiltered :one
SELECT COUNT(*) FROM products AS p
WHERE p.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(category_id)::uuid IS NULL OR p.category_id = sqlc.narg(category_id)::uuid)
  AND (sqlc.narg(is_active)::boolean IS NULL OR p.is_active = sqlc.narg(is_active)::boolean)
  AND (
      cardinality(sqlc.arg(q_patterns)::text[]) = 0
      OR NOT EXISTS (
          SELECT 1
          FROM unnest(sqlc.arg(q_patterns)::text[]) AS tok(pat)
          WHERE public.f_unaccent(p.name) NOT ILIKE public.f_unaccent(tok.pat) ESCAPE '\'
      )
      OR EXISTS (
          SELECT 1 FROM product_presentations AS pp
          WHERE pp.tenant_id = p.tenant_id
            AND pp.product_id = p.id
            AND pp.barcode = sqlc.narg(q_exact)::text
      )
  );

-- UpdateProduct leaves out requires_lot and is_medicine, which only change
-- through UpdateProductLotFlags.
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

-- name: TouchProductUpdatedAt :exec
UPDATE products
SET updated_at = now()
WHERE tenant_id = $1 AND id = $2;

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

-- name: BatchCreatePresentations :batchexec
INSERT INTO product_presentations (
    tenant_id, id, product_id, name, conversion_factor, barcode,
    sale_price_cents, price_includes_tax, tax_type, tax_rate
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10);

-- name: ListExistingBarcodes :many
SELECT barcode FROM product_presentations
WHERE tenant_id = sqlc.arg(tenant_id)
  AND barcode = ANY(sqlc.arg(barcodes)::text[]);

-- name: GetPresentation :one
SELECT * FROM product_presentations
WHERE tenant_id = $1 AND id = $2;

-- name: ListPresentationsByProduct :many
SELECT * FROM product_presentations
WHERE tenant_id = $1 AND product_id = $2
ORDER BY conversion_factor DESC, name, id;

-- name: ListPresentationsByProductIDs :many
SELECT * FROM product_presentations
WHERE tenant_id = sqlc.arg(tenant_id)
  AND product_id = ANY(sqlc.arg(product_ids)::uuid[])
ORDER BY product_id, conversion_factor DESC, name, id;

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

-- name: DeletePresentation :one
DELETE FROM product_presentations
WHERE tenant_id = $1 AND id = $2
RETURNING product_id;

-- name: GetPresentationByBarcode :one
-- Resolves a scanned barcode to exactly one presentation and its product.
SELECT
    pp.id AS presentation_id,
    pp.product_id,
    p.name AS product_name,
    p.base_unit,
    p.is_active AS product_is_active,
    p.requires_lot,
    p.is_medicine,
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

-- name: SearchSellablePresentations :many
-- Fast POS search across active products and active presentations by name or barcode.
SELECT
    pp.id AS presentation_id,
    pp.product_id,
    p.name AS product_name,
    p.base_unit,
    p.is_active AS product_is_active,
    p.requires_lot,
    p.is_medicine,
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
WHERE pp.tenant_id = sqlc.arg(tenant_id)
  AND p.is_active = true
  AND pp.is_active = true
  AND (
      pp.barcode = sqlc.arg(q_exact)::text
      OR NOT EXISTS (
          SELECT 1
          FROM unnest(sqlc.arg(q_patterns)::text[]) AS tok(pat)
          WHERE public.f_unaccent(p.name || ' ' || pp.name) NOT ILIKE public.f_unaccent(tok.pat) ESCAPE '\'
      )
  )
ORDER BY COALESCE(pp.barcode = sqlc.arg(q_exact)::text, false) DESC, p.name, pp.conversion_factor DESC, pp.name, pp.id
LIMIT sqlc.arg(page_limit);

-- ListSellablePresentations is the whole POS catalog. It has the columns of
-- SearchSellablePresentations; keep them in step.
-- name: ListSellablePresentations :many
SELECT
    pp.id AS presentation_id,
    pp.product_id,
    p.name AS product_name,
    p.base_unit,
    p.is_active AS product_is_active,
    p.requires_lot,
    p.is_medicine,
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
WHERE pp.tenant_id = sqlc.arg(tenant_id)
  AND p.is_active = true
  AND pp.is_active = true
ORDER BY p.name, p.id, pp.conversion_factor, pp.id;
