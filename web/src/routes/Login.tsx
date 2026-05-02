import { Link, useSearchParams } from "react-router-dom";

import { useMe } from "../hooks/useMe";

export default function Login() {
  const { me, loading } = useMe();
  const [params] = useSearchParams();
  const next = params.get("next") || "/app";

  if (loading) {
    return <div className="text-stone-400">Checking session...</div>;
  }

  if (me) {
    return (
      <div className="max-w-2xl space-y-4">
        <h1 className="text-3xl font-semibold text-stone-100">You are already signed in</h1>
        <p className="text-stone-400">Continue to your dashboard or jump back to the public metrics page.</p>
        <div className="flex gap-3">
          <Link to={next} className="rounded-full bg-[#d4a843] px-5 py-3 text-sm font-medium text-stone-950 transition hover:bg-[#e0b44e]">
            Go to app
          </Link>
          <Link to="/metrics" className="rounded-full border border-white/20 px-5 py-3 text-sm text-stone-300 transition hover:border-white/40 hover:text-white">
            Public metrics
          </Link>
        </div>
      </div>
    );
  }

  return (
    <div className="grid gap-6 lg:grid-cols-[1.2fr_0.8fr]">
      <section className="space-y-4">
        <div className="text-[11px] uppercase tracking-widest text-amber-400/60">Dashboard auth</div>
        <h1 className="text-3xl font-semibold text-stone-100">Sign in with GitHub</h1>
        <p className="max-w-xl text-sm leading-6 text-stone-400">
          The development flow uses GitHub OAuth for dashboard sessions. If OAuth is not configured in your local env, this button will return a 503 and the rest of the stack still remains usable for API and public metrics work.
        </p>
        <div className="flex flex-wrap gap-3">
          <a href="/api/auth/github" className="rounded-full bg-[#d4a843] px-5 py-3 text-sm font-medium text-stone-950 transition hover:bg-[#e0b44e]">
            Continue with GitHub
          </a>
          <Link to="/" className="rounded-full border border-white/20 px-5 py-3 text-sm text-stone-300 transition hover:border-white/40 hover:text-white">
            Back home
          </Link>
        </div>
      </section>

      <aside className="rounded-xl border border-white/[0.07] bg-white/[0.03] p-6">
        <div className="text-sm font-medium text-stone-200">Local dev notes</div>
        <ul className="mt-4 space-y-3 text-sm leading-6 text-stone-400">
          <li>Backend: `docker compose -f deploy/docker-compose.dev.yml up --build`</li>
          <li>Frontend: `cd web && npm run dev`</li>
          <li>OAuth env vars are optional for startup, but required for the sign-in flow itself.</li>
        </ul>
      </aside>
    </div>
  );
}
