import { Fragment, useMemo, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { ChevronRight, ListTodo, Plus, Search } from "lucide-react";
import { api, request } from "@/lib/api";
import type { Dependency, Phase, Task } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Input, Select } from "@/components/ui/input";
import { Badge, Card, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, ProgressBar, QueryState, StatusBadge } from "@/components/common";
import { TaskDetailDialog, TaskFormDialog } from "@/features/tasks/TaskComponents";
import { fmtDate, humanize } from "@/lib/format";
import { useAuth } from "@/features/auth/auth";
import type { TabProps } from "../ProjectWorkspace";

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
          <Button onClick={() => setForm({ open: true })} disabled={phases.length === 0} title={phases.length === 0 ? "Create a phase first" : undefined}>
            <Plus /> New task
          </Button>
        )}
      </div>
      <QueryState q={tq}>
        {() =>
          phases.length === 0 ? (
            <EmptyState icon={ListTodo} title="No phases yet" description="Projects are organised as phases → tasks → subtasks. Create a phase in the Phases tab first." />
          ) : tasks.length === 0 ? (
            <EmptyState icon={ListTodo} title="No tasks yet" description="Add tasks with weights and deadlines to start calculating progress." action={perms.manage && <Button onClick={() => setForm({ open: true })}><Plus /> New task</Button>} />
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
                        <tr className="bg-slate-50">
                          <td colSpan={8} className="px-3 py-2">
                            <button className="flex w-full items-center gap-2 text-left text-sm font-semibold cursor-pointer" onClick={() => setCollapsed((c) => ({ ...c, [ph.id]: !c[ph.id] }))} aria-expanded={!isCollapsed}>
                              <ChevronRight className={"h-4 w-4 transition-transform " + (isCollapsed ? "" : "rotate-90")} />
                              {ph.name}
                              <span className="font-normal text-muted-foreground">· weight {ph.weight} · {Math.round(ph.progress)}% complete · {top.length} task(s)</span>
                              {perms.manage && (
                                <span className="ml-auto text-xs font-medium text-primary" onClick={(e) => { e.stopPropagation(); setForm({ open: true, phase: ph.id }); }}>+ Add task</span>
                              )}
                            </button>
                          </td>
                        </tr>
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
