-- +goose Up

-- FORCE would hide every row from the backfills and the foreign key checks.
ALTER TABLE purchases NO FORCE ROW LEVEL SECURITY;
ALTER TABLE purchase_items NO FORCE ROW LEVEL SECURITY;
ALTER TABLE tenant_fiscal_profiles NO FORCE ROW LEVEL SECURITY;
ALTER TABLE inventory_movements NO FORCE ROW LEVEL SECURITY;
ALTER TABLE inventory_batches NO FORCE ROW LEVEL SECURITY;

-- Purchases -------------------------------------------------------------------

ALTER TABLE purchases
    ADD COLUMN fiscal_profile_id uuid,
    ADD COLUMN subtotal_cents bigint NOT NULL DEFAULT 0 CHECK (subtotal_cents >= 0),
    ADD COLUMN tax_total_cents bigint NOT NULL DEFAULT 0 CHECK (tax_total_cents >= 0);

-- Purchases posted before this migration had no tax breakdown. Their profile is
-- the one in force on purchased_on, chosen like GetFiscalProfileOn.
UPDATE purchases AS p
SET subtotal_cents = p.total_cents,
    fiscal_profile_id = (
        SELECT f.id FROM tenant_fiscal_profiles AS f
        WHERE f.tenant_id = p.tenant_id
        ORDER BY f.valid_from <= p.purchased_on DESC, abs(f.valid_from - p.purchased_on), f.revision DESC
        LIMIT 1
    );

ALTER TABLE purchases
    ALTER COLUMN fiscal_profile_id SET NOT NULL,
    ADD CONSTRAINT purchases_fiscal_profile_fkey
        FOREIGN KEY (tenant_id, fiscal_profile_id) REFERENCES tenant_fiscal_profiles (tenant_id, id),
    ADD CONSTRAINT purchases_total_matches CHECK (total_cents = subtotal_cents + tax_total_cents);

-- Purchase items --------------------------------------------------------------

-- The tax type and rate rules are those of pos.ValidateTax and
-- product_presentations; change them together.
ALTER TABLE purchase_items
    ADD COLUMN tax_type text NOT NULL DEFAULT 'excluido'
        CHECK (tax_type IN ('excluido', 'exento', 'iva_5', 'iva_19', 'inc')),
    ADD COLUMN tax_rate numeric(5, 2) NOT NULL DEFAULT 0,
    ADD COLUMN cost_includes_tax boolean NOT NULL DEFAULT false,
    ADD COLUMN tax_base_cents bigint NOT NULL DEFAULT 0 CHECK (tax_base_cents >= 0),
    ADD COLUMN tax_amount_cents bigint NOT NULL DEFAULT 0 CHECK (tax_amount_cents >= 0),
    ADD COLUMN tax_deductible boolean NOT NULL DEFAULT false,
    ADD COLUMN batch_id uuid;

UPDATE purchase_items AS pi
SET tax_base_cents = pi.line_total_cents,
    batch_id = m.batch_id
FROM inventory_movements AS m
WHERE m.tenant_id = pi.tenant_id AND m.id = pi.movement_id;

ALTER TABLE purchase_items
    DROP CONSTRAINT purchase_items_line_total_matches,
    ADD CONSTRAINT purchase_items_tax_rate_matches_type CHECK (
        CASE tax_type
            WHEN 'excluido' THEN tax_rate = 0
            WHEN 'exento' THEN tax_rate = 0
            WHEN 'iva_5' THEN tax_rate = 5
            WHEN 'iva_19' THEN tax_rate = 19
            WHEN 'inc' THEN tax_rate > 0 AND tax_rate <= 100
            ELSE false
        END
    ),
    ADD CONSTRAINT purchase_items_total_matches
        CHECK (line_total_cents = tax_base_cents + tax_amount_cents),
    -- unit_cost_cents is quoted with or without tax, so it prices one of the two.
    ADD CONSTRAINT purchase_items_gross_matches CHECK (
        CASE WHEN cost_includes_tax THEN line_total_cents ELSE tax_base_cents END
            = round(quantity * unit_cost_cents)
    ),
    ADD CONSTRAINT purchase_items_untaxed_has_no_tax CHECK (tax_rate > 0 OR tax_amount_cents = 0),
    ADD CONSTRAINT purchase_items_deductible_only_iva
        CHECK (NOT tax_deductible OR tax_type IN ('exento', 'iva_5', 'iva_19')),
    ADD CONSTRAINT purchase_items_batch_fkey
        FOREIGN KEY (tenant_id, product_id, batch_id)
        REFERENCES inventory_batches (tenant_id, product_id, id);

ALTER TABLE purchases FORCE ROW LEVEL SECURITY;
ALTER TABLE purchase_items FORCE ROW LEVEL SECURITY;
ALTER TABLE tenant_fiscal_profiles FORCE ROW LEVEL SECURITY;
ALTER TABLE inventory_movements FORCE ROW LEVEL SECURITY;
ALTER TABLE inventory_batches FORCE ROW LEVEL SECURITY;

-- +goose Down

-- FORCE would hide every row from this check.
ALTER TABLE purchase_items NO FORCE ROW LEVEL SECURITY;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM purchase_items WHERE tax_type <> 'excluido' OR cost_includes_tax) THEN
        RAISE EXCEPTION 'purchase_items has tax breakdowns; rolling back would lose them';
    END IF;
END;
$$;
-- +goose StatementEnd

ALTER TABLE purchase_items
    DROP CONSTRAINT purchase_items_batch_fkey,
    DROP CONSTRAINT purchase_items_deductible_only_iva,
    DROP CONSTRAINT purchase_items_untaxed_has_no_tax,
    DROP CONSTRAINT purchase_items_gross_matches,
    DROP CONSTRAINT purchase_items_total_matches,
    DROP CONSTRAINT purchase_items_tax_rate_matches_type,
    DROP COLUMN batch_id,
    DROP COLUMN tax_deductible,
    DROP COLUMN tax_amount_cents,
    DROP COLUMN tax_base_cents,
    DROP COLUMN cost_includes_tax,
    DROP COLUMN tax_rate,
    DROP COLUMN tax_type,
    ADD CONSTRAINT purchase_items_line_total_matches
        CHECK (line_total_cents = round(quantity * unit_cost_cents));
ALTER TABLE purchase_items FORCE ROW LEVEL SECURITY;

ALTER TABLE purchases
    DROP CONSTRAINT purchases_total_matches,
    DROP CONSTRAINT purchases_fiscal_profile_fkey,
    DROP COLUMN tax_total_cents,
    DROP COLUMN subtotal_cents,
    DROP COLUMN fiscal_profile_id;
