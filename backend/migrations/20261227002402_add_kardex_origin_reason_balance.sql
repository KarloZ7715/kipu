-- +goose Up

-- Lift FORCE ROW LEVEL SECURITY on the three tables read or updated during the
-- backfill. ENABLE ROW LEVEL SECURITY stays on, so kipu_app remains isolated.
ALTER TABLE inventory_movements NO FORCE ROW LEVEL SECURITY;
ALTER TABLE purchase_items NO FORCE ROW LEVEL SECURITY;
ALTER TABLE stock_balances NO FORCE ROW LEVEL SECURITY;

ALTER TABLE inventory_movements
    ADD COLUMN seq            bigint,
    ADD COLUMN source_type    text,
    ADD COLUMN source_id      uuid,
    ADD COLUMN reason         text,
    ADD COLUMN balance_after  numeric(14, 3),
    ADD COLUMN avg_cost_after numeric(18, 6);

-- Assign deterministic sequence numbers and recover purchase / import origins.
-- ctid is a best-effort tie-breaker for rows inserted in the same transaction;
-- concurrent legacy purchases could still have applied in a different order
-- than created_at, though final balances are verified below.
WITH ordered AS (
    SELECT m.id,
           pi.purchase_id,
           row_number() OVER (
               ORDER BY m.created_at,
                        m.tenant_id,
                        m.product_id,
                        m.batch_id NULLS FIRST,
                        m.location_id,
                        pi.line_number NULLS FIRST,
                        m.ctid,
                        m.id
           ) AS seq
    FROM inventory_movements AS m
    LEFT JOIN purchase_items AS pi
        ON pi.tenant_id = m.tenant_id AND pi.movement_id = m.id
)
UPDATE inventory_movements AS m
SET seq         = o.seq,
    source_id   = o.purchase_id,
    source_type = CASE
        WHEN o.purchase_id IS NOT NULL THEN 'purchase'
        WHEN m.movement_type = 'initial_stock' THEN 'catalog_import'
    END
FROM ordered AS o
WHERE o.id = m.id;

-- Backfill running balance per stock_balances key.
WITH running AS (
    SELECT id,
           sum(quantity_delta) OVER (
               PARTITION BY tenant_id, location_id, product_id, batch_id
               ORDER BY seq
           )::numeric(14, 3) AS balance_after
    FROM inventory_movements
)
UPDATE inventory_movements AS m
SET balance_after = r.balance_after
FROM running AS r
WHERE r.id = m.id;

-- Abort if summed movement deltas disagree with stock_balances on any key.
-- +goose StatementBegin
DO $$
DECLARE
    mismatch_count bigint;
BEGIN
    SELECT count(*) INTO mismatch_count
    FROM (
        SELECT tenant_id, location_id, product_id, batch_id
        FROM (
            SELECT tenant_id, location_id, product_id, batch_id, quantity_delta AS qty
            FROM inventory_movements
            UNION ALL
            SELECT tenant_id, location_id, product_id, batch_id, -quantity AS qty
            FROM stock_balances
        ) AS combined
        GROUP BY tenant_id, location_id, product_id, batch_id
        HAVING sum(qty) <> 0
    ) AS mismatches;

    IF mismatch_count > 0 THEN
        RAISE EXCEPTION 'inventory_movements and stock_balances disagree on % key(s)', mismatch_count;
    END IF;
END;
$$;
-- +goose StatementEnd

-- Reconstruct avg_cost_after per key using exact half-up integer math. If a
-- key's final reconstructed average does not match stock_balances.avg_cost
-- (for example, old concurrent purchases or test fixtures), clear that key's
-- legacy avg_cost_after to NULL rather than storing an invented cost.
-- +goose StatementBegin
DO $$
DECLARE
    k              record;
    m              record;
    qty_milli      numeric;
    delta_milli    numeric;
    cost_micros    numeric;
    avg_micros     numeric;
    init_qty       numeric;
    init_val       numeric;
    in_init_prefix boolean;
    has_known_cost boolean;
    num            numeric;
    den            numeric;
    final_avg      numeric(18, 6);
    bal_avg        numeric(18, 6);
