-- name: GetUserByGithubID :one
SELECT * FROM users WHERE github_id = $1;

-- name: CreateUser :one
INSERT INTO users (github_id, github_login, avatar_url)
VALUES ($1, $2, $3)
RETURNING *;

-- name: UpsertUser :one
INSERT INTO users (github_id, github_login, avatar_url)
VALUES ($1, $2, $3)
ON CONFLICT (github_id) DO UPDATE SET
    github_login = EXCLUDED.github_login,
    avatar_url = EXCLUDED.avatar_url
RETURNING *;

-- name: GetUserByID :one
SELECT * FROM users WHERE id = $1;

-- name: CreateAPIKey :one
INSERT INTO api_keys (user_id, name, key_prefix, key_last4, key_hash, prefix_hash)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING *;

-- name: GetActiveKeysByPrefixHash :many
SELECT k.*, u.github_login
FROM api_keys k
JOIN users u ON u.id = k.user_id
WHERE k.prefix_hash = $1 AND k.revoked_at IS NULL;

-- name: ListUserKeys :many
SELECT id, user_id, name, key_prefix, key_last4, revoked_at, created_at
FROM api_keys
WHERE user_id = $1
ORDER BY created_at DESC;

-- name: RevokeAPIKey :exec
UPDATE api_keys SET revoked_at = now()
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL;

-- name: CountActiveKeysToday :one
SELECT COUNT(*) FROM api_keys
WHERE user_id = $1 AND created_at > now() - INTERVAL '24 hours';

-- name: AssignQuotaRule :exec
INSERT INTO quota_assignments (user_id, rule_name)
VALUES ($1, $2)
ON CONFLICT (user_id, rule_name) DO NOTHING;

-- name: ListUserQuotaRules :many
SELECT rule_name FROM quota_assignments WHERE user_id = $1;

-- name: InsertUsageLog :exec
INSERT INTO usage_log (
    api_key_id, user_id, model, input_tokens, output_tokens,
    cost_usd, status, latency_ms
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8);

-- name: GetUsageDailyForUser :many
SELECT
    date_trunc('day', created_at)::timestamptz AS day,
    model,
    SUM(input_tokens)::bigint AS input_tokens,
    SUM(output_tokens)::bigint AS output_tokens,
    SUM(cost_usd) AS cost_usd
FROM usage_log
WHERE user_id = $1 AND created_at > now() - $2::interval
GROUP BY 1, 2
ORDER BY 1 DESC, 2 ASC;

-- name: GetRecentUsageForUser :many
SELECT u.*, k.key_prefix, k.key_last4
FROM usage_log u
JOIN api_keys k ON k.id = u.api_key_id
WHERE u.user_id = $1
ORDER BY u.created_at DESC
LIMIT $2 OFFSET $3;

-- name: GetPublicMetricsSummary :one
SELECT
    COUNT(*) FILTER (WHERE status <> 'denied')::bigint AS allow_count,
    COUNT(*) FILTER (WHERE status = 'denied')::bigint AS deny_count,
    COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY latency_ms), 0)::float8 AS p50_ms,
    COALESCE(percentile_cont(0.99) WITHIN GROUP (ORDER BY latency_ms), 0)::float8 AS p99_ms
FROM usage_log
WHERE created_at > now() - $1::interval;

-- name: GetPublicRequestsTimeline :many
SELECT
    date_trunc('minute', created_at)::timestamptz AS bucket,
    COUNT(*)::bigint AS request_count
FROM usage_log
WHERE created_at > now() - $1::interval
GROUP BY 1
ORDER BY 1 ASC;

-- name: GetPublicTopModels :many
SELECT
    model,
    COUNT(*)::bigint AS request_count
FROM usage_log
WHERE created_at > now() - $1::interval
GROUP BY 1
ORDER BY 2 DESC, 1 ASC
LIMIT $2;
