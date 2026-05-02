import { useEffect, useState } from "react";

import { api } from "../api/client";
import type { RecentUsageRow, UsageDailyRow } from "../api/types";
import { LineChart } from "../components/LineChart";
import { formatDateTime, formatInt, formatUsd } from "../lib/format";

const ranges = ["24h", "7d", "30d"] as const;

export default function Usage() {
  const [range, setRange] = useState<(typeof ranges)[number]>("7d");
  const [daily, setDaily] = useState<UsageDailyRow[]>([]);
  const [recent, setRecent] = useState<RecentUsageRow[]>([]);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    Promise.all([api.usageDaily(range), api.recentUsage(25, 0)])
      .then(([dailyResp, recentResp]) => {
        if (!cancelled) {
          setDaily(dailyResp.rows);
          setRecent(recentResp.rows);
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
  }, [range]);

  if (error) {
    return <div className="text-rose-400">Unable to load usage: {error}</div>;
  }

  const costByDay = new Map<string, number>();
  for (const row of daily) {
    const day = new Date(row.day).toLocaleDateString();
    costByDay.set(day, (costByDay.get(day) || 0) + row.cost_usd);
  }

  return (
    <div className="space-y-8">
      <section className="flex flex-col gap-4 md:flex-row md:items-end md:justify-between">
        <div className="space-y-2">
          <div className="text-xs uppercase tracking-[0.25em] text-amber-400">Usage</div>
          <h1 className="text-3xl font-semibold text-stone-100">Cost and request history</h1>
        </div>
        <div className="flex flex-wrap gap-2">
          {ranges.map((item) => (
            <button
              key={item}
              type="button"
              className={`rounded-full px-4 py-2 text-sm transition ${item === range ? "bg-amber-400 text-stone-950" : "border border-stone-700 text-stone-300 hover:border-stone-500"}`}
              onClick={() => setRange(item)}
            >
              {item}
            </button>
          ))}
        </div>
      </section>

      <section>
        <div className="mb-3 text-sm font-medium text-stone-200">Spend over time</div>
        <LineChart
          points={Array.from(costByDay.entries()).map(([label, value]) => ({
            label,
            value
          }))}
          emptyLabel="No usage data for this range"
        />
      </section>

      <section className="rounded-3xl border border-stone-800/80 bg-black/20 p-5">
        <div className="text-sm font-medium text-stone-200">Recent rows</div>
        <div className="mt-4 overflow-x-auto">
          <table className="min-w-full text-left text-sm">
            <thead className="text-stone-500">
              <tr>
                <th className="pb-3 pr-4 font-medium">Model</th>
                <th className="pb-3 pr-4 font-medium">Tokens</th>
                <th className="pb-3 pr-4 font-medium">Cost</th>
                <th className="pb-3 pr-4 font-medium">Latency</th>
                <th className="pb-3 pr-4 font-medium">Status</th>
                <th className="pb-3 font-medium">Created</th>
              </tr>
            </thead>
            <tbody className="text-stone-300">
              {recent.map((row) => (
                <tr key={row.id} className="border-t border-stone-900/80">
                  <td className="py-3 pr-4">{row.model}</td>
                  <td className="py-3 pr-4">{formatInt(row.input_tokens + row.output_tokens)}</td>
                  <td className="py-3 pr-4 font-mono">{formatUsd(row.cost_usd)}</td>
                  <td className="py-3 pr-4">{row.latency_ms} ms</td>
                  <td className="py-3 pr-4">{row.status}</td>
                  <td className="py-3">{formatDateTime(row.created_at)}</td>
                </tr>
              ))}
            </tbody>
          </table>
          {recent.length === 0 ? <div className="pt-4 text-sm text-stone-500">No usage rows yet.</div> : null}
        </div>
      </section>
    </div>
  );
}
