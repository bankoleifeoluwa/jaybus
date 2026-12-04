import { useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { History } from "lucide-react";
import { api } from "@/lib/api";
import type { ActivityLog } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Badge, Card } from "@/components/ui/misc";
import { EmptyState, QueryState } from "@/components/common";
import { describeAction, fmtDateTime, humanize } from "@/lib/format";
import type { TabProps } from "../ProjectWorkspace";

function fmtVal(v: unknown): string {
  if (v === null || v === undefined || v === "") return "—";
  if (typeof v === "object") return JSON.stringify(v);
  return String(v);
}

export function ChangeDiff({ before, after }: { before: Record<string, unknown> | null; after: Record<string, unknown> | null }) {
  const keys = Array.from(new Set([...Object.keys(before ?? {}), ...Object.keys(after ?? {})])).filter((k) => !["id", "created_at", "updated_at", "project_id"].includes(k));
  if (keys.length === 0) return null;
  return (
    <div className="mt-2 overflow-x-auto rounded-md bg-slate-50 p-2 text-xs">
      <table>
        <tbody>
          {keys.slice(0, 12).map((k) => (
            <tr key={k}>
              <td className="pr-3 align-top text-muted-foreground">{humanize(k)}</td>
              {before && <td className="pr-2 align-top text-red-700 line-through decoration-red-300">{before[k] !== undefined ? fmtVal(before[k]) : ""}</td>}
              <td className="align-top text-emerald-800">{after?.[k] !== undefined ? fmtVal(after[k]) : ""}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export default function ActivityTab({ project }: TabProps) {
  const [page, setPage] = useState(1);
  const q = useQuery({ queryKey: ["project", project.id, "activity", page], queryFn: () => api.list<ActivityLog>(`/projects/${project.id}/activity?page=${page}&page_size=30`), placeholderData: keepPreviousData });
  return (
    <QueryState q={q}>
      {(d) =>
        d.items.length === 0 ? (
          <EmptyState icon={History} title="No activity yet" />
        ) : (
          <Card className="p-5">
            <p className="mb-4 text-xs text-muted-foreground">Append-only audit trail. Records cannot be edited or deleted.</p>
            <ol className="relative space-y-5 border-l pl-5">
              {d.items.map((a) => (
                <li key={a.id}>
                  <span className="absolute -left-1.5 mt-1.5 h-3 w-3 rounded-full border-2 border-white bg-slate-400" />
                  <div className="text-sm">
                    <span className="font-medium">{a.actor_name || "System"}</span>{" "}
                    {a.actor_type !== "USER" && <Badge tone={a.actor_type === "CLIENT" ? "violet" : "neutral"} className="mr-1">{humanize(a.actor_type)}</Badge>}
                    <span className="text-slate-700">{describeAction(a.action)}</span>
                    {(a.after as { title?: string; name?: string } | null)?.title && <span className="text-slate-700"> “{(a.after as { title: string }).title}”</span>}
                  </div>
                  <div className="text-xs text-muted-foreground">{fmtDateTime(a.created_at)} · {a.action}</div>
                  <ChangeDiff before={a.before} after={a.after} />
                </li>
              ))}
            </ol>
            <div className="mt-6 flex items-center justify-between text-sm text-muted-foreground">
              <span>{d.meta.total} events</span>
              <div className="flex gap-2">
                <Button size="sm" variant="outline" disabled={page === 1} onClick={() => setPage((p) => p - 1)}>Newer</Button>
                <Button size="sm" variant="outline" disabled={page * 30 >= (d.meta.total ?? 0)} onClick={() => setPage((p) => p + 1)}>Older</Button>
              </div>
            </div>
          </Card>
        )
      }
    </QueryState>
  );
}
