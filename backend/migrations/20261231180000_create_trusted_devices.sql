-- +goose Up

-- Trusted devices -------------------------------------------------------------

-- A computer that an owner or admin authorized, so cashiers can log in on it
-- with their PIN alone. The browser holds a random token; only its SHA-256 is
-- stored. Devices are revoked, never deleted.
CREATE TABLE trusted_devices (
    tenant_id        uuid NOT NULL REFERENCES tenants (id),
    id               uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    name             text NOT NULL CHECK (name = btrim(name) AND char_length(name) BETWEEN 1 AND 60),
    -- Register this computer works as, when it has a fixed one.
    cash_register_id uuid,
    token_hash       bytea NOT NULL CHECK (octet_length(token_hash) = 32),
    created_by       uuid NOT NULL,
    created_at       timestamptz NOT NULL DEFAULT now(),
    last_used_at     timestamptz,
    expires_at       timestamptz NOT NULL,
    revoked_at       timestamptz,
    revoked_by       uuid,
    UNIQUE (tenant_id, id),
    CONSTRAINT trusted_devices_token_hash_key UNIQUE (token_hash),
    CONSTRAINT trusted_devices_revocation_complete CHECK ((revoked_at IS NULL) = (revoked_by IS NULL)),
    CONSTRAINT trusted_devices_expires_after_created CHECK (expires_at > created_at),
    FOREIGN KEY (tenant_id, cash_register_id) REFERENCES cash_registers (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, revoked_by) REFERENCES users (tenant_id, id)
);

-- A revoked device frees its name.
CREATE UNIQUE INDEX trusted_devices_active_name_key
    ON trusted_devices (tenant_id, lower(name))
    WHERE revoked_at IS NULL;

CREATE INDEX trusted_devices_tenant_created_idx ON trusted_devices (tenant_id, created_at DESC);

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON trusted_devices FROM kipu_app;
GRANT UPDATE (last_used_at, expires_at, revoked_at, revoked_by) ON trusted_devices TO kipu_app;

-- A revoked device never changes and is never trusted again.
-- +goose StatementBegin
CREATE FUNCTION reject_revoked_device_change() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF OLD.revoked_at IS NOT NULL THEN
        RAISE EXCEPTION 'trusted device % is revoked', OLD.id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'trusted_devices_revoked_is_final';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER trusted_devices_revoked_is_final
    BEFORE UPDATE ON trusted_devices
    FOR EACH ROW EXECUTE FUNCTION reject_revoked_device_change();

-- Row-level security ----------------------------------------------------------

ALTER TABLE trusted_devices ENABLE ROW LEVEL SECURITY;
ALTER TABLE trusted_devices FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON trusted_devices
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- Lets trusted_device_lookup, which runs as the owner, find a device before the
-- tenant is known. It applies to the role that migrates (kipu_migrator) only:
-- kipu_app stays under tenant_isolation.
CREATE POLICY device_lookup ON trusted_devices
    FOR SELECT TO CURRENT_USER
    USING (true);

-- Pre-auth lookup -------------------------------------------------------------

-- Resolves exactly one token hash to its tenant and device. Runs with the
-- owner's rights, so callers can look up a token they hold but never list
-- devices. It returns revoked and expired devices too; callers check that
-- inside the tenant's transaction.
-- +goose StatementBegin
CREATE FUNCTION trusted_device_lookup(p_token_hash bytea)
    RETURNS TABLE (tenant_id uuid, device_id uuid)
    LANGUAGE sql
    STABLE
    SECURITY DEFINER
    SET search_path = pg_catalog, public
AS $$
    SELECT d.tenant_id, d.id
    FROM public.trusted_devices AS d
    WHERE d.token_hash = p_token_hash;
$$;
-- +goose StatementEnd

REVOKE ALL ON FUNCTION trusted_device_lookup(bytea) FROM PUBLIC;
GRANT EXECUTE ON FUNCTION trusted_device_lookup(bytea) TO kipu_app;

-- +goose Down

DROP FUNCTION trusted_device_lookup(bytea);
DROP TABLE trusted_devices;
DROP FUNCTION reject_revoked_device_change();
