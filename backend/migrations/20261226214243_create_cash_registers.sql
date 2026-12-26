-- +goose Up

-- Cash registers --------------------------------------------------------------

-- A physical checkout. Registers are deactivated, never deleted, and never
-- move to another location, because sessions and sales point at them.
CREATE TABLE cash_registers (
    tenant_id   uuid NOT NULL REFERENCES tenants (id),
    id          uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    location_id uuid NOT NULL,
    -- Short code shown to staff and on receipts, such as CAJA-1.
    code        text NOT NULL CHECK (code ~ '^[A-Z0-9-]{1,10}$'),
    name        text NOT NULL CHECK (btrim(name) <> ''),
    is_active   boolean NOT NULL DEFAULT true,
    created_at  timestamptz NOT NULL DEFAULT now(),
    updated_at  timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    CONSTRAINT cash_registers_code_key UNIQUE (tenant_id, code),
    FOREIGN KEY (tenant_id, location_id) REFERENCES locations (tenant_id, id)
);

CREATE INDEX cash_registers_tenant_location_idx ON cash_registers (tenant_id, location_id);

CREATE TRIGGER cash_registers_set_updated_at
    BEFORE UPDATE ON cash_registers
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON cash_registers FROM kipu_app;
GRANT UPDATE (code, name, is_active) ON cash_registers TO kipu_app;

-- Cash register sessions ------------------------------------------------------

-- A shift of one register, from its opening cash to its count. It belongs to
-- the register, not to a cashier: switching cashiers by PIN keeps it open.
-- expected_cash_cents is set at closing and must never be sent to a cashier.
CREATE TABLE cash_register_sessions (
    tenant_id           uuid NOT NULL REFERENCES tenants (id),
    id                  uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    register_id         uuid NOT NULL,
    opening_cash_cents  bigint NOT NULL CHECK (opening_cash_cents >= 0),
    opened_by           uuid NOT NULL,
    opened_at           timestamptz NOT NULL DEFAULT now(),
    expected_cash_cents bigint,
    counted_cash_cents  bigint CHECK (counted_cash_cents >= 0),
    -- Positive when there is more cash than expected.
    discrepancy_cents   bigint,
    closed_by           uuid,
    closed_at           timestamptz,
    UNIQUE (tenant_id, id),
    -- Target for foreign keys that must match both the session and its register.
    UNIQUE (tenant_id, register_id, id),
    FOREIGN KEY (tenant_id, register_id) REFERENCES cash_registers (tenant_id, id),
    FOREIGN KEY (tenant_id, opened_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, closed_by) REFERENCES users (tenant_id, id),
    CONSTRAINT cash_register_sessions_closing_complete CHECK (
        num_nonnulls(expected_cash_cents, counted_cash_cents, discrepancy_cents, closed_by, closed_at) IN (0, 5)
    ),
    CONSTRAINT cash_register_sessions_discrepancy_matches
        CHECK (discrepancy_cents = counted_cash_cents - expected_cash_cents),
    CONSTRAINT cash_register_sessions_closed_after_opened CHECK (closed_at >= opened_at)
);

-- One open session per register, even when two people open it at once.
CREATE UNIQUE INDEX cash_register_sessions_one_open_key
    ON cash_register_sessions (tenant_id, register_id)
    WHERE closed_at IS NULL;

REVOKE INSERT, UPDATE, DELETE ON cash_register_sessions FROM kipu_app;
GRANT INSERT (tenant_id, register_id, opening_cash_cents, opened_by)
    ON cash_register_sessions TO kipu_app;
GRANT UPDATE (expected_cash_cents, counted_cash_cents, discrepancy_cents, closed_by, closed_at)
    ON cash_register_sessions TO kipu_app;

-- A session can only open on an active register. FOR SHARE serializes opening
-- against deactivating the register.
-- +goose StatementBegin
CREATE FUNCTION require_active_cash_register() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
DECLARE
    register_active boolean;
BEGIN
    -- A register that is not visible here is left to the foreign key.
    SELECT r.is_active INTO register_active
    FROM public.cash_registers AS r
    WHERE r.tenant_id = NEW.tenant_id AND r.id = NEW.register_id
    FOR SHARE;

    IF register_active IS FALSE THEN
        RAISE EXCEPTION 'cash register % is inactive', NEW.register_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'cash_registers_must_be_active';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER cash_register_sessions_require_active_register
    BEFORE INSERT ON cash_register_sessions
    FOR EACH ROW EXECUTE FUNCTION require_active_cash_register();

