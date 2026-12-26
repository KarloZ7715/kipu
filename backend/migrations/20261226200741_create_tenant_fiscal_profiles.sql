-- +goose Up

-- Tenant fiscal profiles ------------------------------------------------------

-- A tenant's fiscal situation from valid_from (a date in America/Bogota) until
-- the next profile starts. Profiles are never edited: a change of regime or
-- invoicing obligation is a new row, so past operations keep theirs.
CREATE TABLE tenant_fiscal_profiles (
    tenant_id            uuid NOT NULL REFERENCES tenants (id),
    id                   uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    valid_from           date NOT NULL,
    -- NULL until the owner confirms it.
    person_type          text CHECK (person_type IN ('natural', 'legal')),
    document_type        text NOT NULL CHECK (document_type IN ('nit', 'cc', 'ce', 'passport', 'pep', 'ppt')),
    document_number      text NOT NULL CHECK (btrim(document_number) <> ''),
    -- Check digit (DV); only a NIT has one.
    verification_digit   smallint CHECK (verification_digit BETWEEN 0 AND 9),
    legal_name           text NOT NULL CHECK (btrim(legal_name) <> ''),
    tax_regime           text NOT NULL CHECK (tax_regime IN ('responsable_iva', 'no_responsable')),
    -- Régimen simple de tributación.
    is_simple_regime     boolean NOT NULL DEFAULT false,
    -- Responsibility codes as printed on the RUT.
    rut_responsibilities text[] NOT NULL DEFAULT '{}'
        CHECK (array_position(rut_responsibilities, NULL) IS NULL AND '' <> ALL (rut_responsibilities)),
    invoicing_obligation text NOT NULL DEFAULT 'unknown'
        CHECK (invoicing_obligation IN ('unknown', 'not_obligated', 'voluntary', 'obligated')),
    issuance_mode        text NOT NULL DEFAULT 'internal'
        CHECK (issuance_mode IN ('internal', 'external', 'dian')),
    -- NULL for the profile created with the tenant, before it has users.
    created_by           uuid,
    created_at           timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    CONSTRAINT tenant_fiscal_profiles_valid_from_key UNIQUE (tenant_id, valid_from),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id),
    CONSTRAINT tenant_fiscal_profiles_dv_needs_nit
        CHECK (verification_digit IS NULL OR document_type = 'nit'),
    CONSTRAINT tenant_fiscal_profiles_dian_needs_obligation
        CHECK (issuance_mode <> 'dian' OR invoicing_obligation <> 'unknown')
);

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON tenant_fiscal_profiles FROM kipu_app;

-- Move the fiscal columns of tenants to each tenant's first profile. FORCE
-- applies the policies to the table owner too, so without lifting it this
-- migration would read no tenants and silently lose their data. Everything
-- runs in one transaction, and kipu_app stays isolated throughout.
ALTER TABLE tenants NO FORCE ROW LEVEL SECURITY;

INSERT INTO tenant_fiscal_profiles (
    tenant_id, valid_from, document_type, document_number, verification_digit, legal_name, tax_regime
)
SELECT t.id,
       (t.created_at AT TIME ZONE 'America/Bogota')::date,
       'nit',
       -- '900.123.456-7' becomes 900123456 with check digit 7. Any other
       -- shape is kept as it is.
       CASE WHEN n.clean ~ '^[0-9]+-[0-9]$' THEN split_part(n.clean, '-', 1) ELSE n.clean END,
       CASE WHEN n.clean ~ '^[0-9]+-[0-9]$' THEN split_part(n.clean, '-', 2)::smallint END,
       t.legal_name,
       t.tax_regime
FROM tenants AS t
CROSS JOIN LATERAL (
    SELECT COALESCE(NULLIF(regexp_replace(t.nit, '[.[:space:]]', '', 'g'), ''), t.nit) AS clean
) AS n;

ALTER TABLE tenants
    DROP COLUMN nit,
    DROP COLUMN legal_name,
    DROP COLUMN tax_regime;

ALTER TABLE tenants FORCE ROW LEVEL SECURITY;

-- Row-level security ----------------------------------------------------------

ALTER TABLE tenant_fiscal_profiles ENABLE ROW LEVEL SECURITY;
ALTER TABLE tenant_fiscal_profiles FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON tenant_fiscal_profiles
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- +goose Down

-- Lossy: tenants keeps only the profile in force today. A tenant without a
-- profile gets placeholders so the NOT NULL columns can come back.
ALTER TABLE tenants NO FORCE ROW LEVEL SECURITY;
ALTER TABLE tenant_fiscal_profiles NO FORCE ROW LEVEL SECURITY;

ALTER TABLE tenants
    ADD COLUMN nit text NOT NULL DEFAULT 'unknown' CHECK (btrim(nit) <> ''),
    ADD COLUMN legal_name text NOT NULL DEFAULT 'unknown' CHECK (btrim(legal_name) <> ''),
    ADD COLUMN tax_regime text NOT NULL DEFAULT 'no_responsable'
        CHECK (tax_regime IN ('responsable_iva', 'no_responsable'));

UPDATE tenants AS t
SET nit        = p.document_number || COALESCE('-' || p.verification_digit, ''),
    legal_name = p.legal_name,
    tax_regime = p.tax_regime
FROM (
    SELECT DISTINCT ON (tenant_id) *
    FROM tenant_fiscal_profiles
    ORDER BY tenant_id,
             valid_from <= (now() AT TIME ZONE 'America/Bogota')::date DESC,
             abs(valid_from - (now() AT TIME ZONE 'America/Bogota')::date)
) AS p
WHERE p.tenant_id = t.id;

ALTER TABLE tenants
    ALTER COLUMN nit DROP DEFAULT,
    ALTER COLUMN legal_name DROP DEFAULT,
    ALTER COLUMN tax_regime DROP DEFAULT;

ALTER TABLE tenants FORCE ROW LEVEL SECURITY;
DROP TABLE tenant_fiscal_profiles;
