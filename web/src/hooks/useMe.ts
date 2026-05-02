import { useEffect, useState } from "react";

import { api } from "../api/client";
import { ApiError, type Me } from "../api/types";

interface State {
  me: Me | null;
  loading: boolean;
  error: string | null;
}

let cached: Me | null | undefined;

export function useMe(): State {
  const [state, setState] = useState<State>({
    me: cached ?? null,
    loading: cached === undefined,
    error: null
  });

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
          setState({ me, loading: false, error: null });
        }
      })
      .catch((error: unknown) => {
        if (error instanceof ApiError && error.status === 401) {
          cached = null;
          if (!cancelled) {
            setState({ me: null, loading: false, error: null });
          }
          return;
        }

        if (!cancelled) {
          setState({ me: null, loading: false, error: String(error) });
        }
      });

    return () => {
      cancelled = true;
    };
  }, []);

  return state;
}

export function clearMeCache() {
  cached = undefined;
}
