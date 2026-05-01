# Throttle Dashboard + Deploy Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the React + Vite + Tailwind dashboard SPA serving 7 routes; ship a production-shape Dockerfile; deploy the full Throttle stack (gateway, limiter, Redis, Postgres, dashboard) to a Linux VPS via docker-compose; expose the public read-only metrics page over plain HTTP.

**Architecture:** Static SPA built with Vite, served by Caddy from `/var/lib/throttle/dashboard/dist` on the VPS. Caddy reverse-proxies `/api/*`, `/v1/*`, `/healthz` to the gateway and serves the dashboard for everything else. Plain HTTP only — no TLS in this plan (consequence of locked decision: IP-only, no domain). Production runs **without GitHub OAuth** (HTTPS-required); dashboard auth path uses an admin-issued key issuance flow instead. The dev mode (`npm run dev`) still talks to a local gateway with full OAuth.

**Tech Stack:** Node 20+, React 18, Vite 5, Tailwind 3, React Router 6, Recharts 2, plain `fetch` (no TanStack Query, per locked decision). Caddy 2 as the front proxy on the VPS. Ubuntu 22.04+ assumed for deployment.

**Spec:** [docs/superpowers/specs/2026-05-01-throttle-design.md](../specs/2026-05-01-throttle-design.md)

**Depends on:** Plans 1 and 2 complete and tagged. Limiter on `:8081`, gateway on `:8080`, both reachable from the dashboard's origin.

**Locked decisions for this plan:**
- 7 dashboard routes: `/`, `/metrics`, `/login`, `/app`, `/app/keys`, `/app/usage`, `/app/quotas`.
- Plain `fetch` + `useEffect`; no TanStack Query.
- Recharts for charts.
- Generic Ubuntu 22.04+ VPS recipe; user adapts to actual box.
- No domain, no TLS, plain HTTP — OAuth disabled in prod.
- Production key issuance: admin-only endpoint guarded by `ADMIN_TOKEN` env var. The maintainer SSHes in and `curl`s the endpoint to mint demo keys for people who email them. The spec already chose "private API keys handed out by maintainer" — this is the mechanism.

---

## File Structure

```
web/
  package.json
  package-lock.json
  vite.config.ts
  tailwind.config.js
  postcss.config.js
  tsconfig.json
  index.html
  .env.development
  .env.production
  src/
    main.tsx
    App.tsx
    routes/
      Landing.tsx
      PublicMetrics.tsx
      Login.tsx
      AppHome.tsx
      Keys.tsx
      Usage.tsx
      Quotas.tsx
    components/
      Layout.tsx
      ProtectedRoute.tsx
      KeyCreatedModal.tsx
      MetricTile.tsx
      LineChart.tsx
      DonutChart.tsx
      BarChart.tsx
    api/
      client.ts                          # fetch wrapper
      types.ts
    hooks/
      useMe.ts
      usePolling.ts
    lib/
      format.ts                          # money, dates, durations
    styles/
      index.css                          # tailwind base + custom

deploy/
  Dockerfile.dashboard                   # builds the SPA, copies dist into nginx-distroless
  Dockerfile.gateway                     # already exists from Plan 2E (referenced here)
  Dockerfile.limiter                     # already exists from Plan 1
  docker-compose.prod.yml                # production compose
  Caddyfile                              # reverse proxy config
  .env.example

scripts/
  deploy.sh                              # SSH-based deploy script (push image tarballs, restart compose)
  vps-bootstrap.sh                       # one-shot setup: docker, firewall, throttle user

internal/gateway/server/
  admin.go                               # POST /api/admin/issue-key (replaces OAuth in prod)
  admin_test.go
```

This plan is **18 tasks** across three sub-plans. Each ends with something demonstrable:

- **Plan 3A: Dashboard SPA** (Tasks 1–9) — ends with `npm run dev` showing all 7 working routes against the dev gateway
- **Plan 3B: Production auth path + dashboard build** (Tasks 10–13) — admin key issuance endpoint replaces OAuth in prod; dashboard builds to static files
- **Plan 3C: Deploy** (Tasks 14–18) — production docker-compose, Caddyfile, deploy script, ship to VPS

---

# Plan 3A: Dashboard SPA

## Task 1: Initialize Vite + React + Tailwind + Router

**Files:**
- Create: `web/package.json`, `web/vite.config.ts`, `web/tsconfig.json`, `web/tailwind.config.js`, `web/postcss.config.js`, `web/index.html`, `web/src/main.tsx`, `web/src/App.tsx`, `web/src/styles/index.css`
- Modify: `.gitignore`

- [ ] **Step 1: Scaffold with Vite**

```bash
cd web
npm create vite@latest . -- --template react-ts
```

(Pick "Yes" if asked to overwrite — the directory has nothing yet.)

Run: `npm install`

- [ ] **Step 2: Add Tailwind**

```bash
npm install -D tailwindcss@3 postcss autoprefixer
npx tailwindcss init -p
```

- [ ] **Step 3: Configure Tailwind**

Replace `web/tailwind.config.js`:

```javascript
/** @type {import('tailwindcss').Config} */
export default {
  content: ['./index.html', './src/**/*.{ts,tsx}'],
  theme: {
    extend: {
      fontFamily: {
        mono: ['ui-monospace', 'SFMono-Regular', 'Menlo', 'monospace'],
      },
    },
  },
  plugins: [],
};
```

Replace `web/src/index.css` (or `web/src/styles/index.css` — move it there for organization):

```css
@tailwind base;
@tailwind components;
@tailwind utilities;

:root {
  color-scheme: dark;
}

html, body, #root {
  height: 100%;
}

body {
  background: #0b0d10;
  color: #e6e6e6;
  -webkit-font-smoothing: antialiased;
}
```

Move the CSS to `src/styles/index.css` and update `src/main.tsx` import accordingly:

```typescript
import './styles/index.css';
```

- [ ] **Step 4: Install router**

Run: `npm install react-router-dom@6`

- [ ] **Step 5: Set up routing scaffolding**

Replace `web/src/App.tsx`:

```typescript
import { BrowserRouter, Routes, Route } from 'react-router-dom';

import Landing from './routes/Landing';
import PublicMetrics from './routes/PublicMetrics';
import Login from './routes/Login';
import AppHome from './routes/AppHome';
import Keys from './routes/Keys';
import Usage from './routes/Usage';
import Quotas from './routes/Quotas';
import Layout from './components/Layout';
import ProtectedRoute from './components/ProtectedRoute';

export default function App() {
  return (
    <BrowserRouter>
      <Routes>
        <Route element={<Layout />}>
          <Route path="/" element={<Landing />} />
          <Route path="/metrics" element={<PublicMetrics />} />
          <Route path="/login" element={<Login />} />
          <Route element={<ProtectedRoute />}>
            <Route path="/app" element={<AppHome />} />
            <Route path="/app/keys" element={<Keys />} />
            <Route path="/app/usage" element={<Usage />} />
            <Route path="/app/quotas" element={<Quotas />} />
          </Route>
        </Route>
      </Routes>
    </BrowserRouter>
  );
}
```

Create `web/src/components/Layout.tsx`:

```typescript
import { Link, Outlet, useLocation } from 'react-router-dom';

export default function Layout() {
  const loc = useLocation();
  const inApp = loc.pathname.startsWith('/app');
  return (
    <div className="min-h-full flex flex-col">
      <header className="border-b border-zinc-800 px-6 py-3 flex items-center gap-6">
        <Link to="/" className="font-mono font-bold tracking-tight">throttle</Link>
        <nav className="flex gap-4 text-sm text-zinc-400">
          <Link to="/metrics" className="hover:text-zinc-100">metrics</Link>
          <a href="https://github.com" className="hover:text-zinc-100">github</a>
        </nav>
        <div className="ml-auto text-sm">
          {inApp ? (
            <nav className="flex gap-4 text-zinc-400">
              <Link to="/app" className="hover:text-zinc-100">home</Link>
              <Link to="/app/keys" className="hover:text-zinc-100">keys</Link>
              <Link to="/app/usage" className="hover:text-zinc-100">usage</Link>
              <Link to="/app/quotas" className="hover:text-zinc-100">quotas</Link>
            </nav>
          ) : (
            <Link to="/login" className="hover:text-zinc-100">sign in</Link>
          )}
        </div>
      </header>
      <main className="flex-1 px-6 py-8 max-w-6xl w-full mx-auto">
        <Outlet />
      </main>
    </div>
  );
}
```

Create stub route components — each returns a one-line placeholder for now:

`web/src/routes/Landing.tsx`:

```typescript
export default function Landing() {
  return <div>landing — TBD in Task 4</div>;
}
```

Create five more identical-shape stubs: `PublicMetrics.tsx`, `Login.tsx`, `AppHome.tsx`, `Keys.tsx`, `Usage.tsx`, `Quotas.tsx`. Each returns its name.

Create `web/src/components/ProtectedRoute.tsx`:

```typescript
import { Outlet } from 'react-router-dom';

// Stub — real auth check lands in Task 5.
export default function ProtectedRoute() {
  return <Outlet />;
}
```

