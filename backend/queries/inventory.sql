-- All inventory queries must run inside WithTenant. inventory_movements is
-- append-only: never add UPDATE or DELETE queries for it.

-- Inventory movements ---------------------------------------------------------

-- CreateMovement uses the client's id when it sends one.
-- name: CreateMovement :one
INSERT INTO inventory_movements (
    tenant_id, id, location_id, product_id, batch_id, movement_type,
    quantity_delta, unit_cost, created_by, authorized_by,
    source_type, source_id, reason, reason_code, balance_after, avg_cost_before, avg_cost_after
)
VALUES (
    sqlc.arg(tenant_id), COALESCE(sqlc.narg(id)::uuid, gen_random_uuid()),
    sqlc.arg(location_id), sqlc.arg(product_id), sqlc.narg(batch_id), sqlc.arg(movement_type),
    sqlc.arg(quantity_delta), sqlc.arg(unit_cost), sqlc.arg(created_by), sqlc.narg(authorized_by),
    sqlc.narg(source_type), sqlc.narg(source_id), sqlc.narg(reason), sqlc.narg(reason_code),
    sqlc.arg(balance_after),
    sqlc.narg(avg_cost_before), sqlc.narg(avg_cost_after)
)
RETURNING *;

-- name: MovementExists :one
SELECT EXISTS (
    SELECT 1 FROM inventory_movements
    WHERE tenant_id = $1 AND id = $2
);

-- name: GetMovement :one
SELECT * FROM inventory_movements
WHERE tenant_id = $1 AND id = $2;

-- LatestStockVersion identifies the last change to a balance's quantity: cost
-- adjustments are left out. Run it in a statement after LockStockBalance.
-- name: LatestStockVersion :one
SELECT id FROM inventory_movements
WHERE tenant_id = sqlc.arg(tenant_id)
  AND product_id = sqlc.arg(product_id)
  AND location_id = sqlc.arg(location_id)
  AND batch_id IS NOT DISTINCT FROM sqlc.narg(batch_id)
  AND movement_type <> 'cost_adjustment'
ORDER BY seq DESC
LIMIT 1;

-- name: BatchCreateMovements :batchexec
INSERT INTO inventory_movements (
    tenant_id, location_id, product_id, batch_id, movement_type,
    quantity_delta, unit_cost, created_by,
    source_type, source_id, reason, balance_after, avg_cost_before, avg_cost_after
)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14);

-- ListProductMovements returns movements for one product ordered by seq DESC so
-- the newest row per balance key always reflects the current stock_balances row.
-- name: ListProductMovements :many
SELECT m.id,
       m.seq,
       m.location_id,
       l.name AS location_name,
       m.product_id,
       m.batch_id,
       b.lot_code,
       b.expires_on AS batch_expires_on,
       m.movement_type,
       m.quantity_delta,
       m.unit_cost,
       m.balance_after,
       m.avg_cost_before,
       m.avg_cost_after,
       m.source_type,
       m.source_id,
       m.reason,
       m.reason_code,
       m.created_by,
       u.full_name AS created_by_name,
       m.authorized_by,
       a.full_name AS authorized_by_name,
       m.created_at,
       p.id AS purchase_id,
       p.supplier_invoice_number AS purchase_invoice_number,
       s.name AS purchase_supplier_name
FROM inventory_movements AS m
JOIN locations AS l
    ON l.tenant_id = m.tenant_id AND l.id = m.location_id
JOIN users AS u
    ON u.tenant_id = m.tenant_id AND u.id = m.created_by
LEFT JOIN users AS a
    ON a.tenant_id = m.tenant_id AND a.id = m.authorized_by
LEFT JOIN inventory_batches AS b
    ON b.tenant_id = m.tenant_id AND b.id = m.batch_id
LEFT JOIN purchase_reversals AS pr
    ON m.source_type = 'purchase_reversal' AND pr.tenant_id = m.tenant_id AND pr.id = m.source_id
LEFT JOIN purchases AS p
    ON p.tenant_id = m.tenant_id
   AND p.id = CASE m.source_type WHEN 'purchase' THEN m.source_id ELSE pr.purchase_id END
LEFT JOIN suppliers AS s
    ON s.tenant_id = p.tenant_id AND s.id = p.supplier_id
