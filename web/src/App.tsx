import { BrowserRouter, Route, Routes } from "react-router-dom";

import Layout from "./components/Layout";
import ProtectedRoute from "./components/ProtectedRoute";
import AppHome from "./routes/AppHome";
import Keys from "./routes/Keys";
import Landing from "./routes/Landing";
import Login from "./routes/Login";
import PublicMetrics from "./routes/PublicMetrics";
import Quotas from "./routes/Quotas";
import Usage from "./routes/Usage";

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
