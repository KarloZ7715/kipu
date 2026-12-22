-- +goose Up

-- Quick cashier switching by PIN. pin_hash already exists (argon2id, like
-- password_hash); these columns throttle guessing. A 4-digit PIN has only
-- 10,000 values, so failed attempts are counted per user in the database,
-- which holds across API instances and restarts.
ALTER TABLE users
    ADD COLUMN pin_failed_attempts integer NOT NULL DEFAULT 0 CHECK (pin_failed_attempts >= 0),
    ADD COLUMN pin_locked_until    timestamptz,
    ADD CONSTRAINT users_pin_hash_not_blank CHECK (pin_hash IS NULL OR btrim(pin_hash) <> '');

-- +goose Down

ALTER TABLE users
    DROP CONSTRAINT users_pin_hash_not_blank,
    DROP COLUMN pin_locked_until,
    DROP COLUMN pin_failed_attempts;