WHERE m.tenant_id = sqlc.arg(tenant_id)
  AND m.product_id = sqlc.arg(product_id)
  AND (sqlc.narg(location_id)::uuid IS NULL OR m.location_id = sqlc.narg(location_id)::uuid)
  AND (sqlc.narg(batch_id)::uuid IS NULL OR m.batch_id = sqlc.narg(batch_id)::uuid)
  AND (sqlc.narg(movement_type)::text IS NULL OR m.movement_type = sqlc.narg(movement_type)::text)
  AND (sqlc.narg(created_from)::timestamptz IS NULL OR m.created_at >= sqlc.narg(created_from)::timestamptz)
  AND (sqlc.narg(created_to)::timestamptz IS NULL OR m.created_at < sqlc.narg(created_to)::timestamptz)
ORDER BY m.seq DESC
LIMIT sqlc.arg(row_limit)
OFFSET sqlc.arg(row_offset);

-- SummarizeProductMovements returns filtered counts and totals together with
-- opening and closing balances in a single scan over the product's movements.
-- name: SummarizeProductMovements :one
SELECT count(*) FILTER (
           WHERE (sqlc.narg(movement_type)::text IS NULL OR m.movement_type = sqlc.narg(movement_type)::text)
             AND (sqlc.narg(created_from)::timestamptz IS NULL OR m.created_at >= sqlc.narg(created_from)::timestamptz)
             AND (sqlc.narg(created_to)::timestamptz IS NULL OR m.created_at < sqlc.narg(created_to)::timestamptz)
       ) AS total,
       COALESCE(sum(m.quantity_delta) FILTER (
           WHERE m.quantity_delta > 0
             AND (sqlc.narg(movement_type)::text IS NULL OR m.movement_type = sqlc.narg(movement_type)::text)
             AND (sqlc.narg(created_from)::timestamptz IS NULL OR m.created_at >= sqlc.narg(created_from)::timestamptz)
             AND (sqlc.narg(created_to)::timestamptz IS NULL OR m.created_at < sqlc.narg(created_to)::timestamptz)
       ), 0)::numeric(18, 3) AS total_in,
       COALESCE(sum(-m.quantity_delta) FILTER (
           WHERE m.quantity_delta < 0
             AND (sqlc.narg(movement_type)::text IS NULL OR m.movement_type = sqlc.narg(movement_type)::text)
             AND (sqlc.narg(created_from)::timestamptz IS NULL OR m.created_at >= sqlc.narg(created_from)::timestamptz)
             AND (sqlc.narg(created_to)::timestamptz IS NULL OR m.created_at < sqlc.narg(created_to)::timestamptz)
       ), 0)::numeric(18, 3) AS total_out,
       count(*) FILTER (
           WHERE sqlc.narg(created_from)::timestamptz IS NOT NULL
             AND m.created_at < sqlc.narg(created_from)::timestamptz
       ) AS prior_count,
       COALESCE(sum(m.quantity_delta) FILTER (
           WHERE sqlc.narg(created_from)::timestamptz IS NOT NULL
             AND m.created_at < sqlc.narg(created_from)::timestamptz
       ), 0)::numeric(18, 3) AS opening_balance,
       COALESCE(sum(m.quantity_delta) FILTER (
           WHERE sqlc.narg(created_to)::timestamptz IS NULL
              OR m.created_at < sqlc.narg(created_to)::timestamptz
       ), 0)::numeric(18, 3) AS closing_balance
FROM inventory_movements AS m
WHERE m.tenant_id = sqlc.arg(tenant_id)
  AND m.product_id = sqlc.arg(product_id)
  AND (sqlc.narg(location_id)::uuid IS NULL OR m.location_id = sqlc.narg(location_id)::uuid)
  AND (sqlc.narg(batch_id)::uuid IS NULL OR m.batch_id = sqlc.narg(batch_id)::uuid);

-- name: SumMovementQuantity :one
SELECT COALESCE(sum(quantity_delta), 0)::numeric(14, 3) AS quantity
FROM inventory_movements
WHERE tenant_id = sqlc.arg(tenant_id)
  AND location_id = sqlc.arg(location_id)
  AND product_id = sqlc.arg(product_id)
  AND batch_id IS NOT DISTINCT FROM sqlc.narg(batch_id);

