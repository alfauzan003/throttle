import { useEffect, useState } from "react";

import { api } from "../api/client";
import type { QuotasResponse } from "../api/types";

export default function Quotas() {
  const [data, setData] = useState<QuotasResponse | null>(null);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let cancelled = false;
    api
      .quotas()
      .then((resp) => {
        if (!cancelled) {
          setData(resp);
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
    return <div className="text-rose-400">Unable to load quotas: {error}</div>;
  }

  return (
    <div className="space-y-8">
      <section className="space-y-2">
        <div className="text-xs uppercase tracking-[0.25em] text-amber-400">Quotas</div>
        <h1 className="text-3xl font-semibold text-stone-100">Remaining capacity across your keys</h1>
      </section>

      <section className="grid gap-4 md:grid-cols-2">
        {(data?.rules || []).map((rule) => (
          <div key={rule.name} className="rounded-3xl border border-stone-800/80 bg-black/20 p-5">
            <div className="text-sm text-stone-300">{rule.name}</div>
            <div className="mt-2 font-mono text-3xl text-stone-100">{rule.remaining.toFixed(4)}</div>
            <div className="mt-2 text-xs text-stone-500">Reset at {new Date(rule.reset_at_ms).toLocaleString()}</div>
          </div>
        ))}
        {data?.rules?.length === 0 ? <div className="text-sm text-stone-500">No aggregate rules available yet.</div> : null}
      </section>

      <section className="rounded-3xl border border-stone-800/80 bg-black/20 p-5">
        <div className="text-sm font-medium text-stone-200">Per-key breakdown</div>
        <div className="mt-4 space-y-4">
          {(data?.keys || []).map((key) => (
            <div key={key.key_id} className="rounded-2xl border border-stone-800 bg-black/20 p-4">
              <div className="flex flex-wrap items-center justify-between gap-3">
                <div>
                  <div className="text-sm text-stone-200">{key.name}</div>
                  <div className="font-mono text-xs text-stone-500">
                    {key.prefix}...{key.last4}
                  </div>
                </div>
              </div>
              <div className="mt-4 grid gap-3 md:grid-cols-2">
                {key.rules.map((rule) => (
                  <div key={rule.name} className="rounded-2xl border border-stone-800/80 p-3">
                    <div className="text-xs uppercase tracking-[0.2em] text-stone-500">{rule.name}</div>
                    <div className="mt-2 font-mono text-xl text-stone-100">{rule.remaining.toFixed(4)}</div>
                  </div>
                ))}
              </div>
            </div>
          ))}
          {(data?.keys || []).length === 0 ? <div className="text-sm text-stone-500">No key-specific quota data yet.</div> : null}
        </div>
      </section>
    </div>
  );
}
