-- +goose Up

-- No sales exist yet. If any do, the NOT NULL columns below make this fail
-- instead of inventing a register, a number, or a cost for them.

-- Customers -------------------------------------------------------------------

-- Buyers a business chose to identify; most sales have none. Rows are mutable
-- because Ley 1581 grants correction and suppression. Suppressing clears the
-- identity and keeps the row, so sales still point at it.
CREATE TABLE customers (
    tenant_id              uuid NOT NULL REFERENCES tenants (id),
    id                     uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    document_type          text CHECK (document_type IN ('cc', 'ce', 'nit', 'ti', 'passport', 'pep', 'ppt')),
    -- Without separators, and without the check digit for a NIT.
    document_number        text CHECK (document_number ~ '^[A-Z0-9]{3,20}$'),
    name                   text CHECK (btrim(name) <> ''),
    email                  text CHECK (btrim(email) <> ''),
    phone                  text CHECK (btrim(phone) <> ''),
    address                text CHECK (btrim(address) <> ''),
    -- Why the business may hold this data.
    data_basis             text NOT NULL,
    data_purpose           text NOT NULL CHECK (btrim(data_purpose) <> ''),
    consent_at             timestamptz,
    consent_policy_version text CHECK (btrim(consent_policy_version) <> ''),
    consent_recorded_by    uuid,
    suppressed_at          timestamptz,
    created_by             uuid NOT NULL,
    created_at             timestamptz NOT NULL DEFAULT now(),
    updated_at             timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    -- Suppressed rows have NULL documents, which never collide.
    CONSTRAINT customers_document_key UNIQUE (tenant_id, document_type, document_number),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, consent_recorded_by) REFERENCES users (tenant_id, id),
    CONSTRAINT customers_basis_recorded CHECK (
        CASE data_basis
            WHEN 'consent' THEN num_nonnulls(consent_at, consent_policy_version, consent_recorded_by) = 3
            WHEN 'legal_obligation' THEN num_nonnulls(consent_at, consent_policy_version, consent_recorded_by) = 0
            ELSE false
        END
    ),
    CONSTRAINT customers_identified_or_suppressed CHECK (
        CASE WHEN suppressed_at IS NULL
            THEN num_nonnulls(document_type, document_number, name) = 3
            ELSE num_nonnulls(document_type, document_number, name, email, phone, address) = 0
        END
    )
);

CREATE INDEX customers_tenant_name_idx ON customers (tenant_id, name) WHERE suppressed_at IS NULL;

CREATE TRIGGER customers_set_updated_at
    BEFORE UPDATE ON customers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Suppression is final: writing an identity back would undo it.
-- +goose StatementBegin
CREATE FUNCTION reject_suppressed_customer_change() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF OLD.suppressed_at IS NOT NULL THEN
        RAISE EXCEPTION 'customer % is suppressed', OLD.id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'customers_suppressed_is_final';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER customers_suppressed_is_final
    BEFORE UPDATE ON customers
    FOR EACH ROW EXECUTE FUNCTION reject_suppressed_customer_change();

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON customers FROM kipu_app;
GRANT UPDATE (
    document_type, document_number, name, email, phone, address,
    data_basis, data_purpose, consent_at, consent_policy_version, consent_recorded_by, suppressed_at
) ON customers TO kipu_app;

-- Sale counters ---------------------------------------------------------------

-- Last sale_number of each business. Its row lock lasts until the sale commits,
-- so numbers never repeat, and a rollback leaves no gap. It is not a column of
-- tenants because LockTenant would then block sales. It is not the DIAN number.
CREATE TABLE sale_counters (
    tenant_id   uuid NOT NULL PRIMARY KEY REFERENCES tenants (id),
    last_number bigint NOT NULL CHECK (last_number > 0)
);

REVOKE UPDATE, DELETE ON sale_counters FROM kipu_app;
GRANT UPDATE (last_number) ON sale_counters TO kipu_app;

