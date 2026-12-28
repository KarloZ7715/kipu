-- +goose Up

-- How many active users who are not cashiers the business may have, or NULL
-- without a limit. Lowering it deactivates nobody; it only stops adding more.
ALTER TABLE tenants
    ADD COLUMN admin_user_limit integer CHECK (admin_user_limit > 0);

-- Sessions keep the version they were opened with. Increasing it ends all the
-- sessions of the user, also those that make no request in the meantime.
ALTER TABLE users
    ADD COLUMN session_version integer NOT NULL DEFAULT 0;

-- +goose Down

ALTER TABLE users
    DROP COLUMN session_version;

ALTER TABLE tenants
    DROP COLUMN admin_user_limit;
