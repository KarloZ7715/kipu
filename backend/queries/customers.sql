-- All customer queries must run inside WithTenant.

-- CreateCustomer returns no row when the document already belongs to a
-- customer. A unique violation would instead write the document to the
-- database server log.
-- name: CreateCustomer :one
INSERT INTO customers (
    tenant_id, document_type, document_number, name, email, phone, address,
    data_basis, data_purpose, consent_at, consent_policy_version, consent_recorded_by, created_by
)
VALUES (
    sqlc.arg(tenant_id), sqlc.arg(document_type), sqlc.arg(document_number), sqlc.arg(name),
    sqlc.narg(email), sqlc.narg(phone), sqlc.narg(address), sqlc.arg(data_basis), sqlc.arg(data_purpose),
    CASE WHEN sqlc.arg(data_basis)::text = 'consent' THEN now() END,
    sqlc.narg(consent_policy_version), sqlc.narg(consent_recorded_by), sqlc.arg(created_by)
)
ON CONFLICT ON CONSTRAINT customers_document_key DO NOTHING
RETURNING *;

-- LockCustomerForSale makes a suppression wait for the transaction, and returns
-- no row for a suppressed customer.
-- name: LockCustomerForSale :one
SELECT * FROM customers
WHERE tenant_id = $1 AND id = $2 AND suppressed_at IS NULL
FOR SHARE;

-- LockCustomer locks a customer to change it. It waits for the sales in
-- progress, so read them in a later statement.
-- name: LockCustomer :one
SELECT * FROM customers
WHERE tenant_id = $1 AND id = $2 AND suppressed_at IS NULL
FOR UPDATE;

-- name: GetActiveCustomer :one
SELECT * FROM customers
WHERE tenant_id = $1 AND id = $2 AND suppressed_at IS NULL;

-- GetCustomerByDocument never finds a suppressed customer, which has none.
-- name: GetCustomerByDocument :one
SELECT * FROM customers
WHERE tenant_id = $1 AND document_type = $2 AND document_number = $3;

-- SearchCustomers matches the names that hold every pattern, or the document.
-- name: SearchCustomers :many
SELECT * FROM customers AS c
WHERE c.tenant_id = sqlc.arg(tenant_id) AND c.suppressed_at IS NULL
  AND (
      cardinality(sqlc.arg(name_patterns)::text[]) = 0
      OR c.document_number LIKE sqlc.narg(document_pattern)::text ESCAPE '\'
      OR NOT EXISTS (
          SELECT 1
          FROM unnest(sqlc.arg(name_patterns)::text[]) AS tok(pat)
          WHERE public.f_unaccent(c.name) NOT ILIKE public.f_unaccent(tok.pat) ESCAPE '\'
      )
  )
ORDER BY lower(c.name), c.id
LIMIT sqlc.arg(page_limit) OFFSET sqlc.arg(page_offset);

-- name: CountCustomers :one
SELECT count(*) FROM customers AS c
WHERE c.tenant_id = sqlc.arg(tenant_id) AND c.suppressed_at IS NULL
  AND (
      cardinality(sqlc.arg(name_patterns)::text[]) = 0
      OR c.document_number LIKE sqlc.narg(document_pattern)::text ESCAPE '\'
      OR NOT EXISTS (
          SELECT 1
          FROM unnest(sqlc.arg(name_patterns)::text[]) AS tok(pat)
          WHERE public.f_unaccent(c.name) NOT ILIKE public.f_unaccent(tok.pat) ESCAPE '\'
      )
  );

-- name: UpdateCustomerIdentity :one
UPDATE customers
SET document_type = sqlc.arg(document_type), document_number = sqlc.arg(document_number),
    name = sqlc.arg(name), email = sqlc.narg(email)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id) AND suppressed_at IS NULL
RETURNING *;

-- name: UpdateCustomerBasis :one
UPDATE customers
SET data_basis = sqlc.arg(data_basis), data_purpose = sqlc.arg(data_purpose),
    consent_at = CASE WHEN sqlc.arg(data_basis)::text = 'consent' THEN now() END,
    consent_policy_version = sqlc.narg(consent_policy_version),
    consent_recorded_by = sqlc.narg(consent_recorded_by)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id) AND suppressed_at IS NULL
RETURNING *;

-- SuppressCustomer clears the identity and keeps the row that sales point at.
-- name: SuppressCustomer :exec
UPDATE customers
SET document_type = NULL, document_number = NULL, name = NULL, email = NULL,
    phone = NULL, address = NULL, suppressed_at = now()
WHERE tenant_id = $1 AND id = $2 AND suppressed_at IS NULL;

-- CustomerDebtCents is what the customer still owes: what was sold on account,
-- less what returns took off that debt.
-- name: CustomerDebtCents :one
SELECT (
    COALESCE((
        SELECT sum(p.amount_cents)
        FROM sales AS s
        JOIN sale_payments AS p ON p.tenant_id = s.tenant_id AND p.sale_id = s.id
        WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.customer_id = sqlc.arg(customer_id)::uuid
          AND p.method = 'on_account'
    ), 0)
    - COALESCE((
        SELECT sum(f.amount_cents)
        FROM sales AS s
        JOIN sale_returns AS r ON r.tenant_id = s.tenant_id AND r.sale_id = s.id
        JOIN sale_return_refunds AS f ON f.tenant_id = r.tenant_id AND f.return_id = r.id
        WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.customer_id = sqlc.arg(customer_id)::uuid
          AND f.method = 'on_account'
    ), 0)
)::bigint AS debt_cents;

