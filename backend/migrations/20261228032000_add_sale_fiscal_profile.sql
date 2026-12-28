-- +goose Up

-- Every sale records the exact tenant_fiscal_profiles revision in force when it
-- was billed. kipu_app already lacks UPDATE on this column (only fiscal_status,
-- cude, and qr_url are updatable), so past sales stay immutable across later
-- profile changes or corrections.
ALTER TABLE sales
    ADD COLUMN fiscal_profile_id uuid NOT NULL,
    ADD CONSTRAINT sales_fiscal_profile_fkey
        FOREIGN KEY (tenant_id, fiscal_profile_id)
        REFERENCES tenant_fiscal_profiles (tenant_id, id);

-- +goose Down

ALTER TABLE sales
    DROP CONSTRAINT sales_fiscal_profile_fkey,
    DROP COLUMN fiscal_profile_id;
