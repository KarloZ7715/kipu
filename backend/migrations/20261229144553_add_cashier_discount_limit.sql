-- +goose Up

-- Percentage off its list price that a cashier may give on a line without a
-- supervisor's PIN. Zero, the default, asks for a PIN for any discount.
ALTER TABLE tenants
    ADD COLUMN cashier_discount_percent numeric(5, 2) NOT NULL DEFAULT 0
        CHECK (cashier_discount_percent BETWEEN 0 AND 100);

-- +goose Down

ALTER TABLE tenants
    DROP COLUMN cashier_discount_percent;