-- Stock balances --------------------------------------------------------------

-- name: EnsureStockBalance :exec
INSERT INTO stock_balances (tenant_id, location_id, product_id, batch_id)
VALUES ($1, $2, $3, $4)
ON CONFLICT ON CONSTRAINT stock_balances_key DO NOTHING;

-- name: BatchCreateStockBalances :batchexec
INSERT INTO stock_balances (tenant_id, location_id, product_id, batch_id, quantity, avg_cost)
VALUES ($1, $2, $3, $4, $5, $6);

-- LockStockBalance locks one balance until the transaction ends. Callers that
-- lock several must go in (product_id, batch_id NULLS FIRST, location_id)
-- ascending order.
-- name: LockStockBalance :one
SELECT * FROM stock_balances
WHERE tenant_id = sqlc.arg(tenant_id)
  AND location_id = sqlc.arg(location_id)
  AND product_id = sqlc.arg(product_id)
  AND batch_id IS NOT DISTINCT FROM sqlc.narg(batch_id)
FOR UPDATE;

-- name: UpdateStockBalance :one
UPDATE stock_balances
SET quantity = sqlc.arg(quantity), avg_cost = sqlc.arg(avg_cost)
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
RETURNING *;

-- name: ListProductStockBalances :many
SELECT * FROM stock_balances
WHERE tenant_id = $1 AND product_id = $2
ORDER BY location_id, batch_id NULLS FIRST;

-- name: ListProductStockBalancesWithLocation :many
SELECT sb.id,
       sb.location_id,
       l.name AS location_name,
       sb.product_id,
       sb.batch_id,
       sb.quantity,
       sb.avg_cost
FROM stock_balances AS sb
JOIN locations AS l
    ON l.tenant_id = sb.tenant_id AND l.id = sb.location_id
WHERE sb.tenant_id = $1 AND sb.product_id = $2
ORDER BY l.name, sb.location_id, sb.batch_id NULLS FIRST;

-- LockProductLocationBatches locks a product's lot balances with stock at some
-- locations. Empty ones are left out, or every sale would lock all past lots.
-- OF sb: kipu_app has no UPDATE on inventory_batches, so it cannot lock it.
-- name: LockProductLocationBatches :many
SELECT sb.id,
       sb.location_id,
       b.id AS batch_id,
       sb.quantity,
       sb.avg_cost,
       b.expires_on,
       b.created_at AS batch_created_at,
       (b.expires_on < business_date(now()))::boolean AS is_expired
FROM stock_balances AS sb
JOIN inventory_batches AS b
    ON b.tenant_id = sb.tenant_id AND b.product_id = sb.product_id AND b.id = sb.batch_id
WHERE sb.tenant_id = sqlc.arg(tenant_id)
  AND sb.product_id = sqlc.arg(product_id)
  AND sb.location_id = ANY(sqlc.arg(location_ids)::uuid[])
  AND sb.quantity > 0
ORDER BY sb.product_id ASC, sb.batch_id ASC NULLS FIRST, sb.location_id ASC
FOR UPDATE OF sb;

-- name: LockAllProductBalances :many
SELECT * FROM stock_balances
WHERE tenant_id = $1 AND product_id = $2
ORDER BY product_id ASC, batch_id ASC NULLS FIRST, location_id ASC
FOR UPDATE;

-- Purchase reversals ----------------------------------------------------------

-- name: ListPurchaseProductIDs :many
SELECT DISTINCT product_id FROM purchase_items
WHERE tenant_id = $1 AND purchase_id = $2;

-- LockPurchaseBalances locks every balance that a purchase added stock to. Lock
-- its products first.
-- name: LockPurchaseBalances :exec
SELECT sb.id FROM stock_balances AS sb
WHERE sb.tenant_id = sqlc.arg(tenant_id)
  AND EXISTS (
      SELECT 1
      FROM purchase_items AS pi
      JOIN inventory_movements AS m
          ON m.tenant_id = pi.tenant_id AND m.id = pi.movement_id
      WHERE pi.tenant_id = sb.tenant_id
        AND pi.purchase_id = sqlc.arg(purchase_id)
        AND m.location_id = sb.location_id
        AND m.product_id = sb.product_id
        AND m.batch_id IS NOT DISTINCT FROM sb.batch_id
  )
