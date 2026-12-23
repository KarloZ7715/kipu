-- +goose Up

-- Categories ----------------------------------------------------------------

CREATE TABLE categories (
    tenant_id  uuid NOT NULL REFERENCES tenants (id),
    id         uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    name       text NOT NULL CHECK (btrim(name) <> ''),
    created_at timestamptz NOT NULL DEFAULT now(),
    updated_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, name)
);

CREATE TRIGGER categories_set_updated_at
    BEFORE UPDATE ON categories
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Products ------------------------------------------------------------------

-- Stock is always counted in base_unit; presentations convert to it.
CREATE TABLE products (
    tenant_id            uuid NOT NULL REFERENCES tenants (id),
    id                   uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    category_id          uuid,
    name                 text NOT NULL CHECK (btrim(name) <> ''),
    base_unit            text NOT NULL CHECK (base_unit IN ('unit', 'kg', 'g', 'l', 'ml', 'm')),
    min_stock            numeric(14, 3) NOT NULL DEFAULT 0 CHECK (min_stock >= 0),
    -- NULL follows tenants.allow_negative_stock.
    allow_negative_stock boolean,
    -- Products are deactivated, not deleted, once sales or movements use them.
    is_active            boolean NOT NULL DEFAULT true,
    created_at           timestamptz NOT NULL DEFAULT now(),
    updated_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    -- Deleting a category uncategorizes its products; tenant_id stays set.
    FOREIGN KEY (tenant_id, category_id) REFERENCES categories (tenant_id, id)
        ON DELETE SET NULL (category_id)
);

CREATE INDEX products_tenant_name_idx ON products (tenant_id, name);
CREATE INDEX products_tenant_category_idx ON products (tenant_id, category_id);

CREATE TRIGGER products_set_updated_at
    BEFORE UPDATE ON products
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Product presentations -----------------------------------------------------

-- A sellable form of a product (box x100, blister x10, tablet x1, kg).
-- conversion_factor is how many base units one presentation holds.
-- tax_type and tax_rate follow the same rules as internal/pos validateTax.
CREATE TABLE product_presentations (
    tenant_id          uuid NOT NULL REFERENCES tenants (id),
    id                 uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    product_id         uuid NOT NULL,
    name               text NOT NULL CHECK (btrim(name) <> ''),
    conversion_factor  numeric(14, 3) NOT NULL CHECK (conversion_factor > 0),
    barcode            text CHECK (barcode IS NULL OR (barcode = btrim(barcode) AND barcode <> '')),
    sale_price_cents   bigint NOT NULL CHECK (sale_price_cents >= 0),
    price_includes_tax boolean NOT NULL DEFAULT true,
    tax_type           text NOT NULL CHECK (tax_type IN ('excluido', 'exento', 'iva_5', 'iva_19', 'inc')),
    tax_rate           numeric(5, 2) NOT NULL,
    is_active          boolean NOT NULL DEFAULT true,
    created_at         timestamptz NOT NULL DEFAULT now(),
    updated_at         timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    UNIQUE (tenant_id, product_id, name),
    FOREIGN KEY (tenant_id, product_id) REFERENCES products (tenant_id, id) ON DELETE CASCADE,
    CONSTRAINT product_presentations_tax_rate_matches_type CHECK (
        CASE tax_type
            WHEN 'excluido' THEN tax_rate = 0
            WHEN 'exento' THEN tax_rate = 0
            WHEN 'iva_5' THEN tax_rate = 5
            WHEN 'iva_19' THEN tax_rate = 19
            WHEN 'inc' THEN tax_rate > 0 AND tax_rate <= 100
            ELSE false
        END
    )
);

-- One barcode resolves to exactly one presentation within a tenant; other
-- tenants may reuse it.
CREATE UNIQUE INDEX product_presentations_tenant_barcode_key
    ON product_presentations (tenant_id, barcode)
    WHERE barcode IS NOT NULL;

CREATE TRIGGER product_presentations_set_updated_at
    BEFORE UPDATE ON product_presentations
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Row-level security ----------------------------------------------------------

ALTER TABLE categories ENABLE ROW LEVEL SECURITY;
ALTER TABLE categories FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON categories
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE products ENABLE ROW LEVEL SECURITY;
ALTER TABLE products FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON products
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE product_presentations ENABLE ROW LEVEL SECURITY;
ALTER TABLE product_presentations FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON product_presentations
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- +goose Down

DROP TABLE product_presentations;
DROP TABLE products;
DROP TABLE categories;
