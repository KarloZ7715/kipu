-- +goose Up

-- Privacy contact -------------------------------------------------------------

-- Where customers of the business send requests about their data. The privacy
-- notice prints it, so no customer is recorded before it is set.
ALTER TABLE tenants
    ADD COLUMN privacy_contact text CHECK (
        privacy_contact IS NULL
        OR (privacy_contact = btrim(privacy_contact) AND char_length(privacy_contact) BETWEEN 1 AND 200)
    );

-- Customers -------------------------------------------------------------------

-- phone and address stay for a later feature: nothing writes them yet.
ALTER TABLE customers NO FORCE ROW LEVEL SECURITY;

-- No 'ti': it identifies a minor (Ley 1581, art. 7). A legal obligation only
-- covers invoicing; every other purpose needs consent.
ALTER TABLE customers
    DROP CONSTRAINT customers_document_type_check,
    ADD CONSTRAINT customers_document_type_check
        CHECK (document_type IN ('cc', 'ce', 'nit', 'passport', 'pep', 'ppt')),
    DROP CONSTRAINT customers_data_purpose_check,
    ADD CONSTRAINT customers_data_purpose_check
        CHECK (data_purpose IN ('invoicing', 'credit', 'requested')),
    DROP CONSTRAINT customers_basis_recorded,
    ADD CONSTRAINT customers_basis_recorded CHECK (
        CASE data_basis
            WHEN 'consent' THEN num_nonnulls(consent_at, consent_policy_version, consent_recorded_by) = 3
            WHEN 'legal_obligation' THEN data_purpose = 'invoicing'
                AND num_nonnulls(consent_at, consent_policy_version, consent_recorded_by) = 0
            ELSE false
        END
    );

ALTER TABLE customers FORCE ROW LEVEL SECURITY;

-- Sale buyers -----------------------------------------------------------------

-- The buyer as identified on one sale, copied from the customer so that a later
-- correction does not rewrite receipts. It lives outside sales, which is
-- append-only, so that suppressing the customer can erase it.
CREATE TABLE sale_buyers (
    tenant_id       uuid NOT NULL REFERENCES tenants (id),
    sale_id         uuid NOT NULL,
    document_type   text NOT NULL CHECK (document_type IN ('cc', 'ce', 'nit', 'passport', 'pep', 'ppt')),
    document_number text NOT NULL CHECK (document_number ~ '^[A-Z0-9]{3,20}$'),
    name            text NOT NULL CHECK (btrim(name) <> ''),
    email           text CHECK (btrim(email) <> ''),
    PRIMARY KEY (tenant_id, sale_id),
    FOREIGN KEY (tenant_id, sale_id) REFERENCES sales (tenant_id, id)
);

-- Default privileges grant kipu_app UPDATE on every new table.
REVOKE UPDATE ON sale_buyers FROM kipu_app;

-- A buyer is written with its sale, for an active customer. received_at is the
-- default now() of the transaction that stored the sale.
-- +goose StatementBegin
CREATE FUNCTION check_sale_buyer_insert() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
DECLARE
    sale                   record;
    customer_suppressed_at timestamptz;
BEGIN
    SELECT s.customer_id, s.received_at INTO sale
    FROM public.sales AS s
    WHERE s.tenant_id = NEW.tenant_id AND s.id = NEW.sale_id;
    -- A sale that is not visible here is left to row-level security and the
    -- foreign key.
    IF NOT FOUND THEN
        RETURN NEW;
    END IF;
    IF sale.customer_id IS NULL THEN
        RAISE EXCEPTION 'sale % has no customer', NEW.sale_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_buyers_need_customer';
    END IF;
    IF sale.received_at <> now() THEN
        RAISE EXCEPTION 'the buyer of sale % can only be written with it', NEW.sale_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_buyers_written_with_sale';
    END IF;

    SELECT c.suppressed_at INTO customer_suppressed_at
    FROM public.customers AS c
    WHERE c.tenant_id = NEW.tenant_id AND c.id = sale.customer_id
    FOR SHARE;
    IF customer_suppressed_at IS NOT NULL THEN
        RAISE EXCEPTION 'customer % is suppressed', sale.customer_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'customers_suppressed_is_final';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER sale_buyers_require_new_sale
    BEFORE INSERT ON sale_buyers
    FOR EACH ROW EXECUTE FUNCTION check_sale_buyer_insert();

