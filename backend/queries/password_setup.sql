-- All password setup queries must run inside WithTenant.

-- name: SetPasswordSetup :exec
UPDATE users
SET password_setup_hash = sqlc.arg(setup_hash)::bytea, password_setup_expires_at = sqlc.arg(expires_at)::timestamptz
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id);

-- RenewPasswordSetup replaces a pending access. It changes no row when the user
-- already has a password, so it can never reset one.
-- name: RenewPasswordSetup :execrows
UPDATE users
SET password_setup_hash = sqlc.arg(setup_hash)::bytea, password_setup_expires_at = sqlc.arg(expires_at)::timestamptz
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
  AND is_active AND password_setup_hash IS NOT NULL;

-- CompletePasswordSetup spends the access and sets the password in one
-- statement, so two simultaneous requests cannot both use it.
-- name: CompletePasswordSetup :execrows
UPDATE users
SET password_hash = sqlc.arg(password_hash), password_setup_hash = NULL, password_setup_expires_at = NULL
WHERE tenant_id = sqlc.arg(tenant_id) AND id = sqlc.arg(id)
  AND is_active
  AND password_setup_hash = sqlc.arg(setup_hash)::bytea
  AND password_setup_expires_at > now();
