-- +goose Up

-- Returns ---------------------------------------------------------------------

-- What a customer brought back from a sale, and the money given back. The sale
-- never changes, and neither do these rows. A void is the return of a whole
-- sale. The money leaves the session that is open now, not the sale's.
CREATE TABLE sale_returns (
    tenant_id       uuid NOT NULL REFERENCES tenants (id),
    -- Chosen by the client, so a repeated request is not recorded twice.
    id              uuid NOT NULL PRIMARY KEY,
    request_hash    bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    sale_id         uuid NOT NULL,
    -- Order among the returns of the sale, from 1. Two returns that did not see
    -- each other take the same one, so only one of them commits.
    sequence        integer NOT NULL CHECK (sequence > 0),
    kind            text NOT NULL CHECK (kind IN ('return', 'void')),
    location_id     uuid NOT NULL,
    register_id     uuid NOT NULL,
    session_id      uuid NOT NULL,
    reason          text NOT NULL CHECK (btrim(reason) <> '' AND char_length(reason) <= 200),
    subtotal_cents  bigint NOT NULL CHECK (subtotal_cents >= 0),
    tax_total_cents bigint NOT NULL CHECK (tax_total_cents >= 0),
    total_cents     bigint NOT NULL,
    -- Refunds minus total_cents: this return's part of the sale's cash rounding,
    -- and what rounding this and earlier refunds to $50 COP added or left out.
    rounding_cents  bigint NOT NULL,
    created_by      uuid NOT NULL,
    -- Supervisor that approved it, when approval was needed.
    authorized_by   uuid,
    created_at      timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    CONSTRAINT sale_returns_sequence_key UNIQUE (tenant_id, sale_id, sequence),
    CONSTRAINT sale_returns_total_matches CHECK (total_cents = subtotal_cents + tax_total_cents),
    CONSTRAINT sale_returns_sale_fkey
        FOREIGN KEY (tenant_id, sale_id) REFERENCES sales (tenant_id, id),
    CONSTRAINT sale_returns_session_fkey
        FOREIGN KEY (tenant_id, register_id, session_id)
        REFERENCES cash_register_sessions (tenant_id, register_id, id),
    CONSTRAINT sale_returns_register_location_fkey
        FOREIGN KEY (tenant_id, location_id, register_id)
        REFERENCES cash_registers (tenant_id, location_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, authorized_by) REFERENCES users (tenant_id, id)
);

CREATE INDEX sale_returns_tenant_session_idx ON sale_returns (tenant_id, session_id);

-- Quantity returned to one lot, or to the stock without a lot, of a sale line.
-- The amounts are this quantity's part of the line's, after its discounts.
CREATE TABLE sale_return_items (
    tenant_id            uuid NOT NULL REFERENCES tenants (id),
    id                   uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    return_id            uuid NOT NULL,
    sale_item_id         uuid NOT NULL,
    allocation_id        uuid NOT NULL,
    destination          text NOT NULL CHECK (destination IN ('restock', 'writeoff')),
    base_quantity        numeric(14, 3) NOT NULL CHECK (base_quantity > 0),
    tax_base_cents       bigint NOT NULL CHECK (tax_base_cents >= 0),
    tax_amount_cents     bigint NOT NULL CHECK (tax_amount_cents >= 0),
    total_cents          bigint NOT NULL,
    cogs_cents           bigint NOT NULL CHECK (cogs_cents >= 0),
    -- return_in movement, and the writeoff that takes damaged stock out again.
    movement_id          uuid NOT NULL,
    writeoff_movement_id uuid,
    UNIQUE (tenant_id, id),
    CONSTRAINT sale_return_items_destination_key
        UNIQUE (tenant_id, return_id, allocation_id, destination),
    CONSTRAINT sale_return_items_movement_key UNIQUE (tenant_id, movement_id),
    CONSTRAINT sale_return_items_writeoff_movement_key UNIQUE (tenant_id, writeoff_movement_id),
    CONSTRAINT sale_return_items_total_matches CHECK (total_cents = tax_base_cents + tax_amount_cents),
    CONSTRAINT sale_return_items_writeoff_matches
        CHECK ((destination = 'writeoff') = (writeoff_movement_id IS NOT NULL)),
    CONSTRAINT sale_return_items_return_fkey
        FOREIGN KEY (tenant_id, return_id) REFERENCES sale_returns (tenant_id, id),
    CONSTRAINT sale_return_items_sale_item_fkey
        FOREIGN KEY (tenant_id, sale_item_id) REFERENCES sale_items (tenant_id, id),
    CONSTRAINT sale_return_items_allocation_fkey
        FOREIGN KEY (tenant_id, allocation_id) REFERENCES sale_item_allocations (tenant_id, id),
    CONSTRAINT sale_return_items_movement_fkey
        FOREIGN KEY (tenant_id, movement_id) REFERENCES inventory_movements (tenant_id, id),
    CONSTRAINT sale_return_items_writeoff_movement_fkey
        FOREIGN KEY (tenant_id, writeoff_movement_id) REFERENCES inventory_movements (tenant_id, id)
);

