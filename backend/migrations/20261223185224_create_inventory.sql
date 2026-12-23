-- +goose Up

-- Inventory movements (kardex) ----------------------------------------------

-- Append-only: a movement is never edited or deleted; a correction is a new,
-- compensating movement. Quantities are in the product's base_unit, and
-- unit_cost is the cost of one base unit when the movement happened.
-- batch_id is NULL for stock that is not tracked by lot; it gets a foreign
-- key when lots get their own table.
CREATE TABLE inventory_movements (
    tenant_id      uuid NOT NULL REFERENCES tenants (id),
    id             uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    location_id    uuid NOT NULL,
    product_id     uuid NOT NULL,
    batch_id       uuid,
    movement_type  text NOT NULL,
    quantity_delta numeric(14, 3) NOT NULL,
    unit_cost      numeric(18, 6) NOT NULL CHECK (unit_cost >= 0),
    created_by     uuid NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, location_id) REFERENCES locations (tenant_id, id),
    FOREIGN KEY (tenant_id, product_id) REFERENCES products (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id),
    -- Inbound types add stock and outbound types remove it, so the sign of
    -- quantity_delta always matches the type and is never zero.
    CONSTRAINT inventory_movements_delta_matches_type CHECK (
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
    )
);

-- Kardex history of one product, newest first.
CREATE INDEX inventory_movements_tenant_product_idx
    ON inventory_movements (tenant_id, product_id, created_at DESC, id DESC);

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON inventory_movements FROM kipu_app;

-- Stock balances --------------------------------------------------------------

-- Current stock per location, product, and lot, kept in the same transaction
-- as the movements that change it. quantity may go negative when the tenant
-- or product allows it.
CREATE TABLE stock_balances (
    tenant_id   uuid NOT NULL REFERENCES tenants (id),
    id          uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    location_id uuid NOT NULL,
    product_id  uuid NOT NULL,
    batch_id    uuid,
    quantity    numeric(14, 3) NOT NULL DEFAULT 0,
    avg_cost    numeric(18, 6) NOT NULL DEFAULT 0 CHECK (avg_cost >= 0),
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    -- NULLS NOT DISTINCT: one balance without a lot per location and product.
    CONSTRAINT stock_balances_key
        UNIQUE NULLS NOT DISTINCT (tenant_id, location_id, product_id, batch_id),
    FOREIGN KEY (tenant_id, location_id) REFERENCES locations (tenant_id, id),
    FOREIGN KEY (tenant_id, product_id) REFERENCES products (tenant_id, id)
);

CREATE INDEX stock_balances_tenant_product_idx ON stock_balances (tenant_id, product_id);

CREATE TRIGGER stock_balances_set_updated_at
    BEFORE UPDATE ON stock_balances
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Row-level security ----------------------------------------------------------

ALTER TABLE inventory_movements ENABLE ROW LEVEL SECURITY;
ALTER TABLE inventory_movements FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON inventory_movements
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE stock_balances ENABLE ROW LEVEL SECURITY;
ALTER TABLE stock_balances FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON stock_balances
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- +goose Down

DROP TABLE stock_balances;
DROP TABLE inventory_movements;
