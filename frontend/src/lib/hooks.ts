import { useMutation, useQuery, useQueryClient, type QueryKey } from "@tanstack/react-query";
import { toast } from "sonner";
import { api, errorMessage } from "./api";
import type { Client, Member, User } from "./types";

export function useUsers(enabled = true) {
  return useQuery({ queryKey: ["users", "all"], queryFn: async () => (await api.list<User>("/users?page_size=200&active=true")).items, enabled, staleTime: 60_000 });
}

export function useClients(enabled = true) {
  return useQuery({ queryKey: ["clients", "all"], queryFn: async () => (await api.list<Client>("/clients?page_size=200")).items, enabled, staleTime: 60_000 });
}

export function useMembers(projectId: string) {
  return useQuery({ queryKey: ["project", projectId, "members"], queryFn: () => api.get<Member[]>(`/projects/${projectId}/members`) });
}

/** Mutation that toasts on success/failure and invalidates the given keys. */
export function useAction<TVars, TRes = unknown>(fn: (v: TVars) => Promise<TRes>, opts: { success?: string; invalidate?: QueryKey[]; onSuccess?: (r: TRes, v: TVars) => void; silentError?: boolean } = {}) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: fn,
    onSuccess: (r, v) => {
      if (opts.success) toast.success(opts.success);
      opts.invalidate?.forEach((k) => qc.invalidateQueries({ queryKey: k }));
      opts.onSuccess?.(r, v);
    },
    onError: (e) => {
      if (!opts.silentError) toast.error(errorMessage(e));
    },
  });
}

/** Whether the server can send email (SMTP configured). Assumed on until known, so notices do not flash. */
export function useEmailEnabled(): boolean {
  const q = useQuery({ queryKey: ["public-settings"], queryFn: () => api.get<{ email_enabled?: boolean }>("/settings/public"), staleTime: 10 * 60_000 });
  return q.data?.email_enabled !== false;
}

export const EMAIL_OFF_NOTICE = "Email sending is not set up on this server yet, so emails will not be sent. In-app notifications and the client portal still work.";