CREATE INDEX sale_return_items_tenant_sale_item_idx ON sale_return_items (tenant_id, sale_item_id);
CREATE INDEX sale_return_items_tenant_allocation_idx ON sale_return_items (tenant_id, allocation_id);

-- How the money went back. on_account lowers the customer's debt.
CREATE TABLE sale_return_refunds (
    tenant_id      uuid NOT NULL REFERENCES tenants (id),
    id             uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    return_id      uuid NOT NULL,
    method         text NOT NULL CHECK (method IN (
        'cash', 'nequi', 'daviplata', 'bre_b', 'bank_transfer', 'debit_card', 'credit_card',
        'store_credit', 'on_account'
    )),
    amount_cents   bigint NOT NULL CHECK (amount_cents > 0),
    reference_code text CHECK (btrim(reference_code) <> ''),
    UNIQUE (tenant_id, id),
    CONSTRAINT sale_return_refunds_method_key UNIQUE (tenant_id, return_id, method),
    CONSTRAINT sale_return_refunds_return_fkey
        FOREIGN KEY (tenant_id, return_id) REFERENCES sale_returns (tenant_id, id)
);

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON sale_returns, sale_return_items, sale_return_refunds FROM kipu_app;

CREATE TRIGGER sale_returns_require_open_session
    BEFORE INSERT ON sale_returns
    FOR EACH ROW EXECUTE FUNCTION require_open_cash_session();

-- Movements -------------------------------------------------------------------

ALTER TABLE inventory_movements
    DROP CONSTRAINT inventory_movements_source_valid,
    ADD CONSTRAINT inventory_movements_source_valid CHECK (
        (source_type IS NULL AND source_id IS NULL)
        OR CASE source_type
            WHEN 'purchase' THEN source_id IS NOT NULL
            WHEN 'purchase_reversal' THEN source_id IS NOT NULL
            WHEN 'sale' THEN source_id IS NOT NULL
            WHEN 'sale_return' THEN source_id IS NOT NULL AND movement_type IN ('return_in', 'writeoff')
            WHEN 'count' THEN source_id IS NOT NULL
            WHEN 'catalog_import' THEN source_id IS NULL
            WHEN 'adjustment' THEN true
            WHEN 'lot_assignment' THEN source_id IS NULL
            WHEN 'supplier_return' THEN source_id IS NULL
            ELSE false
        END
    );

-- Whole-return invariants -----------------------------------------------------

-- Like check_sale_complete, at commit. sale_returns_sequence_key makes the
-- quantities of concurrent returns safe: only one of them can commit.
-- +goose StatementBegin
CREATE FUNCTION check_sale_return_complete() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
DECLARE
    v_return_id uuid;
    ret         record;
    lines       record;
    refunded    bigint;