-- Only suppressing the customer erases what a receipt printed.
-- +goose StatementBegin
CREATE FUNCTION check_sale_buyer_delete() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF NOT EXISTS (
        SELECT 1
        FROM public.sales AS s
        JOIN public.customers AS c ON c.tenant_id = s.tenant_id AND c.id = s.customer_id
        WHERE s.tenant_id = OLD.tenant_id AND s.id = OLD.sale_id AND c.suppressed_at IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'the buyer of sale % belongs to a customer who is not suppressed', OLD.sale_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'sale_buyers_deleted_by_suppression';
    END IF;
    RETURN OLD;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER sale_buyers_require_suppression
    BEFORE DELETE ON sale_buyers
    FOR EACH ROW EXECUTE FUNCTION check_sale_buyer_delete();

-- The buyer columns of sales were filled without a recorded authorization and
-- cannot be erased. FORCE would hide every row from this check.
ALTER TABLE sales NO FORCE ROW LEVEL SECURITY;

-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM sales
        WHERE num_nonnulls(buyer_id_type, buyer_id_number, buyer_name, buyer_email) > 0
    ) THEN
        RAISE EXCEPTION 'sales hold buyer data without a recorded authorization';
    END IF;
END;
$$;
-- +goose StatementEnd

ALTER TABLE sales
    DROP CONSTRAINT sales_buyer_complete,
    DROP COLUMN buyer_id_type,
    DROP COLUMN buyer_id_number,
    DROP COLUMN buyer_name,
    DROP COLUMN buyer_email;

ALTER TABLE sales FORCE ROW LEVEL SECURITY;

-- Customer data events --------------------------------------------------------

-- What was done with the data of each customer, as Ley 1581 asks to prove. It
-- outlives a suppression, so it holds no personal data: changed_fields has
-- field names, never values.
CREATE TABLE customer_data_events (
    tenant_id      uuid NOT NULL REFERENCES tenants (id),
    id             uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    customer_id    uuid NOT NULL,
    kind           text NOT NULL CHECK (kind IN ('authorized', 'legal_basis', 'corrected', 'exported', 'suppressed')),
    data_basis     text CHECK (data_basis IN ('consent', 'legal_obligation')),
    data_purpose   text CHECK (data_purpose IN ('invoicing', 'credit', 'requested')),
    policy_version text CHECK (btrim(policy_version) <> ''),
    changed_fields text[],
    -- Why the data was suppressed.
    reason         text CHECK (reason IS NULL OR reason IN ('requested', 'revoked')),
    created_by     uuid NOT NULL,
    created_at     timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, customer_id) REFERENCES customers (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id),
    CONSTRAINT customer_data_events_fields_match_kind CHECK (
        CASE kind
            WHEN 'authorized' THEN data_basis IS NOT DISTINCT FROM 'consent'
                AND num_nonnulls(data_purpose, policy_version) = 2
                AND num_nonnulls(changed_fields, reason) = 0
            WHEN 'legal_basis' THEN data_basis IS NOT DISTINCT FROM 'legal_obligation'
                AND data_purpose IS NOT DISTINCT FROM 'invoicing'
                AND num_nonnulls(policy_version, changed_fields, reason) = 0
            WHEN 'corrected' THEN changed_fields IS NOT NULL
                AND cardinality(changed_fields) > 0
                AND changed_fields <@ ARRAY['document_type', 'document_number', 'name', 'email']
                AND num_nonnulls(data_basis, data_purpose, policy_version, reason) = 0
            WHEN 'exported' THEN
                num_nonnulls(data_basis, data_purpose, policy_version, changed_fields, reason) = 0
            WHEN 'suppressed' THEN reason IS NOT NULL
                AND num_nonnulls(data_basis, data_purpose, policy_version, changed_fields) = 0
            ELSE false
        END
    )
);

CREATE INDEX customer_data_events_tenant_customer_idx
    ON customer_data_events (tenant_id, customer_id, created_at DESC, id DESC);

REVOKE UPDATE, DELETE ON customer_data_events FROM kipu_app;

-- User policy acceptances -----------------------------------------------------

