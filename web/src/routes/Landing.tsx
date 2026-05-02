import { Link } from "react-router-dom";

import { useMe } from "../hooks/useMe";

export default function Landing() {
  const { me } = useMe();

  return (
    <div className="space-y-16">
      <section className="grid gap-10 lg:grid-cols-[1.4fr_0.9fr]">
        <div className="space-y-6">
          <div className="text-[11px] uppercase tracking-widest text-amber-400/60">Self-hosted AI gateway</div>
          <h1 className="max-w-3xl text-5xl font-semibold leading-[1.15] tracking-tight text-stone-50">
            OpenAI-compatible completions with real quota enforcement.
          </h1>
          <p className="max-w-xl text-base leading-7 text-stone-400">
            Hand out API keys, enforce spend quotas, and route to Groq, Gemini, or Together AI — all behind one familiar API surface.
          </p>
          <div className="flex flex-wrap gap-3 pt-1">
            <Link
              to="/metrics"
              className="rounded-full bg-[#d4a843] px-5 py-2.5 text-sm font-medium text-stone-950 transition hover:bg-[#e0b44e]"
            >
              Live metrics
            </Link>
            {me ? (
              <Link
                to="/app"
                className="rounded-full border border-white/20 px-5 py-2.5 text-sm text-stone-300 transition hover:border-white/40 hover:text-white"
              >
                Go to dashboard
              </Link>
            ) : (
              <Link
                to="/login"
                className="rounded-full border border-white/20 px-5 py-2.5 text-sm text-stone-300 transition hover:border-white/40 hover:text-white"
              >
                Sign in
              </Link>
            )}
          </div>
        </div>

        <div className="rounded-xl border border-white/[0.06] bg-[#0d1017] p-5 shadow-[0_20px_60px_rgba(0,0,0,0.4)]">
          <div className="mb-3 flex items-center gap-2">
            <span className="h-2.5 w-2.5 rounded-full bg-stone-700" />
            <span className="font-mono text-xs text-stone-500">quick start</span>
          </div>
          <pre className="overflow-x-auto whitespace-pre-wrap font-mono text-[0.8rem] leading-6 text-stone-300">{`curl -X POST http://localhost:8080/v1/chat/completions \\
  -H "Authorization: Bearer ai_live_xxx" \\
  -H "Content-Type: application/json" \\
  -d '{
    "model": "groq/llama-3.3-70b",
    "messages": [
      {"role": "user", "content": "hello"}
    ]
  }'`}</pre>
        </div>
      </section>

      <section className="grid gap-4 md:grid-cols-3">
        <div className="rounded-xl border border-white/[0.07] bg-white/[0.03] p-5 transition-colors hover:border-white/[0.14]">
          <div className="mb-3 text-amber-400/70 text-xl">⚡</div>
          <h2 className="text-sm font-semibold text-stone-100">Quota-aware by design</h2>
          <p className="mt-2 text-sm leading-6 text-stone-500">Pre-flight reservation and post-flight reconciliation so limits track real spend, not just request counts.</p>
        </div>
        <div className="rounded-xl border border-white/[0.07] bg-white/[0.03] p-5 transition-colors hover:border-white/[0.14]">
          <div className="mb-3 text-amber-400/70 text-xl">🔀</div>
          <h2 className="text-sm font-semibold text-stone-100">Multi-provider routing</h2>
          <p className="mt-2 text-sm leading-6 text-stone-500">One API surface routes to Groq, Gemini, and Together AI. Swap providers without touching your client code.</p>
        </div>
        <div className="rounded-xl border border-white/[0.07] bg-white/[0.03] p-5 transition-colors hover:border-white/[0.14]">
          <div className="mb-3 text-amber-400/70 text-xl">🗝️</div>
          <h2 className="text-sm font-semibold text-stone-100">Key management built in</h2>
          <p className="mt-2 text-sm leading-6 text-stone-500">Issue and revoke keys, view per-key usage, and inspect quota headroom — all from the dashboard.</p>
        </div>
      </section>
    </div>
  );
}
