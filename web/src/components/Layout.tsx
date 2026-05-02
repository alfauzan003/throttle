import { Link, Outlet, useLocation, useNavigate } from "react-router-dom";

import { api } from "../api/client";
import { clearMeCache, useMe } from "../hooks/useMe";

export default function Layout() {
  const location = useLocation();
  const navigate = useNavigate();
  const inApp = location.pathname.startsWith("/app");
  const { me } = useMe();

  async function handleLogout() {
    await api.logout();
    clearMeCache();
    navigate("/login");
  }

  function navLink(to: string, label: string, exact = false) {
    const active = exact ? location.pathname === to : location.pathname === to || location.pathname.startsWith(to + "/");
    return (
      <Link
        to={to}
        className={`transition ${active ? "text-stone-100 border-b border-amber-400 pb-px" : "text-stone-400 hover:text-stone-100"}`}
      >
        {label}
      </Link>
    );
  }

  return (
    <div className="min-h-screen bg-[radial-gradient(circle_at_top,_rgba(180,150,60,0.10),_transparent_28%),linear-gradient(180deg,_#13100d_0%,_#0a0c10_60%,_#080a0d_100%)] text-stone-100">
      <header className="border-b border-white/[0.06] bg-black/20 backdrop-blur-sm">
        <div className="mx-auto flex w-full max-w-6xl items-center gap-6 px-6 py-4">
          <Link to="/" className="font-mono text-sm font-bold uppercase tracking-[0.32em] text-stone-100">
            throttle
          </Link>

          <nav className="flex gap-4 text-sm">
            {navLink("/metrics", "metrics", true)}
          </nav>

          <div className="ml-auto text-sm">
            {inApp ? (
              <nav className="flex items-center gap-4">
                {navLink("/app", "home", true)}
                {navLink("/app/keys", "keys")}
                {navLink("/app/usage", "usage")}
                {navLink("/app/quotas", "quotas")}
                {me ? <span className="text-stone-500">{me.github_login}</span> : null}
                <button type="button" className="text-stone-400 transition hover:text-stone-100" onClick={() => void handleLogout()}>
                  sign out
                </button>
              </nav>
            ) : me ? (
              <nav className="flex items-center gap-4 text-stone-400">
                <span className="text-stone-500">{me.github_login}</span>
                <Link to="/app" className="transition hover:text-stone-100">dashboard</Link>
                <button type="button" className="transition hover:text-stone-100" onClick={() => void handleLogout()}>
                  sign out
                </button>
              </nav>
            ) : (
              <Link to="/login" className="text-stone-400 transition hover:text-stone-100">
                sign in
              </Link>
            )}
          </div>
        </div>
      </header>

      <main className="mx-auto w-full max-w-6xl flex-1 px-6 py-10">
        <Outlet />
      </main>
    </div>
  );
}
