-- +goose Up

-- Physical counts -------------------------------------------------------------

-- Append-only: what one user counted for one balance, against what the system
-- had. A difference is applied by an adjustment movement with
-- source_type = 'count' and source_id = stock_counts.id.
CREATE TABLE stock_counts (
    tenant_id        uuid NOT NULL REFERENCES tenants (id),
    id               uuid NOT NULL PRIMARY KEY,
    location_id      uuid NOT NULL,
    product_id       uuid NOT NULL,
    batch_id         uuid,
    system_quantity  numeric(14, 3) NOT NULL,
    counted_quantity numeric(14, 3) NOT NULL CHECK (counted_quantity >= 0),
    -- The stock_version the request named; a repeated request must name it too.
    stock_version    uuid,
    note             text CHECK (btrim(note) <> '' AND char_length(note) <= 500),
    created_by       uuid NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, location_id) REFERENCES locations (tenant_id, id),
    FOREIGN KEY (tenant_id, product_id) REFERENCES products (tenant_id, id),
    FOREIGN KEY (tenant_id, product_id, batch_id)
        REFERENCES inventory_batches (tenant_id, product_id, id),
    FOREIGN KEY (tenant_id, stock_version) REFERENCES inventory_movements (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);

CREATE INDEX stock_counts_tenant_created_idx ON stock_counts (tenant_id, created_at DESC, id);

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON stock_counts FROM kipu_app;

ALTER TABLE stock_counts ENABLE ROW LEVEL SECURITY;
ALTER TABLE stock_counts FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON stock_counts
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- Movements -------------------------------------------------------------------

-- reason_code classifies manual movements; rows older than this migration and
-- movements of other sources leave it NULL.
ALTER TABLE inventory_movements
    ADD COLUMN reason_code text,
    ADD CONSTRAINT inventory_movements_reason_code_valid CHECK (
        reason_code IS NULL
        OR CASE reason_code
            WHEN 'shrinkage' THEN movement_type = 'writeoff'
            WHEN 'damage' THEN movement_type = 'writeoff'
            WHEN 'theft' THEN movement_type = 'writeoff'
            WHEN 'expired' THEN movement_type = 'writeoff' AND batch_id IS NOT NULL
            WHEN 'count_error' THEN movement_type IN ('adjustment_in', 'adjustment_out')
            WHEN 'other' THEN movement_type IN ('adjustment_in', 'adjustment_out')
                AND reason IS NOT NULL AND btrim(reason) <> ''
            ELSE false
        END
    ),
    DROP CONSTRAINT inventory_movements_source_valid,
    ADD CONSTRAINT inventory_movements_source_valid CHECK (
        (source_type IS NULL AND source_id IS NULL)
        OR CASE source_type
            WHEN 'purchase' THEN source_id IS NOT NULL
            WHEN 'purchase_reversal' THEN source_id IS NOT NULL
            WHEN 'sale' THEN source_id IS NOT NULL
            WHEN 'count' THEN source_id IS NOT NULL
            WHEN 'catalog_import' THEN source_id IS NULL
            WHEN 'adjustment' THEN true
            WHEN 'lot_assignment' THEN source_id IS NULL
            WHEN 'supplier_return' THEN source_id IS NULL
            ELSE false
        END
    ),
    ADD CONSTRAINT inventory_movements_count_valid CHECK (
        source_type <> 'count'
        OR (movement_type IN ('adjustment_in', 'adjustment_out') AND reason_code IS NOT DISTINCT FROM 'count_error')
    );

-- A count applies its difference once.
CREATE UNIQUE INDEX inventory_movements_tenant_count_key
    ON inventory_movements (tenant_id, source_id)
    WHERE source_type = 'count';

-- A reason_code explains an adjustment or writeoff as well as a text reason.
-- +goose StatementBegin
CREATE OR REPLACE FUNCTION require_movement_origin_and_reason() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF NEW.source_type IS NULL OR NEW.avg_cost_before IS NULL OR NEW.avg_cost_after IS NULL THEN
        RAISE EXCEPTION 'inventory movement must record source_type, avg_cost_before, and avg_cost_after'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'inventory_movements_origin_recorded';
    END IF;
    IF (NEW.movement_type IN ('adjustment_in', 'adjustment_out', 'writeoff')
            AND NEW.reason IS NULL AND NEW.reason_code IS NULL)
       OR (NEW.movement_type IN ('cost_adjustment', 'purchase_reversal') AND NEW.reason IS NULL) THEN
        RAISE EXCEPTION 'inventory movement % requires a reason', NEW.movement_type
            USING ERRCODE = 'check_violation', CONSTRAINT = 'inventory_movements_reason_required';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

-- +goose Down

-- FORCE would hide every row from these checks.
ALTER TABLE stock_counts NO FORCE ROW LEVEL SECURITY;
ALTER TABLE inventory_movements NO FORCE ROW LEVEL SECURITY;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM stock_counts) THEN
        RAISE EXCEPTION 'stock_counts has rows; rolling back would lose physical counts';
    END IF;
    IF EXISTS (SELECT 1 FROM inventory_movements WHERE reason_code IS NOT NULL) THEN
        RAISE EXCEPTION 'inventory_movements has reason codes; rolling back would lose them';
    END IF;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION require_movement_origin_and_reason() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF NEW.source_type IS NULL OR NEW.avg_cost_before IS NULL OR NEW.avg_cost_after IS NULL THEN
        RAISE EXCEPTION 'inventory movement must record source_type, avg_cost_before, and avg_cost_after'
            USING ERRCODE = 'check_violation', CONSTRAINT = 'inventory_movements_origin_recorded';
    END IF;
    IF NEW.movement_type IN ('adjustment_in', 'adjustment_out', 'writeoff', 'cost_adjustment', 'purchase_reversal')
       AND NEW.reason IS NULL THEN
        RAISE EXCEPTION 'inventory movement % requires a reason', NEW.movement_type
            USING ERRCODE = 'check_violation', CONSTRAINT = 'inventory_movements_reason_required';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

DROP INDEX inventory_movements_tenant_count_key;

ALTER TABLE inventory_movements
    DROP CONSTRAINT inventory_movements_count_valid,
    DROP CONSTRAINT inventory_movements_source_valid,
    ADD CONSTRAINT inventory_movements_source_valid CHECK (
        (source_type IS NULL AND source_id IS NULL)
        OR CASE source_type
            WHEN 'purchase' THEN source_id IS NOT NULL
            WHEN 'purchase_reversal' THEN source_id IS NOT NULL
            WHEN 'sale' THEN source_id IS NOT NULL
            WHEN 'catalog_import' THEN source_id IS NULL
            WHEN 'adjustment' THEN true
            WHEN 'lot_assignment' THEN source_id IS NULL
            WHEN 'supplier_return' THEN source_id IS NULL
            ELSE false
        END
    ),
    DROP CONSTRAINT inventory_movements_reason_code_valid,
    DROP COLUMN reason_code;
ALTER TABLE inventory_movements FORCE ROW LEVEL SECURITY;

DROP TABLE stock_counts;
