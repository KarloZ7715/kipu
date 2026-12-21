-- +goose Up

-- Session store for alexedwards/scs/pgxstore. Tokens are high-entropy opaque
-- keys resolved before a tenant is known, so this table carries no tenant_id
-- and does not use row-level security.
CREATE TABLE sessions (
    token  text PRIMARY KEY,
    data   bytea NOT NULL,
    expiry timestamptz NOT NULL
);

CREATE INDEX sessions_expiry_idx ON sessions (expiry);

-- +goose Down

DROP TABLE sessions;
