import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Layers, Pencil, Plus, Trash2 } from "lucide-react";
import { api } from "@/lib/api";
import type { Phase } from "@/lib/types";
import { useAction, useMembers } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { Card, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, ProgressBar, QueryState, StatusBadge } from "@/components/common";
import { fmtDate, fmtPct, humanize } from "@/lib/format";
import { usePhases, useProjectTasks } from "./TasksTab";
import type { TabProps } from "../ProjectWorkspace";

const isoDate = z.string().regex(/^\d{4}-\d{2}-\d{2}$/, "Select a date");

export const phaseSchema = z
  .object({
    name: z.string().trim().min(1, "Name is required").max(200),
    description: z.string().max(5000).optional(),
    sequence: z.coerce.number().int(),
    start_date: z.string().optional(),
    end_date: z.string().optional(),
    weight: z.coerce.number({ message: "Enter a weight" }).min(0, "Weight cannot be negative").max(10000),
    status: z.enum(["NOT_STARTED", "IN_PROGRESS", "COMPLETED", "ON_HOLD", "CANCELLED"]),
    // New phases are created together with their first task: every phase must have at least one task.
    creating: z.boolean().optional(),
    task_title: z.string().max(300).optional(),
    task_assignee_id: z.string().optional(),
    task_start_date: z.string().optional(),
    task_due_date: z.string().optional(),
    task_weight: z.union([z.literal(""), z.coerce.number().max(10000)]).optional(),
  })
  .refine((v) => !v.start_date || !v.end_date || v.end_date >= v.start_date, { path: ["end_date"], message: "Must be on or after the start date" })
  .superRefine((v, ctx) => {
    if (!v.creating) return;
    if (!v.task_title?.trim()) ctx.addIssue({ code: "custom", path: ["task_title"], message: "Every phase needs a first task — give it a title" });
    if (!isoDate.safeParse(v.task_start_date).success) ctx.addIssue({ code: "custom", path: ["task_start_date"], message: "Select a date" });
    if (!isoDate.safeParse(v.task_due_date).success) ctx.addIssue({ code: "custom", path: ["task_due_date"], message: "Select a date" });
    if (v.task_start_date && v.task_due_date && v.task_due_date < v.task_start_date) ctx.addIssue({ code: "custom", path: ["task_due_date"], message: "Must be on or after the start date" });
    if (v.task_weight === "" || v.task_weight === undefined || Number(v.task_weight) <= 0) ctx.addIssue({ code: "custom", path: ["task_weight"], message: "Weight must be greater than 0" });
  });
type In = z.input<typeof phaseSchema>;
type Out = z.output<typeof phaseSchema>;

