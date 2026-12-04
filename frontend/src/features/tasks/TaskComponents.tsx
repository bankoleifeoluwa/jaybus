import { useEffect, useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Link2, Paperclip, Send, Trash2, Upload } from "lucide-react";
import { api, ApiError } from "@/lib/api";
import type { Comment, DocumentItem, Phase, Task, TaskDetail, TaskStatus } from "@/lib/types";
import { useAction, useMembers } from "@/lib/hooks";
import { Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { Badge, Switch } from "@/components/ui/misc";
import { LoadingBlock, ProgressBar, StatusBadge } from "@/components/common";
import { fmtBytes, fmtDate, fmtDateTime, fmtRelative, humanize } from "@/lib/format";

const isoDate = z.string().regex(/^\d{4}-\d{2}-\d{2}$/, "Select a date");
export const taskSchema = z
  .object({
    title: z.string().trim().min(1, "Title is required").max(300),
    description: z.string().max(10000).optional(),
    phase_id: z.string().uuid("Select a phase"),
    parent_task_id: z.string().optional(),
    assignee_id: z.string().optional(),
    priority: z.enum(["LOW", "NORMAL", "HIGH", "URGENT"]),
    status: z.enum(["BACKLOG", "TODO", "IN_PROGRESS", "BLOCKED", "IN_REVIEW", "COMPLETED", "CANCELLED"]),
    start_date: isoDate,
    due_date: isoDate,
    weight: z.coerce.number({ message: "Enter a weight" }).gt(0, "Weight must be greater than 0").max(10000),
    completion_pct: z.coerce.number().int("Whole numbers only").min(0).max(100, "Maximum 100"),
    estimated_hours: z.union([z.literal(""), z.coerce.number().min(0)]).optional(),
    client_visible: z.boolean(),
  })
  .refine((v) => v.due_date >= v.start_date, { path: ["due_date"], message: "Must be on or after the start date" });

type TaskIn = z.input<typeof taskSchema>;
type TaskOut = z.output<typeof taskSchema>;

export function TaskFormDialog({ open, onOpenChange, projectId, phases, tasks, task, defaultPhaseId, defaultParentId }: {
  open: boolean; onOpenChange: (o: boolean) => void; projectId: string; phases: Phase[]; tasks: Task[]; task?: Task; defaultPhaseId?: string; defaultParentId?: string;
}) {
  const members = useMembers(projectId);
  const form = useForm<TaskIn, unknown, TaskOut>({ resolver: zodResolver(taskSchema) });
  const [cascade, setCascade] = useState(true);
  useEffect(() => {
    if (!open) return;
    const parent = tasks.find((t) => t.id === defaultParentId);
    form.reset(
      task
        ? { title: task.title, description: task.description, phase_id: task.phase_id, parent_task_id: task.parent_task_id ?? "", assignee_id: task.assignee_id ?? "", priority: task.priority, status: task.status,
            start_date: task.start_date, due_date: task.due_date, weight: task.weight, completion_pct: task.completion_pct, estimated_hours: task.estimated_hours ?? "", client_visible: task.client_visible }
        : { title: "", description: "", phase_id: parent?.phase_id ?? defaultPhaseId ?? phases[0]?.id ?? "", parent_task_id: defaultParentId ?? "", assignee_id: "", priority: "NORMAL", status: "TODO",
            start_date: parent?.start_date ?? "", due_date: parent?.due_date ?? "", weight: 1, completion_pct: 0, estimated_hours: "", client_visible: true },
    );
  }, [open, task, defaultPhaseId, defaultParentId, phases, tasks, form]);

  const save = useAction(
    (v: TaskOut) => {
      const body: Record<string, unknown> = { ...v, cascade };
      if (v.estimated_hours === "" || v.estimated_hours === undefined) delete body.estimated_hours;
      if (!v.assignee_id) {
        delete body.assignee_id;
        if (task?.assignee_id) body.clear_assignee = true;
      }
      if (!v.parent_task_id) {
        delete body.parent_task_id;
        if (task?.parent_task_id) body.clear_parent = true;
      }
      return task ? api.patch<Task>(`/tasks/${task.id}`, body) : api.post<Task>(`/projects/${projectId}/tasks`, body);
    },
    { success: task ? "Task updated" : "Task created", invalidate: [["project", projectId], ["tasks"]], onSuccess: () => onOpenChange(false), silentError: true },
  );
  const onSubmit = form.handleSubmit(async (v) => {
    try {
      await save.mutateAsync(v);
    } catch (e) {
      if (e instanceof ApiError) {
        const fe = e.fieldErrors;
        Object.entries(fe).forEach(([k, m]) => form.setError(k as keyof TaskIn, { message: m }));
        if (!Object.keys(fe).length) form.setError("root", { message: e.code === "SCHEDULE_CONFLICT" ? (e.details?.violations as { message: string }[]).map((x) => x.message).join(" • ") : e.message });
      }
    }
  });
  const err = form.formState.errors;
  const parents = tasks.filter((t) => !t.parent_task_id && t.id !== task?.id);
  const people = members.data ?? [];

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={task ? "Edit task" : defaultParentId ? "New subtask" : "New task"} size="lg">
        <form onSubmit={onSubmit} noValidate className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          {err.root && <div className="rounded-md bg-red-50 px-3 py-2 text-sm text-red-700 sm:col-span-2" role="alert">{err.root.message}</div>}
          <Field label="Title" htmlFor="t-title" error={err.title?.message} className="sm:col-span-2">
            <Input id="t-title" {...form.register("title")} aria-invalid={!!err.title} />
          </Field>
          <Field label="Phase" htmlFor="t-phase" error={err.phase_id?.message}>
            <Select id="t-phase" {...form.register("phase_id")}>
              <option value="">Select…</option>
              {phases.map((p) => (
                <option key={p.id} value={p.id}>{p.name}</option>
              ))}
            </Select>
          </Field>
          <Field label="Parent task (makes this a subtask)" htmlFor="t-parent">
            <Select id="t-parent" {...form.register("parent_task_id")}>
              <option value="">None — top-level task</option>
              {parents.map((t) => (
                <option key={t.id} value={t.id}>{t.title}</option>
              ))}
            </Select>
          </Field>
          <Field label="Assignee" htmlFor="t-assignee" hint="Assigning adds the person to the project team.">
            <Select id="t-assignee" {...form.register("assignee_id")}>
              <option value="">Unassigned</option>
              {people.map((m) => (
                <option key={m.user_id} value={m.user_id}>{m.full_name}</option>
              ))}
            </Select>
          </Field>
          <Field label="Priority" htmlFor="t-priority">
            <Select id="t-priority" {...form.register("priority")}>
              {["LOW", "NORMAL", "HIGH", "URGENT"].map((p) => (
                <option key={p} value={p}>{humanize(p)}</option>
              ))}
            </Select>
          </Field>
          <Field label="Start date" htmlFor="t-start" error={err.start_date?.message}>
            <Input id="t-start" type="date" {...form.register("start_date")} />
          </Field>
          <Field label="Due date" htmlFor="t-due" error={err.due_date?.message}>
            <Input id="t-due" type="date" {...form.register("due_date")} />
          </Field>
          <Field label="Status" htmlFor="t-status">
            <Select id="t-status" {...form.register("status")}>
              {["BACKLOG", "TODO", "IN_PROGRESS", "BLOCKED", "IN_REVIEW", "COMPLETED", "CANCELLED"].map((s) => (
                <option key={s} value={s}>{humanize(s)}</option>
              ))}
            </Select>
          </Field>
          <Field label="Completion %" htmlFor="t-pct" error={err.completion_pct?.message}>
            <Input id="t-pct" type="number" min={0} max={100} {...form.register("completion_pct")} />
          </Field>
          <Field label="Weight" htmlFor="t-weight" error={err.weight?.message} hint="Relative contribution to phase progress.">
            <Input id="t-weight" type="number" step="0.5" min={0.5} {...form.register("weight")} />
          </Field>
          <Field label="Estimated hours (optional)" htmlFor="t-hours">
            <Input id="t-hours" type="number" step="0.5" min={0} {...form.register("estimated_hours")} />
          </Field>
          <Field label="Description" htmlFor="t-desc" className="sm:col-span-2">
            <Textarea id="t-desc" rows={3} {...form.register("description")} />
          </Field>
          <div className="flex items-center gap-2 sm:col-span-2">
            <Switch id="t-visible" checked={form.watch("client_visible")} onCheckedChange={(v) => form.setValue("client_visible", v)} />
            <label htmlFor="t-visible" className="text-sm">Show this task on the client portal timeline</label>
          </div>
          {task && (
            <div className="flex items-center gap-2 sm:col-span-2">
              <Switch id="t-cascade" checked={cascade} onCheckedChange={setCascade} />
              <label htmlFor="t-cascade" className="text-sm">If dates change, shift dependent tasks automatically</label>
            </div>
          )}
          <DialogFooter className="sm:col-span-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" loading={form.formState.isSubmitting}>{task ? "Save task" : "Create task"}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

const STAFF_STATUSES: TaskStatus[] = ["TODO", "IN_PROGRESS", "BLOCKED", "IN_REVIEW", "COMPLETED"];

/** Task detail with progress update, comments, evidence and dependencies. */
export function TaskDetailDialog({ taskId, open, onOpenChange, onEdit, allTasks }: { taskId: string | null; open: boolean; onOpenChange: (o: boolean) => void; onEdit?: (t: Task) => void; allTasks?: Task[] }) {
  const q = useQuery({ queryKey: ["task", taskId], queryFn: () => api.get<TaskDetail>(`/tasks/${taskId}`), enabled: open && !!taskId });
  const t = q.data;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={t?.title ?? "Task"} description={t ? `${t.project_name} · ${t.phase_name}` : undefined} size="xl">
        {!t ? <LoadingBlock /> : <TaskDetailBody t={t} onEdit={onEdit} allTasks={allTasks} />}
      </DialogContent>
    </Dialog>
  );
}

function TaskDetailBody({ t, onEdit, allTasks }: { t: TaskDetail; onEdit?: (t: Task) => void; allTasks?: Task[] }) {
  const [pct, setPct] = useState(t.completion_pct);
  const [status, setStatus] = useState<TaskStatus>(t.status);
  useEffect(() => {
    setPct(t.completion_pct);
    setStatus(t.status);
  }, [t.completion_pct, t.status]);
  const inv = [["task", t.id], ["project", t.project_id], ["tasks"]];
  const update = useAction(() => api.patch(`/tasks/${t.id}`, { completion_pct: pct, status }), { success: "Task updated", invalidate: inv });
  const dirty = pct !== t.completion_pct || status !== t.status;

  return (
    <div className="grid gap-6 lg:grid-cols-[minmax(0,1fr)_18rem]">
      <div className="space-y-6">
        {t.description && <p className="whitespace-pre-line text-sm text-slate-700">{t.description}</p>}
        {t.can_update && (
          <div className="rounded-lg border p-4">
            <h4 className="mb-3 text-sm font-semibold">Update progress</h4>
            <div className="grid gap-4 sm:grid-cols-[1fr_12rem_auto] sm:items-end">
              <Field label={`Completion: ${pct}%`} htmlFor="d-pct">
                <input id="d-pct" type="range" min={0} max={100} step={5} value={pct} onChange={(e) => setPct(Number(e.target.value))} className="w-full accent-[var(--color-primary)]" disabled={status === "COMPLETED"} />
              </Field>
              <Field label="Status" htmlFor="d-status">
                <Select id="d-status" value={status} onChange={(e) => setStatus(e.target.value as TaskStatus)}>
                  {(t.can_manage ? (["BACKLOG", ...STAFF_STATUSES, "CANCELLED"] as TaskStatus[]) : STAFF_STATUSES).map((s) => (
                    <option key={s} value={s}>{humanize(s)}</option>
                  ))}
                </Select>
              </Field>
              <Button disabled={!dirty} loading={update.isPending} onClick={() => update.mutate(undefined)}>Save</Button>
            </div>
          </div>
        )}
        {t.subtasks.length > 0 && (
          <div>
            <h4 className="mb-2 text-sm font-semibold">Subtasks</h4>
            <ul className="divide-y rounded-lg border">
              {t.subtasks.map((s) => (
                <li key={s.id} className="flex items-center justify-between gap-3 px-3 py-2 text-sm">
                  <span className="truncate">{s.title}</span>
                  <span className="flex shrink-0 items-center gap-2">
                    <span className="text-xs tabular text-muted-foreground">{s.completion_pct}%</span>
                    <StatusBadge status={s.status} />
                  </span>
                </li>
              ))}
            </ul>
          </div>
        )}
        <Dependencies t={t} allTasks={allTasks} />
        <Evidence t={t} />
        <Comments taskId={t.id} />
      </div>
      <aside className="space-y-4 rounded-lg bg-slate-50 p-4 text-sm">
        <div className="flex flex-wrap gap-2">
          <StatusBadge status={t.status} />
          <StatusBadge status={t.priority} />
          {t.is_overdue && <Badge tone="red">Overdue</Badge>}
          {!t.client_visible && <Badge tone="outline">Internal only</Badge>}
        </div>
        <div>
          <div className="mb-1 flex justify-between text-xs text-muted-foreground">
            <span>Completion</span>
            <span className="tabular">{t.completion_pct}%</span>
          </div>
          <ProgressBar value={t.completion_pct} size="sm" />
        </div>
        {[
          ["Assignee", t.assignee_name ?? "Unassigned"],
          ["Start", fmtDate(t.start_date)],
          ["Due", fmtDate(t.due_date)],
          ["Completed", fmtDate(t.actual_completion_date)],
          ["Weight", String(t.weight)],
          ["Estimate", t.estimated_hours ? `${t.estimated_hours} h` : "—"],
          ["Last updated", fmtRelative(t.updated_at)],
        ].map(([k, v]) => (
          <div key={k} className="flex justify-between gap-3">
            <span className="text-muted-foreground">{k}</span>
            <span className="text-right font-medium">{v}</span>
          </div>
        ))}
        {t.can_manage && onEdit && (
          <Button variant="outline" className="w-full" onClick={() => onEdit(t)}>Edit task</Button>
        )}
      </aside>
    </div>
  );
}

function Dependencies({ t, allTasks }: { t: TaskDetail; allTasks?: Task[] }) {
  const [pred, setPred] = useState("");
  const [type, setType] = useState("FS");
  const [lag, setLag] = useState(0);
  const tasksById = new Map((allTasks ?? []).map((x) => [x.id, x]));
  const inv = [["task", t.id], ["project", t.project_id]];
  const add = useAction(() => api.post(`/tasks/${t.id}/dependencies`, { predecessor_id: pred, type, lag_days: lag, cascade: true }), { success: "Dependency added", invalidate: inv, onSuccess: () => setPred("") });
  const remove = useAction((id: string) => api.del(`/dependencies/${id}`), { success: "Dependency removed", invalidate: inv });
  const name = (id: string) => tasksById.get(id)?.title ?? "Task";
  const labels: Record<string, string> = { FS: "Finish → Start", SS: "Start → Start", FF: "Finish → Finish", SF: "Start → Finish" };
  return (
    <div>
      <h4 className="mb-2 flex items-center gap-1.5 text-sm font-semibold"><Link2 className="h-4 w-4" /> Dependencies</h4>
      {t.predecessors.length + t.successors.length === 0 && <p className="text-sm text-muted-foreground">No dependencies.</p>}
      <ul className="space-y-1.5 text-sm">
        {t.predecessors.map((d) => (
          <li key={d.id} className="flex items-center justify-between rounded-md border px-3 py-1.5">
            <span>Depends on <b className="font-medium">{name(d.predecessor_id)}</b> <span className="text-xs text-muted-foreground">({labels[d.type]}{d.lag_days ? `, lag ${d.lag_days}d` : ""})</span></span>
            {t.can_manage && (
              <button aria-label="Remove dependency" className="text-muted-foreground hover:text-destructive cursor-pointer" onClick={() => remove.mutate(d.id)}><Trash2 className="h-3.5 w-3.5" /></button>
            )}
          </li>
        ))}
        {t.successors.map((d) => (
          <li key={d.id} className="rounded-md border border-dashed px-3 py-1.5 text-muted-foreground">
            Blocks <b className="font-medium text-slate-700">{name(d.successor_id)}</b> ({labels[d.type]})
          </li>
        ))}
      </ul>
      {t.can_manage && allTasks && (
        <div className="mt-3 flex flex-wrap items-end gap-2">
          <Select aria-label="Predecessor" className="min-w-48 flex-1" value={pred} onChange={(e) => setPred(e.target.value)}>
            <option value="">Add predecessor…</option>
            {allTasks.filter((x) => x.id !== t.id && x.status !== "CANCELLED").map((x) => (
              <option key={x.id} value={x.id}>{x.title}</option>
            ))}
          </Select>
          <Select aria-label="Dependency type" className="w-40" value={type} onChange={(e) => setType(e.target.value)}>
            {Object.entries(labels).map(([k, v]) => (
              <option key={k} value={k}>{k} — {v}</option>
            ))}
          </Select>
          <Input aria-label="Lag days" type="number" className="w-24" value={lag} onChange={(e) => setLag(Number(e.target.value))} title="Lag (days)" />
          <Button size="sm" disabled={!pred} loading={add.isPending} onClick={() => add.mutate(undefined)}>Add</Button>
        </div>
      )}
    </div>
  );
}

function Evidence({ t }: { t: TaskDetail }) {
  const q = useQuery({ queryKey: ["task", t.id, "documents"], queryFn: () => api.get<DocumentItem[]>(`/projects/${t.project_id}/documents?task_id=${t.id}`) });
  const input = useRef<HTMLInputElement>(null);
  const upload = useAction(
    (file: File) => {
      const fd = new FormData();
      fd.set("task_id", t.id);
      fd.set("title", file.name.replace(/\.[^.]+$/, ""));
      fd.set("file", file);
      return api.upload(`/projects/${t.project_id}/documents`, fd);
    },
    { success: "Evidence uploaded", invalidate: [["task", t.id, "documents"], ["project", t.project_id]] },
  );
  const open = async (d: DocumentItem) => {
    const r = await api.get<{ url: string }>(`/documents/${d.id}/download?inline=true`);
    window.open(r.url, "_blank", "noopener,noreferrer");
  };
  return (
    <div>
      <div className="mb-2 flex items-center justify-between">
        <h4 className="flex items-center gap-1.5 text-sm font-semibold"><Paperclip className="h-4 w-4" /> Evidence & attachments</h4>
        {t.can_update && (
          <>
            <input ref={input} type="file" hidden onChange={(e) => e.target.files?.[0] && upload.mutate(e.target.files[0])} />
            <Button size="sm" variant="outline" loading={upload.isPending} onClick={() => input.current?.click()}><Upload /> Upload</Button>
          </>
        )}
      </div>
      {(q.data ?? []).length === 0 ? (
        <p className="text-sm text-muted-foreground">No files attached.</p>
      ) : (
        <ul className="grid gap-2 sm:grid-cols-2">
          {q.data!.map((d) => (
            <li key={d.id}>
              <button onClick={() => open(d)} className="flex w-full items-center gap-3 rounded-md border p-2 text-left text-sm hover:bg-muted cursor-pointer">
                {d.preview_url ? <img src={d.preview_url} alt="" className="h-10 w-10 rounded object-cover" /> : <div className="grid h-10 w-10 place-items-center rounded bg-slate-100 text-[10px] font-semibold uppercase text-slate-500">{d.original_filename.split(".").pop()}</div>}
                <span className="min-w-0">
                  <span className="block truncate font-medium">{d.title}</span>
                  <span className="block text-xs text-muted-foreground">{fmtBytes(d.size_bytes)} · {d.uploaded_by_name}</span>
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  );
}

function Comments({ taskId }: { taskId: string }) {
  const q = useQuery({ queryKey: ["task", taskId, "comments"], queryFn: () => api.get<Comment[]>(`/tasks/${taskId}/comments`) });
  const [body, setBody] = useState("");
  const add = useAction(() => api.post(`/tasks/${taskId}/comments`, { body }), { invalidate: [["task", taskId, "comments"]], onSuccess: () => setBody("") });
  return (
    <div>
      <h4 className="mb-1 text-sm font-semibold">Internal comments</h4>
      <p className="mb-3 text-xs text-muted-foreground">Visible to the project team only — never shown to clients.</p>
      <ul className="mb-3 space-y-3">
        {(q.data ?? []).map((c) => (
          <li key={c.id} className="rounded-lg bg-slate-50 px-3 py-2">
            <div className="text-xs text-muted-foreground"><span className="font-medium text-slate-700">{c.author_name}</span> · {fmtDateTime(c.created_at)}</div>
            <p className="mt-0.5 whitespace-pre-line text-sm">{c.body}</p>
          </li>
        ))}
      </ul>
      <form
        className="flex gap-2"
        onSubmit={(e) => {
          e.preventDefault();
          if (body.trim()) add.mutate(undefined);
        }}
      >
        <Textarea rows={2} className="min-h-0" placeholder="Write a comment…" value={body} onChange={(e) => setBody(e.target.value)} aria-label="Comment" />
        <Button type="submit" size="icon" aria-label="Post comment" disabled={!body.trim()} loading={add.isPending}><Send /></Button>
      </form>
    </div>
  );
}
