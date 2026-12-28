-- +goose Up

-- One-time access to choose the first password, so nobody at Kipu ever knows
-- it. The access itself is a random token shown once; only its SHA-256 is
-- stored. Both columns are cleared when the user sets the password, so a
-- non-NULL hash also means that the user has not done it yet.
ALTER TABLE users
    ADD COLUMN password_setup_hash       bytea CHECK (octet_length(password_setup_hash) = 32),
    ADD COLUMN password_setup_expires_at timestamptz,
    ADD CONSTRAINT users_password_setup_complete
        CHECK ((password_setup_hash IS NULL) = (password_setup_expires_at IS NULL));

-- +goose Down

ALTER TABLE users
    DROP CONSTRAINT users_password_setup_complete,
    DROP COLUMN password_setup_expires_at,
    DROP COLUMN password_setup_hash;