BEGIN
    FOR k IN
        SELECT DISTINCT tenant_id, location_id, product_id, batch_id
        FROM inventory_movements
    LOOP
        qty_milli      := 0;
        avg_micros     := 0;
        init_qty       := 0;
        init_val       := 0;
        in_init_prefix := true;
        has_known_cost := false;
        final_avg      := NULL;

        FOR m IN
            SELECT id, movement_type, quantity_delta, unit_cost
            FROM inventory_movements
            WHERE tenant_id = k.tenant_id
              AND location_id = k.location_id
              AND product_id = k.product_id
              AND batch_id IS NOT DISTINCT FROM k.batch_id
            ORDER BY seq ASC
        LOOP
            delta_milli := m.quantity_delta * 1000;
            cost_micros := m.unit_cost * 1000000;

            IF m.movement_type = 'initial_stock' AND in_init_prefix THEN
                init_qty       := init_qty + delta_milli;
                init_val       := init_val + delta_milli * cost_micros;
                avg_micros     := div(2 * init_val + init_qty, 2 * init_qty);
                has_known_cost := true;
            ELSE
                in_init_prefix := false;
                IF m.movement_type = 'purchase_in' THEN
                    IF qty_milli <= 0 THEN
                        avg_micros := cost_micros;
                    ELSE
                        num        := qty_milli * avg_micros + delta_milli * cost_micros;
                        den        := qty_milli + delta_milli;
                        avg_micros := div(2 * num + den, 2 * den);
                    END IF;
                    has_known_cost := true;
                END IF;
            END IF;

            qty_milli := qty_milli + delta_milli;
            IF has_known_cost THEN
                final_avg := (avg_micros * 0.000001)::numeric(18, 6);
                UPDATE inventory_movements
                SET avg_cost_after = final_avg
                WHERE id = m.id;
            END IF;
        END LOOP;

        SELECT sb.avg_cost INTO bal_avg
        FROM stock_balances AS sb
        WHERE sb.tenant_id = k.tenant_id
          AND sb.location_id = k.location_id
          AND sb.product_id = k.product_id
          AND sb.batch_id IS NOT DISTINCT FROM k.batch_id;

        IF bal_avg IS DISTINCT FROM final_avg THEN
            UPDATE inventory_movements
            SET avg_cost_after = NULL
            WHERE tenant_id = k.tenant_id
              AND location_id = k.location_id
              AND product_id = k.product_id
              AND batch_id IS NOT DISTINCT FROM k.batch_id;
        END IF;
    END LOOP;
END;
$$;
-- +goose StatementEnd

ALTER TABLE inventory_movements
    ALTER COLUMN seq SET NOT NULL,
    ALTER COLUMN balance_after SET NOT NULL,
    ALTER COLUMN seq ADD GENERATED ALWAYS AS IDENTITY;

SELECT setval(
    pg_get_serial_sequence('inventory_movements', 'seq'),
    COALESCE((SELECT max(seq) FROM inventory_movements), 0) + 1,
    false
);

ALTER TABLE inventory_movements
    ADD CONSTRAINT inventory_movements_source_valid CHECK (
        (source_type IS NULL AND source_id IS NULL)
        OR CASE source_type
            WHEN 'purchase' THEN source_id IS NOT NULL
            WHEN 'sale' THEN source_id IS NOT NULL
            WHEN 'catalog_import' THEN source_id IS NULL
            WHEN 'adjustment' THEN true
            ELSE false
        END
    ),
    ADD CONSTRAINT inventory_movements_reason_valid CHECK (
        reason IS NULL OR (btrim(reason) <> '' AND char_length(reason) <= 500)
    ),
    ADD CONSTRAINT inventory_movements_avg_cost_after_non_negative CHECK (
        avg_cost_after IS NULL OR avg_cost_after >= 0
    );

-- Enforce origin, avg_cost_after, and required reason on every new insert
-- without blocking future migration backfills on legacy rows (which NOT VALID
-- CHECK constraints would re-check on UPDATE).
-- +goose StatementBegin
CREATE FUNCTION require_movement_origin_and_reason() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF NEW.source_type IS NULL OR NEW.avg_cost_after IS NULL THEN
        RAISE EXCEPTION 'inventory movement must record source_type and avg_cost_after'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'inventory_movements_origin_recorded';
    END IF;
    -- cost_adjustment is reserved for KIP-45 so that migration does not need to
    -- recreate this trigger.
    IF NEW.movement_type IN ('adjustment_in', 'adjustment_out', 'writeoff', 'cost_adjustment')
       AND NEW.reason IS NULL THEN
        RAISE EXCEPTION 'inventory movement % requires a reason', NEW.movement_type
            USING ERRCODE = 'check_violation', CONSTRAINT = 'inventory_movements_reason_required';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER inventory_movements_require_origin_and_reason
    BEFORE INSERT ON inventory_movements
    FOR EACH ROW EXECUTE FUNCTION require_movement_origin_and_reason();

DROP INDEX inventory_movements_tenant_product_idx;
CREATE UNIQUE INDEX inventory_movements_tenant_product_seq_idx
    ON inventory_movements (tenant_id, product_id, seq DESC);

-- Restore FORCE ROW LEVEL SECURITY in the same transaction.
ALTER TABLE inventory_movements FORCE ROW LEVEL SECURITY;
ALTER TABLE purchase_items FORCE ROW LEVEL SECURITY;
ALTER TABLE stock_balances FORCE ROW LEVEL SECURITY;

-- +goose Down

DROP TRIGGER inventory_movements_require_origin_and_reason ON inventory_movements;
DROP FUNCTION require_movement_origin_and_reason();

DROP INDEX inventory_movements_tenant_product_seq_idx;
CREATE INDEX inventory_movements_tenant_product_idx
    ON inventory_movements (tenant_id, product_id, created_at DESC, id DESC);

ALTER TABLE inventory_movements
    DROP CONSTRAINT inventory_movements_avg_cost_after_non_negative,
    DROP CONSTRAINT inventory_movements_reason_valid,
    DROP CONSTRAINT inventory_movements_source_valid,
    DROP COLUMN avg_cost_after,
    DROP COLUMN balance_after,
    DROP COLUMN reason,
    DROP COLUMN source_id,
    DROP COLUMN source_type,
    DROP COLUMN seq;