ORDER BY sb.product_id ASC, sb.batch_id ASC NULLS FIRST, sb.location_id ASC
FOR UPDATE OF sb;

-- CheckPurchaseReversal reports whether a purchase_reversals row belongs to the
-- purchase, and whether its stock already left. A reversal moves every line in
-- one transaction, so looking for the first line's product is enough. Run it in a
-- statement after LockPurchaseBalances.
-- name: CheckPurchaseReversal :one
SELECT EXISTS (
           SELECT 1 FROM purchase_reversals AS r
           WHERE r.tenant_id = sqlc.arg(tenant_id)
             AND r.id = sqlc.arg(reversal_id)
             AND r.purchase_id = sqlc.arg(purchase_id)
       ) AS belongs_to_purchase,
       EXISTS (
           SELECT 1
           FROM (
               SELECT m.product_id, m.seq
               FROM purchase_items AS pi
               JOIN inventory_movements AS m
                   ON m.tenant_id = pi.tenant_id AND m.id = pi.movement_id
               WHERE pi.tenant_id = sqlc.arg(tenant_id) AND pi.purchase_id = sqlc.arg(purchase_id)
               ORDER BY pi.line_number
               LIMIT 1
           ) AS first_line
           JOIN inventory_movements AS undo
               ON undo.tenant_id = sqlc.arg(tenant_id)
              AND undo.product_id = first_line.product_id
              AND undo.seq > first_line.seq
           WHERE undo.movement_type = 'purchase_reversal'
             AND undo.source_id = sqlc.arg(reversal_id)::uuid
       ) AS already_applied;