- [ ] **Step 6: Add .gitignore for web/**

Append to `.gitignore`:

```
# web
web/node_modules/
web/dist/
web/.vite/
```

- [ ] **Step 7: Add Vite proxy for dev**

Replace `web/vite.config.ts`:

```typescript
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

export default defineConfig({
  plugins: [react()],
  server: {
    port: 5173,
    proxy: {
      '/api': 'http://localhost:8080',
      '/v1': 'http://localhost:8080',
      '/healthz': 'http://localhost:8080',
    },
  },
});
```

- [ ] **Step 8: Verify dev server runs**

Run: `npm run dev`

Open `http://localhost:5173`. Expected: dark page with "throttle" header, "landing — TBD" body. Click each nav link and verify all 7 routes render their stubs without errors.

Stop the server.

- [ ] **Step 9: Commit**

```bash
git add web/ .gitignore
git commit -m "feat(dashboard): scaffold Vite + React + Tailwind + Router with 7-route shell"
```

---

## Task 2: API client + types

**Files:**
- Create: `web/src/api/types.ts`
- Create: `web/src/api/client.ts`

- [ ] **Step 1: Define types**

Create `web/src/api/types.ts`:

```typescript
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
  plain: string;       // shown ONCE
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
  status: 'ok' | 'denied' | 'upstream_error';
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

export interface QuotasResponse {
  rules: QuotaRule[];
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
  constructor(public status: number, public bodyText: string) {
    super(`api ${status}: ${bodyText}`);
  }
}
```

- [ ] **Step 2: Implement client**

Create `web/src/api/client.ts`:

```typescript
import { ApiError, ApiKey, CreatedKey, Me, PublicMetrics, QuotasResponse, RecentUsageRow, UsageDailyRow } from './types';

async function call<T>(
  path: string,
  init: RequestInit = {},
): Promise<T> {
  const res = await fetch(path, {
    credentials: 'include',
    ...init,
    headers: { 'content-type': 'application/json', ...(init.headers ?? {}) },
  });
  if (!res.ok) {
    const text = await res.text().catch(() => '');
    throw new ApiError(res.status, text);
  }
  if (res.status === 204) return undefined as T;
  return (await res.json()) as T;
}

export const api = {
  me: () => call<Me>('/api/me'),

  listKeys: () => call<{ keys: ApiKey[] }>('/api/keys'),
  createKey: (name: string) =>
    call<CreatedKey>('/api/keys', { method: 'POST', body: JSON.stringify({ name }) }),
  revokeKey: (id: number) =>
    call<void>(`/api/keys/${id}`, { method: 'DELETE' }),

  usageDaily: (range: '24h' | '7d' | '30d') =>
    call<{ rows: UsageDailyRow[] }>(`/api/usage?range=${range}`),
  recentUsage: (limit = 50, offset = 0) =>
    call<{ rows: RecentUsageRow[] }>(`/api/usage/recent?limit=${limit}&offset=${offset}`),

  quotas: () => call<QuotasResponse>('/api/quotas'),

  publicMetrics: () => call<PublicMetrics>('/api/public/metrics'),

  logout: () => call<void>('/api/auth/logout', { method: 'POST' }),
};
```

- [ ] **Step 3: Build to verify**

Run: `npm run build`

Expected: clean TypeScript build.

- [ ] **Step 4: Commit**

```bash
git add web/src/api/
git commit -m "feat(dashboard): typed API client"
```

---

## Task 3: useMe hook + ProtectedRoute

**Files:**
- Create: `web/src/hooks/useMe.ts`
- Modify: `web/src/components/ProtectedRoute.tsx`

- [ ] **Step 1: Implement useMe**

Create `web/src/hooks/useMe.ts`:

```typescript
import { useEffect, useState } from 'react';
import { api } from '../api/client';
import type { Me } from '../api/types';
import { ApiError } from '../api/types';

interface State {
  me: Me | null;
  loading: boolean;
  error: string | null;
}

let cached: Me | null | undefined;

export function useMe(): State {
  const [state, setState] = useState<State>({ me: cached ?? null, loading: cached === undefined, error: null });

  useEffect(() => {
    if (cached !== undefined) return;
    let cancelled = false;
    api.me()
      .then(me => {
        cached = me;
        if (!cancelled) setState({ me, loading: false, error: null });
      })
      .catch(err => {
        if (err instanceof ApiError && err.status === 401) {
          cached = null;
          if (!cancelled) setState({ me: null, loading: false, error: null });
        } else {
          if (!cancelled) setState({ me: null, loading: false, error: String(err) });
        }
      });
    return () => { cancelled = true; };
  }, []);

  return state;
}

export function clearMeCache() {
  cached = undefined;
}
```

- [ ] **Step 2: Real ProtectedRoute**

Replace `web/src/components/ProtectedRoute.tsx`:

```typescript
import { Navigate, Outlet, useLocation } from 'react-router-dom';
import { useMe } from '../hooks/useMe';

export default function ProtectedRoute() {
  const { me, loading } = useMe();
  const loc = useLocation();
  if (loading) {
    return <div className="text-zinc-400">loading…</div>;
  }
  if (!me) {
    return <Navigate to={`/login?next=${encodeURIComponent(loc.pathname)}`} replace />;
  }
  return <Outlet />;
}
```

- [ ] **Step 3: Build**

Run: `npm run build`

Expected: clean.

- [ ] **Step 4: Commit**

```bash
git add web/src/hooks/ web/src/components/ProtectedRoute.tsx
git commit -m "feat(dashboard): useMe hook and real ProtectedRoute"
```

---

## Task 4: Public-facing routes — Landing, PublicMetrics, Login

**Files:**
- Modify: `web/src/routes/Landing.tsx`
- Modify: `web/src/routes/PublicMetrics.tsx`
- Modify: `web/src/routes/Login.tsx`
- Create: `web/src/components/MetricTile.tsx`
- Create: `web/src/hooks/usePolling.ts`

- [ ] **Step 1: Polling hook**

Create `web/src/hooks/usePolling.ts`:

```typescript
import { useEffect, useState, useRef } from 'react';

export function usePolling<T>(fetcher: () => Promise<T>, intervalMs: number) {
  const [data, setData] = useState<T | null>(null);
  const [error, setError] = useState<string | null>(null);
  const cancelled = useRef(false);

  useEffect(() => {
    cancelled.current = false;
    let timer: ReturnType<typeof setTimeout>;
    const tick = async () => {
      try {
        const v = await fetcher();
        if (!cancelled.current) {
          setData(v);
          setError(null);
        }
      } catch (e) {
        if (!cancelled.current) setError(String(e));
      } finally {
        if (!cancelled.current) timer = setTimeout(tick, intervalMs);
      }
    };
    tick();
    return () => {
      cancelled.current = true;
      clearTimeout(timer);
    };
  }, [intervalMs]);

  return { data, error };
}
```

- [ ] **Step 2: MetricTile**

Create `web/src/components/MetricTile.tsx`:

```typescript
import { ReactNode } from 'react';

interface Props {
  title: string;
  children: ReactNode;
}

export function MetricTile({ title, children }: Props) {
  return (
    <div className="border border-zinc-800 rounded p-4">
      <div className="text-xs uppercase tracking-wider text-zinc-500 mb-2">{title}</div>
      <div className="text-2xl font-mono">{children}</div>
    </div>
  );
}
```

- [ ] **Step 3: Landing page**

Replace `web/src/routes/Landing.tsx`:

```typescript
import { Link } from 'react-router-dom';

export default function Landing() {
  return (
    <div className="space-y-10">
      <section>
        <h1 className="text-4xl font-bold mb-3">Throttle</h1>
        <p className="text-zinc-300 max-w-2xl">
          A multi-provider AI gateway with a sub-millisecond rate limiter in front of it.
          OpenAI-compatible API. Dollar-cost quotas with two-phase reservation and reconciliation.
        </p>
      </section>

      <section className="space-y-3">
        <h2 className="text-xl font-semibold">Try it</h2>
        <pre className="bg-zinc-900 border border-zinc-800 rounded p-4 text-sm overflow-x-auto">
{`curl -s -X POST $THROTTLE_BASE/v1/chat/completions \\
  -H "Authorization: Bearer ai_live_xxx" \\
  -H "content-type: application/json" \\
  -d '{
    "model": "groq/llama-3.3-70b",
    "messages": [{"role": "user", "content": "hello"}]
  }'`}
        </pre>
        <p className="text-zinc-400 text-sm">
          Need a key? Email the maintainer.
          See <Link to="/metrics" className="underline">live metrics</Link>.
        </p>
      </section>

      <section className="space-y-2">
        <h2 className="text-xl font-semibold">Architecture</h2>
        <ul className="list-disc list-inside text-zinc-300 space-y-1 text-sm">
          <li>Standalone HTTP rate limiter (Go + Redis Lua)</li>
          <li>OpenAI-compatible LLM gateway routing to Groq, Gemini, Together AI</li>
          <li>Two-phase pre-flight reservation + post-flight reconciliation</li>
          <li>Per-rule fail-open vs fail-closed</li>
        </ul>
      </section>
    </div>
  );
}
```

- [ ] **Step 4: PublicMetrics page**

Replace `web/src/routes/PublicMetrics.tsx`:

```typescript
import { LineChart as ReLine, Line, XAxis, YAxis, ResponsiveContainer, Tooltip, BarChart, Bar, PieChart, Pie, Cell } from 'recharts';
import { api } from '../api/client';
import { usePolling } from '../hooks/usePolling';
import { MetricTile } from '../components/MetricTile';

export default function PublicMetrics() {
  const { data, error } = usePolling(api.publicMetrics, 2000);

  if (error) return <div className="text-red-400">error: {error}</div>;
  if (!data) return <div className="text-zinc-400">loading…</div>;

  const total = data.allow_count + data.deny_count || 1;
  const ratioData = [
    { name: 'allow', value: data.allow_count },
    { name: 'deny', value: data.deny_count },
  ];

  return (
    <div className="space-y-8">
      <section>
        <h1 className="text-2xl font-semibold mb-4">Live metrics</h1>
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3">
          <MetricTile title="p50 latency">{data.p50_ms.toFixed(2)} ms</MetricTile>
          <MetricTile title="p99 latency">{data.p99_ms.toFixed(2)} ms</MetricTile>
          <MetricTile title="allow ratio">{((data.allow_count / total) * 100).toFixed(1)}%</MetricTile>
          <MetricTile title="total checks">{total}</MetricTile>
        </div>
      </section>

      <section>
        <h2 className="text-lg font-semibold mb-2">Requests / sec (last 5 min)</h2>
        <div className="h-48 border border-zinc-800 rounded p-3">
          <ResponsiveContainer>
            <ReLine data={data.requests_per_sec.map(p => ({ ts: new Date(p.ts).toLocaleTimeString(), value: p.value }))}>
              <XAxis dataKey="ts" stroke="#52525b" tick={{ fontSize: 10 }} />
              <YAxis stroke="#52525b" tick={{ fontSize: 10 }} />
              <Tooltip contentStyle={{ background: '#18181b', border: '1px solid #27272a' }} />
              <Line type="monotone" dataKey="value" stroke="#a3e635" dot={false} strokeWidth={2} />
            </ReLine>
          </ResponsiveContainer>
        </div>
      </section>

      <section className="grid grid-cols-1 md:grid-cols-2 gap-6">
        <div>
          <h2 className="text-lg font-semibold mb-2">Allow vs deny</h2>
          <div className="h-48 border border-zinc-800 rounded p-3">
            <ResponsiveContainer>
              <PieChart>
                <Pie data={ratioData} dataKey="value" innerRadius={40} outerRadius={70}>
                  <Cell fill="#a3e635" />
                  <Cell fill="#f87171" />
                </Pie>
                <Tooltip contentStyle={{ background: '#18181b', border: '1px solid #27272a' }} />
              </PieChart>
            </ResponsiveContainer>
          </div>
        </div>
        <div>
          <h2 className="text-lg font-semibold mb-2">Top models</h2>
          <div className="h-48 border border-zinc-800 rounded p-3">
            <ResponsiveContainer>
              <BarChart data={data.top_models}>
                <XAxis dataKey="model" stroke="#52525b" tick={{ fontSize: 10 }} />
                <YAxis stroke="#52525b" tick={{ fontSize: 10 }} />
                <Tooltip contentStyle={{ background: '#18181b', border: '1px solid #27272a' }} />
                <Bar dataKey="count" fill="#a3e635" />
              </BarChart>
            </ResponsiveContainer>
          </div>
        </div>
      </section>
    </div>
  );
}
```

- [ ] **Step 5: Login page**

Replace `web/src/routes/Login.tsx`:

```typescript
import { useEffect } from 'react';
import { useSearchParams } from 'react-router-dom';
import { useMe } from '../hooks/useMe';

export default function Login() {
  const { me, loading } = useMe();
  const [params] = useSearchParams();
  const next = params.get('next') ?? '/app';

  useEffect(() => {
    if (!loading && me) {
      window.location.replace(next);
    }
  }, [me, loading, next]);

  return (
    <div className="max-w-md mx-auto space-y-6 text-center mt-12">
      <h1 className="text-2xl font-semibold">Sign in</h1>
      <a
        href={`/api/auth/github?next=${encodeURIComponent(next)}`}
        className="inline-block bg-zinc-100 text-zinc-900 px-4 py-2 rounded font-medium hover:bg-white"
      >
        Continue with GitHub
      </a>
      <p className="text-zinc-400 text-sm">
        OAuth requires a domain with HTTPS. On the public deployment, sign-in is disabled — email the maintainer for an API key.
      </p>
    </div>
  );
}
```

- [ ] **Step 6: Add Recharts**

Run: `npm install recharts`

- [ ] **Step 7: Build**

Run: `npm run build`

Expected: clean.

- [ ] **Step 8: Commit**

```bash
git add web/
git commit -m "feat(dashboard): landing, public metrics, login pages"
```

---

## Task 5: AppHome — overview page for signed-in users

**Files:**
- Modify: `web/src/routes/AppHome.tsx`

- [ ] **Step 1: Implement**

Replace `web/src/routes/AppHome.tsx`:

```typescript
import { useEffect, useState } from 'react';
import { Link } from 'react-router-dom';
import { api } from '../api/client';
import type { ApiKey, QuotasResponse, RecentUsageRow } from '../api/types';
import { useMe } from '../hooks/useMe';
import { MetricTile } from '../components/MetricTile';
import { fmtUSD } from '../lib/format';

export default function AppHome() {
  const { me } = useMe();
  const [keys, setKeys] = useState<ApiKey[]>([]);
  const [quotas, setQuotas] = useState<QuotasResponse | null>(null);
  const [recent, setRecent] = useState<RecentUsageRow[]>([]);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    Promise.all([
      api.listKeys(),
      api.quotas(),
      api.recentUsage(5),
    ])
      .then(([k, q, r]) => {
        setKeys(k.keys);
        setQuotas(q);
        setRecent(r.rows);
      })
      .catch(e => setError(String(e)));
  }, []);

  if (error) return <div className="text-red-400">error: {error}</div>;

  const activeKeys = keys.filter(k => !k.revoked).length;
  const dailySpend = quotas?.rules.find(r => r.name === 'llm_spend_daily');

  return (
    <div className="space-y-8">
      <h1 className="text-2xl font-semibold">Welcome, {me?.github_login}</h1>

      <section className="grid grid-cols-1 md:grid-cols-3 gap-3">
        <MetricTile title="active api keys">{activeKeys}</MetricTile>
        <MetricTile title="daily spend remaining">
          {dailySpend ? fmtUSD(dailySpend.remaining) : '—'}
        </MetricTile>
        <MetricTile title="recent requests">{recent.length}</MetricTile>
      </section>

      <section>
        <div className="flex items-center justify-between mb-3">
          <h2 className="text-lg font-semibold">Recent activity</h2>
          <Link to="/app/usage" className="text-sm underline text-zinc-400">view all →</Link>
        </div>
        {recent.length === 0 ? (
          <div className="text-zinc-500 text-sm">No requests yet. Try a curl from the landing page.</div>
        ) : (
          <table className="w-full text-sm">
            <thead className="text-zinc-500 text-left">
              <tr>
                <th className="py-1">when</th>
                <th>model</th>
                <th>tokens</th>
                <th className="text-right">cost</th>
              </tr>
            </thead>
            <tbody>
              {recent.map(row => (
                <tr key={row.id} className="border-t border-zinc-800">
                  <td className="py-2 font-mono text-xs">{new Date(row.created_at).toLocaleTimeString()}</td>
                  <td className="font-mono">{row.model}</td>
                  <td>{row.input_tokens + row.output_tokens}</td>
                  <td className="text-right font-mono">{fmtUSD(row.cost_usd)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </section>
    </div>
  );
}
```

- [ ] **Step 2: Format helper**

Create `web/src/lib/format.ts`:

```typescript
export function fmtUSD(n: number): string {
  if (n >= 1) return `$${n.toFixed(2)}`;
  if (n >= 0.01) return `$${n.toFixed(4)}`;
  return `$${n.toFixed(6)}`;
}

export function fmtRelativeMs(ms: number): string {
  const now = Date.now();
  const diff = ms - now;
  const abs = Math.abs(diff);
  if (abs < 60000) return diff > 0 ? `in ${Math.round(abs / 1000)}s` : `${Math.round(abs / 1000)}s ago`;
  if (abs < 3600000) return diff > 0 ? `in ${Math.round(abs / 60000)}m` : `${Math.round(abs / 60000)}m ago`;
  return new Date(ms).toLocaleString();
}
```

- [ ] **Step 3: Commit**

```bash
git add web/src/routes/AppHome.tsx web/src/lib/
git commit -m "feat(dashboard): app home with summary tiles and recent activity"
```

---

## Task 6: Keys page

**Files:**
- Modify: `web/src/routes/Keys.tsx`
- Create: `web/src/components/KeyCreatedModal.tsx`

- [ ] **Step 1: KeyCreatedModal**

Create `web/src/components/KeyCreatedModal.tsx`:

```typescript
import { useState } from 'react';
import type { CreatedKey } from '../api/types';

interface Props {
  created: CreatedKey;
  onClose: () => void;
}

export function KeyCreatedModal({ created, onClose }: Props) {
  const [copied, setCopied] = useState(false);
  return (
    <div className="fixed inset-0 bg-black/70 flex items-center justify-center z-50">
      <div className="bg-zinc-900 border border-zinc-700 rounded-lg p-6 max-w-lg w-full mx-4 space-y-4">
        <h2 className="text-lg font-semibold">Your new API key</h2>
        <div className="bg-amber-950 border border-amber-900 text-amber-200 text-sm p-3 rounded">
          Copy this now. It will not be shown again.
        </div>
        <div className="bg-zinc-950 border border-zinc-800 rounded p-3 font-mono text-sm break-all">
          {created.plain}
        </div>
        <div className="flex gap-2">
          <button
            onClick={() => {
              navigator.clipboard.writeText(created.plain);
              setCopied(true);
              setTimeout(() => setCopied(false), 1500);
            }}
            className="bg-zinc-100 text-zinc-900 px-3 py-1.5 rounded text-sm font-medium hover:bg-white"
          >
            {copied ? 'Copied!' : 'Copy'}
          </button>
          <button
            onClick={onClose}
            className="border border-zinc-700 px-3 py-1.5 rounded text-sm hover:bg-zinc-800"
          >
            I've copied it, close
          </button>
        </div>
      </div>
    </div>
  );
}
```

- [ ] **Step 2: Keys page**

Replace `web/src/routes/Keys.tsx`:

```typescript
import { useEffect, useState } from 'react';
import { api } from '../api/client';
import type { ApiKey, CreatedKey } from '../api/types';
import { KeyCreatedModal } from '../components/KeyCreatedModal';

export default function Keys() {
  const [keys, setKeys] = useState<ApiKey[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [creating, setCreating] = useState(false);
  const [name, setName] = useState('');
  const [created, setCreated] = useState<CreatedKey | null>(null);

  const reload = () => {
    api.listKeys()
      .then(r => setKeys(r.keys))
      .catch(e => setError(String(e)));
  };

  useEffect(reload, []);

  const onCreate = async (e: React.FormEvent) => {
    e.preventDefault();
    setCreating(true);
    try {
      const k = await api.createKey(name || 'default');
      setCreated(k);
      setName('');
      reload();
    } catch (e) {
      setError(String(e));
    } finally {
      setCreating(false);
    }
  };

  const onRevoke = async (id: number) => {
    if (!confirm('Revoke this key? Cannot be undone.')) return;
    try {
      await api.revokeKey(id);
      reload();
    } catch (e) {
      setError(String(e));
    }
  };

  return (
    <div className="space-y-6">
      <h1 className="text-2xl font-semibold">API Keys</h1>

      {error && <div className="text-red-400 text-sm">{error}</div>}

      <form onSubmit={onCreate} className="flex gap-2">
        <input
          value={name}
          onChange={e => setName(e.target.value)}
          placeholder="Key name (e.g., laptop)"
          className="bg-zinc-900 border border-zinc-700 rounded px-3 py-1.5 text-sm flex-1"
        />
        <button
          type="submit"
          disabled={creating}
          className="bg-zinc-100 text-zinc-900 px-4 py-1.5 rounded text-sm font-medium disabled:opacity-50"
        >
          {creating ? 'Creating…' : 'Create key'}
        </button>
      </form>

      <table className="w-full text-sm">
        <thead className="text-zinc-500 text-left">
          <tr>
            <th className="py-1">name</th>
            <th>key</th>
            <th>created</th>
            <th>status</th>
            <th></th>
          </tr>
        </thead>
        <tbody>
          {keys.map(k => (
            <tr key={k.id} className="border-t border-zinc-800">
              <td className="py-2">{k.name}</td>
              <td className="font-mono text-xs">{k.prefix}…{k.last4}</td>
              <td className="text-xs text-zinc-400">{new Date(k.created_at).toLocaleDateString()}</td>
              <td>{k.revoked ? <span className="text-red-400">revoked</span> : <span className="text-emerald-400">active</span>}</td>
              <td className="text-right">
                {!k.revoked && (
                  <button
                    onClick={() => onRevoke(k.id)}
                    className="text-red-400 text-xs hover:underline"
                  >
                    revoke
                  </button>
                )}
              </td>
            </tr>
          ))}
          {keys.length === 0 && (
            <tr>
              <td colSpan={5} className="py-6 text-center text-zinc-500 text-sm">
                No keys yet.
              </td>
            </tr>
          )}
        </tbody>
      </table>

      {created && <KeyCreatedModal created={created} onClose={() => setCreated(null)} />}
    </div>
  );
}
```

- [ ] **Step 3: Build**

Run: `npm run build`

Expected: clean.

- [ ] **Step 4: Commit**

```bash
git add web/src/routes/Keys.tsx web/src/components/KeyCreatedModal.tsx
git commit -m "feat(dashboard): keys management page with copy-once modal"
```

---

## Task 7: Usage page

**Files:**
- Modify: `web/src/routes/Usage.tsx`

- [ ] **Step 1: Implement**

Replace `web/src/routes/Usage.tsx`:

```typescript
import { useEffect, useState } from 'react';
import { LineChart, Line, XAxis, YAxis, ResponsiveContainer, Tooltip, Legend } from 'recharts';
import { api } from '../api/client';
import type { RecentUsageRow, UsageDailyRow } from '../api/types';
import { fmtUSD } from '../lib/format';

const ranges = ['24h', '7d', '30d'] as const;
type Range = typeof ranges[number];

export default function Usage() {
  const [range, setRange] = useState<Range>('7d');
  const [daily, setDaily] = useState<UsageDailyRow[]>([]);
  const [recent, setRecent] = useState<RecentUsageRow[]>([]);
  const [page, setPage] = useState(0);
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    api.usageDaily(range)
      .then(r => setDaily(r.rows))
      .catch(e => setError(String(e)));
  }, [range]);

  useEffect(() => {
    api.recentUsage(50, page * 50)
      .then(r => setRecent(r.rows))
      .catch(e => setError(String(e)));
  }, [page]);

  // Pivot for chart: one series per model
  const modelSet = new Set(daily.map(d => d.model));
  const days = Array.from(new Set(daily.map(d => d.day))).sort();
  const chartData = days.map(day => {
    const row: Record<string, number | string> = { day: day.slice(0, 10) };
    for (const model of modelSet) {
      const cell = daily.find(d => d.day === day && d.model === model);
      row[model] = cell ? Number(cell.cost_usd) : 0;
    }
    return row;
  });
  const colors = ['#a3e635', '#60a5fa', '#f472b6', '#fb923c'];

  return (
    <div className="space-y-6">
      <div className="flex items-center justify-between">
        <h1 className="text-2xl font-semibold">Usage</h1>
        <div className="flex gap-1">
          {ranges.map(r => (
            <button
              key={r}
              onClick={() => setRange(r)}
              className={`px-3 py-1 text-sm rounded ${range === r ? 'bg-zinc-100 text-zinc-900' : 'border border-zinc-700 text-zinc-300 hover:bg-zinc-800'}`}
            >
              {r}
            </button>
          ))}
        </div>
      </div>

      {error && <div className="text-red-400 text-sm">{error}</div>}

      <div className="h-64 border border-zinc-800 rounded p-3">
        <ResponsiveContainer>
          <LineChart data={chartData}>
            <XAxis dataKey="day" stroke="#52525b" tick={{ fontSize: 10 }} />
            <YAxis stroke="#52525b" tick={{ fontSize: 10 }} tickFormatter={v => `$${Number(v).toFixed(3)}`} />
            <Tooltip contentStyle={{ background: '#18181b', border: '1px solid #27272a' }} formatter={(v: number) => fmtUSD(v)} />
            <Legend />
            {Array.from(modelSet).map((m, i) => (
              <Line key={m} type="monotone" dataKey={m} stroke={colors[i % colors.length]} dot={false} />
            ))}
          </LineChart>
        </ResponsiveContainer>
      </div>

      <section>
        <h2 className="text-lg font-semibold mb-3">Recent requests</h2>
        <table className="w-full text-sm">
          <thead className="text-zinc-500 text-left">
            <tr>
              <th className="py-1">when</th>
              <th>key</th>
              <th>model</th>
              <th>tokens</th>
              <th>status</th>
              <th>latency</th>
              <th className="text-right">cost</th>
            </tr>
          </thead>
          <tbody>
            {recent.map(row => (
              <tr key={row.id} className="border-t border-zinc-800">
                <td className="py-2 font-mono text-xs">{new Date(row.created_at).toLocaleString()}</td>
                <td className="font-mono text-xs">{row.key_prefix}…{row.key_last4}</td>
                <td className="font-mono">{row.model}</td>
                <td>{row.input_tokens}/{row.output_tokens}</td>
                <td>
                  <span className={
                    row.status === 'ok' ? 'text-emerald-400' :
                    row.status === 'denied' ? 'text-amber-400' :
                    'text-red-400'
                  }>{row.status}</span>
                </td>
                <td>{row.latency_ms}ms</td>
                <td className="text-right font-mono">{fmtUSD(row.cost_usd)}</td>
              </tr>
            ))}
          </tbody>
        </table>
        <div className="flex justify-between mt-3">
          <button
            onClick={() => setPage(p => Math.max(0, p - 1))}
            disabled={page === 0}
            className="text-sm text-zinc-400 disabled:opacity-30"
          >
            ← prev
          </button>
          <span className="text-sm text-zinc-500">page {page + 1}</span>
          <button
            onClick={() => setPage(p => p + 1)}
            disabled={recent.length < 50}
            className="text-sm text-zinc-400 disabled:opacity-30"
          >
            next →
          </button>
        </div>
      </section>
    </div>
  );
}
```

- [ ] **Step 2: Build**

Run: `npm run build`

Expected: clean.

- [ ] **Step 3: Commit**

```bash
git add web/src/routes/Usage.tsx
git commit -m "feat(dashboard): usage page with time-series chart and paginated history"
```

---

## Task 8: Quotas page

**Files:**
- Modify: `web/src/routes/Quotas.tsx`

- [ ] **Step 1: Implement**

Replace `web/src/routes/Quotas.tsx`:

```typescript
import { api } from '../api/client';
import { usePolling } from '../hooks/usePolling';
import { fmtUSD, fmtRelativeMs } from '../lib/format';

const SPEND_RULES = new Set(['llm_spend_daily', 'llm_spend_per_minute']);
// Capacities are duplicated from limiter rules.yaml. They are stable; if you
// change a capacity in the limiter config you also change it here.
const CAPACITIES: Record<string, number> = {
  llm_spend_daily: 0.10,
  llm_spend_per_minute: 0.05,
  signup_per_ip: 5,
  key_issuance_per_user: 10,
};

export default function Quotas() {
  const { data, error } = usePolling(api.quotas, 5000);

  if (error) return <div className="text-red-400">error: {error}</div>;
  if (!data) return <div className="text-zinc-400">loading…</div>;

  return (
    <div className="space-y-6">
      <h1 className="text-2xl font-semibold">Quotas</h1>
      <p className="text-zinc-400 text-sm">
        Live state polled every 5 seconds. Bars show remaining vs full capacity.
      </p>

      <div className="space-y-3">
        {data.rules.map(rule => {
          const cap = CAPACITIES[rule.name] ?? rule.remaining;
          const pct = Math.max(0, Math.min(100, (rule.remaining / cap) * 100));
          const color =
            pct < 10 ? 'bg-red-500' :
            pct < 30 ? 'bg-amber-400' :
            'bg-emerald-400';
          const fmt = SPEND_RULES.has(rule.name) ? fmtUSD : (n: number) => String(n);
          return (
            <div key={rule.name} className="border border-zinc-800 rounded p-4">
              <div className="flex justify-between items-baseline mb-2">
                <div className="font-mono">{rule.name}</div>
                <div className="text-sm text-zinc-400">
                  {fmt(rule.remaining)} / {fmt(cap)}
                </div>
              </div>
              <div className="bg-zinc-800 h-2 rounded overflow-hidden">
                <div className={`h-full ${color}`} style={{ width: `${pct}%` }} />
              </div>
              <div className="text-xs text-zinc-500 mt-1">
                resets {fmtRelativeMs(rule.reset_at_ms)}
              </div>
            </div>
          );
        })}
      </div>
    </div>
  );
}
```

- [ ] **Step 2: Build**

Run: `npm run build`

Expected: clean.

- [ ] **Step 3: Commit**

```bash
git add web/src/routes/Quotas.tsx
git commit -m "feat(dashboard): quotas page with live progress bars"
```

---

## Task 9: Manual smoke test of the dev dashboard

- [ ] **Step 1: Start the full local stack**

Three terminals, three commands:

```bash
# Terminal 1: postgres + redis
docker compose -f deploy/docker-compose.dev.yml up postgres redis

# Terminal 2: limiter
./bin/limiter -rules=config/rules.yaml

# Terminal 3: gateway
SESSION_SECRET=$(openssl rand -hex 32) \
GITHUB_CLIENT_ID=... GITHUB_CLIENT_SECRET=... \
GITHUB_REDIRECT_URL=http://localhost:8080/api/auth/github/callback \
./bin/gateway -insecure-cookies
```

- [ ] **Step 2: Start dashboard dev server**

```bash
cd web
npm run dev
```

- [ ] **Step 3: Verify each route**

Open `http://localhost:5173`:

- `/` — Landing renders, curl example shown
- `/metrics` — Public metrics page polls every 2s; if no traffic, the four tiles show zeros
- `/login` — Sign in button visible; clicking redirects to GitHub
- After signing in, you're on `/app`
- `/app/keys` — Create a key, modal appears with the plain text, copy button works, key appears in list
- `/app/usage` — Empty state ("no requests yet") if you haven't called `/v1/chat/completions`. After Plan 2D ships, this populates.
- `/app/quotas` — Lists all rules from limiter `/v1/quota/<your-user-id>`, bars render

If a route renders a 401 or 404, fix before committing.

- [ ] **Step 4: Commit verification log**

Append to `web/README.md` (create it):

```markdown
# Throttle Dashboard

React + Vite + Tailwind SPA for the Throttle gateway.

## Dev

```
npm run dev
```

Vite proxies `/api/*`, `/v1/*`, `/healthz` to `http://localhost:8080` (the gateway).

## Build

```
npm run build
```

Outputs static files to `dist/`. Served by Caddy in production.

## Routes

- `/` — public landing
- `/metrics` — public read-only metrics, 2s polling
- `/login` — GitHub OAuth (dev only; prod has OAuth disabled)
- `/app` — authenticated home
- `/app/keys` — manage API keys
- `/app/usage` — time-series spend + paginated history
- `/app/quotas` — live quota state

## Smoke test (verified $(date))

All 7 routes verified end-to-end against local gateway + limiter + postgres + redis.
```

- [ ] **Step 5: Tag**

```bash
git add web/README.md
git commit -m "docs(dashboard): README and smoke-test record"
git tag v0.3.0-3A -m "Throttle 3A: dashboard SPA complete"
```

---

# Plan 3B: Production auth path + dashboard build

## Task 10: Admin key issuance endpoint (replaces OAuth in prod)

**Files:**
- Create: `internal/gateway/server/admin.go`
- Create: `internal/gateway/server/admin_test.go`
- Modify: `internal/gateway/server/server.go` (add route)
- Modify: `cmd/gateway/main.go` (read `ADMIN_TOKEN` env var, register handler if set)

- [ ] **Step 1: Write the failing test**

Create `internal/gateway/server/admin_test.go`:

```go
package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAdminIssueKey_RejectsMissingToken(t *testing.T) {
	h := NewAdminHandler("super-secret", nil)
	req := httptest.NewRequest("POST", "/api/admin/issue-key", bytes.NewBufferString(`{}`))
	rec := httptest.NewRecorder()
	h.IssueKey(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestAdminIssueKey_RejectsWrongToken(t *testing.T) {
	h := NewAdminHandler("super-secret", nil)
	req := httptest.NewRequest("POST", "/api/admin/issue-key", bytes.NewBufferString(`{}`))
	req.Header.Set("X-Admin-Token", "guess")
	rec := httptest.NewRecorder()
	h.IssueKey(rec, req)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("got %d", rec.Code)
	}
}

func TestAdminIssueKey_RejectsEmptyConfiguredToken(t *testing.T) {
	h := NewAdminHandler("", nil)
	req := httptest.NewRequest("POST", "/api/admin/issue-key", bytes.NewBufferString(`{}`))
	req.Header.Set("X-Admin-Token", "anything")
	rec := httptest.NewRecorder()
	h.IssueKey(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("empty admin token must hard-deny, got %d", rec.Code)
	}
}

func TestAdminIssueKey_RejectsBadEmail(t *testing.T) {
	h := NewAdminHandler("super-secret", nil)
	body, _ := json.Marshal(map[string]string{"github_login": "demo", "email": "bogus"})
	req := httptest.NewRequest("POST", "/api/admin/issue-key", bytes.NewReader(body))
	req.Header.Set("X-Admin-Token", "super-secret")
	rec := httptest.NewRecorder()
	h.IssueKey(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("got %d", rec.Code)
	}
}
```

- [ ] **Step 2: Implement**

Create `internal/gateway/server/admin.go`:

```go
package server

import (
	"crypto/subtle"
	"encoding/json"
	"fmt"
	"net/http"
	"net/mail"

	"github.com/habibalfauzan1/throttle/internal/gateway/auth"
	"github.com/habibalfauzan1/throttle/internal/store/postgres"
)

// AdminHandler exposes maintainer-only endpoints behind a static token in the
// X-Admin-Token header. Used in production where OAuth is disabled (no TLS).
type AdminHandler struct {
	token string
	q     *postgres.Queries
}

func NewAdminHandler(token string, q *postgres.Queries) *AdminHandler {
	return &AdminHandler{token: token, q: q}
}

type issueKeyRequest struct {
	GithubLogin string `json:"github_login"` // synthetic identity for the issued key
	Email       string `json:"email"`        // for record-keeping; not stored in users table
	KeyName     string `json:"key_name"`
}

type issueKeyResponse struct {
	UserID   int64  `json:"user_id"`
	KeyID    int64  `json:"key_id"`
	Plain    string `json:"plain"`
	Prefix   string `json:"prefix"`
	Last4    string `json:"last4"`
}

func (h *AdminHandler) IssueKey(w http.ResponseWriter, r *http.Request) {
	if h.token == "" {
		http.Error(w, "admin endpoint disabled", http.StatusForbidden)
		return
	}
	got := r.Header.Get("X-Admin-Token")
	if subtle.ConstantTimeCompare([]byte(got), []byte(h.token)) != 1 {
		http.Error(w, "unauthorized", http.StatusUnauthorized)
		return
	}

	var req issueKeyRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "bad json", http.StatusBadRequest)
		return
	}
	if req.GithubLogin == "" {
		http.Error(w, "github_login required", http.StatusBadRequest)
		return
	}
	if req.Email != "" {
		if _, err := mail.ParseAddress(req.Email); err != nil {
			http.Error(w, "invalid email", http.StatusBadRequest)
			return
		}
	}
	if req.KeyName == "" {
		req.KeyName = "demo"
	}

	if h.q == nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}

	// Synthetic GitHub ID derived from login: deterministic, large negative
	// space so it can't collide with real GitHub IDs (which are positive int64).
	syntheticID := -hashString(req.GithubLogin)

	user, err := h.q.UpsertUser(r.Context(), postgres.UpsertUserParams{
		GithubID:    syntheticID,
		GithubLogin: req.GithubLogin,
		AvatarUrl:   nil,
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("upsert user: %v", err), http.StatusInternalServerError)
		return
	}
	for _, rule := range []string{"llm_spend_daily", "llm_spend_per_minute", "key_issuance_per_user"} {
		_ = h.q.AssignQuotaRule(r.Context(), postgres.AssignQuotaRuleParams{UserID: user.ID, RuleName: rule})
	}

	gen, err := auth.GenerateKey()
	if err != nil {
		http.Error(w, "generate key", http.StatusInternalServerError)
		return
	}
	row, err := h.q.CreateAPIKey(r.Context(), postgres.CreateAPIKeyParams{
		UserID:     user.ID,
		Name:       req.KeyName,
		KeyPrefix:  gen.Prefix,
		KeyLast4:   gen.Last4,
		KeyHash:    gen.Hash,
		PrefixHash: auth.PrefixHash(gen.Plain),
	})
	if err != nil {
		http.Error(w, fmt.Sprintf("create key: %v", err), http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(issueKeyResponse{
		UserID: user.ID, KeyID: row.ID, Plain: gen.Plain, Prefix: gen.Prefix, Last4: gen.Last4,
	})
}

// hashString — small deterministic non-negative int64 for synthetic GitHub IDs.
func hashString(s string) int64 {
	var h int64 = 14695981039346656037 // FNV-1a offset basis (uint64 bit pattern)
	for i := 0; i < len(s); i++ {
		h ^= int64(s[i])
		h *= 1099511628211
	}
	if h < 0 {
		h = -h
	}
	return h
}
```

- [ ] **Step 3: Register the route**

Modify `internal/gateway/server/server.go`. Add `Admin *AdminHandler` to the `Server` struct, and in `Routes()`:

```go
if s.Admin != nil {
	mux.HandleFunc("POST /api/admin/issue-key", s.Admin.IssueKey)
}
```

Modify `cmd/gateway/main.go` to read `ADMIN_TOKEN` and construct the handler:

```go
adminToken := os.Getenv("ADMIN_TOKEN") // empty = endpoint disabled
srv.Admin = server.NewAdminHandler(adminToken, db.Queries)
```

- [ ] **Step 4: Run tests**

Run: `go test ./internal/gateway/server/... -v`

Expected: PASS.

- [ ] **Step 5: Manual smoke test**

```bash
ADMIN_TOKEN=test-only-for-smoke ./bin/gateway -insecure-cookies

curl -s -X POST http://localhost:8080/api/admin/issue-key \
  -H 'X-Admin-Token: test-only-for-smoke' \
  -H 'content-type: application/json' \
  -d '{"github_login":"demo-user","email":"a@b.test","key_name":"demo-laptop"}'
```

Expected: response includes a fresh `ai_live_xxx`. Use it against `/v1/echo`:

```bash
curl -s -X POST http://localhost:8080/v1/echo \
  -H "Authorization: Bearer ai_live_xxx" -d '{}'
```

Expected: `{"user_id":...,"key_id":...,"github_login":"demo-user"}`.

- [ ] **Step 6: Commit**

```bash
git add internal/gateway/server/admin.go internal/gateway/server/admin_test.go internal/gateway/server/server.go cmd/gateway/main.go
git commit -m "feat(gateway): admin token endpoint for prod key issuance"
```

---

## Task 11: Production env file template

**Files:**
- Create: `deploy/.env.example`

- [ ] **Step 1: Document every env var the prod stack reads**

Create `deploy/.env.example`:

```bash
# Throttle production environment.
# Copy to deploy/.env on the VPS and fill in real values. Never commit deploy/.env.

# --- Postgres ---
POSTGRES_PASSWORD=changeme-strong-password

# --- Gateway ---
# 32 hex bytes; generate with: openssl rand -hex 32
SESSION_SECRET=

# Empty in prod (OAuth requires HTTPS; we have plain HTTP only here).
# In dev set these and run with -insecure-cookies.
GITHUB_CLIENT_ID=
GITHUB_CLIENT_SECRET=
GITHUB_REDIRECT_URL=

# Required for prod key issuance via /api/admin/issue-key.
# Generate with: openssl rand -hex 32
ADMIN_TOKEN=

# Provider API keys (free tier — Plan 2B). Leave blank for any provider not in use.
GROQ_API_KEY=
GEMINI_API_KEY=
TOGETHER_API_KEY=

# --- Caddy ---
# Public hostname or IP. Used to set the site label in Caddyfile.
PUBLIC_HOST=:80
```

- [ ] **Step 2: Commit**

```bash
git add deploy/.env.example
git commit -m "docs(deploy): production env var template"
```

---

## Task 12: Dashboard production Dockerfile

**Files:**
- Create: `deploy/Dockerfile.dashboard`
- Create: `web/.env.production`

- [ ] **Step 1: Production env**

Create `web/.env.production`:

```
# Empty: Vite uses relative URLs in build output; Caddy reverse-proxies same-origin.
```

- [ ] **Step 2: Multi-stage Dockerfile**

Create `deploy/Dockerfile.dashboard`:

```dockerfile
# syntax=docker/dockerfile:1.7

# --- build stage ---
FROM node:20-alpine AS build
WORKDIR /web
COPY web/package.json web/package-lock.json ./
RUN npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

# --- runtime stage: serve static files via Caddy ---
FROM caddy:2-alpine
COPY --from=build /web/dist /srv/dashboard
# The Caddyfile at /etc/caddy/Caddyfile is mounted from the host in compose.
EXPOSE 80
```

- [ ] **Step 3: Verify the build**

Run: `docker build -f deploy/Dockerfile.dashboard -t throttle/dashboard:dev .` (from repo root)

Expected: image builds; ~15MB final size from the Caddy stage.

Inspect: `docker run --rm -it throttle/dashboard:dev sh -c "ls /srv/dashboard"`

Expected: `index.html` and `assets/` directory.

- [ ] **Step 4: Commit**

```bash
git add deploy/Dockerfile.dashboard web/.env.production
git commit -m "build(dashboard): production Dockerfile (Caddy + static dist)"
```

---

## Task 13: Caddyfile

**Files:**
- Create: `deploy/Caddyfile`

- [ ] **Step 1: Write the Caddyfile**

Create `deploy/Caddyfile`:

```
# Plain HTTP only — no TLS. The site is reached by IP or by an unsecured hostname.
# {$PUBLIC_HOST} is substituted from the env at container start.
{$PUBLIC_HOST} {
	# Dashboard SPA — serve from the built dist.
	root * /srv/dashboard
	encode gzip

	# Reverse-proxy backend paths to the gateway service on the docker network.
	@api path /api/* /v1/* /healthz
	handle @api {
		reverse_proxy gateway:8080
	}

	# Limiter Prometheus metrics, optional public exposure.
	# Comment this block to keep limiter metrics private.
	handle /limiter-metrics {
		reverse_proxy limiter:8082
	}

	# Default: SPA fallback for client-side routing.
	handle {
		try_files {path} /index.html
		file_server
	}

	log {
		output stdout
		format console
	}
}
```

- [ ] **Step 2: Commit**

```bash
git add deploy/Caddyfile
git commit -m "build(deploy): Caddyfile reverse-proxying api+v1 to gateway, SPA fallback"
```

---

# Plan 3C: Deploy

## Task 14: Production docker-compose

**Files:**
- Create: `deploy/docker-compose.prod.yml`

- [ ] **Step 1: Write production compose**

Create `deploy/docker-compose.prod.yml`:

```yaml
services:
  redis:
    image: redis:7-alpine
    restart: unless-stopped
    volumes:
      - redis_data:/data
    networks: [throttle]

  postgres:
    image: postgres:16-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: throttle
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD}
      POSTGRES_DB: throttle
    volumes:
      - postgres_data:/var/lib/postgresql/data
    networks: [throttle]
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U throttle"]
      interval: 5s
      timeout: 3s
      retries: 5

  migrate:
    image: migrate/migrate:v4.17.1
    depends_on:
      postgres:
        condition: service_healthy
    volumes:
      - ../migrations:/migrations:ro
    command: ["-path", "/migrations", "-database", "postgres://throttle:${POSTGRES_PASSWORD}@postgres:5432/throttle?sslmode=disable", "up"]
    networks: [throttle]
    restart: "no"

  limiter:
    image: throttle/limiter:latest
    restart: unless-stopped
    depends_on:
      - redis
    volumes:
      - ../config:/config:ro
    command:
      - "-rules=/config/rules.yaml"
      - "-redis=redis:6379"
      - "-addr=:8081"
      - "-metrics-addr=:8082"
    networks: [throttle]

  gateway:
    image: throttle/gateway:latest
    restart: unless-stopped
    depends_on:
      postgres:
        condition: service_healthy
      migrate:
        condition: service_completed_successfully
      limiter:
        condition: service_started
    environment:
      SESSION_SECRET: ${SESSION_SECRET}
      ADMIN_TOKEN: ${ADMIN_TOKEN}
      GITHUB_CLIENT_ID: ${GITHUB_CLIENT_ID}
      GITHUB_CLIENT_SECRET: ${GITHUB_CLIENT_SECRET}
      GITHUB_REDIRECT_URL: ${GITHUB_REDIRECT_URL}
      GROQ_API_KEY: ${GROQ_API_KEY}
      GEMINI_API_KEY: ${GEMINI_API_KEY}
      TOGETHER_API_KEY: ${TOGETHER_API_KEY}
    command:
      - "-addr=:8080"
      - "-db=postgres://throttle:${POSTGRES_PASSWORD}@postgres:5432/throttle?sslmode=disable"
    networks: [throttle]

  dashboard:
    image: throttle/dashboard:latest
    restart: unless-stopped
    depends_on:
      - gateway
      - limiter
    environment:
      PUBLIC_HOST: ${PUBLIC_HOST}
    volumes:
      - ../deploy/Caddyfile:/etc/caddy/Caddyfile:ro
      - caddy_data:/data
      - caddy_config:/config
    ports:
      - "80:80"
    networks: [throttle]

networks:
  throttle:
    driver: bridge

volumes:
  redis_data:
  postgres_data:
  caddy_data:
  caddy_config:
```

- [ ] **Step 2: Commit**

```bash
git add deploy/docker-compose.prod.yml
git commit -m "build(deploy): production docker-compose"
```

---

## Task 15: VPS bootstrap script

**Files:**
- Create: `scripts/vps-bootstrap.sh`

- [ ] **Step 1: Write the script**

Create `scripts/vps-bootstrap.sh`:

```bash
#!/usr/bin/env bash
# scripts/vps-bootstrap.sh
#
# One-shot bootstrap for an Ubuntu 22.04+ VPS. Idempotent — safe to re-run.
# Run as root (or sudo): sudo bash scripts/vps-bootstrap.sh
#
# This script:
#  1. updates packages
#  2. installs docker + compose plugin
#  3. creates a `throttle` system user, locks password
#  4. enables ufw and opens ports 22, 80
#  5. enables fail2ban for ssh
#  6. creates /var/lib/throttle with the right ownership
#
# It does NOT pull images or start the stack — that is the deploy script's job.

set -euo pipefail

if [[ "$EUID" -ne 0 ]]; then
    echo "must run as root" >&2
    exit 1
fi

if ! command -v lsb_release >/dev/null; then
    apt-get update
    apt-get install -y lsb-release
fi

# 1. update
apt-get update
apt-get upgrade -y

# 2. docker
if ! command -v docker >/dev/null; then
    apt-get install -y ca-certificates curl
    install -m 0755 -d /etc/apt/keyrings
    curl -fsSL https://download.docker.com/linux/ubuntu/gpg -o /etc/apt/keyrings/docker.asc
    chmod a+r /etc/apt/keyrings/docker.asc
    echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.asc] https://download.docker.com/linux/ubuntu $(lsb_release -cs) stable" \
        > /etc/apt/sources.list.d/docker.list
    apt-get update
    apt-get install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
    systemctl enable --now docker
fi

# 3. throttle user
if ! id throttle &>/dev/null; then
    useradd --system --create-home --shell /usr/sbin/nologin throttle
    usermod -aG docker throttle
fi

# 4. firewall
apt-get install -y ufw
ufw --force reset
ufw default deny incoming
ufw default allow outgoing
ufw allow 22/tcp
ufw allow 80/tcp
ufw --force enable

# 5. fail2ban
apt-get install -y fail2ban
systemctl enable --now fail2ban

# 6. install dir
install -d -o throttle -g throttle -m 0755 /var/lib/throttle
install -d -o throttle -g throttle -m 0755 /var/lib/throttle/config
install -d -o throttle -g throttle -m 0755 /var/lib/throttle/migrations
install -d -o throttle -g throttle -m 0755 /var/lib/throttle/deploy

echo "bootstrap complete."
echo "next steps:"
echo "  - ssh keys for the deploy user (you, not 'throttle' — 'throttle' is the runtime user)"
echo "  - run scripts/deploy.sh from your laptop"
```

Make executable: `chmod +x scripts/vps-bootstrap.sh`

- [ ] **Step 2: Commit**

```bash
git add scripts/vps-bootstrap.sh
git commit -m "build(deploy): VPS bootstrap script (docker, ufw, fail2ban)"
```

---

## Task 16: Deploy script

**Files:**
- Create: `scripts/deploy.sh`

- [ ] **Step 1: Write the script**

Create `scripts/deploy.sh`:

```bash
#!/usr/bin/env bash
# scripts/deploy.sh
#
# Push images and config to the VPS, then restart the stack.
# Run from the repo root on your laptop.
#
# Required env (set in your shell, not committed):
#   THROTTLE_HOST=user@vps.example
#   (the SSH user must be in the docker group on the VPS)
#
# Optional:
#   IMAGE_TAG=v0.4.0      # defaults to git short SHA
#
# Usage: scripts/deploy.sh

set -euo pipefail

: "${THROTTLE_HOST:?THROTTLE_HOST not set (e.g. user@vps.example)}"
TAG="${IMAGE_TAG:-$(git rev-parse --short HEAD)}"

echo "==> building images locally with tag $TAG"
docker build -f deploy/Dockerfile.limiter   -t "throttle/limiter:$TAG"   .
docker build -f deploy/Dockerfile.gateway   -t "throttle/gateway:$TAG"   .
docker build -f deploy/Dockerfile.dashboard -t "throttle/dashboard:$TAG" .

# Also tag :latest for the docker-compose file's image references.
for svc in limiter gateway dashboard; do
    docker tag "throttle/$svc:$TAG" "throttle/$svc:latest"
done

echo "==> exporting images to a tarball"
TARBALL=$(mktemp -t throttle-images.XXXXXX.tar)
docker save -o "$TARBALL" \
    throttle/limiter:latest \
    throttle/gateway:latest \
    throttle/dashboard:latest

echo "==> shipping tarball to $THROTTLE_HOST"
scp "$TARBALL" "$THROTTLE_HOST:/tmp/throttle-images.tar"

echo "==> rsyncing config/migrations/deploy"
rsync -avz --delete config/      "$THROTTLE_HOST:/var/lib/throttle/config/"
rsync -avz --delete migrations/  "$THROTTLE_HOST:/var/lib/throttle/migrations/"
rsync -avz --delete deploy/      "$THROTTLE_HOST:/var/lib/throttle/deploy/"

echo "==> loading and restarting on remote"
ssh "$THROTTLE_HOST" bash -se <<'REMOTE'
set -euo pipefail
docker load -i /tmp/throttle-images.tar
rm -f /tmp/throttle-images.tar

cd /var/lib/throttle/deploy
if [[ ! -f .env ]]; then
    echo "ERROR: /var/lib/throttle/deploy/.env missing. Copy .env.example and fill it in." >&2
    exit 1
fi

docker compose --env-file .env -f docker-compose.prod.yml up -d
docker compose --env-file .env -f docker-compose.prod.yml ps
REMOTE

rm -f "$TARBALL"
echo "==> done. visit http://$(ssh "$THROTTLE_HOST" hostname -I | awk '{print $1}')"
```

Make executable: `chmod +x scripts/deploy.sh`

- [ ] **Step 2: Commit**

```bash
git add scripts/deploy.sh
git commit -m "build(deploy): deploy.sh (build → ship → load → up)"
```

---

## Task 17: First deploy

This is a manual integration step. The previous tasks built the pieces; this puts them in production.

- [ ] **Step 1: Bootstrap the VPS**

```bash
scp scripts/vps-bootstrap.sh root@your-vps:/tmp/
ssh root@your-vps 'sudo bash /tmp/vps-bootstrap.sh'
```

Expected: script runs to "bootstrap complete." Re-run it once to confirm idempotence (no errors, no double-installs).

- [ ] **Step 2: Add your laptop's SSH key for the deploy user**

(You're using your normal SSH user, not `throttle`. The `throttle` system user only owns files; it never logs in. Your deploy user must be in the `docker` group, which the bootstrap puts every new sudo-capable user into via Docker's standard install — verify with `ssh user@vps id`.)

- [ ] **Step 3: Create production .env on the VPS**

```bash
ssh user@vps
cd /var/lib/throttle/deploy
sudo cp /var/lib/throttle/deploy/.env.example .env
sudo nano .env
# Fill in:
#   POSTGRES_PASSWORD=$(openssl rand -hex 24)
#   SESSION_SECRET=$(openssl rand -hex 32)
#   ADMIN_TOKEN=$(openssl rand -hex 32)
#   GROQ_API_KEY=...
#   GEMINI_API_KEY=...
#   TOGETHER_API_KEY=...
#   GITHUB_CLIENT_ID=     # leave empty (no TLS, no OAuth in prod)
#   GITHUB_CLIENT_SECRET=
#   GITHUB_REDIRECT_URL=
#   PUBLIC_HOST=:80       # Caddy on plain HTTP
sudo chmod 0600 .env
sudo chown root:root .env
```

- [ ] **Step 4: Run the deploy script**

From your laptop:

```bash
export THROTTLE_HOST=user@your-vps
./scripts/deploy.sh
```

Expected: script completes; final line prints the IP.

- [ ] **Step 5: Verify each service**

```bash
# Public landing
curl -sS http://YOUR_VPS_IP/ | head -20

# Public metrics endpoint (proxied to gateway)
curl -sS http://YOUR_VPS_IP/api/public/metrics

# Healthz (proxied to gateway)
curl -sS http://YOUR_VPS_IP/healthz

# Issue a demo key via the admin endpoint (use real ADMIN_TOKEN)
curl -sS -X POST http://YOUR_VPS_IP/api/admin/issue-key \
  -H 'X-Admin-Token: YOUR_ADMIN_TOKEN' \
  -H 'content-type: application/json' \
  -d '{"github_login":"demo","email":"a@b.test","key_name":"first-prod-key"}'

# Use the issued key
curl -sS -X POST http://YOUR_VPS_IP/v1/echo \
  -H "Authorization: Bearer ai_live_xxx" -d '{}'
```

Expected: all five succeed.

- [ ] **Step 6: Browser smoke test**

Open `http://YOUR_VPS_IP/` in a browser. Verify:
- Landing renders
- `/metrics` shows zeros (no traffic) and starts polling
- `/login` shows the disabled-OAuth message
- `/app/*` redirects to `/login` (no session)

- [ ] **Step 7: Tag**

```bash
git tag v0.4.0 -m "Throttle v0.4.0: deployed"
```

---

## Task 18: README and documentation pass

**Files:**
- Modify: `README.md`
- Create: `docs/deploying.md`
- Create: `docs/operating.md`

- [ ] **Step 1: Operating runbook**

Create `docs/operating.md`:

```markdown
# Operating Throttle

The deployed stack consists of five containers managed by `docker-compose.prod.yml` on a single VPS.

## Service inventory

| Service | Image | Purpose | Port |
|---|---|---|---|
| dashboard | `throttle/dashboard:latest` | Caddy serving the React SPA + reverse-proxying `/api`, `/v1`, `/healthz` | 80 (host) |
| gateway | `throttle/gateway:latest` | OpenAI-compatible LLM gateway | 8080 (network only) |
| limiter | `throttle/limiter:latest` | Rate-limit service | 8081, 8082 (network only) |
| postgres | `postgres:16-alpine` | users, keys, usage_log | 5432 (network only) |
| redis | `redis:7-alpine` | quota state, reservations | 6379 (network only) |

Plus a one-shot `migrate` container that runs `golang-migrate up` on startup.

## Common ops

### Issue a demo key for someone

```bash
ssh user@vps
source /var/lib/throttle/deploy/.env
curl -sS -X POST http://localhost/api/admin/issue-key \
  -H "X-Admin-Token: $ADMIN_TOKEN" \
  -H 'content-type: application/json' \
  -d '{"github_login":"recipient","email":"them@example.com","key_name":"recipient-laptop"}' | jq
```

Send the `plain` field. They cannot retrieve it again.

### Tail logs

```bash
cd /var/lib/throttle/deploy
docker compose --env-file .env -f docker-compose.prod.yml logs -f gateway
docker compose --env-file .env -f docker-compose.prod.yml logs -f limiter
```

### Rotate the admin token

```bash
ssh user@vps
sudo nano /var/lib/throttle/deploy/.env
# update ADMIN_TOKEN, save
cd /var/lib/throttle/deploy
sudo docker compose --env-file .env -f docker-compose.prod.yml up -d gateway
```

### Database backup

```bash
ssh user@vps
sudo docker compose --env-file /var/lib/throttle/deploy/.env -f /var/lib/throttle/deploy/docker-compose.prod.yml exec -T postgres \
  pg_dump -U throttle throttle | gzip > /tmp/throttle-$(date +%F).sql.gz
```

Copy off-box with scp.

### Hot-reload limiter rules

Edit `/var/lib/throttle/config/rules.yaml` on the VPS. The limiter watches this file via `fsnotify` and applies changes within ~200ms; verify with:

```bash
curl -sS http://localhost:8082/metrics | grep limiter_config_reload_total
```

### Roll back to a previous image

The `deploy.sh` script tags every push as both `:latest` and `:<git-sha>`. To roll back, redeploy from the previous git SHA:

```bash
git checkout <previous-sha>
./scripts/deploy.sh
```

## Failure-mode cheat sheet

See [docs/failure-modes.md](failure-modes.md) for what happens when each component fails.
```

- [ ] **Step 2: Deploying doc**

Create `docs/deploying.md`:

```markdown
# Deploying Throttle

A single-VPS deployment via docker-compose. Plain HTTP only — no TLS, no domain.

## Prerequisites

- Ubuntu 22.04+ VPS with root access
- Local laptop with docker, rsync, ssh
- Free-tier API keys for at least one of: Groq, Gemini, Together AI

## One-time bootstrap

```bash
scp scripts/vps-bootstrap.sh root@vps:/tmp/
ssh root@vps 'sudo bash /tmp/vps-bootstrap.sh'
```

This installs docker, configures ufw (allows 22 + 80), enables fail2ban, and creates `/var/lib/throttle/`.

## Configure environment

```bash
ssh user@vps
sudo cp /var/lib/throttle/deploy/.env.example /var/lib/throttle/deploy/.env
sudo $EDITOR /var/lib/throttle/deploy/.env
sudo chmod 0600 /var/lib/throttle/deploy/.env
```

Generate strong secrets with `openssl rand -hex 32` for `SESSION_SECRET` and `ADMIN_TOKEN`. Use a strong password for `POSTGRES_PASSWORD`. Leave the GitHub OAuth vars empty (production has no HTTPS, so OAuth is disabled).

## Deploy

```bash
export THROTTLE_HOST=user@vps
./scripts/deploy.sh
```

This script:
1. Builds the three Docker images locally
2. Saves them to a tarball
3. SCPs the tarball + config + migrations to the VPS
4. SSHs in, loads images, runs `docker compose up -d`

## Verify

```bash
curl -sS http://YOUR_VPS_IP/healthz
curl -sS http://YOUR_VPS_IP/api/public/metrics
```

## Issuing the first demo key

The admin endpoint is the only way to mint keys in production.

```bash
curl -sS -X POST http://YOUR_VPS_IP/api/admin/issue-key \
  -H 'X-Admin-Token: YOUR_ADMIN_TOKEN' \
  -H 'content-type: application/json' \
  -d '{"github_login":"yourself","email":"you@example.com","key_name":"first-key"}'
```

## Why no TLS

This deployment was deliberately scoped to plain HTTP for portfolio simplicity. To add TLS later (the spec lists this as future work):

1. Acquire a domain that points at the VPS IP
2. Replace `{$PUBLIC_HOST}` with the domain in `Caddyfile` and remove the `:80` site label
3. Caddy will auto-issue a Let's Encrypt cert
4. Re-enable GitHub OAuth in the gateway env: set `GITHUB_*` vars and remove the disabled-OAuth notice from the dashboard's `/login` page
```

- [ ] **Step 3: Final README**

Replace `README.md`:

```markdown
# Throttle

A self-hosted, multi-provider AI gateway with a sub-millisecond standalone rate-limit service in front of it.

## What this is

- A standalone HTTP rate-limit service (`limiter`) — three algorithms (token bucket, fixed window, sliding window log), atomic via Redis Lua, hot-reloadable YAML rules, per-rule fail-open vs fail-closed, two-phase reservation + reconciliation API for cost-based quotas.
- An OpenAI-compatible LLM gateway (`gateway`) — routes requests to Groq, Gemini, or Together AI, applies the limiter pre-flight (estimated USD) and post-flight (actual USD), persists usage to Postgres, and serves dashboard APIs.
- A React + Vite + Tailwind dashboard — landing page, public metrics, signed-in usage views, key management, live quota state.

The whole thing runs on a single VPS via docker-compose.

## Architecture

```
                 Internet
                    │
                    ▼
              ┌──────────┐
              │  Caddy   │   plain HTTP, port 80
              └─────┬────┘
        ┌──────┬───┴───┬──────┐
        ▼      ▼       ▼      ▼
   dashboard gateway   gateway limiter
   (static)  /api/*   /v1/*   :8081
                │       │       │
                └─┬─────┘       │
                  ▼             ▼
              postgres        redis
```

See [docs/architecture.md](docs/architecture.md) for the long version.

## Quick start (local)

```bash
docker compose -f deploy/docker-compose.dev.yml up -d postgres redis
make migrate-up
make build && ./bin/limiter -rules=config/rules.yaml &
./bin/gateway -insecure-cookies &
cd web && npm install && npm run dev
```

Open http://localhost:5173.

## API examples

```bash
# Issue a key (admin-only, requires ADMIN_TOKEN in dev too)
curl -sS -X POST http://localhost:8080/api/admin/issue-key \
  -H 'X-Admin-Token: dev-token' \
  -d '{"github_login":"me","email":"x@y.test","key_name":"laptop"}'

# Call the gateway like OpenAI
curl -sS http://localhost:8080/v1/chat/completions \
  -H "Authorization: Bearer ai_live_xxx" \
  -H 'content-type: application/json' \
  -d '{
    "model": "groq/llama-3.3-70b",
    "messages": [{"role": "user", "content": "hello"}]
  }'

# Inspect quotas
curl -sS http://localhost:8080/api/quotas \
  -H "Authorization: Bearer ai_live_xxx"
```

## Documentation

- [Architecture](docs/architecture.md)
- [Algorithms](docs/algorithms.md) — token bucket, fixed window, sliding window log; tradeoffs
- [Failure modes](docs/failure-modes.md) — fail-open vs fail-closed; what each component does when broken
- [Deploying](docs/deploying.md)
- [Operating](docs/operating.md)
- [Design spec](docs/superpowers/specs/2026-05-01-throttle-design.md)
- [Plans](docs/superpowers/plans/) — the three implementation plans

## Benchmarks

p50 / p99 / sustained req/s numbers are in [`loadtest/results/`](loadtest/results/) and surfaced on the public `/metrics` page of the deployed instance. Run reproducibly with:

```bash
LIMITER_URL=https://your-deploy k6 run loadtest/k6_limiter.js
```

See [`loadtest/README.md`](loadtest/README.md) for the test setup.

## License

All rights reserved.
```

- [ ] **Step 4: Commit**

```bash
git add README.md docs/deploying.md docs/operating.md
git commit -m "docs: deployment runbook, operating guide, refreshed README"
git tag v0.4.1 -m "Throttle v0.4.1: documentation pass"
```

---

## What is intentionally NOT in this plan

- **TLS / HTTPS.** Locked decision: plain HTTP only. Future work.
- **Domain.** Same. Future work.
- **GitHub OAuth in production.** Direct consequence of no TLS. Admin-token key issuance fills the gap. OAuth still works in dev.
- **CI image push to a registry.** Deploy script ships images via tarball over SSH; no GHCR/Docker Hub. Future work — once you have a domain you'll likely also want CI-driven deploys.
- **Per-team or multi-user quotas.** Spec future work.
- **Email notifications when approaching quotas.** Spec future work.
- **Backup automation.** Manual `pg_dump` documented in operating.md. Production cron job is future work.

If any of these creep in during execution, stop and confirm with the user.

---

## Self-review notes

**Spec coverage check (dashboard + deploy sections):**

| Spec § | Coverage |
|---|---|
| §8.1 Seven dashboard routes | All 7 — Tasks 4 (Landing, PublicMetrics, Login), 5 (AppHome), 6 (Keys), 7 (Usage), 8 (Quotas) ✓ |
| §8.2 Public metrics page (4 tiles, 2s polling) | Task 4 ✓ |
| §8.3 Auth flow | Task 4 (Login redirect to gateway OAuth route, dev-only); Task 10 (admin endpoint replaces in prod) ✓ |
| §8.4 API key UX (copy-once, prefix+last4 display, instant revoke) | Task 6 ✓ |
| §8.5 Out-of-scope features | Documented in "What is intentionally NOT in this plan" ✓ |
| §11.6 No browser E2E tests | Honored — dashboard testing is manual smoke (Task 9, 17) ✓ |
| Deploy on user's existing VPS via docker-compose | Tasks 14–17 ✓ |
| Caddy as front proxy | Task 13 ✓ |
| docker-compose with limiter, gateway, dashboard, postgres, redis | Task 14 ✓ |

**Placeholder scan:** No TBDs in code. README has placeholders for benchmark numbers (intentional — filled in after running k6 in production).

**Type consistency:** Dashboard `Me`, `ApiKey`, `CreatedKey`, `RecentUsageRow`, `QuotasResponse`, `PublicMetrics` defined in Task 2 used unchanged in Tasks 3, 5–8. Backend `AdminHandler` defined in Task 10 wired in Tasks 10 (server.go) and 16 (deploy via env var).

**Caveat noted:** The `Quotas.tsx` page hardcodes capacity values from `rules.yaml` so it can compute percentages. This is a spec drift risk — if you change a capacity in the limiter config, you must also change it in `web/src/routes/Quotas.tsx`. The right long-term fix is a `GET /api/quotas/capacities` endpoint that returns the current capacity per rule. That is **future work**, deliberately deferred to keep this plan to 18 tasks.
