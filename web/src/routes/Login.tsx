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
          <Link to={next} className="rounded-full bg-amber-400 px-5 py-3 text-sm font-medium text-stone-950">
            Go to app
          </Link>
          <Link to="/metrics" className="rounded-full border border-stone-700 px-5 py-3 text-sm text-stone-200">
            Public metrics
          </Link>
        </div>
      </div>
    );
  }

  return (
    <div className="grid gap-6 lg:grid-cols-[1.2fr_0.8fr]">
      <section className="space-y-4">
        <div className="text-xs uppercase tracking-[0.25em] text-amber-400">Dashboard auth</div>
        <h1 className="text-3xl font-semibold text-stone-100">Sign in with GitHub</h1>
        <p className="max-w-xl text-sm leading-6 text-stone-400">
          The development flow uses GitHub OAuth for dashboard sessions. If OAuth is not configured in your local env, this button will return a 503 and the rest of the stack still remains usable for API and public metrics work.
        </p>
        <div className="flex flex-wrap gap-3">
          <a href="/api/auth/github" className="rounded-full bg-amber-400 px-5 py-3 text-sm font-medium text-stone-950 transition hover:bg-amber-300">
            Continue with GitHub
          </a>
          <Link to="/" className="rounded-full border border-stone-700 px-5 py-3 text-sm text-stone-200">
            Back home
          </Link>
        </div>
      </section>

      <aside className="rounded-3xl border border-stone-800/80 bg-black/25 p-6">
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
