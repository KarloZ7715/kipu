-- name: CreateCustomer :one
INSERT INTO customers (
    tenant_id, document_type, document_number, name, email, phone, address,
    data_basis, data_purpose, consent_at, consent_policy_version, consent_recorded_by, created_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13)
RETURNING *;

-- LockCustomerForSale makes a suppression wait for the sale, and returns no row
-- for a suppressed customer.
-- name: LockCustomerForSale :one
SELECT * FROM customers
WHERE tenant_id = $1 AND id = $2 AND suppressed_at IS NULL
FOR SHARE;

-- name: GetCustomerByDocument :one
SELECT * FROM customers
WHERE tenant_id = $1 AND document_type = $2 AND document_number = $3;
