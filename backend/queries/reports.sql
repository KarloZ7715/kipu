-- Reports must run inside WithTenant, and only owners and admins may read them:
-- they add up sales and show costs. Dates are days in Colombia, both included.
--
-- A sale counts on the day it occurred, even if it was recorded later, and a
-- return on the day it was made, so a return never changes the figures of a past
-- day. Goods returned damaged were lost, so only restocked goods take their cost
-- out of what was sold.
--
-- Days are computed inline: business_date() cannot be inlined, which is slow
-- over many rows. The bounds are repeated in each part, not shared in a CTE,
-- which would hide from the planner how many rows they select.

-- name: ReportSalesByDay :many
WITH sold AS (
    SELECT (s.occurred_at AT TIME ZONE 'America/Bogota')::date AS day,
           count(*) AS sale_count,
           sum(s.total_cents) AS total_cents,
           sum(s.subtotal_cents) AS net_cents,
           sum(s.cash_rounding_cents) AS rounding_cents
    FROM sales AS s
    WHERE s.tenant_id = sqlc.arg(tenant_id)
      AND s.occurred_at >= sqlc.arg(date_from)::date::timestamp AT TIME ZONE 'America/Bogota'
      AND s.occurred_at < (sqlc.arg(date_to)::date + 1)::timestamp AT TIME ZONE 'America/Bogota'
    GROUP BY 1
), sold_cost AS (
    SELECT (s.occurred_at AT TIME ZONE 'America/Bogota')::date AS day, sum(i.cogs_cents) AS cogs_cents
    FROM sales AS s
    JOIN sale_items AS i ON i.tenant_id = s.tenant_id AND i.sale_id = s.id
    WHERE s.tenant_id = sqlc.arg(tenant_id)
      AND s.occurred_at >= sqlc.arg(date_from)::date::timestamp AT TIME ZONE 'America/Bogota'
      AND s.occurred_at < (sqlc.arg(date_to)::date + 1)::timestamp AT TIME ZONE 'America/Bogota'
    GROUP BY 1
), returned AS (
    SELECT (r.created_at AT TIME ZONE 'America/Bogota')::date AS day,
           count(*) AS return_count,
           sum(r.total_cents) AS total_cents,
           sum(r.subtotal_cents) AS net_cents,
           sum(r.rounding_cents) AS rounding_cents
    FROM sale_returns AS r
    WHERE r.tenant_id = sqlc.arg(tenant_id)
      AND r.created_at >= sqlc.arg(date_from)::date::timestamp AT TIME ZONE 'America/Bogota'
      AND r.created_at < (sqlc.arg(date_to)::date + 1)::timestamp AT TIME ZONE 'America/Bogota'
    GROUP BY 1
), restocked AS (
    SELECT (r.created_at AT TIME ZONE 'America/Bogota')::date AS day, sum(i.cogs_cents) AS cogs_cents
    FROM sale_returns AS r
    JOIN sale_return_items AS i ON i.tenant_id = r.tenant_id AND i.return_id = r.id AND i.destination = 'restock'
    WHERE r.tenant_id = sqlc.arg(tenant_id)
      AND r.created_at >= sqlc.arg(date_from)::date::timestamp AT TIME ZONE 'America/Bogota'
      AND r.created_at < (sqlc.arg(date_to)::date + 1)::timestamp AT TIME ZONE 'America/Bogota'
    GROUP BY 1
)
SELECT d.day::date AS day,
       COALESCE(sold.sale_count, 0)::bigint AS sale_count,
       COALESCE(sold.total_cents, 0)::bigint AS sold_cents,
       COALESCE(sold.net_cents, 0)::bigint AS sold_net_cents,
       COALESCE(sold.rounding_cents, 0)::bigint AS sold_rounding_cents,
       COALESCE(sold_cost.cogs_cents, 0)::bigint AS sold_cogs_cents,
       COALESCE(returned.return_count, 0)::bigint AS return_count,
       COALESCE(returned.total_cents, 0)::bigint AS returned_cents,
       COALESCE(returned.net_cents, 0)::bigint AS returned_net_cents,
       COALESCE(returned.rounding_cents, 0)::bigint AS returned_rounding_cents,
       COALESCE(restocked.cogs_cents, 0)::bigint AS restocked_cogs_cents
FROM generate_series(sqlc.arg(date_from)::date::timestamp, sqlc.arg(date_to)::date::timestamp, interval '1 day') AS d (day)
LEFT JOIN sold ON sold.day = d.day::date
LEFT JOIN sold_cost ON sold_cost.day = d.day::date
LEFT JOIN returned ON returned.day = d.day::date
LEFT JOIN restocked ON restocked.day = d.day::date
ORDER BY 1;

