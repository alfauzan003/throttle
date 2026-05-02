import { type FormEvent, useEffect, useState } from "react";

import { api } from "../api/client";
import type { ApiKey, CreatedKey } from "../api/types";
import { KeyCreatedModal } from "../components/KeyCreatedModal";
import { formatDateTime } from "../lib/format";

export default function Keys() {
  const [keys, setKeys] = useState<ApiKey[]>([]);
  const [name, setName] = useState("default");
  const [createdKey, setCreatedKey] = useState<CreatedKey | null>(null);
  const [error, setError] = useState<string | null>(null);
  const [busy, setBusy] = useState(false);

  async function refresh() {
    const resp = await api.listKeys();
    setKeys(resp.keys);
  }

  useEffect(() => {
    void refresh().catch((err) => setError(String(err)));
  }, []);

  async function handleCreate(e: FormEvent<HTMLFormElement>) {
    e.preventDefault();
    setBusy(true);
    try {
      const next = await api.createKey(name.trim() || "default");
      setCreatedKey(next);
      setName("default");
      await refresh();
      setError(null);
    } catch (err) {
      setError(String(err));
    } finally {
      setBusy(false);
    }
  }

  async function handleRevoke(id: number) {
    setBusy(true);
    try {
      await api.revokeKey(id);
      await refresh();
      setError(null);
    } catch (err) {
      setError(String(err));
    } finally {
      setBusy(false);
    }
  }

  return (
    <div className="space-y-8">
      <section className="space-y-2">
        <div className="text-xs uppercase tracking-[0.25em] text-amber-400">API keys</div>
        <h1 className="text-3xl font-semibold text-stone-100">Create and revoke gateway credentials</h1>
        <p className="text-sm text-stone-400">Keys are shown in full only once. After creation, the dashboard keeps only the prefix and last 4 for display.</p>
      </section>

      <section className="rounded-3xl border border-stone-800/80 bg-black/20 p-5">
        <form className="flex flex-col gap-4 md:flex-row md:items-end" onSubmit={handleCreate}>
          <label className="flex-1">
            <div className="mb-2 text-sm text-stone-300">Key name</div>
            <input
              value={name}
              onChange={(e) => setName(e.target.value)}
              className="w-full rounded-2xl border border-stone-700 bg-black/30 px-4 py-3 text-stone-100 outline-none transition focus:border-amber-400"
              placeholder="default"
            />
          </label>
          <button type="submit" disabled={busy} className="rounded-full bg-amber-400 px-5 py-3 text-sm font-medium text-stone-950 transition hover:bg-amber-300 disabled:opacity-60">
            {busy ? "Working..." : "Create key"}
          </button>
        </form>
        {error ? <div className="mt-4 text-sm text-rose-400">{error}</div> : null}
      </section>

      <section className="rounded-3xl border border-stone-800/80 bg-black/20 p-5">
        <div className="text-sm font-medium text-stone-200">Existing keys</div>
        <div className="mt-4 overflow-x-auto">
          <table className="min-w-full text-left text-sm">
            <thead className="text-stone-500">
              <tr>
                <th className="pb-3 pr-4 font-medium">Name</th>
                <th className="pb-3 pr-4 font-medium">Prefix</th>
                <th className="pb-3 pr-4 font-medium">Last 4</th>
                <th className="pb-3 pr-4 font-medium">Created</th>
                <th className="pb-3 font-medium">Action</th>
              </tr>
            </thead>
            <tbody className="text-stone-300">
              {keys.map((key) => (
                <tr key={key.id} className="border-t border-stone-900/80">
                  <td className="py-3 pr-4">{key.name}</td>
                  <td className="py-3 pr-4 font-mono">{key.prefix}</td>
                  <td className="py-3 pr-4 font-mono">{key.last4}</td>
                  <td className="py-3 pr-4">{formatDateTime(key.created_at)}</td>
                  <td className="py-3">
                    {key.revoked ? (
                      <span className="text-stone-500">revoked</span>
                    ) : (
                      <button type="button" className="text-rose-300 transition hover:text-rose-200" onClick={() => void handleRevoke(key.id)}>
                        revoke
                      </button>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
          {keys.length === 0 ? <div className="pt-4 text-sm text-stone-500">No keys yet.</div> : null}
        </div>
      </section>

      {createdKey ? <KeyCreatedModal createdKey={createdKey} onClose={() => setCreatedKey(null)} /> : null}
    </div>
  );
}
