-- All cash queries must run inside WithTenant. cash_movements is append-only,
-- and a closed session cannot change.

-- Cash registers --------------------------------------------------------------

-- name: CreateCashRegister :one
INSERT INTO cash_registers (tenant_id, location_id, code, name)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- ListCashRegisters returns every register, or only register_id when set, with
-- its open session. It must never select the expected cash: cashiers read it.
-- name: ListCashRegisters :many
SELECT r.id, r.location_id, l.name AS location_name, r.code, r.name, r.is_active,
       r.created_at, r.updated_at,
       s.id AS session_id, s.opened_at, u.full_name AS opened_by_name
FROM cash_registers AS r
JOIN locations AS l ON l.tenant_id = r.tenant_id AND l.id = r.location_id
LEFT JOIN cash_register_sessions AS s
    ON s.tenant_id = r.tenant_id AND s.register_id = r.id AND s.closed_at IS NULL
LEFT JOIN users AS u ON u.tenant_id = s.tenant_id AND u.id = s.opened_by
WHERE r.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(register_id)::uuid IS NULL OR r.id = sqlc.narg(register_id)::uuid)
ORDER BY r.code;

-- name: GetCashRegister :one
SELECT * FROM cash_registers
WHERE tenant_id = $1 AND id = $2;

-- LockCashRegister makes opening a session and deactivating the register wait
-- for each other. NO KEY UPDATE does not block rows that reference it.
-- name: LockCashRegister :one
SELECT * FROM cash_registers
WHERE tenant_id = $1 AND id = $2
FOR NO KEY UPDATE;

-- name: UpdateCashRegister :exec
UPDATE cash_registers
SET code = sqlc.arg(code), name = sqlc.arg(name), is_active = sqlc.arg(is_active)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id);

-- Cash register sessions ------------------------------------------------------

-- name: CreateCashSession :one
INSERT INTO cash_register_sessions (tenant_id, register_id, opening_cash_cents, opened_by)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: GetOpenCashSession :one
SELECT * FROM cash_register_sessions
WHERE tenant_id = $1 AND register_id = $2 AND closed_at IS NULL;

-- name: LockCashSession :one
SELECT * FROM cash_register_sessions
WHERE tenant_id = $1 AND id = $2
FOR UPDATE;

-- LockCashSessionForMovement makes a closing wait for the movement, but not
-- other movements and sales of the session.
-- name: LockCashSessionForMovement :one
SELECT * FROM cash_register_sessions
WHERE tenant_id = $1 AND id = $2
FOR SHARE;

-- Cash movements --------------------------------------------------------------

-- name: CashMovementExists :one
SELECT EXISTS (SELECT 1 FROM cash_movements WHERE tenant_id = $1 AND id = $2);

-- CreateCashMovement takes the ID from the client, so a repeated request fails
-- instead of moving the cash twice.
-- name: CreateCashMovement :one
INSERT INTO cash_movements (
    tenant_id, id, session_id, movement_type, amount_cents, reason, created_by, authorized_by
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
RETURNING *;

-- Closing and reports ---------------------------------------------------------

-- Everything below but CreateCashSessionNote, ListSessionPaymentTotals, and
-- ListSessionRefundTotals
-- reveals the expected cash, or lets a cashier work it out: only owners and
-- admins may read it.

-- SumSessionCash adds up the drawer of a session. sale_payments.amount_cents is
-- already without the change. When closing, run it in a statement after
-- LockCashSession, or it can miss a concurrent sale or movement.
-- name: SumSessionCash :one
SELECT
    (SELECT COALESCE(sum(p.amount_cents), 0)
     FROM sales AS s
     JOIN sale_payments AS p ON p.tenant_id = s.tenant_id AND p.sale_id = s.id
     WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.session_id = sqlc.arg(session_id)
       AND p.method = 'cash')::bigint AS sales_cents,
    (SELECT COALESCE(sum(m.amount_cents) FILTER (WHERE m.movement_type = 'cash_in'), 0)
     FROM cash_movements AS m
     WHERE m.tenant_id = sqlc.arg(tenant_id) AND m.session_id = sqlc.arg(session_id))::bigint AS in_cents,
    (SELECT COALESCE(sum(m.amount_cents) FILTER (WHERE m.movement_type = 'cash_out'), 0)
     FROM cash_movements AS m
     WHERE m.tenant_id = sqlc.arg(tenant_id) AND m.session_id = sqlc.arg(session_id))::bigint AS out_cents,
    (SELECT COALESCE(sum(f.amount_cents), 0)
     FROM sale_returns AS r
     JOIN sale_return_refunds AS f ON f.tenant_id = r.tenant_id AND f.return_id = r.id
     WHERE r.tenant_id = sqlc.arg(tenant_id) AND r.session_id = sqlc.arg(session_id)
       AND f.method = 'cash')::bigint AS refund_cents;

-- CloseCashSession uses the clock instead of now(), which is when the
-- transaction started: a sale it waited for would look later than the closing.
-- name: CloseCashSession :exec
UPDATE cash_register_sessions
SET expected_cash_cents = sqlc.arg(expected_cash_cents)::bigint,
    counted_cash_cents  = sqlc.arg(counted_cash_cents)::bigint,
    discrepancy_cents   = sqlc.arg(counted_cash_cents)::bigint - sqlc.arg(expected_cash_cents)::bigint,
    closed_by           = sqlc.arg(closed_by)::uuid,
    closed_at           = clock_timestamp()
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id);