-- ReportPaymentsByDay returns what came in and went back with each method.
-- name: ReportPaymentsByDay :many
WITH entries AS (
    SELECT (s.occurred_at AT TIME ZONE 'America/Bogota')::date AS day, p.method,
           p.amount_cents AS paid_cents, 0::bigint AS refunded_cents, 1 AS payment
    FROM sales AS s
    JOIN sale_payments AS p ON p.tenant_id = s.tenant_id AND p.sale_id = s.id
    WHERE s.tenant_id = sqlc.arg(tenant_id)
      AND s.occurred_at >= sqlc.arg(date_from)::date::timestamp AT TIME ZONE 'America/Bogota'
      AND s.occurred_at < (sqlc.arg(date_to)::date + 1)::timestamp AT TIME ZONE 'America/Bogota'
    UNION ALL
    SELECT (r.created_at AT TIME ZONE 'America/Bogota')::date, f.method, 0, f.amount_cents, 0
    FROM sale_returns AS r
    JOIN sale_return_refunds AS f ON f.tenant_id = r.tenant_id AND f.return_id = r.id
    WHERE r.tenant_id = sqlc.arg(tenant_id)
      AND r.created_at >= sqlc.arg(date_from)::date::timestamp AT TIME ZONE 'America/Bogota'
      AND r.created_at < (sqlc.arg(date_to)::date + 1)::timestamp AT TIME ZONE 'America/Bogota'
)
SELECT day::date AS day, method,
       sum(payment)::bigint AS payment_count,
       sum(paid_cents)::bigint AS paid_cents,
       sum(refunded_cents)::bigint AS refunded_cents
FROM entries
GROUP BY day, method
ORDER BY day, method;

-- ReportProducts returns what each product sold less what came back in the
-- period, in base units, with its stock today. sort is quantity, net, or profit,
-- the highest first. row_count is how many products there are over every page.
-- name: ReportProducts :many
WITH entries AS (
    SELECT i.product_id, i.base_quantity AS quantity, i.tax_base_cents AS net_cents, i.cogs_cents
    FROM sales AS s
    JOIN sale_items AS i ON i.tenant_id = s.tenant_id AND i.sale_id = s.id
    WHERE s.tenant_id = sqlc.arg(tenant_id)
      AND s.occurred_at >= sqlc.arg(date_from)::date::timestamp AT TIME ZONE 'America/Bogota'
      AND s.occurred_at < (sqlc.arg(date_to)::date + 1)::timestamp AT TIME ZONE 'America/Bogota'
    UNION ALL
    SELECT i.product_id, -ri.base_quantity, -ri.tax_base_cents,
           CASE WHEN ri.destination = 'restock' THEN -ri.cogs_cents ELSE 0 END
    FROM sale_returns AS r
    JOIN sale_return_items AS ri ON ri.tenant_id = r.tenant_id AND ri.return_id = r.id
    JOIN sale_items AS i ON i.tenant_id = ri.tenant_id AND i.id = ri.sale_item_id
    WHERE r.tenant_id = sqlc.arg(tenant_id)
      AND r.created_at >= sqlc.arg(date_from)::date::timestamp AT TIME ZONE 'America/Bogota'
      AND r.created_at < (sqlc.arg(date_to)::date + 1)::timestamp AT TIME ZONE 'America/Bogota'
), totals AS (
    SELECT product_id,
           sum(quantity) AS quantity,
           sum(net_cents) AS net_cents,
           sum(cogs_cents) AS cogs_cents,
           count(*) OVER () AS row_count
    FROM entries
    GROUP BY product_id
)
SELECT t.product_id, p.name AS product_name, p.base_unit, p.is_active,
       t.quantity::numeric(20, 3)::text AS quantity,
       t.net_cents::bigint AS net_cents,
       t.cogs_cents::bigint AS cogs_cents,
       stock.on_hand,
       t.row_count
FROM totals AS t
JOIN products AS p ON p.tenant_id = sqlc.arg(tenant_id) AND p.id = t.product_id
CROSS JOIN LATERAL (
    SELECT COALESCE(sum(sb.quantity), 0)::numeric(20, 3)::text AS on_hand
    FROM stock_balances AS sb
    WHERE sb.tenant_id = p.tenant_id AND sb.product_id = p.id
) AS stock
ORDER BY CASE sqlc.arg(sort)::text
             WHEN 'quantity' THEN t.quantity
             WHEN 'net' THEN t.net_cents
             ELSE t.net_cents - t.cogs_cents
         END DESC, p.name, p.id
LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset);

-- ReportUnsoldProducts returns the products with stock that nobody bought in
-- the period, inactive ones included, the most money held in them first.
-- name: ReportUnsoldProducts :many
WITH sold AS (
    SELECT DISTINCT i.product_id
    FROM sales AS s
    JOIN sale_items AS i ON i.tenant_id = s.tenant_id AND i.sale_id = s.id
    WHERE s.tenant_id = sqlc.arg(tenant_id)
      AND s.occurred_at >= sqlc.arg(date_from)::date::timestamp AT TIME ZONE 'America/Bogota'
      AND s.occurred_at < (sqlc.arg(date_to)::date + 1)::timestamp AT TIME ZONE 'America/Bogota'
), stock AS (
    -- on_hand counts balances below zero, as the other reports do; the money is
    -- only in those above it.
    SELECT sb.product_id, sum(sb.quantity) AS on_hand,
           round(COALESCE(sum(sb.quantity * sb.avg_cost) FILTER (WHERE sb.quantity > 0), 0) * 100) AS value_cents
    FROM stock_balances AS sb
    WHERE sb.tenant_id = sqlc.arg(tenant_id)
    GROUP BY sb.product_id
    HAVING sum(sb.quantity) > 0
), page AS (
    SELECT p.id, p.name, p.base_unit, p.is_active, stock.on_hand, stock.value_cents,
           count(*) OVER () AS row_count
    FROM stock
    JOIN products AS p ON p.tenant_id = sqlc.arg(tenant_id) AND p.id = stock.product_id
    WHERE NOT EXISTS (SELECT 1 FROM sold WHERE sold.product_id = p.id)
    ORDER BY stock.value_cents DESC, p.name, p.id
    LIMIT sqlc.arg(row_limit) OFFSET sqlc.arg(row_offset)
)
SELECT page.id AS product_id, page.name AS product_name, page.base_unit, page.is_active,
       page.on_hand::numeric(20, 3)::text AS on_hand,
       page.value_cents::bigint AS value_cents,
       last_sale.occurred_at AS last_sold_at,
       page.row_count
FROM page
LEFT JOIN LATERAL (
    -- By occurred_at, not by recording order: a sale can be recorded late.
    SELECT s.id
    FROM sale_items AS si
    JOIN sales AS s ON s.tenant_id = si.tenant_id AND s.id = si.sale_id
    WHERE si.tenant_id = sqlc.arg(tenant_id) AND si.product_id = page.id
    ORDER BY s.occurred_at DESC, s.id DESC
    LIMIT 1
) AS latest ON true
-- Joined again because sqlc would type the time of the subquery as never null.
LEFT JOIN sales AS last_sale ON last_sale.tenant_id = sqlc.arg(tenant_id) AND last_sale.id = latest.id
ORDER BY page.value_cents DESC, page.name, page.id;

-- ReportStockValue values the stock at its average cost today. Balances below
-- zero are apart: they are sales of stock nobody recorded, not money.
-- name: ReportStockValue :many
SELECT p.id AS product_id, p.name AS product_name, p.base_unit, p.is_active,
       v.on_hand, v.value_cents, v.expired_cents, v.negative_cents
FROM products AS p
JOIN LATERAL (
    SELECT sum(sb.quantity)::numeric(20, 3)::text AS on_hand,
           round(COALESCE(sum(sb.quantity * sb.avg_cost) FILTER (WHERE sb.quantity > 0), 0) * 100)::bigint AS value_cents,
           round(COALESCE(sum(sb.quantity * sb.avg_cost) FILTER (
               WHERE sb.quantity > 0 AND b.expires_on < (SELECT business_date(now()))
           ), 0) * 100)::bigint AS expired_cents,
           round(COALESCE(sum(sb.quantity * sb.avg_cost) FILTER (WHERE sb.quantity < 0), 0) * 100)::bigint AS negative_cents,
           count(*) AS balances
    FROM stock_balances AS sb
    LEFT JOIN inventory_batches AS b ON b.tenant_id = sb.tenant_id AND b.id = sb.batch_id
    WHERE sb.tenant_id = p.tenant_id AND sb.product_id = p.id AND sb.quantity <> 0
) AS v ON v.balances > 0
WHERE p.tenant_id = sqlc.arg(tenant_id)
ORDER BY v.value_cents DESC, p.name, p.id;