-- Sales -----------------------------------------------------------------------

ALTER TABLE cash_registers
    ADD CONSTRAINT cash_registers_tenant_location_id_key UNIQUE (tenant_id, location_id, id);

DROP TRIGGER sales_set_updated_at ON sales;

-- Fiscal state moves to its own table, so nothing in a sale changes and
-- kipu_app keeps no UPDATE privilege on it.
ALTER TABLE sales
    DROP CONSTRAINT sales_accepted_has_cude,
    DROP COLUMN fiscal_status,
    DROP COLUMN cude,
    DROP COLUMN qr_url,
    DROP COLUMN updated_at;

-- received_at is when the server stored the sale; occurred_at, when it was made.
ALTER TABLE sales RENAME COLUMN created_at TO received_at;

-- subtotal_cents and tax_total_cents are after every discount. discount_cents
-- is only the discount on the whole sale, already split among its lines in
-- sale_items.sale_discount_cents; each line's own discount is not in it.
ALTER TABLE sales
    ADD COLUMN request_hash   bytea NOT NULL CHECK (octet_length(request_hash) = 32),
    ADD COLUMN register_id    uuid NOT NULL,
    ADD COLUMN session_id     uuid NOT NULL,
    ADD COLUMN sale_number    bigint NOT NULL CHECK (sale_number > 0),
    -- Lines the sale was made with, so that no line, not even a free one, can
    -- be added after it commits.
    ADD COLUMN line_count     integer NOT NULL CHECK (line_count > 0),
    ADD COLUMN customer_id    uuid,
    ADD COLUMN discount_cents bigint NOT NULL CHECK (discount_cents >= 0),
    ADD COLUMN occurred_at    timestamptz NOT NULL,
    -- Supervisor that approved it, when approval was needed.
    ADD COLUMN authorized_by  uuid,
    ADD CONSTRAINT sales_sale_number_key UNIQUE (tenant_id, sale_number),
    -- Together: the session belongs to the register, and the register to the location.
    ADD CONSTRAINT sales_session_fkey
        FOREIGN KEY (tenant_id, register_id, session_id)
        REFERENCES cash_register_sessions (tenant_id, register_id, id),
    ADD CONSTRAINT sales_register_location_fkey
        FOREIGN KEY (tenant_id, location_id, register_id)
        REFERENCES cash_registers (tenant_id, location_id, id),
    ADD CONSTRAINT sales_customer_fkey
        FOREIGN KEY (tenant_id, customer_id) REFERENCES customers (tenant_id, id),
    ADD CONSTRAINT sales_authorized_by_fkey
        FOREIGN KEY (tenant_id, authorized_by) REFERENCES users (tenant_id, id);

CREATE INDEX sales_tenant_session_idx ON sales (tenant_id, session_id);
CREATE INDEX sales_tenant_occurred_idx ON sales (tenant_id, occurred_at DESC, id DESC);
CREATE INDEX sales_tenant_customer_idx ON sales (tenant_id, customer_id) WHERE customer_id IS NOT NULL;

-- A sale only enters an open session, and a closing waits for it, exactly as
-- for cash_movements. AFTER INSERT, because ON CONFLICT DO NOTHING fires BEFORE
-- triggers too: retrying a stored sale must work once its session is closed.
CREATE TRIGGER sales_require_open_session
    AFTER INSERT ON sales
    FOR EACH ROW EXECUTE FUNCTION require_open_cash_session();

-- A suppressed customer cannot buy, and a suppression waits for the sale.
-- +goose StatementBegin
CREATE FUNCTION require_active_customer() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
DECLARE
    customer_suppressed_at timestamptz;
