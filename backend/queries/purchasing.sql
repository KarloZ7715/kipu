-- All purchasing queries must run inside WithTenant. purchases and
-- purchase_items are append-only posted documents: never add UPDATE or DELETE
-- queries for them.

-- Suppliers -----------------------------------------------------------------

-- name: CreateSupplier :one
INSERT INTO suppliers (tenant_id, name, nit, contact_name, phone, email, address)
VALUES ($1, $2, $3, $4, $5, $6, $7)
RETURNING *;

-- name: GetSupplier :one
SELECT * FROM suppliers
WHERE tenant_id = $1 AND id = $2;

-- name: UpdateSupplier :one
UPDATE suppliers
SET name         = sqlc.arg(name),
    nit          = sqlc.narg(nit),
    contact_name = sqlc.narg(contact_name),
    phone        = sqlc.narg(phone),
    email        = sqlc.narg(email),
    address      = sqlc.narg(address),
    is_active    = sqlc.arg(is_active)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: ListSuppliersFiltered :many
SELECT s.* FROM suppliers AS s
WHERE s.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(is_active)::boolean IS NULL OR s.is_active = sqlc.narg(is_active)::boolean)
  AND (
      cardinality(sqlc.arg(q_patterns)::text[]) = 0
      OR NOT EXISTS (
          SELECT 1
          FROM unnest(sqlc.arg(q_patterns)::text[]) AS tok(pat)
          WHERE public.f_unaccent(s.name) NOT ILIKE public.f_unaccent(tok.pat) ESCAPE '\'
            AND COALESCE(s.nit, '') NOT ILIKE replace(tok.pat, '.', '') ESCAPE '\'
      )
  )
ORDER BY s.name, s.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountSuppliersFiltered :one
SELECT COUNT(*) FROM suppliers AS s
WHERE s.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(is_active)::boolean IS NULL OR s.is_active = sqlc.narg(is_active)::boolean)
  AND (
      cardinality(sqlc.arg(q_patterns)::text[]) = 0
      OR NOT EXISTS (
          SELECT 1
          FROM unnest(sqlc.arg(q_patterns)::text[]) AS tok(pat)
          WHERE public.f_unaccent(s.name) NOT ILIKE public.f_unaccent(tok.pat) ESCAPE '\'
            AND COALESCE(s.nit, '') NOT ILIKE replace(tok.pat, '.', '') ESCAPE '\'
      )
  );

-- Purchases -----------------------------------------------------------------

-- name: CreatePurchase :one
INSERT INTO purchases (
    tenant_id, id, supplier_id, location_id, supplier_invoice_number,
    purchased_on, total_cents, created_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- name: GetPurchase :one
SELECT
    p.tenant_id,
    p.id,
    p.supplier_id,
    s.name AS supplier_name,
    p.location_id,
    l.name AS location_name,
    p.supplier_invoice_number,
    p.purchased_on,
    p.status,
    p.total_cents,
    p.created_by,
    u.full_name AS created_by_name,
    p.created_at
FROM purchases AS p
JOIN suppliers AS s ON s.tenant_id = p.tenant_id AND s.id = p.supplier_id
JOIN locations AS l ON l.tenant_id = p.tenant_id AND l.id = p.location_id
JOIN users AS u ON u.tenant_id = p.tenant_id AND u.id = p.created_by
WHERE p.tenant_id = $1 AND p.id = $2;

-- name: ListPurchasesFiltered :many
SELECT
    p.tenant_id,
    p.id,
    p.supplier_id,
    s.name AS supplier_name,
    p.location_id,
    l.name AS location_name,
    p.supplier_invoice_number,
    p.purchased_on,
    p.status,
    p.total_cents,
    p.created_by,
    u.full_name AS created_by_name,
    p.created_at
FROM purchases AS p
JOIN suppliers AS s ON s.tenant_id = p.tenant_id AND s.id = p.supplier_id
JOIN locations AS l ON l.tenant_id = p.tenant_id AND l.id = p.location_id
JOIN users AS u ON u.tenant_id = p.tenant_id AND u.id = p.created_by
WHERE p.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(supplier_id)::uuid IS NULL OR p.supplier_id = sqlc.narg(supplier_id)::uuid)
  AND (sqlc.narg(location_id)::uuid IS NULL OR p.location_id = sqlc.narg(location_id)::uuid)
  AND (sqlc.narg(date_from)::date IS NULL OR p.purchased_on >= sqlc.narg(date_from)::date)
  AND (sqlc.narg(date_to)::date IS NULL OR p.purchased_on <= sqlc.narg(date_to)::date)
ORDER BY p.purchased_on DESC, p.created_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountPurchasesFiltered :one
SELECT COUNT(*) FROM purchases AS p
WHERE p.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(supplier_id)::uuid IS NULL OR p.supplier_id = sqlc.narg(supplier_id)::uuid)
  AND (sqlc.narg(location_id)::uuid IS NULL OR p.location_id = sqlc.narg(location_id)::uuid)
  AND (sqlc.narg(date_from)::date IS NULL OR p.purchased_on >= sqlc.narg(date_from)::date)
  AND (sqlc.narg(date_to)::date IS NULL OR p.purchased_on <= sqlc.narg(date_to)::date);

-- Purchase items ------------------------------------------------------------

-- name: ListPresentationsForPurchase :many
SELECT
    pp.id AS presentation_id,
    pp.product_id,
    pp.conversion_factor,
    pp.is_active AS presentation_is_active,
    p.is_active AS product_is_active
FROM product_presentations AS pp
JOIN products AS p ON p.tenant_id = pp.tenant_id AND p.id = pp.product_id
WHERE pp.tenant_id = sqlc.arg(tenant_id)
  AND pp.id = ANY(sqlc.arg(presentation_ids)::uuid[]);

-- name: CreatePurchaseItem :one
INSERT INTO purchase_items (
    tenant_id, purchase_id, line_number, product_id, presentation_id, movement_id,
    quantity, conversion_factor, base_quantity, unit_cost_cents, base_unit_cost, line_total_cents
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12)
RETURNING *;

-- name: ListPurchaseItems :many
SELECT
    pi.tenant_id,
    pi.id,
    pi.purchase_id,
    pi.line_number,
    pi.product_id,
    pr.name AS product_name,
    pr.base_unit,
    pi.presentation_id,
    pp.name AS presentation_name,
    pi.movement_id,
    pi.quantity,
    pi.conversion_factor,
    pi.base_quantity,
    pi.unit_cost_cents,
    pi.base_unit_cost,
    pi.line_total_cents,
    pi.created_at
FROM purchase_items AS pi
JOIN products AS pr ON pr.tenant_id = pi.tenant_id AND pr.id = pi.product_id
JOIN product_presentations AS pp
    ON pp.tenant_id = pi.tenant_id
   AND pp.product_id = pi.product_id
   AND pp.id = pi.presentation_id
WHERE pi.tenant_id = $1 AND pi.purchase_id = $2
ORDER BY pi.line_number;