-- ListPurchaseReversalLines returns the movements of a purchase, oldest first,
-- each with its current balance and that balance's history. To act on it, run it
-- in a statement after LockPurchaseBalances.
--
-- The history is read once per balance, not per line, because the stock is locked
-- meanwhile. A movement is undone when it is a purchase_reversal or belongs to a
-- reversed purchase. The cost to restore is the one before the undone purchases
-- that directly precede this one, or before this one when there are none, and
-- restore_quantity is the stock at that point. Rows older than avg_cost_before
-- take it from the movement before them.
-- name: ListPurchaseReversalLines :many
WITH lines AS MATERIALIZED (
    SELECT m.tenant_id,
           m.location_id,
           m.product_id,
           m.batch_id,
           m.seq,
           m.quantity_delta,
           m.unit_cost,
           (m.balance_after - m.quantity_delta)::numeric(14, 3) AS balance_before,
           sb.id AS balance_id,
           sb.quantity AS balance_quantity,
           sb.avg_cost AS balance_avg_cost
    FROM purchase_items AS pi
    JOIN inventory_movements AS m
        ON m.tenant_id = pi.tenant_id AND m.id = pi.movement_id
    JOIN stock_balances AS sb
        ON sb.tenant_id = m.tenant_id
       AND sb.location_id = m.location_id
       AND sb.product_id = m.product_id
       AND sb.batch_id IS NOT DISTINCT FROM m.batch_id
    WHERE pi.tenant_id = sqlc.arg(tenant_id) AND pi.purchase_id = sqlc.arg(purchase_id)
),
balances AS MATERIALIZED (
    SELECT tenant_id, location_id, product_id, batch_id, balance_id, balance_quantity,
           min(seq) AS first_seq,
           max(seq) AS last_seq
    FROM lines
    GROUP BY tenant_id, location_id, product_id, batch_id, balance_id, balance_quantity
),
history AS MATERIALIZED (
    SELECT k.balance_id,
           since.has_later_depletion,
           since.has_later_cost_adjustment,
           since.has_later_active_movements,
           GREATEST(k.balance_quantity, since.max_balance) AS peak_balance,
           origin.balance_after - origin.quantity_delta AS restore_quantity,
           COALESCE(origin.avg_cost_before, (
               SELECT prev.avg_cost_after FROM inventory_movements AS prev
               WHERE prev.tenant_id = k.tenant_id
                 AND prev.product_id = k.product_id
                 AND prev.location_id = k.location_id
                 AND prev.batch_id IS NOT DISTINCT FROM k.batch_id
                 AND prev.seq < origin.seq
               ORDER BY prev.seq DESC
               LIMIT 1
           ), 0) AS restore_avg_cost
    FROM balances AS k
    CROSS JOIN LATERAL (
        SELECT bool_or(later.seq > k.first_seq AND later.balance_after <= 0) AS has_later_depletion,
               bool_or(later.seq > k.first_seq AND later.movement_type = 'cost_adjustment') AS has_later_cost_adjustment,
               bool_or(
                   later.seq > k.last_seq
                   AND later.movement_type <> 'purchase_reversal'
                   AND NOT (later.movement_type = 'purchase_in' AND r.id IS NOT NULL)
               ) AS has_later_active_movements,
               max(later.balance_after) AS max_balance
        FROM inventory_movements AS later
        LEFT JOIN purchase_reversals AS r
            ON later.source_type = 'purchase' AND r.tenant_id = later.tenant_id AND r.purchase_id = later.source_id
        WHERE later.tenant_id = k.tenant_id
          AND later.product_id = k.product_id
          AND later.location_id = k.location_id
          AND later.batch_id IS NOT DISTINCT FROM k.batch_id
          AND later.seq >= k.first_seq
    ) AS since
    -- The newest earlier movement that is not undone.
    LEFT JOIN LATERAL (
        SELECT earlier.seq
        FROM inventory_movements AS earlier
        LEFT JOIN purchase_reversals AS r
            ON earlier.source_type = 'purchase' AND r.tenant_id = earlier.tenant_id AND r.purchase_id = earlier.source_id
        WHERE earlier.tenant_id = k.tenant_id
          AND earlier.product_id = k.product_id
          AND earlier.location_id = k.location_id
          AND earlier.batch_id IS NOT DISTINCT FROM k.batch_id
          AND earlier.seq < k.first_seq
          AND earlier.movement_type <> 'purchase_reversal'
          AND NOT (earlier.movement_type = 'purchase_in' AND r.id IS NOT NULL)
        ORDER BY earlier.seq DESC
        LIMIT 1
    ) AS active ON true
    -- The oldest undone purchase after it, or this purchase when there is none.
    CROSS JOIN LATERAL (
        SELECT m.seq, m.balance_after, m.quantity_delta, m.avg_cost_before
        FROM inventory_movements AS m
        WHERE m.tenant_id = k.tenant_id
          AND m.product_id = k.product_id
          AND m.location_id = k.location_id
          AND m.batch_id IS NOT DISTINCT FROM k.batch_id
          AND m.seq > COALESCE(active.seq, 0)
          AND m.seq <= k.first_seq
          AND m.movement_type = 'purchase_in'
        ORDER BY m.seq
        LIMIT 1
    ) AS origin
)
SELECT l.location_id,
       loc.name AS location_name,
       l.product_id,
       prod.name AS product_name,
       prod.base_unit,
       l.batch_id,
       b.lot_code,
       l.quantity_delta,
       l.unit_cost,
       l.balance_before,
       l.balance_id,
       l.balance_quantity,
       l.balance_avg_cost,
       COALESCE(b.expires_on < business_date(now()), false)::boolean AS is_expired,
       h.has_later_depletion::boolean AS has_later_depletion,
       h.has_later_cost_adjustment::boolean AS has_later_cost_adjustment,
       h.has_later_active_movements::boolean AS has_later_active_movements,
       h.peak_balance::numeric(14, 3) AS peak_balance,
       h.restore_quantity::numeric(14, 3) AS restore_quantity,
       h.restore_avg_cost::numeric(18, 6) AS restore_avg_cost
FROM lines AS l
JOIN history AS h ON h.balance_id = l.balance_id
JOIN locations AS loc
    ON loc.tenant_id = l.tenant_id AND loc.id = l.location_id
JOIN products AS prod
    ON prod.tenant_id = l.tenant_id AND prod.id = l.product_id
LEFT JOIN inventory_batches AS b
    ON b.tenant_id = l.tenant_id AND b.id = l.batch_id
ORDER BY l.seq;

-- Lots ------------------------------------------------------------------------

