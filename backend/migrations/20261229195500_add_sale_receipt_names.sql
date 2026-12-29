-- +goose Up

-- A receipt names the cashier and the register. Both can be renamed later, so
-- each sale keeps them as they were and a reprint never changes.
ALTER TABLE sales
    ADD COLUMN cashier_name  text CHECK (btrim(cashier_name) <> ''),
    ADD COLUMN register_code text CHECK (btrim(register_code) <> '');

-- Sales made before these columns take the current names, the only ones known.
ALTER TABLE sales NO FORCE ROW LEVEL SECURITY;
ALTER TABLE users NO FORCE ROW LEVEL SECURITY;
ALTER TABLE cash_registers NO FORCE ROW LEVEL SECURITY;

UPDATE sales AS s
SET cashier_name = u.full_name, register_code = r.code
FROM users AS u, cash_registers AS r
WHERE u.tenant_id = s.tenant_id AND u.id = s.created_by
  AND r.tenant_id = s.tenant_id AND r.id = s.register_id;

ALTER TABLE sales FORCE ROW LEVEL SECURITY;
ALTER TABLE users FORCE ROW LEVEL SECURITY;
ALTER TABLE cash_registers FORCE ROW LEVEL SECURITY;

ALTER TABLE sales
    ALTER COLUMN cashier_name SET NOT NULL,
    ALTER COLUMN register_code SET NOT NULL;

-- +goose Down

ALTER TABLE sales
    DROP COLUMN register_code,
    DROP COLUMN cashier_name;
