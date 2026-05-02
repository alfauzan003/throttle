import { useEffect, useState } from "react";

import { api } from "../api/client";
import { ApiError, type Me } from "../api/types";

interface State {
  me: Me | null;
  loading: boolean;
  error: string | null;
}

let cached: Me | null | undefined;
const listeners = new Set<(s: State) => void>();

function broadcast(s: State) {
  for (const fn of listeners) fn(s);
}

export function useMe(): State {
  const [state, setState] = useState<State>({
    me: cached ?? null,
    loading: cached === undefined,
    error: null
  });

  useEffect(() => {
    listeners.add(setState);
    return () => {
      listeners.delete(setState);
    };
  }, []);

  useEffect(() => {
    if (cached !== undefined) {
      return;
    }

    let cancelled = false;
    api
      .me()
      .then((me) => {
        cached = me;
        if (!cancelled) {
          broadcast({ me, loading: false, error: null });
        }
      })
      .catch((error: unknown) => {
        if (error instanceof ApiError && error.status === 401) {
          cached = null;
          if (!cancelled) {
            broadcast({ me: null, loading: false, error: null });
          }
          return;
        }

        if (!cancelled) {
          broadcast({ me: null, loading: false, error: String(error) });
        }
      });

    return () => {
      cancelled = true;
    };
  }, []);

  return state;
}

export function clearMeCache() {
  cached = null;
  broadcast({ me: null, loading: false, error: null });
}
