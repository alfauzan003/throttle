import {
  ApiError,
  type ApiKey,
  type CreatedKey,
  type Me,
  type PublicMetrics,
  type QuotasResponse,
  type RecentUsageRow,
  type UsageDailyRow
} from "./types";

async function call<T>(path: string, init: RequestInit = {}): Promise<T> {
  const response = await fetch(path, {
    credentials: "include",
    ...init,
    headers: {
      "content-type": "application/json",
      ...(init.headers ?? {})
    }
  });

  if (!response.ok) {
    const bodyText = await response.text().catch(() => "");
    throw new ApiError(response.status, bodyText);
  }

  if (response.status === 204) {
    return undefined as T;
  }

  return (await response.json()) as T;
}

export const api = {
  me: () => call<Me>("/api/me"),

  listKeys: () => call<{ keys: ApiKey[] }>("/api/keys"),
  createKey: (name: string) =>
    call<CreatedKey>("/api/keys", {
      method: "POST",
      body: JSON.stringify({ name })
    }),
  revokeKey: (id: number) =>
    call<void>(`/api/keys/${id}`, {
      method: "DELETE"
    }),

  usageDaily: (range: "24h" | "7d" | "30d") =>
    call<{ rows: UsageDailyRow[] }>(`/api/usage?range=${range}`),
  recentUsage: (limit = 50, offset = 0) =>
    call<{ rows: RecentUsageRow[] }>(`/api/usage/recent?limit=${limit}&offset=${offset}`),

  quotas: () => call<QuotasResponse>("/api/quotas"),

  publicMetrics: () => call<PublicMetrics>("/api/public/metrics"),

  logout: () =>
    call<void>("/api/auth/logout", {
      method: "POST"
    })
};
