import { BarChart } from "../components/BarChart";
import { DonutChart } from "../components/DonutChart";
import { LineChart } from "../components/LineChart";
import { MetricTile } from "../components/MetricTile";
import { api } from "../api/client";
import { usePolling } from "../hooks/usePolling";
import { formatInt, formatShortTime } from "../lib/format";

export default function PublicMetrics() {
  const { data, error, loading } = usePolling(api.publicMetrics, 2000);

  if (loading) {
    return <div className="text-stone-400">Loading public metrics...</div>;
  }
  if (error) {
    return <div className="text-rose-400">Unable to load metrics: {error}</div>;
  }
  if (!data) {
    return <div className="text-stone-400">No public metrics yet.</div>;
  }

  const totalChecks = data.allow_count + data.deny_count;
  const allowRatio = totalChecks === 0 ? 0 : (data.allow_count / totalChecks) * 100;

  return (
    <div className="space-y-8">
      <section className="space-y-2">
        <div className="text-[11px] uppercase tracking-widest text-amber-400/60">Public read-only dashboard</div>
        <h1 className="text-3xl font-semibold text-stone-100">Live gateway activity</h1>
        <p className="max-w-2xl text-sm leading-6 text-stone-400">This view intentionally exposes only aggregates: no usernames, no API keys, and no request bodies.</p>
      </section>

      <section className="grid gap-4 md:grid-cols-2 xl:grid-cols-4">
        <MetricTile title="P50 latency" value={formatShortTime(data.p50_ms)} />
        <MetricTile title="P99 latency" value={formatShortTime(data.p99_ms)} />
        <MetricTile title="Allow ratio" value={`${allowRatio.toFixed(1)}%`} hint={`${formatInt(data.allow_count)} allow / ${formatInt(data.deny_count)} deny`} />
        <MetricTile title="Total checks" value={formatInt(totalChecks)} hint="Last 24 hours" />
      </section>

      <section className="grid gap-4 lg:grid-cols-2">
        <div>
          <div className="mb-3 text-sm font-medium text-stone-200">Requests per second</div>
          <LineChart
            points={data.requests_per_sec.map((point) => ({
              label: new Date(point.ts).toLocaleTimeString([], { hour: "2-digit", minute: "2-digit" }),
              value: point.value
            }))}
            emptyLabel="No recent traffic"
          />
        </div>

        <div>
          <div className="mb-3 text-sm font-medium text-stone-200">Allow vs deny</div>
          <DonutChart
            centerLabel="checks"
            slices={[
              { label: "allow", value: data.allow_count, color: "#d4a843" },
              { label: "deny", value: data.deny_count, color: "#ef4444" }
            ]}
          />
        </div>
      </section>

      <section>
        <div className="mb-3 text-sm font-medium text-stone-200">Top models by request count</div>
        <BarChart rows={data.top_models.map((row) => ({ label: row.model, value: row.count }))} emptyLabel="No model traffic yet" />
      </section>
    </div>
  );
}