BEGIN
    -- A customer that is not visible here is left to the foreign key.
    SELECT c.suppressed_at INTO customer_suppressed_at
    FROM public.customers AS c
    WHERE c.tenant_id = NEW.tenant_id AND c.id = NEW.customer_id
    FOR SHARE;

    IF customer_suppressed_at IS NOT NULL THEN
        RAISE EXCEPTION 'customer % is suppressed', NEW.customer_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'customers_suppressed_is_final';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER sales_require_active_customer
    AFTER INSERT ON sales
    FOR EACH ROW WHEN (NEW.customer_id IS NOT NULL)
    EXECUTE FUNCTION require_active_customer();

-- Sale items ------------------------------------------------------------------

ALTER TABLE sale_items RENAME COLUMN unit_price_cents TO list_price_cents;
ALTER TABLE sale_items RENAME CONSTRAINT sale_items_unit_price_cents_check TO sale_items_list_price_cents_check;

-- list_price_cents is the catalog price of one presentation. Both discounts are
-- amounts for the whole line, in the same terms as that price: with tax when
-- price_includes_tax. tax_base_cents, tax_amount_cents (all the line's taxes),
-- and line_total_cents are after discounts.
-- tax_type is the line's treatment, the only thing that tells exento from
-- excluido; the taxes charged are in sale_item_taxes.
ALTER TABLE sale_items
    DROP CONSTRAINT sale_items_tax_rate_matches_type,
    DROP CONSTRAINT sale_items_untaxed_has_no_tax,
    DROP COLUMN tax_rate,
    DROP COLUMN unit_cost,
    ADD COLUMN base_quantity       numeric(14, 3) NOT NULL CHECK (base_quantity > 0),
    ADD COLUMN discount_cents      bigint NOT NULL CHECK (discount_cents >= 0),
    -- This line's share of sales.discount_cents.
    ADD COLUMN sale_discount_cents bigint NOT NULL CHECK (sale_discount_cents >= 0),
    ADD COLUMN cogs_cents          bigint NOT NULL CHECK (cogs_cents >= 0),
    ADD CONSTRAINT sale_items_tenant_product_id_key UNIQUE (tenant_id, product_id, id),
    ADD CONSTRAINT sale_items_tax_type_check
        CHECK (tax_type IN ('excluido', 'exento', 'iva_5', 'iva_19', 'inc')),
    ADD CONSTRAINT sale_items_base_quantity_exact
        CHECK (base_quantity = quantity * conversion_factor),
    ADD CONSTRAINT sale_items_price_matches CHECK (
        CASE WHEN price_includes_tax THEN line_total_cents ELSE tax_base_cents END
        = round(quantity * list_price_cents) - discount_cents - sale_discount_cents
    );

-- Sale item taxes -------------------------------------------------------------

-- One row per tax charged on a line. An exento line has an IVA row at 0%; an
-- excluido line, or an IVA line of a no_responsable business, has none.
CREATE TABLE sale_item_taxes (
    tenant_id          uuid NOT NULL REFERENCES tenants (id),
    id                 uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    sale_item_id       uuid NOT NULL,
    tax_code           text NOT NULL,
    -- Percentage taxes: 19.000 is 19%.
    base_cents         bigint CHECK (base_cents >= 0),
    rate               numeric(14, 3) CHECK (rate BETWEEN 0 AND 100),
    -- Fixed taxes: amount for each base unit, such as one plastic bag.
    fixed_amount_cents bigint CHECK (fixed_amount_cents > 0),
    amount_cents       bigint NOT NULL CHECK (amount_cents >= 0),
    UNIQUE (tenant_id, id),
    CONSTRAINT sale_item_taxes_code_key UNIQUE (tenant_id, sale_item_id, tax_code),
    FOREIGN KEY (tenant_id, sale_item_id) REFERENCES sale_items (tenant_id, id),
    CONSTRAINT sale_item_taxes_kind_matches_code CHECK (
        CASE tax_code
            WHEN 'iva' THEN num_nonnulls(base_cents, rate) = 2 AND fixed_amount_cents IS NULL
            WHEN 'inc' THEN num_nonnulls(base_cents, rate) = 2 AND fixed_amount_cents IS NULL AND rate > 0
            WHEN 'inc_bolsas' THEN num_nonnulls(base_cents, rate) = 0 AND fixed_amount_cents IS NOT NULL
            ELSE false
        END
    ),
    -- Extracting tax from a price that includes it rounds the base, so the tax
    -- can be up to one cent away from base * rate.
    CONSTRAINT sale_item_taxes_amount_matches_rate
        CHECK (abs(amount_cents - base_cents * rate / 100) <= 1),
    CONSTRAINT sale_item_taxes_zero_rate_is_zero CHECK (rate > 0 OR amount_cents = 0)
);

REVOKE UPDATE, DELETE ON sale_item_taxes FROM kipu_app;

-- Sale item allocations -------------------------------------------------------

-- The stock each line took: one row per lot, or one row without a lot. Each row
-- has its own kardex movement, and returns use its lot and cost. product_id ties
-- the line, the lot, and the movement to the same product.
CREATE TABLE sale_item_allocations (
    tenant_id     uuid NOT NULL REFERENCES tenants (id),
    id            uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    sale_item_id  uuid NOT NULL,
    product_id    uuid NOT NULL,
    batch_id      uuid,
    movement_id   uuid NOT NULL,
    base_quantity numeric(14, 3) NOT NULL CHECK (base_quantity > 0),
    -- inventory_movements.unit_cost is in pesos: round(base_quantity * unit_cost * 100).
    cogs_cents    bigint NOT NULL CHECK (cogs_cents >= 0),
    UNIQUE (tenant_id, id),
    CONSTRAINT sale_item_allocations_batch_key
        UNIQUE NULLS NOT DISTINCT (tenant_id, sale_item_id, batch_id),
    CONSTRAINT sale_item_allocations_movement_key UNIQUE (tenant_id, movement_id),
    CONSTRAINT sale_item_allocations_item_fkey
        FOREIGN KEY (tenant_id, product_id, sale_item_id)
        REFERENCES sale_items (tenant_id, product_id, id),
    CONSTRAINT sale_item_allocations_batch_fkey
        FOREIGN KEY (tenant_id, product_id, batch_id)
        REFERENCES inventory_batches (tenant_id, product_id, id),
    CONSTRAINT sale_item_allocations_movement_fkey
        FOREIGN KEY (tenant_id, product_id, movement_id)
        REFERENCES inventory_movements (tenant_id, product_id, id)
);

-- Finds the sales of a recalled lot.
CREATE INDEX sale_item_allocations_tenant_batch_idx
    ON sale_item_allocations (tenant_id, batch_id) WHERE batch_id IS NOT NULL;

REVOKE UPDATE, DELETE ON sale_item_allocations FROM kipu_app;

-- Sale payments ---------------------------------------------------------------

-- amount_cents stays the amount applied to the sale, and is what a cash count
-- adds up. tendered_cents is the cash received, and change_cents what went back.
ALTER TABLE sale_payments
    DROP CONSTRAINT sale_payments_method_check,
    ADD COLUMN tendered_cents bigint,
    ADD COLUMN change_cents   bigint CHECK (change_cents >= 0),
    ADD CONSTRAINT sale_payments_method_check CHECK (method IN (
        'cash', 'nequi', 'daviplata', 'bre_b', 'bank_transfer', 'debit_card', 'credit_card',
        'store_credit', 'on_account'
    )),
    ADD CONSTRAINT sale_payments_cash_tendered CHECK (
        CASE WHEN method = 'cash'
            THEN num_nonnulls(tendered_cents, change_cents) = 2
                 AND tendered_cents = amount_cents + change_cents
            ELSE num_nonnulls(tendered_cents, change_cents) = 0
        END
    );

-- Whole-sale invariants -------------------------------------------------------

-- A sale cannot be fixed after it commits, so its parts are checked together at
-- commit. The triggers are on parents and children: a parent without children
-- is also wrong, and so is a child added to an old sale. A sale hidden by
-- row-level security (the tenant changed inside the transaction) is an error.
-- +goose StatementBegin
CREATE FUNCTION check_sale_item_complete() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
DECLARE
    item_id uuid;
    item    record;
    stock   record;
    tax     record;
BEGIN
    IF TG_TABLE_NAME = 'sale_items' THEN
        item_id := NEW.id;
    ELSE
        item_id := NEW.sale_item_id;
    END IF;

    SELECT i.sale_id, i.base_quantity, i.cogs_cents, i.tax_type, i.tax_base_cents,
           i.tax_amount_cents, s.location_id, p.tax_regime
    INTO item
    FROM public.sale_items AS i
    JOIN public.sales AS s ON s.tenant_id = i.tenant_id AND s.id = i.sale_id
    JOIN public.tenant_fiscal_profiles AS p ON p.tenant_id = s.tenant_id AND p.id = s.fiscal_profile_id
    WHERE i.tenant_id = NEW.tenant_id AND i.id = item_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'sale item % is not visible in the current tenant', item_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_items_visible_at_commit';
    END IF;

    SELECT COALESCE(sum(a.base_quantity), 0) AS base_quantity,
           COALESCE(sum(a.cogs_cents), 0) AS cogs_cents,
           COALESCE(bool_and(
               m.movement_type = 'sale_out'
               AND m.source_type = 'sale' AND m.source_id = item.sale_id
               AND m.location_id = item.location_id
               AND m.batch_id IS NOT DISTINCT FROM a.batch_id
               AND m.quantity_delta = -a.base_quantity
               AND a.cogs_cents = round(a.base_quantity * m.unit_cost * 100)
           ), true) AS movements_match
    INTO stock
    FROM public.sale_item_allocations AS a
    JOIN public.inventory_movements AS m ON m.tenant_id = a.tenant_id AND m.id = a.movement_id
    WHERE a.tenant_id = NEW.tenant_id AND a.sale_item_id = item_id;

    IF stock.base_quantity <> item.base_quantity OR stock.cogs_cents <> item.cogs_cents THEN
        RAISE EXCEPTION 'allocations of sale item % do not add up to its quantity and cost', item_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_items_allocations_match';
    END IF;
    IF NOT stock.movements_match THEN
        RAISE EXCEPTION 'an allocation of sale item % does not match its movement', item_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_item_allocations_movement_matches';
    END IF;

    SELECT COALESCE(sum(t.amount_cents), 0) AS amount_cents,
           max(t.rate) FILTER (WHERE t.tax_code = 'iva') AS iva_rate,
           count(*) FILTER (WHERE t.tax_code = 'inc') AS inc_rows,
           COALESCE(bool_and(t.base_cents = item.tax_base_cents)
               FILTER (WHERE t.base_cents IS NOT NULL), true) AS bases_match,
           COALESCE(bool_and(t.amount_cents = round(t.fixed_amount_cents * item.base_quantity))
               FILTER (WHERE t.fixed_amount_cents IS NOT NULL), true) AS fixed_match
    INTO tax
    FROM public.sale_item_taxes AS t
    WHERE t.tenant_id = NEW.tenant_id AND t.sale_item_id = item_id;

    IF tax.amount_cents <> item.tax_amount_cents OR NOT tax.fixed_match THEN
        RAISE EXCEPTION 'taxes of sale item % do not add up', item_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_items_taxes_match';
    END IF;
    IF NOT tax.bases_match THEN
        RAISE EXCEPTION 'a tax of sale item % is not on its tax base', item_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_items_tax_bases_match';
    END IF;
    IF tax.iva_rate IS DISTINCT FROM (CASE
            WHEN item.tax_regime = 'no_responsable' THEN NULL
            WHEN item.tax_type = 'exento' THEN 0
            WHEN item.tax_type = 'iva_5' THEN 5
            WHEN item.tax_type = 'iva_19' THEN 19
        END)
        OR (tax.inc_rows = 1) <> (item.tax_type = 'inc') THEN
        RAISE EXCEPTION 'taxes of sale item % do not match its tax type %', item_id, item.tax_type
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_items_taxes_match_type';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE FUNCTION check_sale_complete() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
DECLARE
    v_sale_id         uuid;
    sale              record;
    lines             record;
    paid              record;
    due               bigint;
    expected_rounding bigint;
BEGIN
    IF TG_TABLE_NAME = 'sales' THEN
        v_sale_id := NEW.id;
    ELSE
        v_sale_id := NEW.sale_id;
    END IF;

    SELECT s.subtotal_cents, s.tax_total_cents, s.total_cents, s.discount_cents,
           s.cash_rounding_cents, s.customer_id, s.line_count
    INTO sale
    FROM public.sales AS s
    WHERE s.tenant_id = NEW.tenant_id AND s.id = v_sale_id;
    IF NOT FOUND THEN
        RAISE EXCEPTION 'sale % is not visible in the current tenant', v_sale_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_visible_at_commit';
    END IF;

    SELECT count(*) AS n, sum(i.tax_base_cents) AS base_cents,
           sum(i.tax_amount_cents) AS tax_cents, sum(i.sale_discount_cents) AS discount_cents
    INTO lines
    FROM public.sale_items AS i
    WHERE i.tenant_id = NEW.tenant_id AND i.sale_id = v_sale_id;
    IF lines.n <> sale.line_count
        OR lines.base_cents <> sale.subtotal_cents
        OR lines.tax_cents <> sale.tax_total_cents
        OR lines.discount_cents <> sale.discount_cents THEN
        RAISE EXCEPTION 'items of sale % do not add up to its line count and totals', v_sale_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_items_match';
    END IF;

    SELECT COALESCE(sum(p.amount_cents) FILTER (WHERE p.method = 'cash'), 0) AS cash_cents,
           COALESCE(sum(p.amount_cents) FILTER (WHERE p.method <> 'cash'), 0) AS non_cash_cents,
           COALESCE(bool_or(p.method IN ('store_credit', 'on_account')), false) AS needs_customer
    INTO paid
    FROM public.sale_payments AS p
    WHERE p.tenant_id = NEW.tenant_id AND p.sale_id = v_sale_id;

    -- Only the part due in cash is rounded, to $50 COP and never down to zero:
    -- the same rule as pos.RoundCash50Delta. The divisions are of integers.
    due := sale.total_cents - paid.non_cash_cents;
    expected_rounding := CASE
        WHEN paid.cash_cents = 0 OR due <= 0 THEN 0
        WHEN due < 5000 THEN 5000 - due
        ELSE (due + 2500) / 5000 * 5000 - due
    END;
    IF due < 0
        OR sale.cash_rounding_cents <> expected_rounding
        OR paid.cash_cents + paid.non_cash_cents <> sale.total_cents + sale.cash_rounding_cents THEN
        RAISE EXCEPTION 'payments of sale % do not match its total and cash rounding', v_sale_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_payments_match';
    END IF;
    IF paid.needs_customer AND sale.customer_id IS NULL THEN
        RAISE EXCEPTION 'sale % on credit has no customer', v_sale_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sales_credit_needs_customer';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

-- The other direction of check_sale_item_complete: stock that left for a sale
-- belongs to one of its lines. Source type 'sale' is only for those movements;
-- a customer return needs its own source type.
-- +goose StatementBegin
CREATE FUNCTION check_sale_movement_allocated() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1 FROM public.sale_item_allocations AS a
        WHERE a.tenant_id = NEW.tenant_id AND a.movement_id = NEW.id
    ) THEN
        RAISE EXCEPTION 'movement % of sale % has no allocation', NEW.id, NEW.source_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'inventory_movements_sale_allocated';
    END IF;
    RETURN NULL;
