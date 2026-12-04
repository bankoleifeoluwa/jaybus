import * as React from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { api, ApiError, setUnauthorizedHandler } from "@/lib/api";
import type { Role, User } from "@/lib/types";

interface AuthCtx {
  user: User | null;
  loading: boolean;
  login: (email: string, password: string) => Promise<User>;
  logout: () => Promise<void>;
  can: (...roles: Role[]) => boolean;
}

const Ctx = React.createContext<AuthCtx | null>(null);

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const qc = useQueryClient();
  const me = useQuery({
    queryKey: ["me"],
    queryFn: async () => {
      try {
        return await api.get<User>("/users/me");
      } catch (e) {
        if (e instanceof ApiError && e.status === 401) return null;
        throw e;
      }
    },
    staleTime: 5 * 60_000,
    retry: false,
  });

  React.useEffect(() => {
    setUnauthorizedHandler(() => qc.setQueryData(["me"], null));
  }, [qc]);

  // Keep the session alive while the app is open (slides the idle expiry and rotates CSRF).
  React.useEffect(() => {
    if (!me.data) return;
    const id = window.setInterval(() => api.post("/auth/refresh").catch(() => undefined), 20 * 60_000);
    return () => window.clearInterval(id);
  }, [me.data]);

  const value = React.useMemo<AuthCtx>(
    () => ({
      user: me.data ?? null,
      loading: me.isLoading,
      login: async (email, password) => {
        const u = await api.post<User>("/auth/login", { email, password });
        // Drop data cached for any previous user, but keep the "me" query (and its observer) alive.
        qc.removeQueries({ predicate: (q) => q.queryKey[0] !== "me" });
        qc.setQueryData(["me"], u);
        return u;
      },
      logout: async () => {
        await api.post("/auth/logout").catch(() => undefined);
        qc.removeQueries({ predicate: (q) => q.queryKey[0] !== "me" });
        qc.setQueryData(["me"], null);
      },
      can: (...roles) => !!me.data && roles.includes(me.data.role),
    }),
    [me.data, me.isLoading, qc],
  );
  return <Ctx.Provider value={value}>{children}</Ctx.Provider>;
}

export function useAuth() {
  const c = React.useContext(Ctx);
  if (!c) throw new Error("useAuth outside AuthProvider");
  return c;
}
