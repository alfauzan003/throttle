package postgres

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type DBTX interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	Query(context.Context, string, ...any) (pgx.Rows, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

type Queries struct {
	db DBTX
}

func New(db DBTX) *Queries {
	return &Queries{db: db}
}

const getUserByGithubID = `-- name: GetUserByGithubID :one
SELECT id, github_id, github_login, avatar_url, created_at FROM users WHERE github_id = $1
`

func (q *Queries) GetUserByGithubID(ctx context.Context, githubID int64) (User, error) {
	row := q.db.QueryRow(ctx, getUserByGithubID, githubID)
	var user User
	err := row.Scan(&user.ID, &user.GithubID, &user.GithubLogin, &user.AvatarUrl, &user.CreatedAt)
	return user, err
}

const createUser = `-- name: CreateUser :one
INSERT INTO users (github_id, github_login, avatar_url)
VALUES ($1, $2, $3)
RETURNING id, github_id, github_login, avatar_url, created_at
`

type CreateUserParams struct {
	GithubID    int64
	GithubLogin string
	AvatarUrl   *string
}

func (q *Queries) CreateUser(ctx context.Context, arg CreateUserParams) (User, error) {
	row := q.db.QueryRow(ctx, createUser, arg.GithubID, arg.GithubLogin, arg.AvatarUrl)
	var user User
	err := row.Scan(&user.ID, &user.GithubID, &user.GithubLogin, &user.AvatarUrl, &user.CreatedAt)
	return user, err
}

const upsertUser = `-- name: UpsertUser :one
INSERT INTO users (github_id, github_login, avatar_url)
VALUES ($1, $2, $3)
ON CONFLICT (github_id) DO UPDATE SET
    github_login = EXCLUDED.github_login,
    avatar_url = EXCLUDED.avatar_url
RETURNING id, github_id, github_login, avatar_url, created_at
`

type UpsertUserParams struct {
	GithubID    int64
	GithubLogin string
	AvatarUrl   *string
}

func (q *Queries) UpsertUser(ctx context.Context, arg UpsertUserParams) (User, error) {
	row := q.db.QueryRow(ctx, upsertUser, arg.GithubID, arg.GithubLogin, arg.AvatarUrl)
	var user User
	err := row.Scan(&user.ID, &user.GithubID, &user.GithubLogin, &user.AvatarUrl, &user.CreatedAt)
	return user, err
}

const getUserByID = `-- name: GetUserByID :one
SELECT id, github_id, github_login, avatar_url, created_at FROM users WHERE id = $1
`

func (q *Queries) GetUserByID(ctx context.Context, id int64) (User, error) {
	row := q.db.QueryRow(ctx, getUserByID, id)
	var user User
	err := row.Scan(&user.ID, &user.GithubID, &user.GithubLogin, &user.AvatarUrl, &user.CreatedAt)
	return user, err
}

const createAPIKey = `-- name: CreateAPIKey :one
INSERT INTO api_keys (user_id, name, key_prefix, key_last4, key_hash, prefix_hash)
VALUES ($1, $2, $3, $4, $5, $6)
RETURNING id, user_id, name, key_prefix, key_last4, key_hash, prefix_hash, revoked_at, created_at
`

type CreateAPIKeyParams struct {
	UserID     int64
	Name       string
	KeyPrefix  string
	KeyLast4   string
	KeyHash    string
	PrefixHash string
}

func (q *Queries) CreateAPIKey(ctx context.Context, arg CreateAPIKeyParams) (ApiKey, error) {
	row := q.db.QueryRow(ctx, createAPIKey, arg.UserID, arg.Name, arg.KeyPrefix, arg.KeyLast4, arg.KeyHash, arg.PrefixHash)
	var key ApiKey
	err := row.Scan(&key.ID, &key.UserID, &key.Name, &key.KeyPrefix, &key.KeyLast4, &key.KeyHash, &key.PrefixHash, &key.RevokedAt, &key.CreatedAt)
	return key, err
}

const getActiveKeysByPrefixHash = `-- name: GetActiveKeysByPrefixHash :many
SELECT k.id, k.user_id, k.name, k.key_prefix, k.key_last4, k.key_hash, k.prefix_hash, k.revoked_at, k.created_at, u.github_login
FROM api_keys k
JOIN users u ON u.id = k.user_id
WHERE k.prefix_hash = $1 AND k.revoked_at IS NULL
`

type GetActiveKeysByPrefixHashRow struct {
	ID          int64      `json:"id"`
	UserID      int64      `json:"user_id"`
	Name        string     `json:"name"`
	KeyPrefix   string     `json:"key_prefix"`
	KeyLast4    string     `json:"key_last4"`
	KeyHash     string     `json:"key_hash"`
	PrefixHash  string     `json:"prefix_hash"`
	RevokedAt   *time.Time `json:"revoked_at"`
	CreatedAt   time.Time  `json:"created_at"`
	GithubLogin string     `json:"github_login"`
}

func (q *Queries) GetActiveKeysByPrefixHash(ctx context.Context, prefixHash string) ([]GetActiveKeysByPrefixHashRow, error) {
	rows, err := q.db.Query(ctx, getActiveKeysByPrefixHash, prefixHash)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []GetActiveKeysByPrefixHashRow
	for rows.Next() {
		var item GetActiveKeysByPrefixHashRow
		if err := rows.Scan(
			&item.ID,
			&item.UserID,
			&item.Name,
			&item.KeyPrefix,
			&item.KeyLast4,
			&item.KeyHash,
			&item.PrefixHash,
			&item.RevokedAt,
			&item.CreatedAt,
			&item.GithubLogin,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const listUserKeys = `-- name: ListUserKeys :many
SELECT id, user_id, name, key_prefix, key_last4, revoked_at, created_at
FROM api_keys
WHERE user_id = $1
ORDER BY created_at DESC
`

type ListUserKeysRow struct {
	ID        int64      `json:"id"`
	UserID    int64      `json:"user_id"`
	Name      string     `json:"name"`
	KeyPrefix string     `json:"key_prefix"`
	KeyLast4  string     `json:"key_last4"`
	RevokedAt *time.Time `json:"revoked_at"`
	CreatedAt time.Time  `json:"created_at"`
}

func (q *Queries) ListUserKeys(ctx context.Context, userID int64) ([]ListUserKeysRow, error) {
	rows, err := q.db.Query(ctx, listUserKeys, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []ListUserKeysRow
	for rows.Next() {
		var item ListUserKeysRow
		if err := rows.Scan(&item.ID, &item.UserID, &item.Name, &item.KeyPrefix, &item.KeyLast4, &item.RevokedAt, &item.CreatedAt); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const revokeAPIKey = `-- name: RevokeAPIKey :exec
UPDATE api_keys SET revoked_at = now()
WHERE id = $1 AND user_id = $2 AND revoked_at IS NULL
`

type RevokeAPIKeyParams struct {
	ID     int64
	UserID int64
}

func (q *Queries) RevokeAPIKey(ctx context.Context, arg RevokeAPIKeyParams) error {
	_, err := q.db.Exec(ctx, revokeAPIKey, arg.ID, arg.UserID)
	return err
}

const countActiveKeysToday = `-- name: CountActiveKeysToday :one
SELECT COUNT(*) FROM api_keys
WHERE user_id = $1 AND created_at > now() - INTERVAL '24 hours'
`

func (q *Queries) CountActiveKeysToday(ctx context.Context, userID int64) (int64, error) {
	row := q.db.QueryRow(ctx, countActiveKeysToday, userID)
	var count int64
	err := row.Scan(&count)
	return count, err
}

const assignQuotaRule = `-- name: AssignQuotaRule :exec
INSERT INTO quota_assignments (user_id, rule_name)
VALUES ($1, $2)
ON CONFLICT (user_id, rule_name) DO NOTHING
`

type AssignQuotaRuleParams struct {
	UserID   int64
	RuleName string
}

func (q *Queries) AssignQuotaRule(ctx context.Context, arg AssignQuotaRuleParams) error {
	_, err := q.db.Exec(ctx, assignQuotaRule, arg.UserID, arg.RuleName)
	return err
}

const listUserQuotaRules = `-- name: ListUserQuotaRules :many
SELECT rule_name FROM quota_assignments WHERE user_id = $1
`

func (q *Queries) ListUserQuotaRules(ctx context.Context, userID int64) ([]string, error) {
	rows, err := q.db.Query(ctx, listUserQuotaRules, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []string
	for rows.Next() {
		var ruleName string
		if err := rows.Scan(&ruleName); err != nil {
			return nil, err
		}
		items = append(items, ruleName)
	}
	return items, rows.Err()
}

const insertUsageLog = `-- name: InsertUsageLog :exec
INSERT INTO usage_log (
    api_key_id, user_id, model, input_tokens, output_tokens,
    cost_usd, status, latency_ms
) VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
`

type InsertUsageLogParams struct {
	ApiKeyID     int64
	UserID       int64
	Model        string
	InputTokens  int32
	OutputTokens int32
	CostUsd      float64
	Status       string
	LatencyMs    int32
}

func (q *Queries) InsertUsageLog(ctx context.Context, arg InsertUsageLogParams) error {
	_, err := q.db.Exec(
		ctx,
		insertUsageLog,
		arg.ApiKeyID,
		arg.UserID,
		arg.Model,
		arg.InputTokens,
		arg.OutputTokens,
		arg.CostUsd,
		arg.Status,
		arg.LatencyMs,
	)
	return err
}

const getUsageDailyForUser = `-- name: GetUsageDailyForUser :many
SELECT
    date_trunc('day', created_at)::timestamptz AS day,
    model,
    SUM(input_tokens)::bigint AS input_tokens,
    SUM(output_tokens)::bigint AS output_tokens,
    SUM(cost_usd) AS cost_usd
FROM usage_log
WHERE user_id = $1 AND created_at > now() - $2::interval
GROUP BY 1, 2
ORDER BY 1 DESC, 2 ASC
`

type GetUsageDailyForUserParams struct {
	UserID   int64
	Interval string
}

type GetUsageDailyForUserRow struct {
	Day          time.Time `json:"day"`
	Model        string    `json:"model"`
	InputTokens  int64     `json:"input_tokens"`
	OutputTokens int64     `json:"output_tokens"`
	CostUsd      float64   `json:"cost_usd"`
}

func (q *Queries) GetUsageDailyForUser(ctx context.Context, arg GetUsageDailyForUserParams) ([]GetUsageDailyForUserRow, error) {
	rows, err := q.db.Query(ctx, getUsageDailyForUser, arg.UserID, arg.Interval)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []GetUsageDailyForUserRow
	for rows.Next() {
		var item GetUsageDailyForUserRow
		if err := rows.Scan(&item.Day, &item.Model, &item.InputTokens, &item.OutputTokens, &item.CostUsd); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const getRecentUsageForUser = `-- name: GetRecentUsageForUser :many
SELECT u.id, u.api_key_id, u.user_id, u.model, u.input_tokens, u.output_tokens, u.cost_usd, u.status, u.latency_ms, u.created_at, k.key_prefix, k.key_last4
FROM usage_log u
JOIN api_keys k ON k.id = u.api_key_id
WHERE u.user_id = $1
ORDER BY u.created_at DESC
LIMIT $2 OFFSET $3
`

type GetRecentUsageForUserParams struct {
	UserID int64
	Limit  int32
	Offset int32
}

type GetRecentUsageForUserRow struct {
	ID           int64     `json:"id"`
	ApiKeyID     int64     `json:"api_key_id"`
	UserID       int64     `json:"user_id"`
	Model        string    `json:"model"`
	InputTokens  int32     `json:"input_tokens"`
	OutputTokens int32     `json:"output_tokens"`
	CostUsd      float64   `json:"cost_usd"`
	Status       string    `json:"status"`
	LatencyMs    int32     `json:"latency_ms"`
	CreatedAt    time.Time `json:"created_at"`
	KeyPrefix    string    `json:"key_prefix"`
	KeyLast4     string    `json:"key_last4"`
}

func (q *Queries) GetRecentUsageForUser(ctx context.Context, arg GetRecentUsageForUserParams) ([]GetRecentUsageForUserRow, error) {
	rows, err := q.db.Query(ctx, getRecentUsageForUser, arg.UserID, arg.Limit, arg.Offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []GetRecentUsageForUserRow
	for rows.Next() {
		var item GetRecentUsageForUserRow
		if err := rows.Scan(
			&item.ID,
			&item.ApiKeyID,
			&item.UserID,
			&item.Model,
			&item.InputTokens,
			&item.OutputTokens,
			&item.CostUsd,
			&item.Status,
			&item.LatencyMs,
			&item.CreatedAt,
			&item.KeyPrefix,
			&item.KeyLast4,
		); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const getPublicMetricsSummary = `-- name: GetPublicMetricsSummary :one
SELECT
    COUNT(*) FILTER (WHERE status <> 'denied')::bigint AS allow_count,
    COUNT(*) FILTER (WHERE status = 'denied')::bigint AS deny_count,
    COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY latency_ms), 0)::float8 AS p50_ms,
    COALESCE(percentile_cont(0.99) WITHIN GROUP (ORDER BY latency_ms), 0)::float8 AS p99_ms
FROM usage_log
WHERE created_at > now() - $1::interval
`

type GetPublicMetricsSummaryRow struct {
	AllowCount int64   `json:"allow_count"`
	DenyCount  int64   `json:"deny_count"`
	P50Ms      float64 `json:"p50_ms"`
	P99Ms      float64 `json:"p99_ms"`
}

func (q *Queries) GetPublicMetricsSummary(ctx context.Context, interval string) (GetPublicMetricsSummaryRow, error) {
	row := q.db.QueryRow(ctx, getPublicMetricsSummary, interval)
	var item GetPublicMetricsSummaryRow
	err := row.Scan(&item.AllowCount, &item.DenyCount, &item.P50Ms, &item.P99Ms)
	return item, err
}

const getPublicRequestsTimeline = `-- name: GetPublicRequestsTimeline :many
SELECT
    date_trunc('minute', created_at)::timestamptz AS bucket,
    COUNT(*)::bigint AS request_count
FROM usage_log
WHERE created_at > now() - $1::interval
GROUP BY 1
ORDER BY 1 ASC
`

type GetPublicRequestsTimelineRow struct {
	Bucket       time.Time `json:"bucket"`
	RequestCount int64     `json:"request_count"`
}

func (q *Queries) GetPublicRequestsTimeline(ctx context.Context, interval string) ([]GetPublicRequestsTimelineRow, error) {
	rows, err := q.db.Query(ctx, getPublicRequestsTimeline, interval)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []GetPublicRequestsTimelineRow
	for rows.Next() {
		var item GetPublicRequestsTimelineRow
		if err := rows.Scan(&item.Bucket, &item.RequestCount); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}

const getPublicTopModels = `-- name: GetPublicTopModels :many
SELECT
    model,
    COUNT(*)::bigint AS request_count
FROM usage_log
WHERE created_at > now() - $1::interval
GROUP BY 1
ORDER BY 2 DESC, 1 ASC
LIMIT $2
`

type GetPublicTopModelsParams struct {
	Interval string
	Limit    int32
}

type GetPublicTopModelsRow struct {
	Model        string `json:"model"`
	RequestCount int64  `json:"request_count"`
}

func (q *Queries) GetPublicTopModels(ctx context.Context, arg GetPublicTopModelsParams) ([]GetPublicTopModelsRow, error) {
	rows, err := q.db.Query(ctx, getPublicTopModels, arg.Interval, arg.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var items []GetPublicTopModelsRow
	for rows.Next() {
		var item GetPublicTopModelsRow
		if err := rows.Scan(&item.Model, &item.RequestCount); err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	return items, rows.Err()
}