END;
$$;
-- +goose StatementEnd

CREATE CONSTRAINT TRIGGER inventory_movements_sale_allocated
    AFTER INSERT ON inventory_movements DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW WHEN (NEW.source_type = 'sale')
    EXECUTE FUNCTION check_sale_movement_allocated();

CREATE CONSTRAINT TRIGGER sales_complete
    AFTER INSERT ON sales DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_sale_complete();
CREATE CONSTRAINT TRIGGER sale_items_sale_complete
    AFTER INSERT ON sale_items DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_sale_complete();
CREATE CONSTRAINT TRIGGER sale_payments_sale_complete
    AFTER INSERT ON sale_payments DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_sale_complete();

CREATE CONSTRAINT TRIGGER sale_items_complete
    AFTER INSERT ON sale_items DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_sale_item_complete();
CREATE CONSTRAINT TRIGGER sale_item_taxes_item_complete
    AFTER INSERT ON sale_item_taxes DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_sale_item_complete();
CREATE CONSTRAINT TRIGGER sale_item_allocations_item_complete
    AFTER INSERT ON sale_item_allocations DEFERRABLE INITIALLY DEFERRED
    FOR EACH ROW EXECUTE FUNCTION check_sale_item_complete();

-- Row-level security ----------------------------------------------------------

