-- +goose Up

-- Purchase reversals ----------------------------------------------------------

-- Undoes a whole purchase. The purchase row is never edited: it counts as
-- reversed when it has a row here, and its stock leaves through
-- purchase_reversal movements that point back to this row.
CREATE TABLE purchase_reversals (
    tenant_id   uuid NOT NULL REFERENCES tenants (id),
    id          uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    purchase_id uuid NOT NULL,
    reason      text NOT NULL CHECK (btrim(reason) <> '' AND char_length(reason) <= 500),
    created_by  uuid NOT NULL,
    created_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    -- A purchase is reversed at most once, even by concurrent requests.
    CONSTRAINT purchase_reversals_purchase_key UNIQUE (tenant_id, purchase_id),
    CONSTRAINT purchase_reversals_purchase_fkey
        FOREIGN KEY (tenant_id, purchase_id) REFERENCES purchases (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON purchase_reversals FROM kipu_app;

ALTER TABLE purchase_reversals ENABLE ROW LEVEL SECURITY;
ALTER TABLE purchase_reversals FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON purchase_reversals
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- Purchases -------------------------------------------------------------------

-- An invoice can be entered again after its purchase is reversed. The attempt
-- is 1 + the reversed purchases with the same invoice, so two purchases that
-- are not reversed always collide.
ALTER TABLE purchases
    ADD COLUMN invoice_attempt integer NOT NULL DEFAULT 1 CHECK (invoice_attempt >= 1);

DROP INDEX purchases_supplier_invoice_key;
CREATE UNIQUE INDEX purchases_supplier_invoice_key
    ON purchases (tenant_id, supplier_id, lower(supplier_invoice_number), invoice_attempt)
    WHERE supplier_invoice_number IS NOT NULL;

-- Movements -------------------------------------------------------------------

-- avg_cost_before is NULL only on rows older than this migration.
ALTER TABLE inventory_movements
    ADD COLUMN avg_cost_before numeric(18, 6)
        CONSTRAINT inventory_movements_avg_cost_before_non_negative
        CHECK (avg_cost_before IS NULL OR avg_cost_before >= 0),
    DROP CONSTRAINT inventory_movements_delta_matches_type,
    -- Inbound types add stock, outbound types remove it, and cost_adjustment
    -- only changes the average cost.
    ADD CONSTRAINT inventory_movements_delta_matches_type CHECK (
        CASE movement_type
            WHEN 'initial_stock' THEN quantity_delta > 0
            WHEN 'purchase_in' THEN quantity_delta > 0
            WHEN 'return_in' THEN quantity_delta > 0
            WHEN 'adjustment_in' THEN quantity_delta > 0
            WHEN 'sale_out' THEN quantity_delta < 0
            WHEN 'adjustment_out' THEN quantity_delta < 0
            WHEN 'writeoff' THEN quantity_delta < 0
            WHEN 'purchase_reversal' THEN quantity_delta < 0
            WHEN 'cost_adjustment' THEN quantity_delta = 0
            ELSE false
        END
    ),
    ADD CONSTRAINT inventory_movements_cost_adjustment_valid CHECK (
        movement_type <> 'cost_adjustment' OR unit_cost = avg_cost_after
    ),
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
    );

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

-- +goose Down

-- FORCE would hide every row from these checks.
ALTER TABLE purchase_reversals NO FORCE ROW LEVEL SECURITY;
ALTER TABLE inventory_movements NO FORCE ROW LEVEL SECURITY;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM purchase_reversals) THEN
        RAISE EXCEPTION 'purchase_reversals has rows; rolling back would lose which purchases were reversed';
    END IF;
    IF EXISTS (
        SELECT 1 FROM inventory_movements
        WHERE movement_type IN ('cost_adjustment', 'purchase_reversal') OR source_type = 'purchase_reversal'
    ) THEN
        RAISE EXCEPTION 'inventory_movements has cost adjustments or purchase reversals, which the previous schema cannot hold';
    END IF;
END;
$$;
-- +goose StatementEnd
ALTER TABLE inventory_movements FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
CREATE OR REPLACE FUNCTION require_movement_origin_and_reason() RETURNS trigger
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

ALTER TABLE inventory_movements
    DROP CONSTRAINT inventory_movements_source_valid,
    ADD CONSTRAINT inventory_movements_source_valid CHECK (
        (source_type IS NULL AND source_id IS NULL)
        OR CASE source_type
            WHEN 'purchase' THEN source_id IS NOT NULL
            WHEN 'sale' THEN source_id IS NOT NULL
            WHEN 'catalog_import' THEN source_id IS NULL
            WHEN 'adjustment' THEN true
            WHEN 'lot_assignment' THEN source_id IS NULL
            WHEN 'supplier_return' THEN source_id IS NULL
            ELSE false
        END
    ),
    DROP CONSTRAINT inventory_movements_cost_adjustment_valid,
    DROP CONSTRAINT inventory_movements_delta_matches_type,
    ADD CONSTRAINT inventory_movements_delta_matches_type CHECK (
        CASE movement_type
            WHEN 'initial_stock' THEN quantity_delta > 0
            WHEN 'purchase_in' THEN quantity_delta > 0
            WHEN 'return_in' THEN quantity_delta > 0
            WHEN 'adjustment_in' THEN quantity_delta > 0
            WHEN 'sale_out' THEN quantity_delta < 0
            WHEN 'adjustment_out' THEN quantity_delta < 0
            WHEN 'writeoff' THEN quantity_delta < 0
            ELSE false
        END
    ),
    DROP COLUMN avg_cost_before;

-- Without reversals every invoice is on its first attempt.
DROP INDEX purchases_supplier_invoice_key;
CREATE UNIQUE INDEX purchases_supplier_invoice_key
    ON purchases (tenant_id, supplier_id, lower(supplier_invoice_number))
    WHERE supplier_invoice_number IS NOT NULL;
ALTER TABLE purchases DROP COLUMN invoice_attempt;

DROP TABLE purchase_reversals;