BEGIN
    IF TG_TABLE_NAME = 'sale_returns' THEN
        v_return_id := NEW.id;
    ELSE
        v_return_id := NEW.return_id;
    END IF;

    SELECT r.sale_id, r.kind, r.location_id, r.subtotal_cents, r.tax_total_cents, r.total_cents, r.rounding_cents
    INTO ret
    FROM public.sale_returns AS r
    WHERE r.tenant_id = NEW.tenant_id AND r.id = v_return_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'sale return % is not visible in the current tenant', v_return_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_returns_visible_at_commit';
    END IF;

    SELECT count(*) AS n,
           COALESCE(sum(ri.tax_base_cents), 0) AS base_cents,
           COALESCE(sum(ri.tax_amount_cents), 0) AS tax_cents,
           COALESCE(bool_and(
               i.sale_id = ret.sale_id AND a.sale_item_id = ri.sale_item_id
               AND m.movement_type = 'return_in'
               AND m.source_type = 'sale_return' AND m.source_id = v_return_id
               AND m.location_id = ret.location_id AND m.product_id = a.product_id
               AND m.batch_id IS NOT DISTINCT FROM a.batch_id
               AND m.quantity_delta = ri.base_quantity
               AND m.unit_cost = sold.unit_cost
               AND (ri.writeoff_movement_id IS NULL OR (
                   w.movement_type = 'writeoff'
                   AND w.source_type = 'sale_return' AND w.source_id = v_return_id
                   AND w.location_id = m.location_id AND w.product_id = m.product_id
                   AND w.batch_id IS NOT DISTINCT FROM m.batch_id
                   AND w.quantity_delta = -m.quantity_delta AND w.unit_cost = m.unit_cost
               ))
           ), true) AS movements_match
    INTO lines
    FROM public.sale_return_items AS ri
    JOIN public.sale_items AS i ON i.tenant_id = ri.tenant_id AND i.id = ri.sale_item_id
    JOIN public.sale_item_allocations AS a ON a.tenant_id = ri.tenant_id AND a.id = ri.allocation_id
    JOIN public.inventory_movements AS sold ON sold.tenant_id = a.tenant_id AND sold.id = a.movement_id
    JOIN public.inventory_movements AS m ON m.tenant_id = ri.tenant_id AND m.id = ri.movement_id
    LEFT JOIN public.inventory_movements AS w ON w.tenant_id = ri.tenant_id AND w.id = ri.writeoff_movement_id
    WHERE ri.tenant_id = NEW.tenant_id AND ri.return_id = v_return_id;

    IF lines.n = 0 OR lines.base_cents <> ret.subtotal_cents OR lines.tax_cents <> ret.tax_total_cents THEN
        RAISE EXCEPTION 'items of sale return % do not add up to its totals', v_return_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_returns_items_match';
    END IF;
    IF NOT lines.movements_match THEN
        RAISE EXCEPTION 'an item of sale return % does not match its sale or its movements', v_return_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_return_items_movement_matches';
    END IF;

    SELECT COALESCE(sum(f.amount_cents), 0) INTO refunded
    FROM public.sale_return_refunds AS f
    WHERE f.tenant_id = NEW.tenant_id AND f.return_id = v_return_id;
    IF refunded <> ret.total_cents + ret.rounding_cents THEN
        RAISE EXCEPTION 'refunds of sale return % do not match its total and rounding', v_return_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_returns_refunds_match';
    END IF;

    -- Over every return of the sale: no lot gets back more than it gave, and no
    -- line gives back more than it charged.
    IF EXISTS (
        SELECT 1
        FROM public.sale_items AS i
        JOIN public.sale_item_allocations AS a ON a.tenant_id = i.tenant_id AND a.sale_item_id = i.id
        JOIN public.sale_return_items AS ri ON ri.tenant_id = a.tenant_id AND ri.allocation_id = a.id
        WHERE i.tenant_id = NEW.tenant_id AND i.sale_id = ret.sale_id
        GROUP BY a.id, a.base_quantity
        HAVING sum(ri.base_quantity) > a.base_quantity
    ) OR EXISTS (
        SELECT 1
        FROM public.sale_items AS i
        JOIN public.sale_return_items AS ri ON ri.tenant_id = i.tenant_id AND ri.sale_item_id = i.id
        WHERE i.tenant_id = NEW.tenant_id AND i.sale_id = ret.sale_id
        GROUP BY i.id, i.base_quantity, i.tax_base_cents, i.tax_amount_cents
        HAVING sum(ri.tax_base_cents) > i.tax_base_cents OR sum(ri.tax_amount_cents) > i.tax_amount_cents
            OR (sum(ri.base_quantity) = i.base_quantity
                AND (sum(ri.tax_base_cents) <> i.tax_base_cents OR sum(ri.tax_amount_cents) <> i.tax_amount_cents))
    ) THEN
        RAISE EXCEPTION 'returns of sale % do not fit what was sold', ret.sale_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_returns_within_sale';
    END IF;

    IF ret.kind = 'void' AND (
        SELECT sum(i.base_quantity) FROM public.sale_items AS i
        WHERE i.tenant_id = NEW.tenant_id AND i.sale_id = ret.sale_id
    ) <> (
        SELECT sum(ri.base_quantity) FROM public.sale_return_items AS ri
        WHERE ri.tenant_id = NEW.tenant_id AND ri.return_id = v_return_id
    ) THEN
        RAISE EXCEPTION 'void % does not return the whole sale', v_return_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_returns_void_is_whole';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER sale_returns_complete
    AFTER INSERT ON sale_returns DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_sale_return_complete();
CREATE CONSTRAINT TRIGGER sale_return_items_return_complete
    AFTER INSERT ON sale_return_items DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_sale_return_complete();
CREATE CONSTRAINT TRIGGER sale_return_refunds_return_complete
    AFTER INSERT ON sale_return_refunds DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_sale_return_complete();

-- Stock moved by a return belongs to one of its items.
-- +goose StatementBegin
CREATE FUNCTION check_sale_return_movement() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.sale_return_items AS ri
        WHERE ri.tenant_id = NEW.tenant_id AND NEW.id IN (ri.movement_id, ri.writeoff_movement_id)
          AND ri.return_id = NEW.source_id
    ) THEN
        RAISE EXCEPTION 'movement % of sale return % has no item', NEW.id, NEW.source_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'inventory_movements_sale_return_item';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER inventory_movements_sale_return_item
    AFTER INSERT ON inventory_movements DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.source_type = 'sale_return')
    EXECUTE FUNCTION check_sale_return_movement();

-- Row-level security ----------------------------------------------------------

ALTER TABLE sale_returns ENABLE ROW LEVEL SECURITY;
ALTER TABLE sale_returns FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sale_returns
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE sale_return_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE sale_return_items FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sale_return_items
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE sale_return_refunds ENABLE ROW LEVEL SECURITY;
ALTER TABLE sale_return_refunds FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sale_return_refunds
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- +goose Down

-- FORCE would hide every row from this check.
ALTER TABLE sale_returns NO FORCE ROW LEVEL SECURITY;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM sale_returns) THEN
        RAISE EXCEPTION 'sale_returns has rows; rolling back would lose returns and refunds';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP TRIGGER inventory_movements_sale_return_item ON inventory_movements;
DROP FUNCTION check_sale_return_movement();

ALTER TABLE inventory_movements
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
    );

DROP TABLE sale_return_refunds;
DROP TABLE sale_return_items;
DROP TABLE sale_returns;
DROP FUNCTION check_sale_return_complete();