ALTER TABLE customers ENABLE ROW LEVEL SECURITY;
ALTER TABLE customers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON customers
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE sale_counters ENABLE ROW LEVEL SECURITY;
ALTER TABLE sale_counters FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sale_counters
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE sale_item_taxes ENABLE ROW LEVEL SECURITY;
ALTER TABLE sale_item_taxes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sale_item_taxes
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE sale_item_allocations ENABLE ROW LEVEL SECURITY;
ALTER TABLE sale_item_allocations FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sale_item_allocations
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- +goose Down

-- Lossy: discounts, taxes other than IVA and INC, lots, and customers are gone.
-- It fails if a sale was paid with store_credit or on_account, or if a line's
-- only tax is a fixed one, which the old columns cannot hold.
DROP TRIGGER sales_complete ON sales;
DROP TRIGGER sale_items_sale_complete ON sale_items;
DROP TRIGGER sale_payments_sale_complete ON sale_payments;
DROP TRIGGER sale_items_complete ON sale_items;
DROP TRIGGER inventory_movements_sale_allocated ON inventory_movements;
DROP FUNCTION check_sale_movement_allocated();

ALTER TABLE sale_payments
    DROP CONSTRAINT sale_payments_cash_tendered,
    DROP CONSTRAINT sale_payments_method_check,
    DROP COLUMN tendered_cents,
    DROP COLUMN change_cents,
    ADD CONSTRAINT sale_payments_method_check CHECK (method IN (
        'cash', 'nequi', 'daviplata', 'bre_b', 'bank_transfer', 'debit_card', 'credit_card'
    ));