-- Which versions of the privacy policy each user accepted, and when.
CREATE TABLE user_policy_acceptances (
    tenant_id      uuid NOT NULL REFERENCES tenants (id),
    user_id        uuid NOT NULL,
    policy_version text NOT NULL CHECK (btrim(policy_version) <> ''),
    accepted_at    timestamptz NOT NULL DEFAULT now(),
    PRIMARY KEY (tenant_id, user_id, policy_version),
    FOREIGN KEY (tenant_id, user_id) REFERENCES users (tenant_id, id)
);

REVOKE UPDATE, DELETE ON user_policy_acceptances FROM kipu_app;

-- Row-level security ----------------------------------------------------------

ALTER TABLE sale_buyers ENABLE ROW LEVEL SECURITY;
ALTER TABLE sale_buyers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON sale_buyers
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE customer_data_events ENABLE ROW LEVEL SECURITY;
ALTER TABLE customer_data_events FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON customer_data_events
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE user_policy_acceptances ENABLE ROW LEVEL SECURITY;
ALTER TABLE user_policy_acceptances FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON user_policy_acceptances
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- +goose Down

-- FORCE would hide every row from this check.
ALTER TABLE customer_data_events NO FORCE ROW LEVEL SECURITY;
ALTER TABLE user_policy_acceptances NO FORCE ROW LEVEL SECURITY;
-- +goose StatementBegin
DO $$
BEGIN
    IF EXISTS (SELECT 1 FROM customer_data_events) OR EXISTS (SELECT 1 FROM user_policy_acceptances) THEN
        RAISE EXCEPTION 'rolling back would lose the record of data authorizations and policy acceptances';
    END IF;
END;
$$;
-- +goose StatementEnd

DROP TABLE user_policy_acceptances;
DROP TABLE customer_data_events;

-- The buyers go back to their sales.
ALTER TABLE sales NO FORCE ROW LEVEL SECURITY;
ALTER TABLE sale_buyers NO FORCE ROW LEVEL SECURITY;

ALTER TABLE sales
    ADD COLUMN buyer_id_type   text CHECK (buyer_id_type IN ('cc', 'ce', 'nit', 'ti', 'passport', 'pep', 'ppt')),
    ADD COLUMN buyer_id_number text CHECK (btrim(buyer_id_number) <> ''),
    ADD COLUMN buyer_name      text CHECK (btrim(buyer_name) <> ''),
    ADD COLUMN buyer_email     text CHECK (btrim(buyer_email) <> '');

UPDATE sales AS s
SET buyer_id_type = b.document_type, buyer_id_number = b.document_number,
    buyer_name = b.name, buyer_email = b.email
FROM sale_buyers AS b
WHERE b.tenant_id = s.tenant_id AND b.sale_id = s.id;

ALTER TABLE sales
    ADD CONSTRAINT sales_buyer_complete CHECK (
        num_nonnulls(buyer_id_type, buyer_id_number, buyer_name) = 3
        OR num_nonnulls(buyer_id_type, buyer_id_number, buyer_name, buyer_email) = 0
    );

ALTER TABLE sales FORCE ROW LEVEL SECURITY;

DROP TABLE sale_buyers;
DROP FUNCTION check_sale_buyer_insert();
DROP FUNCTION check_sale_buyer_delete();

ALTER TABLE customers NO FORCE ROW LEVEL SECURITY;

ALTER TABLE customers
    DROP CONSTRAINT customers_document_type_check,
    ADD CONSTRAINT customers_document_type_check
        CHECK (document_type IN ('cc', 'ce', 'nit', 'ti', 'passport', 'pep', 'ppt')),
    DROP CONSTRAINT customers_data_purpose_check,
    ADD CONSTRAINT customers_data_purpose_check CHECK (btrim(data_purpose) <> ''),
    DROP CONSTRAINT customers_basis_recorded,
    ADD CONSTRAINT customers_basis_recorded CHECK (
        CASE data_basis
            WHEN 'consent' THEN num_nonnulls(consent_at, consent_policy_version, consent_recorded_by) = 3
            WHEN 'legal_obligation' THEN num_nonnulls(consent_at, consent_policy_version, consent_recorded_by) = 0
            ELSE false
        END
    );

ALTER TABLE customers FORCE ROW LEVEL SECURITY;

ALTER TABLE tenants
    DROP COLUMN privacy_contact;
