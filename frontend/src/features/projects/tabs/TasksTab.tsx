import { Fragment, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronRight, ListTodo, Pencil, Plus, Search, Trash2 } from "lucide-react";
import { api, request } from "@/lib/api";
import type { Dependency, Phase, Task } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { ConfirmDialog } from "@/components/ui/dialog";
import { Input, Select } from "@/components/ui/input";
import { Badge, Card, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, ProgressBar, QueryState, StatusBadge } from "@/components/common";
import { TaskDetailDialog, TaskFormDialog } from "@/features/tasks/TaskComponents";
import { fmtDate, fmtPct, humanize } from "@/lib/format";
import { useAction } from "@/lib/hooks";
import { useAuth } from "@/features/auth/auth";
import type { TabProps } from "../ProjectWorkspace";
import { PhaseDialog } from "../PhaseDialog";

export function useProjectTasks(projectId: string) {
  return useQuery({
    queryKey: ["project", projectId, "tasks"],
    queryFn: async () => {
      const r = await request<Task[]>(`/projects/${projectId}/tasks`);
      return { tasks: r.data ?? [], dependencies: (r.raw.dependencies as Dependency[]) ?? [] };
    },
  });
}
export function usePhases(projectId: string) {
  return useQuery({ queryKey: ["project", projectId, "phases"], queryFn: () => api.get<Phase[]>(`/projects/${projectId}/phases`) });
}