ALTER TABLE sale_items
    ADD COLUMN tax_rate  numeric(5, 2) NOT NULL DEFAULT 0,
    ADD COLUMN unit_cost numeric(18, 6) NOT NULL DEFAULT 0 CHECK (unit_cost >= 0);

-- FORCE would hide every row from this UPDATE.
ALTER TABLE sale_items NO FORCE ROW LEVEL SECURITY;
ALTER TABLE sale_item_taxes NO FORCE ROW LEVEL SECURITY;
UPDATE sale_items AS i
SET unit_cost = i.cogs_cents / 100.0 / i.base_quantity,
    tax_rate  = COALESCE((
        SELECT t.rate FROM sale_item_taxes AS t
        WHERE t.tenant_id = i.tenant_id AND t.sale_item_id = i.id AND t.tax_code IN ('iva', 'inc')
    ), 0);
ALTER TABLE sale_items FORCE ROW LEVEL SECURITY;

DROP TABLE sale_item_allocations;
DROP TABLE sale_item_taxes;
DROP FUNCTION check_sale_item_complete();
DROP FUNCTION check_sale_complete();

ALTER TABLE sale_items
    ALTER COLUMN tax_rate DROP DEFAULT,
    ALTER COLUMN unit_cost DROP DEFAULT,
    DROP CONSTRAINT sale_items_price_matches,
    DROP CONSTRAINT sale_items_base_quantity_exact,
    DROP CONSTRAINT sale_items_tax_type_check,
    DROP CONSTRAINT sale_items_tenant_product_id_key,
    DROP COLUMN cogs_cents,
    DROP COLUMN sale_discount_cents,
    DROP COLUMN discount_cents,
    DROP COLUMN base_quantity,
    ADD CONSTRAINT sale_items_tax_rate_matches_type CHECK (
        CASE tax_type
            WHEN 'excluido' THEN tax_rate = 0
            WHEN 'exento' THEN tax_rate = 0
            WHEN 'iva_5' THEN tax_rate IN (0, 5)
            WHEN 'iva_19' THEN tax_rate IN (0, 19)
            WHEN 'inc' THEN tax_rate > 0 AND tax_rate <= 100
            ELSE false
        END
    ),
    ADD CONSTRAINT sale_items_untaxed_has_no_tax CHECK (tax_rate > 0 OR tax_amount_cents = 0);
