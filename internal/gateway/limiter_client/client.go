package limiter_client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"time"
)

var ErrUnavailable = errors.New("limiter unavailable")

type Config struct {
	BaseURL    string
	Timeout    time.Duration
	MaxRetries int
}

type Client struct {
	baseURL    *url.URL
	httpClient *http.Client
	maxRetries int
}

type CheckRequest struct {
	Key  string  `json:"key"`
	Rule string  `json:"rule"`
	Cost float64 `json:"cost"`
}

type CheckResponse struct {
	Allowed       bool    `json:"allowed"`
	Remaining     float64 `json:"remaining"`
	ResetAtMS     int64   `json:"reset_at_ms"`
	ReservationID string  `json:"reservation_id,omitempty"`
	RetryAfterMS  int64   `json:"retry_after_ms,omitempty"`
}

type ReconcileRequest struct {
	ReservationID string  `json:"reservation_id"`
	ActualCost    float64 `json:"actual_cost"`
}

type QuotaRule struct {
	Name      string  `json:"name"`
	Remaining float64 `json:"remaining"`
	ResetAtMS int64   `json:"reset_at_ms"`
}

type QuotaResponse struct {
	Rules []QuotaRule `json:"rules"`
}

type HealthResponse struct {
	OK          bool   `json:"ok"`
	RuleVersion string `json:"rule_version"`
}

func New(cfg Config) *Client {
	if cfg.Timeout == 0 {
		cfg.Timeout = 2 * time.Second
	}
	parsed, _ := url.Parse(cfg.BaseURL)
	return &Client{
		baseURL: parsed,
		httpClient: &http.Client{
			Timeout: cfg.Timeout,
		},
		maxRetries: cfg.MaxRetries,
	}
}

func (c *Client) Check(ctx context.Context, req CheckRequest) (CheckResponse, error) {
	var out CheckResponse
	if err := c.doJSON(ctx, http.MethodPost, "/v1/check", req, &out); err != nil {
		return CheckResponse{}, err
	}
	return out, nil
}

func (c *Client) Reconcile(ctx context.Context, reservationID string, actualCost float64) error {
	return c.doJSON(ctx, http.MethodPost, "/v1/reconcile", ReconcileRequest{
		ReservationID: reservationID,
		ActualCost:    actualCost,
	}, nil)
}

func (c *Client) Quota(ctx context.Context, key string) (QuotaResponse, error) {
	var out QuotaResponse
	if err := c.doJSON(ctx, http.MethodGet, "/v1/quota/"+url.PathEscape(key), nil, &out); err != nil {
		return QuotaResponse{}, err
	}
	return out, nil
}

func (c *Client) Health(ctx context.Context) (HealthResponse, error) {
	var out HealthResponse
	if err := c.doJSON(ctx, http.MethodGet, "/healthz", nil, &out); err != nil {
		return HealthResponse{}, err
	}
	return out, nil
}

func (c *Client) doJSON(ctx context.Context, method string, route string, body any, out any) error {
	var payload []byte
	var err error
	if body != nil {
		payload, err = json.Marshal(body)
		if err != nil {
			return fmt.Errorf("marshal request: %w", err)
		}
	}

	attempts := c.maxRetries + 1
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		lastErr = c.doOnce(ctx, method, route, payload, out)
		if lastErr == nil {
			return nil
		}
		if !errors.Is(lastErr, ErrUnavailable) {
			return lastErr
		}
	}

	return lastErr
}

func (c *Client) doOnce(ctx context.Context, method string, route string, payload []byte, out any) error {
	var reader io.Reader
	if payload != nil {
		reader = bytes.NewReader(payload)
	}

	req, err := http.NewRequestWithContext(ctx, method, c.join(route), reader)
	if err != nil {
		return fmt.Errorf("build request: %w", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode >= 500 {
		return fmt.Errorf("%w: status %d", ErrUnavailable, resp.StatusCode)
	}
	if resp.StatusCode >= 400 {
		body, _ := io.ReadAll(resp.Body)
		return fmt.Errorf("limiter error %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
	}

	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decode response: %w", err)
	}
	return nil
}

func (c *Client) join(route string) string {
	if c.baseURL == nil {
		return route
	}
	clone := *c.baseURL
	clone.Path = path.Join(clone.Path, strings.TrimPrefix(route, "/"))
	return clone.String()
}
