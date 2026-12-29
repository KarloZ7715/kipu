-- +goose Up

-- Cash session notes ----------------------------------------------------------

-- Explanations of a closed session, such as why cash was missing. The count of
-- a closed session never changes, so a correction is a note. Append-only.
CREATE TABLE cash_session_notes (
    tenant_id  uuid NOT NULL REFERENCES tenants (id),
    id         uuid NOT NULL DEFAULT gen_random_uuid() PRIMARY KEY,
    session_id uuid NOT NULL,
    note       text NOT NULL CHECK (btrim(note) <> ''),
    created_by uuid NOT NULL,
    created_at timestamptz NOT NULL DEFAULT now(),
    UNIQUE (tenant_id, id),
    FOREIGN KEY (tenant_id, session_id) REFERENCES cash_register_sessions (tenant_id, id),
    FOREIGN KEY (tenant_id, created_by) REFERENCES users (tenant_id, id)
);

CREATE INDEX cash_session_notes_tenant_session_idx ON cash_session_notes (tenant_id, session_id, created_at);

-- Default privileges grant kipu_app UPDATE and DELETE on every new table.
REVOKE UPDATE, DELETE ON cash_session_notes FROM kipu_app;

ALTER TABLE cash_session_notes ENABLE ROW LEVEL SECURITY;
ALTER TABLE cash_session_notes FORCE ROW LEVEL SECURITY;
CREATE POLICY tenant_isolation ON cash_session_notes
    USING (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid)
    WITH CHECK (tenant_id = NULLIF(current_setting('app.current_tenant_id', true), '')::uuid);

-- Lists sessions newest first.
CREATE INDEX cash_register_sessions_tenant_opened_idx
    ON cash_register_sessions (tenant_id, opened_at DESC, id DESC);

-- +goose Down

DROP INDEX cash_register_sessions_tenant_opened_idx;
DROP TABLE cash_session_notes;
