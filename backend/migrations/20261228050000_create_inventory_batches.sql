-- +goose Up

-- Products --------------------------------------------------------------------

ALTER TABLE products
    ADD COLUMN requires_lot boolean NOT NULL DEFAULT false,
    ADD COLUMN is_medicine  boolean NOT NULL DEFAULT false,
    ADD CONSTRAINT products_medicine_requires_lot CHECK (NOT is_medicine OR requires_lot);

-- Business date ---------------------------------------------------------------

-- The calendar day in Colombia at an instant. A lot is valid through the end
-- of expires_on there, so it is expired when expires_on < business_date(now()).
-- STABLE, not IMMUTABLE: a time zone data update can change the result.
-- +goose StatementBegin
CREATE FUNCTION business_date(p_at timestamptz) RETURNS date
    LANGUAGE sql
    STABLE
    PARALLEL SAFE
    SET search_path = pg_catalog
AS $$
    SELECT (p_at AT TIME ZONE 'America/Bogota')::date;
$$;
-- +goose StatementEnd

-- Inventory batches (lots) ----------------------------------------------------

-- A lot of one product. Rows are immutable, so nobody can extend an expiry
-- date. lot_code is stored normalized (see NormalizeLotCode in
-- internal/inventory).
CREATE TABLE inventory_batches (
    tenant_id  uuid NOT NULL REFERENCES tenants (id),
    id         uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    product_id uuid NOT NULL,
    lot_code   text NOT NULL CHECK (lot_code ~ '^[A-Z0-9]([A-Z0-9 ./_-]{0,38}[A-Z0-9])?$'),
    expires_on date NOT NULL,
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    -- Lets stock rows prove that their lot belongs to their product.
    UNIQUE (tenant_id, product_id, id),
    CONSTRAINT inventory_batches_lot_key UNIQUE (tenant_id, product_id, lot_code),
    FOREIGN KEY (tenant_id, product_id) REFERENCES products (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);

CREATE INDEX inventory_batches_tenant_expires_idx ON inventory_batches (tenant_id, expires_on);

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON inventory_batches FROM kipu_app;

ALTER TABLE inventory_batches ENABLE ROW LEVEL SECURITY;
ALTER TABLE inventory_batches FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON inventory_batches
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- Movements and balances ------------------------------------------------------

-- Under FORCE, validating a foreign key would see no existing rows and pass
-- without checking them.
ALTER TABLE inventory_movements NO FORCE ROW LEVEL SECURITY;
ALTER TABLE stock_balances NO FORCE ROW LEVEL SECURITY;

ALTER TABLE stock_balances
    ADD CONSTRAINT stock_balances_batch_fkey
        FOREIGN KEY (tenant_id, product_id, batch_id)
        REFERENCES inventory_batches (tenant_id, product_id, id),
    ADD CONSTRAINT stock_balances_batch_non_negative CHECK (batch_id IS NULL OR quantity >= 0);

ALTER TABLE inventory_movements
    ADD COLUMN authorized_by uuid,
    ADD CONSTRAINT inventory_movements_authorized_by_fkey
        FOREIGN KEY (tenant_id, authorized_by) REFERENCES users (tenant_id, id),
    ADD CONSTRAINT inventory_movements_batch_fkey
        FOREIGN KEY (tenant_id, product_id, batch_id)
        REFERENCES inventory_batches (tenant_id, product_id, id),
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
    ADD CONSTRAINT inventory_movements_supplier_return_valid CHECK (
        source_type <> 'supplier_return'
        OR (movement_type = 'adjustment_out' AND batch_id IS NOT NULL AND authorized_by IS NOT NULL)
    );

ALTER TABLE inventory_movements FORCE ROW LEVEL SECURITY;
ALTER TABLE stock_balances FORCE ROW LEVEL SECURITY;

CREATE INDEX inventory_movements_tenant_batch_seq_idx
    ON inventory_movements (tenant_id, batch_id, seq DESC)
    WHERE batch_id IS NOT NULL;

-- Lot rules -------------------------------------------------------------------

-- Last line of defense for writes that skip internal/inventory: stock of a
-- lot-tracked product always names its lot, and stock of an expired lot only
-- leaves as a writeoff or supplier return authorized by an owner or admin.
-- +goose StatementBegin
CREATE FUNCTION enforce_lot_and_expiry_rules() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
DECLARE
    v_requires_lot boolean;
    v_expires_on   date;
BEGIN
    -- The lock keeps lot tracking from being switched until this commits.
    SELECT p.requires_lot INTO v_requires_lot
    FROM public.products AS p
    WHERE p.tenant_id = NEW.tenant_id AND p.id = NEW.product_id
    FOR SHARE;

    IF v_requires_lot AND NEW.batch_id IS NULL THEN
        RAISE EXCEPTION 'product % requires a lot', NEW.product_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'inventory_movements_batch_required';
    END IF;

    IF NEW.batch_id IS NOT NULL AND NEW.quantity_delta < 0 THEN
        SELECT b.expires_on INTO v_expires_on
        FROM public.inventory_batches AS b
        WHERE b.tenant_id = NEW.tenant_id AND b.product_id = NEW.product_id AND b.id = NEW.batch_id;

        IF v_expires_on < public.business_date(now())
           AND ((NEW.movement_type = 'writeoff'
                 OR (NEW.movement_type = 'adjustment_out' AND NEW.source_type = 'supplier_return'))
                AND EXISTS (
                    SELECT 1 FROM public.users AS u
                    WHERE u.tenant_id = NEW.tenant_id AND u.id = NEW.authorized_by
                      AND u.role IN ('owner', 'admin')
                )
               ) IS NOT TRUE THEN
            RAISE EXCEPTION 'lot % expired on %', NEW.batch_id, v_expires_on
                USING ERRCODE = 'check_violation', CONSTRAINT = 'inventory_movements_expired_batch_blocked';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER inventory_movements_enforce_lot_and_expiry
    BEFORE INSERT ON inventory_movements
    FOR EACH ROW EXECUTE FUNCTION enforce_lot_and_expiry_rules();

-- Lot tracking only switches when no stock would be left on the wrong side:
-- without a lot when turning on, or in a lot when turning off.
-- +goose StatementBegin
CREATE FUNCTION enforce_product_lot_transition() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF NOT OLD.requires_lot AND NEW.requires_lot AND EXISTS (
        SELECT 1 FROM public.stock_balances
        WHERE tenant_id = NEW.tenant_id AND product_id = NEW.id
          AND batch_id IS NULL AND quantity <> 0
    ) THEN
        RAISE EXCEPTION 'product % has stock without a lot', NEW.id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'products_unbatched_stock_assigned';
    END IF;
    IF OLD.requires_lot AND NOT NEW.requires_lot AND EXISTS (
        SELECT 1 FROM public.stock_balances
        WHERE tenant_id = NEW.tenant_id AND product_id = NEW.id
          AND batch_id IS NOT NULL AND quantity <> 0
    ) THEN
        RAISE EXCEPTION 'product % has stock in lots', NEW.id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'products_batch_stock_empty';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER products_enforce_lot_transition
    BEFORE UPDATE OF requires_lot ON products
    FOR EACH ROW EXECUTE FUNCTION enforce_product_lot_transition();

-- +goose Down

-- FORCE would hide every row from these checks.
ALTER TABLE inventory_batches NO FORCE ROW LEVEL SECURITY;
ALTER TABLE products NO FORCE ROW LEVEL SECURITY;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM inventory_batches) THEN
        RAISE EXCEPTION 'inventory_batches has rows; rolling back would lose lots and expiry dates';
    END IF;
    IF EXISTS (SELECT 1 FROM products WHERE requires_lot OR is_medicine) THEN
        RAISE EXCEPTION 'some products are tracked by lot or are medicines; rolling back would lose those flags';
    END IF;
END;
$$;
-- +goose StatementEnd
ALTER TABLE products FORCE ROW LEVEL SECURITY;

DROP TRIGGER products_enforce_lot_transition ON products;
DROP FUNCTION enforce_product_lot_transition();
DROP TRIGGER inventory_movements_enforce_lot_and_expiry ON inventory_movements;
DROP FUNCTION enforce_lot_and_expiry_rules();

DROP INDEX inventory_movements_tenant_batch_seq_idx;
ALTER TABLE inventory_movements
    DROP CONSTRAINT inventory_movements_supplier_return_valid,
    DROP CONSTRAINT inventory_movements_source_valid,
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
    DROP CONSTRAINT inventory_movements_batch_fkey,
    DROP CONSTRAINT inventory_movements_authorized_by_fkey,
    DROP COLUMN authorized_by;
ALTER TABLE stock_balances
    DROP CONSTRAINT stock_balances_batch_non_negative,
    DROP CONSTRAINT stock_balances_batch_fkey;

DROP TABLE inventory_batches;
DROP FUNCTION business_date(timestamptz);

ALTER TABLE products
    DROP CONSTRAINT products_medicine_requires_lot,
    DROP COLUMN is_medicine,
    DROP COLUMN requires_lot;
