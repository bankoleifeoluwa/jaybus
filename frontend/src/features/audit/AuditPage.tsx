import { Fragment, useState } from "react";
import { Link } from "react-router-dom";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { ScrollText } from "lucide-react";
import { api } from "@/lib/api";
import type { ActivityLog } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Select } from "@/components/ui/input";
import { Badge, Card, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, PageHeader, QueryState } from "@/components/common";
import { ChangeDiff } from "@/features/projects/tabs/ActivityTab";
import { fmtDateTime, humanize } from "@/lib/format";

const TYPES = ["project", "task", "phase", "milestone", "dependency", "baseline", "progress_adjustment", "share_link", "document", "project_update", "report", "expense", "user", "client", "settings", "project_member"];

export default function AuditPage() {
  const [type, setType] = useState("");
  const [page, setPage] = useState(1);
  const [open, setOpen] = useState<string | null>(null);
  const q = useQuery({ queryKey: ["audit", type, page], queryFn: () => api.list<ActivityLog>(`/audit-logs?page=${page}&page_size=50${type ? "&entity_type=" + type : ""}`), placeholderData: keepPreviousData });
  return (
    <div>
      <PageHeader title="Audit log" description="Append-only record of significant actions across the system. Never exposed to clients." />
      <Select className="mb-4 w-56" value={type} onChange={(e) => { setType(e.target.value); setPage(1); }} aria-label="Entity type">
        <option value="">All entity types</option>
        {TYPES.map((t) => <option key={t} value={t}>{humanize(t)}</option>)}
      </Select>
      <QueryState q={q}>
        {(d) =>
          d.items.length === 0 ? <EmptyState icon={ScrollText} title="No audit records" /> : (
            <Card>
              <Table>
                <THead><TR><TH>When</TH><TH>Actor</TH><TH>Action</TH><TH>Entity</TH><TH>Project</TH><TH /></TR></THead>
                <TBody>
                  {d.items.map((a) => (
                    <Fragment key={a.id}>
                      <TR>
                        <TD className="text-sm whitespace-nowrap">{fmtDateTime(a.created_at)}</TD>
                        <TD className="text-sm">{a.actor_name || "System"} {a.actor_type !== "USER" && <Badge tone={a.actor_type === "CLIENT" ? "violet" : "neutral"}>{humanize(a.actor_type)}</Badge>}</TD>
                        <TD className="font-mono text-xs">{a.action}</TD>
                        <TD className="text-sm">{humanize(a.entity_type)}</TD>
                        <TD className="text-sm">{a.project_id ? <Link to={`/projects/${a.project_id}/activity`} className="text-primary hover:underline">Open</Link> : "—"}</TD>
                        <TD className="text-right">{(a.before || a.after) && <Button size="sm" variant="ghost" onClick={() => setOpen(open === a.id ? null : a.id)}>{open === a.id ? "Hide" : "Changes"}</Button>}</TD>
                      </TR>
                      {open === a.id && (
                        <tr><td colSpan={6} className="px-3 pb-3"><ChangeDiff before={a.before} after={a.after} />{a.metadata && <pre className="mt-1 text-xs text-muted-foreground">{JSON.stringify(a.metadata)}</pre>}</td></tr>
                      )}
                    </Fragment>
                  ))}
                </TBody>
              </Table>
              <div className="flex items-center justify-between border-t px-4 py-2.5 text-sm text-muted-foreground">
                <span>{d.meta.total} record(s)</span>
                <div className="flex gap-2">
                  <Button size="sm" variant="outline" disabled={page === 1} onClick={() => setPage((p) => p - 1)}>Previous</Button>
                  <Button size="sm" variant="outline" disabled={page * 50 >= (d.meta.total ?? 0)} onClick={() => setPage((p) => p + 1)}>Next</Button>
                </div>
              </div>
            </Card>
          )
        }
      </QueryState>
    </div>
  );
}