-- name: EnsureInventoryBatch :exec
INSERT INTO inventory_batches (tenant_id, product_id, lot_code, expires_on, created_by)
VALUES ($1, $2, $3, $4, $5)
ON CONFLICT ON CONSTRAINT inventory_batches_lot_key DO NOTHING;

-- BatchCreateInventoryBatches fails on a lot that already exists, so it is only
-- for products created in the same transaction.
-- name: BatchCreateInventoryBatches :batchexec
INSERT INTO inventory_batches (tenant_id, id, product_id, lot_code, expires_on, created_by)
VALUES ($1, $2, $3, $4, $5, $6);

-- name: GetInventoryBatchByLot :one
SELECT * FROM inventory_batches
WHERE tenant_id = $1 AND product_id = $2 AND lot_code = $3;

-- name: GetInventoryBatch :one
SELECT *, (expires_on < business_date(now()))::boolean AS is_expired
FROM inventory_batches
WHERE tenant_id = $1 AND id = $2;

-- ListProductBatches returns one row per lot and location. A lot-tracked
-- product may keep an empty balance without a lot from before; it is left out.
-- name: ListProductBatches :many
SELECT sb.location_id,
       l.name AS location_name,
       sb.batch_id,
       b.lot_code,
       b.expires_on,
       b.created_at AS batch_created_at,
       COALESCE(b.expires_on < business_date(now()), false)::boolean AS is_expired,
       sb.quantity,
       sb.avg_cost,
       -- The same rule as LatestStockVersion, read with the quantity it versions.
       v.id AS stock_version
FROM stock_balances AS sb
JOIN products AS p
    ON p.tenant_id = sb.tenant_id AND p.id = sb.product_id
JOIN locations AS l
    ON l.tenant_id = sb.tenant_id AND l.id = sb.location_id
LEFT JOIN inventory_batches AS b
    ON b.tenant_id = sb.tenant_id AND b.id = sb.batch_id
LEFT JOIN LATERAL (
    SELECT m.id FROM inventory_movements AS m
    WHERE m.tenant_id = sb.tenant_id
      AND m.product_id = sb.product_id
      AND m.location_id = sb.location_id
      AND m.batch_id IS NOT DISTINCT FROM sb.batch_id
      AND m.movement_type <> 'cost_adjustment'
    ORDER BY m.seq DESC
    LIMIT 1
) AS latest ON true
-- Joining the table again is what makes sqlc type stock_version as nullable.
LEFT JOIN inventory_movements AS v
    ON v.tenant_id = sb.tenant_id AND v.id = latest.id
WHERE sb.tenant_id = sqlc.arg(tenant_id)
  AND sb.product_id = sqlc.arg(product_id)
  AND (sqlc.narg(location_id)::uuid IS NULL OR sb.location_id = sqlc.narg(location_id)::uuid)
  AND (sb.batch_id IS NOT NULL OR NOT p.requires_lot)
ORDER BY b.expires_on ASC NULLS FIRST, b.created_at, b.id, l.name, sb.location_id;

-- ListExpiringBatches returns lots with stock that expire within some days or,
-- when include_expired is set, already expired.
-- name: ListExpiringBatches :many
SELECT b.id AS batch_id,
       b.lot_code,
       b.expires_on,
       (b.expires_on - business_date(now()))::integer AS days_left,
       b.product_id,
       p.name AS product_name,
       p.base_unit,
       sb.location_id,
       l.name AS location_name,
       sb.quantity
FROM inventory_batches AS b
JOIN stock_balances AS sb
    ON sb.tenant_id = b.tenant_id AND sb.product_id = b.product_id AND sb.batch_id = b.id
JOIN products AS p
    ON p.tenant_id = b.tenant_id AND p.id = b.product_id
JOIN locations AS l
    ON l.tenant_id = sb.tenant_id AND l.id = sb.location_id
WHERE b.tenant_id = sqlc.arg(tenant_id)
  AND b.expires_on <= business_date(now()) + sqlc.arg(within_days)::integer
  AND (sqlc.arg(include_expired)::boolean OR b.expires_on >= business_date(now()))
  AND sb.quantity > 0
  AND (sqlc.narg(location_id)::uuid IS NULL OR sb.location_id = sqlc.narg(location_id)::uuid)
