-- +goose Up

-- Reports add up the returns made between two dates.
CREATE INDEX sale_returns_tenant_created_idx ON sale_returns (tenant_id, created_at);

-- +goose Down

DROP INDEX sale_returns_tenant_created_idx;
