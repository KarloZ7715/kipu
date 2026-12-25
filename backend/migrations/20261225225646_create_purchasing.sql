-- +goose Up

-- Lets purchase_items prove at the database level that its presentation and
-- kardex movement belong to the same product and tenant.
ALTER TABLE product_presentations
    ADD CONSTRAINT product_presentations_tenant_product_id_key
        UNIQUE (tenant_id, product_id, id);

ALTER TABLE inventory_movements
    ADD CONSTRAINT inventory_movements_tenant_product_id_key
        UNIQUE (tenant_id, product_id, id);

-- Suppliers -----------------------------------------------------------------

CREATE TABLE suppliers (
    tenant_id    uuid NOT NULL REFERENCES tenants (id),
    id           uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    name         text NOT NULL CHECK (btrim(name) <> ''),
    nit          text CHECK (nit IS NULL OR (nit = btrim(nit) AND nit <> '')),
    contact_name text,
    phone        text,
    email        text,
    address      text,
    is_active    boolean NOT NULL DEFAULT true,
    created_at   timestamptz NOT NULL DEFAULT now(),
    updated_at   timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    CONSTRAINT suppliers_tenant_name_key UNIQUE (tenant_id, name)
);

CREATE UNIQUE INDEX suppliers_tenant_nit_key
    ON suppliers (tenant_id, nit)
    WHERE nit IS NOT NULL;

CREATE TRIGGER suppliers_set_updated_at
    BEFORE UPDATE ON suppliers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Purchases -----------------------------------------------------------------

-- Posted purchase receptions are immutable accounting records; corrections are
-- entered as separate compensating adjustments. purchased_on has no default so
-- UTC servers never stamp tomorrow's date after 19:00 COT.
CREATE TABLE purchases (
    tenant_id               uuid NOT NULL REFERENCES tenants (id),
    id                      uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    supplier_id             uuid NOT NULL,
    location_id             uuid NOT NULL,
    supplier_invoice_number text CHECK (
        supplier_invoice_number IS NULL OR
        (supplier_invoice_number = btrim(supplier_invoice_number) AND supplier_invoice_number <> '')
    ),
    purchased_on            date NOT NULL,
    status                  text NOT NULL DEFAULT 'received' CHECK (status IN ('received')),
    total_cents             bigint NOT NULL CHECK (total_cents >= 0),
    created_by              uuid NOT NULL,
    created_at              timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    CONSTRAINT purchases_supplier_fkey
        FOREIGN KEY (tenant_id, supplier_id) REFERENCES suppliers (tenant_id, id),
    CONSTRAINT purchases_location_fkey
        FOREIGN KEY (tenant_id, location_id) REFERENCES locations (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);

CREATE UNIQUE INDEX purchases_supplier_invoice_key
    ON purchases (tenant_id, supplier_id, lower(supplier_invoice_number))
    WHERE supplier_invoice_number IS NOT NULL;

CREATE INDEX purchases_tenant_date_idx
    ON purchases (tenant_id, purchased_on DESC, created_at DESC, id DESC);

CREATE INDEX purchases_tenant_supplier_date_idx
    ON purchases (tenant_id, supplier_id, purchased_on DESC);

-- Purchase items ------------------------------------------------------------

CREATE TABLE purchase_items (
    tenant_id         uuid NOT NULL REFERENCES tenants (id),
    id                uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    purchase_id       uuid NOT NULL,
    line_number       integer NOT NULL CHECK (line_number > 0),
    product_id        uuid NOT NULL,
    presentation_id   uuid NOT NULL,
    movement_id       uuid NOT NULL,
    quantity          numeric(14, 3) NOT NULL CHECK (quantity > 0),
    conversion_factor numeric(14, 3) NOT NULL CHECK (conversion_factor > 0),
    base_quantity     numeric(14, 3) NOT NULL CHECK (base_quantity > 0),
    unit_cost_cents   bigint NOT NULL CHECK (unit_cost_cents >= 0),
    base_unit_cost    numeric(18, 6) NOT NULL CHECK (base_unit_cost >= 0),
    line_total_cents  bigint NOT NULL CHECK (line_total_cents >= 0),
    created_at        timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, purchase_id, line_number),
    UNIQUE (tenant_id, movement_id),
    FOREIGN KEY (tenant_id, purchase_id) REFERENCES purchases (tenant_id, id),
    FOREIGN KEY (tenant_id, product_id) REFERENCES products (tenant_id, id),
    CONSTRAINT purchase_items_presentation_fkey
        FOREIGN KEY (tenant_id, product_id, presentation_id)
        REFERENCES product_presentations (tenant_id, product_id, id),
    CONSTRAINT purchase_items_movement_fkey
        FOREIGN KEY (tenant_id, product_id, movement_id)
        REFERENCES inventory_movements (tenant_id, product_id, id),
    CONSTRAINT purchase_items_base_quantity_exact
        CHECK (base_quantity = quantity * conversion_factor),
    CONSTRAINT purchase_items_line_total_matches
        CHECK (line_total_cents = round(quantity * unit_cost_cents))
);

CREATE INDEX purchase_items_tenant_product_idx
    ON purchase_items (tenant_id, product_id, presentation_id);

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON purchases, purchase_items FROM kipu_app;

-- Row-level security ----------------------------------------------------------

ALTER TABLE suppliers ENABLE ROW LEVEL SECURITY;
ALTER TABLE suppliers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON suppliers
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE purchases ENABLE ROW LEVEL SECURITY;
ALTER TABLE purchases FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON purchases
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE purchase_items ENABLE ROW LEVEL SECURITY;
ALTER TABLE purchase_items FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON purchase_items
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- +goose Down

DROP TABLE purchase_items;
DROP TABLE purchases;
DROP TABLE suppliers;
ALTER TABLE inventory_movements
    DROP CONSTRAINT IF EXISTS inventory_movements_tenant_product_id_key;
ALTER TABLE product_presentations
    DROP CONSTRAINT IF EXISTS product_presentations_tenant_product_id_key;
