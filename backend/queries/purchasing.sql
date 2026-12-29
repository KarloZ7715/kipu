-- All purchasing queries must run inside WithTenant. purchases, purchase_items,
-- and purchase_reversals are append-only posted documents: never add UPDATE or
-- DELETE queries for them.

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

-- CreatePurchase numbers the invoice attempt after the reversed purchases with
-- the same invoice, so it only conflicts with one that is not reversed.
-- name: CreatePurchase :one
INSERT INTO purchases (
    tenant_id, id, supplier_id, location_id, supplier_invoice_number,
    purchased_on, fiscal_profile_id, subtotal_cents, tax_total_cents, total_cents,
    created_by, invoice_attempt
)
VALUES (
    sqlc.arg(tenant_id), sqlc.arg(id), sqlc.arg(supplier_id), sqlc.arg(location_id),
    sqlc.narg(supplier_invoice_number), sqlc.arg(purchased_on), sqlc.arg(fiscal_profile_id),
    sqlc.arg(subtotal_cents), sqlc.arg(tax_total_cents), sqlc.arg(total_cents), sqlc.arg(created_by),
    1 + (
        SELECT count(*)
        FROM purchases AS prior
        JOIN purchase_reversals AS r
            ON r.tenant_id = prior.tenant_id AND r.purchase_id = prior.id
        WHERE prior.tenant_id = sqlc.arg(tenant_id)
          AND prior.supplier_id = sqlc.arg(supplier_id)
          AND lower(prior.supplier_invoice_number) = lower(sqlc.narg(supplier_invoice_number)::text)
    )
)
RETURNING *;

-- name: CreatePurchaseReversal :one
INSERT INTO purchase_reversals (tenant_id, purchase_id, reason, created_by)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: PurchaseIsReversed :one
SELECT EXISTS (
    SELECT 1 FROM purchase_reversals AS r
    WHERE r.tenant_id = p.tenant_id AND r.purchase_id = p.id
)
FROM purchases AS p
WHERE p.tenant_id = $1 AND p.id = $2;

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
    p.fiscal_profile_id,
    p.subtotal_cents,
    p.tax_total_cents,
    p.total_cents,
    p.created_by,
    u.full_name AS created_by_name,
    p.created_at,
    r.id AS reversal_id,
    r.reason AS reversal_reason,
    r.created_by AS reversed_by,
    ru.full_name AS reversed_by_name,
    r.created_at AS reversed_at
FROM purchases AS p
JOIN suppliers AS s ON s.tenant_id = p.tenant_id AND s.id = p.supplier_id
JOIN locations AS l ON l.tenant_id = p.tenant_id AND l.id = p.location_id
JOIN users AS u ON u.tenant_id = p.tenant_id AND u.id = p.created_by
LEFT JOIN purchase_reversals AS r ON r.tenant_id = p.tenant_id AND r.purchase_id = p.id
LEFT JOIN users AS ru ON ru.tenant_id = r.tenant_id AND ru.id = r.created_by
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
    p.fiscal_profile_id,
    p.subtotal_cents,
    p.tax_total_cents,
    p.total_cents,
    p.created_by,
    u.full_name AS created_by_name,
    p.created_at,
    r.id AS reversal_id,
    r.reason AS reversal_reason,
    r.created_by AS reversed_by,
    ru.full_name AS reversed_by_name,
    r.created_at AS reversed_at
FROM purchases AS p
JOIN suppliers AS s ON s.tenant_id = p.tenant_id AND s.id = p.supplier_id
JOIN locations AS l ON l.tenant_id = p.tenant_id AND l.id = p.location_id
JOIN users AS u ON u.tenant_id = p.tenant_id AND u.id = p.created_by
LEFT JOIN purchase_reversals AS r ON r.tenant_id = p.tenant_id AND r.purchase_id = p.id
LEFT JOIN users AS ru ON ru.tenant_id = r.tenant_id AND ru.id = r.created_by
WHERE p.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(supplier_id)::uuid IS NULL OR p.supplier_id = sqlc.narg(supplier_id)::uuid)
  AND (sqlc.narg(location_id)::uuid IS NULL OR p.location_id = sqlc.narg(location_id)::uuid)
  AND (sqlc.narg(date_from)::date IS NULL OR p.purchased_on >= sqlc.narg(date_from)::date)
  AND (sqlc.narg(date_to)::date IS NULL OR p.purchased_on <= sqlc.narg(date_to)::date)
  AND (sqlc.narg(invoice_pattern)::text IS NULL
       OR p.supplier_invoice_number ILIKE sqlc.narg(invoice_pattern)::text ESCAPE '\')
ORDER BY p.purchased_on DESC, p.created_at DESC, p.id DESC
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountPurchasesFiltered :one
SELECT COUNT(*) FROM purchases AS p
WHERE p.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(supplier_id)::uuid IS NULL OR p.supplier_id = sqlc.narg(supplier_id)::uuid)
  AND (sqlc.narg(location_id)::uuid IS NULL OR p.location_id = sqlc.narg(location_id)::uuid)
  AND (sqlc.narg(date_from)::date IS NULL OR p.purchased_on >= sqlc.narg(date_from)::date)
  AND (sqlc.narg(date_to)::date IS NULL OR p.purchased_on <= sqlc.narg(date_to)::date)
  AND (sqlc.narg(invoice_pattern)::text IS NULL
       OR p.supplier_invoice_number ILIKE sqlc.narg(invoice_pattern)::text ESCAPE '\');

-- Purchase items ------------------------------------------------------------

-- name: ListPresentationsForPurchase :many
SELECT
    pp.id AS presentation_id,
    pp.product_id,
    pp.conversion_factor,
    pp.is_active AS presentation_is_active,
    p.is_active AS product_is_active,
    p.requires_lot
FROM product_presentations AS pp
JOIN products AS p ON p.tenant_id = pp.tenant_id AND p.id = pp.product_id
WHERE pp.tenant_id = sqlc.arg(tenant_id)
  AND pp.id = ANY(sqlc.arg(presentation_ids)::uuid[]);

-- LotIsExpired tells whether a lot with this expiry date can no longer be
-- received.
-- name: LotIsExpired :one
SELECT (sqlc.arg(expires_on)::date < business_date(now()))::boolean AS expired;

-- name: CreatePurchaseItem :one
INSERT INTO purchase_items (
    tenant_id, purchase_id, line_number, product_id, presentation_id, movement_id,
    quantity, conversion_factor, base_quantity, unit_cost_cents, base_unit_cost, line_total_cents,
    tax_type, tax_rate, cost_includes_tax, tax_base_cents, tax_amount_cents, tax_deductible, batch_id
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19)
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
    pi.tax_type,
    pi.tax_rate,
    pi.cost_includes_tax,
    pi.tax_base_cents,
    pi.tax_amount_cents,
    pi.tax_deductible,
    pi.batch_id,
    b.lot_code,
    b.expires_on,
    pi.created_at
FROM purchase_items AS pi
JOIN products AS pr ON pr.tenant_id = pi.tenant_id AND pr.id = pi.product_id
JOIN product_presentations AS pp
    ON pp.tenant_id = pi.tenant_id
   AND pp.product_id = pi.product_id
   AND pp.id = pi.presentation_id
LEFT JOIN inventory_batches AS b
    ON b.tenant_id = pi.tenant_id AND b.product_id = pi.product_id AND b.id = pi.batch_id
WHERE pi.tenant_id = $1 AND pi.purchase_id = $2
ORDER BY pi.line_number;
