package postgres

import "time"

type User struct {
	ID          int64      `json:"id"`
	GithubID    int64      `json:"github_id"`
	GithubLogin string     `json:"github_login"`
	AvatarUrl   *string    `json:"avatar_url"`
	CreatedAt   time.Time  `json:"created_at"`
}

type ApiKey struct {
	ID         int64      `json:"id"`
	UserID     int64      `json:"user_id"`
	Name       string     `json:"name"`
	KeyPrefix  string     `json:"key_prefix"`
	KeyLast4   string     `json:"key_last4"`
	KeyHash    string     `json:"key_hash"`
	PrefixHash string     `json:"prefix_hash"`
	RevokedAt  *time.Time `json:"revoked_at"`
	CreatedAt  time.Time  `json:"created_at"`
}

type QuotaAssignment struct {
	ID        int64     `json:"id"`
	UserID    int64     `json:"user_id"`
	RuleName  string    `json:"rule_name"`
	CreatedAt time.Time `json:"created_at"`
}

type UsageLog struct {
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
}