ORDER BY b.expires_on ASC, b.lot_code ASC, b.id, l.name, sb.location_id
LIMIT sqlc.arg(row_limit)
OFFSET sqlc.arg(row_offset);

-- name: CountExpiringBatches :one
SELECT count(*)
FROM inventory_batches AS b
JOIN stock_balances AS sb
    ON sb.tenant_id = b.tenant_id AND sb.product_id = b.product_id AND sb.batch_id = b.id
WHERE b.tenant_id = sqlc.arg(tenant_id)
  AND b.expires_on <= business_date(now()) + sqlc.arg(within_days)::integer
  AND (sqlc.arg(include_expired)::boolean OR b.expires_on >= business_date(now()))
  AND sb.quantity > 0
  AND (sqlc.narg(location_id)::uuid IS NULL OR sb.location_id = sqlc.narg(location_id)::uuid);

-- BusinessToday is the day that decides whether a lot expired.
-- name: BusinessToday :one
SELECT business_date(now())::date AS today;

-- Product rules ---------------------------------------------------------------

-- ListProductInventoryRules resolves each product's rules and keeps them from
-- changing until the transaction ends. allow_negative_stock is the product's
-- when set, otherwise its tenant's, and never applies to lot-tracked stock.
-- Lock products before their balances.
-- name: ListProductInventoryRules :many
SELECT p.id AS product_id,
       (COALESCE(p.allow_negative_stock, t.allow_negative_stock) AND NOT p.requires_lot)::boolean AS allow_negative_stock,
       p.requires_lot,
       p.is_medicine
FROM products AS p
JOIN tenants AS t ON t.id = p.tenant_id
WHERE p.tenant_id = sqlc.arg(tenant_id) AND p.id = ANY(sqlc.arg(product_ids)::uuid[])
ORDER BY p.id ASC
FOR SHARE OF p;

-- name: LockProductForLotTracking :one
SELECT id, requires_lot, is_medicine FROM products
WHERE tenant_id = $1 AND id = $2
FOR UPDATE;

-- name: UpdateProductLotFlags :one
UPDATE products
SET requires_lot = $3, is_medicine = $4
WHERE tenant_id = $1 AND id = $2
RETURNING *;

-- name: TenantHasModule :one
SELECT EXISTS (
    SELECT 1 FROM tenants
    WHERE id = sqlc.arg(tenant_id)
      AND enabled_modules @> jsonb_build_array(sqlc.arg(module)::text)
);

-- POS -------------------------------------------------------------------------

-- name: GetCashSessionLocation :one
SELECT r.location_id
FROM cash_register_sessions AS s
JOIN cash_registers AS r
    ON r.tenant_id = s.tenant_id AND r.id = s.register_id
WHERE s.tenant_id = sqlc.arg(tenant_id) AND s.id = sqlc.arg(session_id);

-- ListPOSAvailability returns one row per balance of each product at a location,
-- and one row with a null quantity for a product without balances. It is a
-- single statement so totals and lots cannot disagree. It never reads costs.
-- Lots follow compareFEFO so the POS shows them in the order a sale takes them.
-- allow_negative_stock follows ListProductInventoryRules; keep them in step.
-- name: ListPOSAvailability :many
SELECT p.id AS product_id,
       p.is_active,
       p.requires_lot,
       (COALESCE(p.allow_negative_stock, t.allow_negative_stock) AND NOT p.requires_lot)::boolean AS allow_negative_stock,
       sb.batch_id,
       b.lot_code,
       b.expires_on,
       COALESCE(b.expires_on < business_date(now()), false)::boolean AS is_expired,
       sb.quantity
FROM products AS p
JOIN tenants AS t ON t.id = p.tenant_id
LEFT JOIN stock_balances AS sb
    ON sb.tenant_id = p.tenant_id AND sb.product_id = p.id AND sb.location_id = sqlc.arg(location_id)
LEFT JOIN inventory_batches AS b
    ON b.tenant_id = sb.tenant_id AND b.id = sb.batch_id
WHERE p.tenant_id = sqlc.arg(tenant_id) AND p.id = ANY(sqlc.arg(product_ids)::uuid[])
ORDER BY p.id, b.expires_on, b.created_at, b.id;
