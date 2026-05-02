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

  return (
    <div className="min-h-screen bg-[radial-gradient(circle_at_top,_rgba(201,170,96,0.15),_transparent_28%),linear-gradient(180deg,_#13100d_0%,_#0b0d10_60%,_#090a0c_100%)] text-stone-100">
      <header className="border-b border-stone-800/80 bg-black/20 backdrop-blur-sm">
        <div className="mx-auto flex w-full max-w-6xl items-center gap-6 px-6 py-4">
          <Link to="/" className="font-mono text-sm font-bold uppercase tracking-[0.32em] text-stone-100">
            throttle
          </Link>

          <nav className="flex gap-4 text-sm text-stone-400">
            <Link to="/metrics" className="transition hover:text-stone-100">
              metrics
            </Link>
          </nav>

          <div className="ml-auto text-sm">
            {inApp ? (
              <nav className="flex items-center gap-4 text-stone-400">
                <Link to="/app" className="transition hover:text-stone-100">
                  home
                </Link>
                <Link to="/app/keys" className="transition hover:text-stone-100">
                  keys
                </Link>
                <Link to="/app/usage" className="transition hover:text-stone-100">
                  usage
                </Link>
                <Link to="/app/quotas" className="transition hover:text-stone-100">
                  quotas
                </Link>
                {me ? <span className="text-stone-500">{me.github_login}</span> : null}
                <button type="button" className="transition hover:text-stone-100" onClick={() => void handleLogout()}>
                  sign out
                </button>
              </nav>
            ) : me ? (
              <nav className="flex items-center gap-4 text-stone-400">
                <span className="text-stone-500">{me.github_login}</span>
                <Link to="/app" className="transition hover:text-stone-100">
                  dashboard
                </Link>
                <button type="button" className="transition hover:text-stone-100" onClick={() => void handleLogout()}>
                  sign out
                </button>
              </nav>
            ) : (
              <Link to="/login" className="transition hover:text-stone-100">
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
