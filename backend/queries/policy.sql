-- All policy queries must run inside WithTenant.

-- name: CreatePolicyAcceptance :exec
INSERT INTO user_policy_acceptances (tenant_id, user_id, policy_version)
VALUES ($1, $2, $3)
ON CONFLICT DO NOTHING;

-- name: HasAcceptedPolicy :one
SELECT EXISTS (
    SELECT 1 FROM user_policy_acceptances
    WHERE tenant_id = $1 AND user_id = $2 AND policy_version = $3
);
