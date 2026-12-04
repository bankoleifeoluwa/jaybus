import { useState } from "react";
import { Link } from "react-router-dom";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { Bell, CheckCheck } from "lucide-react";
import { api, request } from "@/lib/api";
import type { Notification } from "@/lib/types";
import { useAction } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/misc";
import { EmptyState, PageHeader, QueryState } from "@/components/common";
import { fmtDateTime } from "@/lib/format";
import { cn } from "@/lib/utils";

export default function NotificationsPage() {
  const [unread, setUnread] = useState(false);
  const [page, setPage] = useState(1);
  const q = useQuery({
    queryKey: ["notifications", "page", unread, page],
    queryFn: async () => {
      const r = await request<Notification[]>(`/notifications?page=${page}&page_size=30${unread ? "&unread=true" : ""}`);
      return { items: r.data ?? [], total: r.meta?.total ?? 0, unread: r.meta?.unread ?? 0 };
    },
    placeholderData: keepPreviousData,
  });
  const readAll = useAction(() => api.post("/notifications/read-all"), { invalidate: [["notifications"]] });
  const read = useAction((id: string) => api.post(`/notifications/${id}/read`), { invalidate: [["notifications"]] });
  return (
    <div>
      <PageHeader
        title="Notifications"
        description="Assignments, completions, approvals and delays. Configure which ones you receive in Settings."
        actions={<Button variant="outline" onClick={() => readAll.mutate(undefined)} disabled={!q.data?.unread}><CheckCheck /> Mark all read</Button>}
      />
      <label className="mb-3 flex items-center gap-2 text-sm text-slate-600"><input type="checkbox" checked={unread} onChange={(e) => { setUnread(e.target.checked); setPage(1); }} /> Unread only</label>
      <QueryState q={q}>
        {(d) =>
          d.items.length === 0 ? <EmptyState icon={Bell} title="No notifications" /> : (
            <Card className="divide-y">
              {d.items.map((n) => (
                <div key={n.id} className={cn("flex items-start gap-3 px-4 py-3", !n.read_at && "bg-blue-50/40")}>
                  <span className={cn("mt-1.5 h-2 w-2 shrink-0 rounded-full", n.read_at ? "bg-slate-200" : "bg-primary")} />
                  <div className="min-w-0 flex-1">
                    <div className="text-sm font-medium">{n.title}</div>
                    <div className="whitespace-pre-line text-sm text-slate-600">{n.body}</div>
                    <div className="mt-1 text-xs text-muted-foreground">
                      {fmtDateTime(n.created_at)}
                      {n.project_id && <> · <Link to={`/projects/${n.project_id}`} className="text-primary hover:underline" onClick={() => !n.read_at && read.mutate(n.id)}>Open project</Link></>}
                    </div>
                  </div>
                  {!n.read_at && <Button size="sm" variant="ghost" onClick={() => read.mutate(n.id)}>Mark read</Button>}
                </div>
              ))}
              <div className="flex items-center justify-between px-4 py-2.5 text-sm text-muted-foreground">
                <span>{d.total} notification(s)</span>
                <div className="flex gap-2">
                  <Button size="sm" variant="outline" disabled={page === 1} onClick={() => setPage((p) => p - 1)}>Previous</Button>
                  <Button size="sm" variant="outline" disabled={page * 30 >= d.total} onClick={() => setPage((p) => p + 1)}>Next</Button>
                </div>
              </div>
            </Card>
          )
        }
      </QueryState>
    </div>
  );
}