export default function TasksTab({ project, perms }: TabProps) {
  const { user } = useAuth();
  const tq = useProjectTasks(project.id);
  const pq = usePhases(project.id);
  const [search, setSearch] = useState("");
  const [status, setStatus] = useState("");
  const [mine, setMine] = useState(false);
  const [form, setForm] = useState<{ open: boolean; task?: Task; parent?: string; phase?: string }>({ open: false });
  const [detail, setDetail] = useState<string | null>(null);
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [phaseDlg, setPhaseDlg] = useState<{ open: boolean; phase?: Phase }>({ open: false });
  const [delPhase, setDelPhase] = useState<Phase | null>(null);
  const removePhase = useAction((id: string) => api.del(`/phases/${id}`), { success: "Phase removed", invalidate: [["project", project.id]], onSuccess: () => setDelPhase(null) });

  const tasks = tq.data?.tasks ?? [];
  const phases = pq.data ?? [];
  const filtered = useMemo(
    () =>
      tasks.filter(
        (t) =>
          (!search || t.title.toLowerCase().includes(search.toLowerCase())) &&
          (!status || (status === "OVERDUE" ? t.is_overdue : t.status === status)) &&
          (!mine || t.assignee_id === user?.id),
      ),
    [tasks, search, status, mine, user],
  );
  const totalWeight = phases.filter((p) => p.status !== "CANCELLED").reduce((s, p) => s + p.weight, 0);
  const children = useMemo(() => {
    const m = new Map<string, Task[]>();
    filtered.forEach((t) => t.parent_task_id && m.set(t.parent_task_id, [...(m.get(t.parent_task_id) ?? []), t]));
    return m;
  }, [filtered]);

  const row = (t: Task, sub = false) => (
    <TR key={t.id} className="cursor-pointer" onClick={() => setDetail(t.id)}>
      <TD className={sub ? "pl-10" : ""}>
        <div className="flex items-center gap-2">
          {sub && <span className="text-muted-foreground">↳</span>}
          <span className="font-medium">{t.title}</span>
          {!t.client_visible && <Badge tone="outline">Internal</Badge>}
        </div>
      </TD>
      <TD className="text-sm">{t.assignee_name ?? <span className="text-muted-foreground">Unassigned</span>}</TD>
      <TD><StatusBadge status={t.status} /></TD>
      <TD><StatusBadge status={t.priority} /></TD>
      <TD className="text-sm whitespace-nowrap">{fmtDate(t.start_date, "d MMM")} – <span className={t.is_overdue ? "font-medium text-red-700" : ""}>{fmtDate(t.due_date, "d MMM yyyy")}</span></TD>
      <TD>
        <div className="flex items-center gap-2">
          <ProgressBar value={t.completion_pct} size="sm" className="w-20" />
          <span className="text-xs tabular">{t.completion_pct}%</span>
        </div>
      </TD>
      <TD className="text-right text-sm tabular">{t.weight}</TD>
      <TD className="text-right">
        {perms.manage && !sub && (
          <Button size="sm" variant="ghost" onClick={(e) => { e.stopPropagation(); setForm({ open: true, parent: t.id }); }}>+ Subtask</Button>
        )}
      </TD>
    </TR>
  );

  return (
    <div>
      <div className="mb-4 flex flex-col gap-2 sm:flex-row sm:items-center">
        <div className="relative max-w-xs flex-1">
          <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
          <Input placeholder="Search tasks" className="pl-8" value={search} onChange={(e) => setSearch(e.target.value)} aria-label="Search tasks" />
        </div>
        <Select className="sm:w-44" value={status} onChange={(e) => setStatus(e.target.value)} aria-label="Status filter">
          <option value="">All statuses</option>
          <option value="OVERDUE">Overdue</option>
          {["BACKLOG", "TODO", "IN_PROGRESS", "BLOCKED", "IN_REVIEW", "COMPLETED", "CANCELLED"].map((s) => (
            <option key={s} value={s}>{humanize(s)}</option>
          ))}
        </Select>
        <label className="flex items-center gap-2 text-sm text-slate-600">
          <input type="checkbox" checked={mine} onChange={(e) => setMine(e.target.checked)} /> Assigned to me
        </label>
        <div className="flex-1" />
        {perms.manage && (
          <>
            <Button variant="outline" onClick={() => setPhaseDlg({ open: true })}><Plus /> New phase</Button>
            <Button onClick={() => setForm({ open: true })} disabled={phases.length === 0} title={phases.length === 0 ? "Add a phase first" : undefined}><Plus /> New task</Button>
          </>
        )}
      </div>
      <QueryState q={tq}>
        {() =>
          phases.length === 0 ? (
            <EmptyState icon={ListTodo} title="Start by adding a phase" description="Work is organised as phases → tasks → subtasks, all managed here. Add a phase such as design, procurement or installation, then add tasks to it." action={perms.manage && <Button onClick={() => setPhaseDlg({ open: true })}><Plus /> Add first phase</Button>} />
          ) : (
            <Card>
              <Table>
                <THead>
                  <TR>
                    <TH>Task</TH>
                    <TH>Assignee</TH>
                    <TH>Status</TH>
                    <TH>Priority</TH>
                    <TH>Dates</TH>
                    <TH>Completion</TH>
                    <TH className="text-right">Weight</TH>
                    <TH />
                  </TR>
                </THead>
                <TBody>
                  {phases.map((ph) => {
                    const top = filtered.filter((t) => t.phase_id === ph.id && !t.parent_task_id);
                    const orphanSubs = filtered.filter((t) => t.phase_id === ph.id && t.parent_task_id && !filtered.some((p) => p.id === t.parent_task_id));
                    if (top.length + orphanSubs.length === 0 && (search || status || mine)) return null;
                    const isCollapsed = collapsed[ph.id];
                    return (
                      <Fragment key={ph.id}>
                        <tr className="bg-slate-50" data-testid={`phase-${ph.id}`}>
                          <td colSpan={8} className="px-3 py-2">
                            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
                              <button className="flex min-w-0 flex-1 items-center gap-2 text-left text-sm font-semibold cursor-pointer" onClick={() => setCollapsed((c) => ({ ...c, [ph.id]: !c[ph.id] }))} aria-expanded={!isCollapsed} aria-label={`${isCollapsed ? "Expand" : "Collapse"} phase ${ph.name}`}>
                                <ChevronRight className={"h-4 w-4 shrink-0 transition-transform " + (isCollapsed ? "" : "rotate-90")} />
                                <span className="truncate">{ph.name}</span>
                                <StatusBadge status={ph.status} />
                                <span className="hidden font-normal text-muted-foreground md:inline">
                                  weight {ph.weight}{totalWeight > 0 && ph.status !== "CANCELLED" ? ` (${fmtPct((ph.weight / totalWeight) * 100, 0)} of project)` : ""}
                                  {ph.start_date && ` · ${fmtDate(ph.start_date, "d MMM")} – ${fmtDate(ph.end_date, "d MMM yyyy")}`}
                                </span>
                              </button>
                              <div className="flex items-center gap-2">
                                <ProgressBar value={ph.progress} size="sm" className="w-24" label={`${ph.name} progress`} />
                                <span className="w-9 text-right text-xs tabular">{fmtPct(ph.progress, 0)}</span>
                              </div>
                              {perms.manage && (
                                <div className="flex items-center">
                                  <Button size="sm" variant="ghost" onClick={() => setForm({ open: true, phase: ph.id })}><Plus /> Task</Button>
                                  <Button size="icon-sm" variant="ghost" aria-label={`Edit phase ${ph.name}`} onClick={() => setPhaseDlg({ open: true, phase: ph })}><Pencil /></Button>
                                  <Button size="icon-sm" variant="ghost" aria-label={`Delete phase ${ph.name}`} onClick={() => setDelPhase(ph)}><Trash2 /></Button>
                                </div>
                              )}
                            </div>
                          </td>
                        </tr>
                        {!isCollapsed && top.length + orphanSubs.length === 0 && (
                          <tr><td colSpan={8} className="px-10 py-3 text-sm text-muted-foreground">No tasks in this phase yet.{perms.manage && <> <button className="font-medium text-primary hover:underline cursor-pointer" onClick={() => setForm({ open: true, phase: ph.id })}>Add a task</button></>}</td></tr>
                        )}
                        {!isCollapsed && top.map((t) => [row(t), ...(children.get(t.id) ?? []).map((s) => row(s, true))])}
                        {!isCollapsed && orphanSubs.map((s) => row(s, true))}
                      </Fragment>
                    );
                  })}
                </TBody>
              </Table>
            </Card>
          )
        }
      </QueryState>
      <PhaseDialog open={phaseDlg.open} onOpenChange={(o) => setPhaseDlg((d) => ({ ...d, open: o }))} projectId={project.id} phase={phaseDlg.phase} nextSeq={(phases.at(-1)?.sequence ?? 0) + 1} />
      <ConfirmDialog
        open={!!delPhase}
        onOpenChange={(o) => !o && setDelPhase(null)}
        title={`Delete phase "${delPhase?.name}"?`}
        description="Only empty phases can be deleted. To keep history, set a phase with tasks to Cancelled instead of deleting it."
        confirmLabel="Delete phase"
        destructive
        loading={removePhase.isPending}
        onConfirm={() => delPhase && removePhase.mutate(delPhase.id)}
      />
      <TaskFormDialog open={form.open} onOpenChange={(o) => setForm((f) => ({ ...f, open: o }))} projectId={project.id} phases={phases} tasks={tasks} task={form.task} defaultParentId={form.parent} defaultPhaseId={form.phase} />
      <TaskDetailDialog
        taskId={detail}
        open={!!detail}
        onOpenChange={(o) => !o && setDetail(null)}
        allTasks={tasks}
        onEdit={(t) => {
          setDetail(null);
          setForm({ open: true, task: tasks.find((x) => x.id === t.id) ?? t });
        }}
      />
    </div>
  );
}