-- ListCashSessions returns sessions newest first, or only session_id when set.
-- name: ListCashSessions :many
SELECT s.id, s.register_id, r.code AS register_code, r.name AS register_name,
       s.opened_at, o.full_name AS opened_by_name, s.closed_at, c.full_name AS closed_by_name,
       s.opening_cash_cents, s.expected_cash_cents, s.counted_cash_cents, s.discrepancy_cents
FROM cash_register_sessions AS s
JOIN cash_registers AS r ON r.tenant_id = s.tenant_id AND r.id = s.register_id
JOIN users AS o ON o.tenant_id = s.tenant_id AND o.id = s.opened_by
LEFT JOIN users AS c ON c.tenant_id = s.tenant_id AND c.id = s.closed_by
WHERE s.tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(register_id)::uuid IS NULL OR s.register_id = sqlc.narg(register_id)::uuid)
  AND (sqlc.narg(session_id)::uuid IS NULL OR s.id = sqlc.narg(session_id)::uuid)
ORDER BY s.opened_at DESC, s.id DESC
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- name: CountCashSessions :one
SELECT count(*) FROM cash_register_sessions
WHERE tenant_id = sqlc.arg(tenant_id)
  AND (sqlc.narg(register_id)::uuid IS NULL OR register_id = sqlc.narg(register_id)::uuid);

-- SumSessionSales adds up what was sold. discount_cents has both the discounts
-- on lines and on whole sales.
-- name: SumSessionSales :one
SELECT count(*) AS sale_count,
       COALESCE(sum(s.total_cents), 0)::bigint AS total_cents,
       COALESCE(sum(s.cash_rounding_cents), 0)::bigint AS cash_rounding_cents,
       (COALESCE(sum(s.discount_cents), 0) + COALESCE(sum(l.discount_cents), 0))::bigint AS discount_cents
FROM sales AS s
LEFT JOIN LATERAL (
    SELECT sum(i.discount_cents) AS discount_cents
    FROM sale_items AS i
    WHERE i.tenant_id = s.tenant_id AND i.sale_id = s.id
) AS l ON true
WHERE s.tenant_id = $1 AND s.session_id = $2;

-- ListSessionPaymentTotals adds up each payment method. Never send the cash row
-- to a cashier.
-- name: ListSessionPaymentTotals :many
SELECT p.method, count(*) AS payment_count, sum(p.amount_cents)::bigint AS total_cents
FROM sales AS s
JOIN sale_payments AS p ON p.tenant_id = s.tenant_id AND p.sale_id = s.id
WHERE s.tenant_id = $1 AND s.session_id = $2
GROUP BY p.method
ORDER BY p.method;

-- ListSessionRefundTotals adds up what was given back with each method, for sales
-- of any session. Never send the cash row to a cashier.
-- name: ListSessionRefundTotals :many
SELECT f.method, count(*) AS payment_count, sum(f.amount_cents)::bigint AS total_cents
FROM sale_returns AS r
JOIN sale_return_refunds AS f ON f.tenant_id = r.tenant_id AND f.return_id = r.id
WHERE r.tenant_id = $1 AND r.session_id = $2
GROUP BY f.method
ORDER BY f.method;

-- ListSessionDigitalPayments returns the payments to check one by one against
-- the bank or the wallet.
-- name: ListSessionDigitalPayments :many
SELECT p.id, s.id AS sale_id, s.sale_number, s.occurred_at, p.method, p.amount_cents, p.reference_code
FROM sales AS s
JOIN sale_payments AS p ON p.tenant_id = s.tenant_id AND p.sale_id = s.id
WHERE s.tenant_id = $1 AND s.session_id = $2
  AND p.method NOT IN ('cash', 'store_credit', 'on_account')
ORDER BY p.method, s.sale_number, p.id;

-- name: ListSessionMovements :many
SELECT m.id, m.movement_type, m.amount_cents, m.reason, m.created_at,
       u.full_name AS created_by_name, a.full_name AS authorized_by_name
FROM cash_movements AS m
JOIN users AS u ON u.tenant_id = m.tenant_id AND u.id = m.created_by
LEFT JOIN users AS a ON a.tenant_id = m.tenant_id AND a.id = m.authorized_by
WHERE m.tenant_id = $1 AND m.session_id = $2
ORDER BY m.created_at, m.id;

-- name: CreateCashSessionNote :one
INSERT INTO cash_session_notes (tenant_id, session_id, note, created_by)
VALUES ($1, $2, $3, $4)
RETURNING *;

-- name: ListCashSessionNotes :many
SELECT n.id, n.note, n.created_at, u.full_name AS created_by_name
FROM cash_session_notes AS n
JOIN users AS u ON u.tenant_id = n.tenant_id AND u.id = n.created_by
WHERE n.tenant_id = $1 AND n.session_id = $2
ORDER BY n.created_at, n.id;