-- A register with an open session cannot be deactivated.
-- +goose StatementBegin
CREATE FUNCTION reject_deactivating_open_cash_register() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF OLD.is_active AND NOT NEW.is_active THEN
        IF EXISTS (
            SELECT 1
            FROM public.cash_register_sessions AS s
            WHERE s.tenant_id = NEW.tenant_id
              AND s.register_id = NEW.id
              AND s.closed_at IS NULL
        ) THEN
            RAISE EXCEPTION 'cash register % has an open session', NEW.id
                USING ERRCODE = 'check_violation', CONSTRAINT = 'cash_registers_no_open_session_on_deactivate';
        END IF;
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER cash_registers_reject_deactivate_with_open_session
    BEFORE UPDATE ON cash_registers
    FOR EACH ROW EXECUTE FUNCTION reject_deactivating_open_cash_register();

-- A closed session never changes and never reopens.
-- +goose StatementBegin
CREATE FUNCTION reject_closed_cash_session_change() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
BEGIN
    IF OLD.closed_at IS NOT NULL THEN
        RAISE EXCEPTION 'cash register session % is closed', OLD.id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'cash_register_sessions_closed_is_final';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER cash_register_sessions_closed_is_final
    BEFORE UPDATE ON cash_register_sessions
    FOR EACH ROW EXECUTE FUNCTION reject_closed_cash_session_change();

-- Cash movements --------------------------------------------------------------

-- Manual cash in and out of a session's drawer, such as change, delivery fees,
-- or a partial withdrawal. Append-only: a correction is another movement.
CREATE TABLE cash_movements (
    tenant_id     uuid NOT NULL REFERENCES tenants (id),
    id            uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    session_id    uuid NOT NULL,
    movement_type text NOT NULL CHECK (movement_type IN ('cash_in', 'cash_out')),
    amount_cents  bigint NOT NULL CHECK (amount_cents > 0),
    reason        text NOT NULL CHECK (btrim(reason) <> ''),
    created_by    uuid NOT NULL,
    -- Supervisor that approved it, when approval was needed.
    authorized_by uuid,
    created_at    timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, session_id) REFERENCES cash_register_sessions (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id),
    FOREIGN KEY (tenant_id, authorized_by) REFERENCES users (tenant_id, id)
);

CREATE INDEX cash_movements_tenant_session_idx ON cash_movements (tenant_id, session_id, created_at);

REVOKE UPDATE, DELETE ON cash_movements FROM kipu_app;

-- Cash only moves in an open session. FOR SHARE makes a movement wait for a
-- closing and makes a closing lock (FOR UPDATE) wait for in-flight movements.
-- A closing must lock the session row first and sum movements in a later
-- statement so the total never misses a concurrent movement.
-- +goose StatementBegin
CREATE FUNCTION require_open_cash_session() RETURNS trigger
    LANGUAGE plpgsql
    SET search_path = pg_catalog, public
AS $$
DECLARE
    session_closed_at timestamptz;
BEGIN
    -- A session that is not visible here is left to the foreign key.
    SELECT s.closed_at INTO session_closed_at
    FROM public.cash_register_sessions AS s
    WHERE s.tenant_id = NEW.tenant_id AND s.id = NEW.session_id
    FOR SHARE;

    IF session_closed_at IS NOT NULL THEN
        RAISE EXCEPTION 'cash register session % is closed', NEW.session_id
            USING ERRCODE = 'check_violation', CONSTRAINT = 'cash_register_sessions_closed_is_final';
    END IF;
    RETURN NEW;
END;
$$;
-- +goose StatementEnd

CREATE TRIGGER cash_movements_require_open_session
    BEFORE INSERT ON cash_movements
    FOR EACH ROW EXECUTE FUNCTION require_open_cash_session();

-- Row-level security ----------------------------------------------------------

ALTER TABLE cash_registers ENABLE ROW LEVEL SECURITY;
ALTER TABLE cash_registers FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cash_registers
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE cash_register_sessions ENABLE ROW LEVEL SECURITY;
ALTER TABLE cash_register_sessions FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cash_register_sessions
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

ALTER TABLE cash_movements ENABLE ROW LEVEL SECURITY;
ALTER TABLE cash_movements FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cash_movements
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- +goose Down

DROP TABLE cash_movements;
DROP FUNCTION require_open_cash_session();
DROP TRIGGER cash_registers_reject_deactivate_with_open_session ON cash_registers;
DROP FUNCTION reject_deactivating_open_cash_register();
DROP TABLE cash_register_sessions;
DROP FUNCTION require_active_cash_register();
DROP FUNCTION reject_closed_cash_session_change();
DROP TABLE cash_registers;
