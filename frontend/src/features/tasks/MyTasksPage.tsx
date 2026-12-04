import { useState } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ClipboardCheck } from "lucide-react";
import { api } from "@/lib/api";
import type { Task } from "@/lib/types";
import { Card, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, PageHeader, ProgressBar, QueryState, StatCard, StatusBadge } from "@/components/common";
import { TaskDetailDialog } from "./TaskComponents";
import { fmtDate } from "@/lib/format";

export default function MyTasksPage() {
  const [done, setDone] = useState(false);
  const [sel, setSel] = useState<string | null>(null);
  const q = useQuery({ queryKey: ["tasks", "mine", done], queryFn: () => api.get<Task[]>(`/tasks/mine${done ? "?include_done=true" : ""}`) });
  const tasks = q.data ?? [];
  const overdue = tasks.filter((t) => t.is_overdue).length;
  const week = new Date(Date.now() + 7 * 86400000).toISOString().slice(0, 10);
  const dueSoon = tasks.filter((t) => !t.is_overdue && t.status !== "COMPLETED" && t.due_date <= week).length;

  return (
    <div>
      <PageHeader title="My tasks" description="Work assigned to you across all projects. Open a task to update progress, upload evidence or comment." />
      <div className="mb-6 grid gap-4 sm:grid-cols-3">
        <StatCard label="Open tasks" value={tasks.filter((t) => t.status !== "COMPLETED" && t.status !== "CANCELLED").length} />
        <StatCard label="Overdue" value={overdue} tone="red" />
        <StatCard label="Due in the next 7 days" value={dueSoon} tone="amber" />
      </div>
      <label className="mb-3 flex items-center gap-2 text-sm text-slate-600"><input type="checkbox" checked={done} onChange={(e) => setDone(e.target.checked)} /> Show completed and cancelled</label>
      <QueryState q={q}>
        {(ts) =>
          ts.length === 0 ? (
            <EmptyState icon={ClipboardCheck} title="No tasks assigned" description="When a project manager assigns you work it will appear here." />
          ) : (
            <Card>
              <Table>
                <THead><TR><TH>Task</TH><TH>Project</TH><TH>Status</TH><TH>Due</TH><TH className="w-40">Completion</TH></TR></THead>
                <TBody>
                  {ts.map((t) => (
                    <TR key={t.id} className="cursor-pointer" onClick={() => setSel(t.id)}>
                      <TD><div className="font-medium">{t.title}</div><div className="text-xs text-muted-foreground">{t.phase_name}</div></TD>
                      <TD className="text-sm"><Link to={`/projects/${t.project_id}`} onClick={(e) => e.stopPropagation()} className="hover:underline">{t.project_name}</Link></TD>
                      <TD><StatusBadge status={t.status} /></TD>
                      <TD className={"text-sm " + (t.is_overdue ? "font-medium text-red-700" : "")}>{fmtDate(t.due_date)}{t.is_overdue && " · overdue"}</TD>
                      <TD><div className="flex items-center gap-2"><ProgressBar value={t.completion_pct} size="sm" /><span className="text-xs tabular">{t.completion_pct}%</span></div></TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </Card>
          )
        }
      </QueryState>
      <TaskDetailDialog taskId={sel} open={!!sel} onOpenChange={(o) => !o && setSel(null)} />
    </div>
  );
}