function PhaseDialog({ open, onOpenChange, projectId, phase, nextSeq }: { open: boolean; onOpenChange: (o: boolean) => void; projectId: string; phase?: Phase; nextSeq: number }) {
  const form = useForm<In, unknown, Out>({ resolver: zodResolver(phaseSchema) });
  const members = useMembers(projectId);
  const creating = !phase;
  useEffect(() => {
    if (open)
      form.reset(
        phase
          ? { ...phase, start_date: phase.start_date ?? "", end_date: phase.end_date ?? "", status: phase.status as Out["status"], creating: false }
          : { name: "", description: "", sequence: nextSeq, start_date: "", end_date: "", weight: 1, status: "NOT_STARTED", creating: true,
              task_title: "", task_assignee_id: "", task_start_date: "", task_due_date: "", task_weight: 1 },
      );
  }, [open, phase, nextSeq, form]);
  const save = useAction(
    (v: Out) => {
      const { creating: _c, task_title, task_assignee_id, task_start_date, task_due_date, task_weight, ...phaseBody } = v;
      void _c;
      const body: Record<string, unknown> = { ...phaseBody };
      if (!phase) {
        body.first_task = { title: task_title, start_date: task_start_date, due_date: task_due_date, weight: Number(task_weight), ...(task_assignee_id ? { assignee_id: task_assignee_id } : {}) };
      }
      if (!v.start_date) delete body.start_date;
      if (!v.end_date) delete body.end_date;
      if (phase && !v.start_date && !v.end_date && (phase.start_date || phase.end_date)) body.clear_dates = true;
      return phase ? api.patch(`/phases/${phase.id}`, body) : api.post(`/projects/${projectId}/phases`, body);
    },
    { success: phase ? "Phase updated" : "Phase and first task created", invalidate: [["project", projectId]], onSuccess: () => onOpenChange(false) },
  );
  const err = form.formState.errors;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={phase ? "Edit phase" : "New phase"} description={phase ? undefined : "A phase is always created together with its first task."} size={creating ? "lg" : "md"}>
        <form onSubmit={form.handleSubmit((v) => save.mutate(v))} noValidate className="grid grid-cols-2 gap-4">
          <Field label="Name" htmlFor="ph-name" error={err.name?.message} className="col-span-2">
            <Input id="ph-name" {...form.register("name")} />
          </Field>
          <Field label="Weight" htmlFor="ph-weight" error={err.weight?.message} hint="Influence on overall project progress.">
            <Input id="ph-weight" type="number" step="1" min={0} {...form.register("weight")} />
          </Field>
          <Field label="Order" htmlFor="ph-seq">
            <Input id="ph-seq" type="number" {...form.register("sequence")} />
          </Field>
          <Field label="Start date" htmlFor="ph-start">
            <Input id="ph-start" type="date" {...form.register("start_date")} />
          </Field>
          <Field label="End date" htmlFor="ph-end" error={err.end_date?.message}>
            <Input id="ph-end" type="date" {...form.register("end_date")} />
          </Field>
          <Field label="Status" htmlFor="ph-status" className="col-span-2">
            <Select id="ph-status" {...form.register("status")}>
              {["NOT_STARTED", "IN_PROGRESS", "COMPLETED", "ON_HOLD", "CANCELLED"].map((s) => (
                <option key={s} value={s}>{humanize(s)}</option>
              ))}
            </Select>
          </Field>
          <Field label="Description" htmlFor="ph-desc" className="col-span-2">
            <Textarea id="ph-desc" {...form.register("description")} />
          </Field>
          {creating && (
            <div className="col-span-2 rounded-lg border bg-slate-50/60 p-3">
              <div className="text-sm font-medium">First task</div>
              <p className="mb-3 text-xs text-muted-foreground">Every phase needs at least one task. You can add more in the Tasks tab.</p>
              <div className="grid grid-cols-2 gap-3">
                <Field label="Task title" htmlFor="ft-title" error={err.task_title?.message} className="col-span-2">
                  <Input id="ft-title" {...form.register("task_title")} aria-invalid={!!err.task_title} />
                </Field>
                <Field label="Assignee (optional)" htmlFor="ft-assignee">
                  <Select id="ft-assignee" {...form.register("task_assignee_id")}>
                    <option value="">Unassigned</option>
                    {(members.data ?? []).map((m) => (
                      <option key={m.user_id} value={m.user_id}>{m.full_name}</option>
                    ))}
                  </Select>
                </Field>
                <Field label="Task weight" htmlFor="ft-weight" error={err.task_weight?.message}>
                  <Input id="ft-weight" type="number" step="0.5" min={0.5} {...form.register("task_weight")} />
                </Field>
                <Field label="Task start date" htmlFor="ft-start" error={err.task_start_date?.message}>
                  <Input id="ft-start" type="date" {...form.register("task_start_date")} />
                </Field>
                <Field label="Task due date" htmlFor="ft-due" error={err.task_due_date?.message}>
                  <Input id="ft-due" type="date" {...form.register("task_due_date")} />
                </Field>
              </div>
            </div>
          )}
          <DialogFooter className="col-span-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" loading={save.isPending}>{creating ? "Create phase and task" : "Save phase"}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export default function PhasesTab({ project, perms }: TabProps) {
  const q = usePhases(project.id);
  const tq = useProjectTasks(project.id);
  const [dlg, setDlg] = useState<{ open: boolean; phase?: Phase }>({ open: false });
  const [del, setDel] = useState<Phase | null>(null);
  const remove = useAction((id: string) => api.del(`/phases/${id}`), { success: "Phase removed", invalidate: [["project", project.id]], onSuccess: () => setDel(null) });
  const phases = q.data ?? [];
  // Number of tasks (not subtasks) in each phase. Every phase must have at least one.
  const taskCount = new Map<string, number>();
  (tq.data?.tasks ?? []).filter((t) => !t.parent_task_id).forEach((t) => taskCount.set(t.phase_id, (taskCount.get(t.phase_id) ?? 0) + 1));
  const emptyPhases = tq.data ? phases.filter((p) => !(taskCount.get(p.id) ?? 0)) : [];
  const totalWeight = phases.filter((p) => p.status !== "CANCELLED").reduce((s, p) => s + p.weight, 0);

  return (
    <div>
      <div className="mb-4 flex items-center justify-between">
        <p className="text-sm text-muted-foreground">Phase weights determine how much each phase contributes to overall progress{totalWeight > 0 && ` (total weight ${totalWeight})`}.</p>
        {perms.manage && <Button onClick={() => setDlg({ open: true })}><Plus /> New phase</Button>}
      </div>
      {emptyPhases.length > 0 && (
        <div role="alert" className="mb-4 rounded-lg border border-amber-200 bg-amber-50 px-4 py-2.5 text-sm text-amber-900">
          Every phase needs at least one task, but {emptyPhases.length === 1 ? `“${emptyPhases[0].name}” has none` : `${emptyPhases.length} phases have none (${emptyPhases.map((p) => `“${p.name}”`).join(", ")})`}.{" "}
          <Link to={`/projects/${project.id}/tasks`} className="font-medium underline">Add a task in the Tasks tab</Link>.
        </div>
      )}
      <QueryState q={q}>
        {() =>
          phases.length === 0 ? (
            <EmptyState icon={Layers} title="No phases yet" description="Break the project into phases such as design, procurement, installation and commissioning." action={perms.manage && <Button onClick={() => setDlg({ open: true })}><Plus /> New phase</Button>} />
          ) : (
            <Card>
              <Table>
                <THead>
                  <TR>
                    <TH>#</TH>
                    <TH>Phase</TH>
                    <TH>Dates</TH>
                    <TH>Status</TH>
                    <TH className="text-right">Tasks</TH>
                    <TH className="text-right">Weight</TH>
                    <TH className="text-right">Share</TH>
                    <TH className="w-48">Progress</TH>
                    <TH />
                  </TR>
                </THead>
                <TBody>
                  {phases.map((p) => (
                    <TR key={p.id}>
                      <TD className="text-muted-foreground tabular">{p.sequence}</TD>
                      <TD>
                        <div className="font-medium">{p.name}</div>
                        {p.description && <div className="max-w-md truncate text-xs text-muted-foreground">{p.description}</div>}
                      </TD>
                      <TD className="text-sm whitespace-nowrap">{p.start_date ? `${fmtDate(p.start_date, "d MMM")} – ${fmtDate(p.end_date)}` : "—"}</TD>
                      <TD><StatusBadge status={p.status} /></TD>
                      <TD className="text-right tabular">
                        {!tq.data ? "—" : (taskCount.get(p.id) ?? 0) > 0 ? taskCount.get(p.id) : <span className="font-medium text-amber-700">None</span>}
                      </TD>
                      <TD className="text-right tabular">{p.weight}</TD>
                      <TD className="text-right text-sm tabular text-muted-foreground">{totalWeight > 0 && p.status !== "CANCELLED" ? fmtPct((p.weight / totalWeight) * 100, 0) : "—"}</TD>
                      <TD>
                        <div className="flex items-center gap-2">
                          <ProgressBar value={p.progress} size="sm" />
                          <span className="w-10 text-right text-xs tabular">{fmtPct(p.progress, 0)}</span>
                        </div>
                      </TD>
                      <TD className="text-right whitespace-nowrap">
                        {perms.manage && (
                          <>
                            <Button size="icon-sm" variant="ghost" aria-label="Edit phase" onClick={() => setDlg({ open: true, phase: p })}><Pencil /></Button>
                            <Button size="icon-sm" variant="ghost" aria-label="Delete phase" onClick={() => setDel(p)}><Trash2 /></Button>
                          </>
                        )}
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </Card>
          )
        }
      </QueryState>
      <PhaseDialog open={dlg.open} onOpenChange={(o) => setDlg((d) => ({ ...d, open: o }))} projectId={project.id} phase={dlg.phase} nextSeq={(phases.at(-1)?.sequence ?? 0) + 1} />
      <ConfirmDialog
        open={!!del}
        onOpenChange={(o) => !o && setDel(null)}
        title={`Delete phase "${del?.name}"?`}
        description="Only empty phases can be deleted. To keep history, cancel a phase with tasks instead of deleting it."
        confirmLabel="Delete phase"
        destructive
        loading={remove.isPending}
        onConfirm={() => del && remove.mutate(del.id)}
      />
    </div>
  );
}