ALTER TABLE sale_items RENAME CONSTRAINT sale_items_list_price_cents_check TO sale_items_unit_price_cents_check;
ALTER TABLE sale_items RENAME COLUMN list_price_cents TO unit_price_cents;

DROP TRIGGER sales_require_active_customer ON sales;
DROP FUNCTION require_active_customer();
DROP TRIGGER sales_require_open_session ON sales;
DROP INDEX sales_tenant_customer_idx;
DROP INDEX sales_tenant_occurred_idx;
DROP INDEX sales_tenant_session_idx;
ALTER TABLE sales
    DROP CONSTRAINT sales_authorized_by_fkey,
    DROP CONSTRAINT sales_customer_fkey,
    DROP CONSTRAINT sales_register_location_fkey,
    DROP CONSTRAINT sales_session_fkey,
    DROP CONSTRAINT sales_sale_number_key,
    DROP COLUMN authorized_by,
    DROP COLUMN occurred_at,
    DROP COLUMN discount_cents,
    DROP COLUMN customer_id,
    DROP COLUMN line_count,
    DROP COLUMN sale_number,
    DROP COLUMN session_id,
    DROP COLUMN register_id,
    DROP COLUMN request_hash;
ALTER TABLE sales RENAME COLUMN received_at TO created_at;
ALTER TABLE sales
    ADD COLUMN fiscal_status text NOT NULL DEFAULT 'not_required'
        CHECK (fiscal_status IN ('not_required', 'pending', 'accepted', 'rejected')),
    ADD COLUMN cude          text CHECK (btrim(cude) <> ''),
    ADD COLUMN qr_url        text CHECK (btrim(qr_url) <> ''),
    ADD COLUMN updated_at    timestamptz NOT NULL DEFAULT now(),
    ADD CONSTRAINT sales_accepted_has_cude CHECK (fiscal_status <> 'accepted' OR cude IS NOT NULL);
CREATE TRIGGER sales_set_updated_at
    BEFORE UPDATE ON sales
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();
GRANT UPDATE (fiscal_status, cude, qr_url) ON sales TO kipu_app;

ALTER TABLE cash_registers DROP CONSTRAINT cash_registers_tenant_location_id_key;
DROP TABLE sale_counters;
DROP TRIGGER customers_suppressed_is_final ON customers;
DROP FUNCTION reject_suppressed_customer_change();
DROP TABLE customers;
