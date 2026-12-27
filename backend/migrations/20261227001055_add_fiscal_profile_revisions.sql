-- +goose Up

-- A correction is a new revision of a profile on its same start date; a real
-- change is a profile with another start date. The highest revision of a date
-- is the one in force, and the table stays append-only.
ALTER TABLE tenant_fiscal_profiles
    ADD COLUMN revision integer NOT NULL DEFAULT 1 CHECK (revision > 0),
    -- Why the document or person type was corrected.
    ADD COLUMN correction_reason text CHECK (btrim(correction_reason) <> ''),
    ADD CONSTRAINT tenant_fiscal_profiles_reason_needs_revision
        CHECK (correction_reason IS NULL OR revision > 1),
    DROP CONSTRAINT tenant_fiscal_profiles_valid_from_key,
    ADD CONSTRAINT tenant_fiscal_profiles_revision_key UNIQUE (tenant_id, valid_from, revision);

-- +goose Down

-- Lossy: only the revision in force of each date survives. FORCE hides every
-- row from the table owner, so it is lifted to delete the others.
ALTER TABLE tenant_fiscal_profiles NO FORCE ROW LEVEL SECURITY;

DELETE FROM tenant_fiscal_profiles AS p
USING tenant_fiscal_profiles AS newer
WHERE newer.tenant_id = p.tenant_id AND newer.valid_from = p.valid_from AND newer.revision > p.revision;

ALTER TABLE tenant_fiscal_profiles
    DROP CONSTRAINT tenant_fiscal_profiles_revision_key,
    DROP COLUMN correction_reason,
    DROP COLUMN revision,
    ADD CONSTRAINT tenant_fiscal_profiles_valid_from_key UNIQUE (tenant_id, valid_from);

ALTER TABLE tenant_fiscal_profiles FORCE ROW LEVEL SECURITY;