-- Sale buyers ---------------------------------------------------------------

-- CreateSaleBuyer must run in the transaction that creates the sale.
-- name: CreateSaleBuyer :exec
INSERT INTO sale_buyers (tenant_id, sale_id, document_type, document_number, name, email)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetSaleBuyer :one
SELECT * FROM sale_buyers
WHERE tenant_id = $1 AND sale_id = $2;

-- DeleteCustomerSaleBuyers only works once the customer is suppressed.
-- name: DeleteCustomerSaleBuyers :exec
DELETE FROM sale_buyers AS sb
USING sales AS s
WHERE sb.tenant_id = sqlc.arg(tenant_id) AND s.tenant_id = sb.tenant_id AND s.id = sb.sale_id
  AND s.customer_id = sqlc.arg(customer_id)::uuid;

-- Data events ---------------------------------------------------------------

-- changed_fields holds field names, never values.
-- name: CreateCustomerDataEvent :exec
INSERT INTO customer_data_events (
    tenant_id, customer_id, kind, data_basis, data_purpose, policy_version,
    changed_fields, reason, created_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9);

-- name: ListCustomerDataEvents :many
SELECT e.*, u.full_name AS created_by_name
FROM customer_data_events AS e
JOIN users AS u ON u.tenant_id = e.tenant_id AND u.id = e.created_by
WHERE e.tenant_id = $1 AND e.customer_id = $2
ORDER BY e.created_at DESC, e.id DESC;

-- name: ListCustomerPurposes :many
SELECT DISTINCT data_purpose::text AS data_purpose
FROM customer_data_events
WHERE tenant_id = $1 AND customer_id = $2 AND data_purpose IS NOT NULL
ORDER BY 1;

-- Access requests -----------------------------------------------------------

-- The ListCustomer queries below feed the export a customer receives. Never
-- select costs, approvals, or who worked the sale in them.

-- name: CountCustomerSales :one
SELECT count(*) FROM sales
WHERE tenant_id = sqlc.arg(tenant_id) AND customer_id = sqlc.arg(customer_id)::uuid;

-- name: ListCustomerSales :many
SELECT s.id, s.sale_number, s.occurred_at, s.subtotal_cents, s.tax_total_cents, s.total_cents,
       s.discount_cents, s.cash_rounding_cents,
       b.document_type AS buyer_document_type, b.document_number AS buyer_document_number,
       b.name AS buyer_name, b.email AS buyer_email
FROM sales AS s
LEFT JOIN sale_buyers AS b ON b.tenant_id = s.tenant_id AND b.sale_id = s.id
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.customer_id = sqlc.arg(customer_id)::uuid
ORDER BY s.occurred_at, s.sale_number;

-- name: ListCustomerSaleItems :many
SELECT i.sale_id, i.line_number, i.product_name, i.presentation_name, i.quantity::text AS quantity,
       i.list_price_cents, i.price_includes_tax, i.discount_cents, i.sale_discount_cents,
       i.tax_type, i.tax_base_cents, i.tax_amount_cents, i.line_total_cents
FROM sales AS s
JOIN sale_items AS i ON i.tenant_id = s.tenant_id AND i.sale_id = s.id
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.customer_id = sqlc.arg(customer_id)::uuid
ORDER BY i.sale_id, i.line_number;

-- name: ListCustomerSalePayments :many
SELECT p.sale_id, p.method, p.amount_cents, p.reference_code
FROM sales AS s
JOIN sale_payments AS p ON p.tenant_id = s.tenant_id AND p.sale_id = s.id
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.customer_id = sqlc.arg(customer_id)::uuid
ORDER BY p.sale_id, p.id;

-- name: ListCustomerSaleReturns :many
SELECT r.id, r.sale_id, r.kind, r.created_at, r.subtotal_cents, r.tax_total_cents,
       r.total_cents, r.rounding_cents
FROM sales AS s
JOIN sale_returns AS r ON r.tenant_id = s.tenant_id AND r.sale_id = s.id
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.customer_id = sqlc.arg(customer_id)::uuid
ORDER BY r.sale_id, r.sequence;

-- ListCustomerSaleReturnItems adds up the lots of each returned line.
-- name: ListCustomerSaleReturnItems :many
SELECT ri.return_id, i.line_number, i.product_name, i.presentation_name,
       sum(ri.base_quantity)::numeric(14, 3)::text AS base_quantity,
       sum(ri.tax_amount_cents)::bigint AS tax_amount_cents,
       sum(ri.total_cents)::bigint AS total_cents
FROM sales AS s
JOIN sale_returns AS r ON r.tenant_id = s.tenant_id AND r.sale_id = s.id
JOIN sale_return_items AS ri ON ri.tenant_id = r.tenant_id AND ri.return_id = r.id
JOIN sale_items AS i ON i.tenant_id = ri.tenant_id AND i.id = ri.sale_item_id
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.customer_id = sqlc.arg(customer_id)::uuid
GROUP BY ri.return_id, i.id, i.line_number, i.product_name, i.presentation_name
ORDER BY ri.return_id, i.line_number;

-- name: ListCustomerSaleRefunds :many
SELECT f.return_id, f.method, f.amount_cents, f.reference_code
FROM sales AS s
JOIN sale_returns AS r ON r.tenant_id = s.tenant_id AND r.sale_id = s.id
JOIN sale_return_refunds AS f ON f.tenant_id = r.tenant_id AND f.return_id = r.id
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.customer_id = sqlc.arg(customer_id)::uuid
ORDER BY f.return_id, f.method;
