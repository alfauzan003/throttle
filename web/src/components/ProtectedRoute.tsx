import { Navigate, Outlet, useLocation } from "react-router-dom";

import { useMe } from "../hooks/useMe";

export default function ProtectedRoute() {
  const { me, loading } = useMe();
  const location = useLocation();

  if (loading) {
    return <div className="text-stone-400">loading...</div>;
  }

  if (!me) {
    return <Navigate to={`/login?next=${encodeURIComponent(location.pathname)}`} replace />;
  }

  return <Outlet />;
}
