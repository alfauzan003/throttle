import { useEffect, useState } from "react";

import { api } from "../api/client";
import type { QuotasResponse, RecentUsageRow } from "../api/types";
import { MetricTile } from "../components/MetricTile";
import { useMe } from "../hooks/useMe";
import { formatDateTime, formatInt, formatUsd } from "../lib/format";

export default function AppHome() {
  const { me } = useMe();
  const [recent, setRecent] = useState<RecentUsageRow[]>([]);
  const [quotas, setQuotas] = useState<QuotasResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.recentUsage(8, 0), api.quotas()])
      .then(([recentResp, quotaResp]) => {
        if (!cancelled) {
          setRecent(recentResp.rows);
          setQuotas(quotaResp);
          setError(null);
        }
      })
      .catch((err) => {
        if (!cancelled) {
          setError(String(err));
        }
      });

    return () => {
      cancelled = true;
    };
  }, []);

  if (error) {
    return <div className="text-rose-400">Unable to load app overview: {error}</div>;
  }

  const totalCost = recent.reduce((sum, row) => sum + row.cost_usd, 0);
  const totalTokens = recent.reduce((sum, row) => sum + row.input_tokens + row.output_tokens, 0);

  return (
    <div className="space-y-8">
      <section className="space-y-2">
        <div className="text-xs uppercase tracking-[0.25em] text-amber-400">Signed-in overview</div>
        <h1 className="text-3xl font-semibold text-stone-100">{me ? `Welcome back, ${me.github_login}` : "Your dashboard"}</h1>
        <p className="text-sm text-stone-400">This page gives you a fast pulse on recent usage, cost, and quota headroom across your active keys.</p>
      </section>

      <section className="grid gap-4 md:grid-cols-3">
        <MetricTile title="Recent requests" value={formatInt(recent.length)} hint="Latest 8 rows" />
        <MetricTile title="Recent spend" value={formatUsd(totalCost)} hint="Sum of recent usage rows" />
        <MetricTile title="Recent tokens" value={formatInt(totalTokens)} hint="Prompt + completion tokens" />
      </section>

      <section className="grid gap-4 lg:grid-cols-[1fr_1.1fr]">
        <div className="rounded-3xl border border-stone-800/80 bg-black/20 p-5">
          <div className="text-sm font-medium text-stone-200">Quota snapshot</div>
          <div className="mt-4 space-y-3">
            {quotas?.rules?.length ? (
              quotas.rules.map((rule) => (
                <div key={rule.name} className="rounded-2xl border border-stone-800 bg-black/20 p-4">
                  <div className="text-sm text-stone-200">{rule.name}</div>
                  <div className="mt-1 font-mono text-xl text-stone-100">{rule.remaining.toFixed(4)}</div>
                  <div className="mt-1 text-xs text-stone-500">Resets {new Date(rule.reset_at_ms).toLocaleString()}</div>
                </div>
              ))
            ) : (
              <div className="text-sm text-stone-500">No quota rules assigned yet.</div>
            )}
          </div>
        </div>

        <div className="rounded-3xl border border-stone-800/80 bg-black/20 p-5">
          <div className="text-sm font-medium text-stone-200">Recent activity</div>
          <div className="mt-4 overflow-x-auto">
            <table className="min-w-full text-left text-sm">
              <thead className="text-stone-500">
                <tr>
                  <th className="pb-3 pr-4 font-medium">Model</th>
                  <th className="pb-3 pr-4 font-medium">Cost</th>
                  <th className="pb-3 pr-4 font-medium">Status</th>
                  <th className="pb-3 font-medium">Created</th>
                </tr>
              </thead>
              <tbody className="text-stone-300">
                {recent.map((row) => (
                  <tr key={row.id} className="border-t border-stone-900/80">
                    <td className="py-3 pr-4">{row.model}</td>
                    <td className="py-3 pr-4 font-mono">{formatUsd(row.cost_usd)}</td>
                    <td className="py-3 pr-4">{row.status}</td>
                    <td className="py-3">{formatDateTime(row.created_at)}</td>
                  </tr>
                ))}
              </tbody>
            </table>
            {recent.length === 0 ? <div className="pt-4 text-sm text-stone-500">No usage rows yet.</div> : null}
          </div>
        </div>
      </section>
    </div>
  );
}
