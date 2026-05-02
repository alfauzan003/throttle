export interface Me {
  user_id: number;
  github_login: string;
}

export interface ApiKey {
  id: number;
  name: string;
  prefix: string;
  last4: string;
  revoked: boolean;
  created_at: string;
}

export interface CreatedKey {
  id: number;
  plain: string;
  prefix: string;
  last4: string;
  name: string;
}

export interface UsageDailyRow {
  day: string;
  model: string;
  input_tokens: number;
  output_tokens: number;
  cost_usd: number;
}

export interface RecentUsageRow {
  id: number;
  model: string;
  input_tokens: number;
  output_tokens: number;
  cost_usd: number;
  status: "ok" | "denied" | "upstream_error";
  latency_ms: number;
  created_at: string;
  key_prefix: string;
  key_last4: string;
}

export interface QuotaRule {
  name: string;
  remaining: number;
  reset_at_ms: number;
}

export interface QuotaKey {
  key_id: number;
  name: string;
  prefix: string;
  last4: string;
  rules: QuotaRule[];
}

export interface QuotasResponse {
  rules: QuotaRule[];
  keys?: QuotaKey[];
}

export interface PublicMetrics {
  requests_per_sec: { ts: number; value: number }[];
  allow_count: number;
  deny_count: number;
  p50_ms: number;
  p99_ms: number;
  top_models: { model: string; count: number }[];
}

export class ApiError extends Error {
  status: number;
  bodyText: string;

  constructor(status: number, bodyText: string) {
    super(`api ${status}: ${bodyText}`);
    this.status = status;
    this.bodyText = bodyText;
  }
}
