import { useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { FolderKanban, Plus, Search } from "lucide-react";
import { api } from "@/lib/api";
import type { Project } from "@/lib/types";
import { useAuth } from "@/features/auth/auth";
import { Button } from "@/components/ui/button";
import { Input, Select } from "@/components/ui/input";
import { Card, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, PageHeader, ProgressBar, QueryState, StatusBadge } from "@/components/common";
import { fmtDate, fmtPct, humanize } from "@/lib/format";
import { ProjectFormDialog } from "./ProjectFormDialog";

export default function ProjectsPage() {
  const { can } = useAuth();
  const [params, setParams] = useSearchParams();
  const [open, setOpen] = useState(false);
  const search = params.get("search") ?? "";
  const status = params.get("status") ?? "";
  const archived = params.get("archived") === "1";
  const page = Number(params.get("page") ?? 1);
  const qs = useMemo(() => {
    const p = new URLSearchParams({ page: String(page), page_size: "25" });
    if (search) p.set("search", search);
    if (status) p.set("status", status);
    if (archived) p.set("include_archived", "true");
    return p.toString();
  }, [search, status, archived, page]);
  const q = useQuery({ queryKey: ["projects", qs], queryFn: () => api.list<Project>(`/projects?${qs}`), placeholderData: keepPreviousData });
  const update = (k: string, v: string) => {
    const p = new URLSearchParams(params);
    if (v) p.set(k, v);
    else p.delete(k);
    if (k !== "page") p.delete("page");
    setParams(p, { replace: true });
  };
  const total = q.data?.meta.total ?? 0;

  return (
    <div>
      <PageHeader
        title="Projects"
        description="All projects you manage or contribute to."
        actions={can("SUPER_ADMIN", "PROJECT_MANAGER") && (
          <Button onClick={() => setOpen(true)}>
            <Plus /> New project
          </Button>
        )}
      />
      <div className="mb-4 flex flex-col gap-2 sm:flex-row sm:items-center">
        <div className="relative max-w-sm flex-1">
          <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
          <Input placeholder="Search name, reference or client" className="pl-8" defaultValue={search} onChange={(e) => update("search", e.target.value)} aria-label="Search projects" />
        </div>
        <Select className="sm:w-44" value={status} onChange={(e) => update("status", e.target.value)} aria-label="Filter by status">
          <option value="">All statuses</option>
          {["DRAFT", "PLANNED", "ACTIVE", "ON_HOLD", "DELAYED", "COMPLETED", "CANCELLED"].map((s) => (
            <option key={s} value={s}>{humanize(s)}</option>
          ))}
        </Select>
        <label className="flex items-center gap-2 text-sm text-slate-600">
          <input type="checkbox" checked={archived} onChange={(e) => update("archived", e.target.checked ? "1" : "")} /> Include archived
        </label>
      </div>
      <QueryState q={q}>
        {(d) =>
          d.items.length === 0 ? (
            <EmptyState icon={FolderKanban} title="No projects found" description={search || status ? "Try different filters." : "Create your first project to get started."} />
          ) : (
            <Card>
              <Table>
                <THead>
                  <TR>
                    <TH>Project</TH>
                    <TH>Client</TH>
                    <TH>Manager</TH>
                    <TH>Status</TH>
                    <TH>Priority</TH>
                    <TH className="w-44">Progress</TH>
                    <TH>Planned finish</TH>
                  </TR>
                </THead>
                <TBody>
                  {d.items.map((p) => (
                    <TR key={p.id}>
                      <TD>
                        <Link to={`/projects/${p.id}`} className="font-medium text-slate-900 hover:underline">{p.name}</Link>
                        <div className="text-xs text-muted-foreground">{p.reference}</div>
                      </TD>
                      <TD className="text-sm">{p.client_name}</TD>
                      <TD className="text-sm">{p.manager_name ?? <span className="text-muted-foreground">Unassigned</span>}</TD>
                      <TD><StatusBadge status={p.status} /></TD>
                      <TD><StatusBadge status={p.priority} /></TD>
                      <TD>
                        <div className="flex items-center gap-2">
                          <ProgressBar value={p.published_progress} size="sm" />
                          <span className="w-10 text-right text-xs tabular">{fmtPct(p.published_progress, 0)}</span>
                        </div>
                      </TD>
                      <TD className="text-sm">{fmtDate(p.planned_end_date)}</TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
              <div className="flex items-center justify-between border-t px-4 py-2.5 text-sm text-muted-foreground">
                <span>{total} project{total === 1 ? "" : "s"}</span>
                <div className="flex gap-2">
                  <Button variant="outline" size="sm" disabled={page <= 1} onClick={() => update("page", String(page - 1))}>Previous</Button>
                  <Button variant="outline" size="sm" disabled={page * 25 >= total} onClick={() => update("page", String(page + 1))}>Next</Button>
                </div>
              </div>
            </Card>
          )
        }
      </QueryState>
      <ProjectFormDialog open={open} onOpenChange={setOpen} />
    </div>
  );
}
