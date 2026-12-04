import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { CheckCircle2, Diamond, Pencil, Plus, RotateCcw } from "lucide-react";
import { api } from "@/lib/api";
import type { Approval, Milestone } from "@/lib/types";
import { useAction, useMembers } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { Badge, Card, Switch } from "@/components/ui/misc";
import { EmptyState, QueryState, StatusBadge } from "@/components/common";
import { fmtDate, fmtDateTime } from "@/lib/format";
import { useAuth } from "@/features/auth/auth";
import { usePhases } from "./TasksTab";
import type { TabProps } from "../ProjectWorkspace";

export const milestoneSchema = z.object({
  title: z.string().trim().min(1, "Title is required").max(300),
  description: z.string().max(5000).optional(),
  target_date: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, "Select a date"),
  phase_id: z.string().optional(),
  responsible_id: z.string().optional(),
  client_visible: z.boolean(),
  requires_approval: z.boolean(),
});
type Out = z.output<typeof milestoneSchema>;

function MilestoneDialog({ open, onOpenChange, projectId, ms }: { open: boolean; onOpenChange: (o: boolean) => void; projectId: string; ms?: Milestone }) {
  const phases = usePhases(projectId);
  const members = useMembers(projectId);
  const form = useForm<Out>({ resolver: zodResolver(milestoneSchema) });
  useEffect(() => {
    if (open)
      form.reset(ms ? { title: ms.title, description: ms.description, target_date: ms.target_date, phase_id: ms.phase_id ?? "", responsible_id: ms.responsible_id ?? "", client_visible: ms.client_visible, requires_approval: ms.requires_approval }
        : { title: "", description: "", target_date: "", phase_id: "", responsible_id: "", client_visible: true, requires_approval: false });
  }, [open, ms, form]);
  const save = useAction(
    (v: Out) => {
      const body: Record<string, unknown> = { ...v };
      if (!v.phase_id) { delete body.phase_id; if (ms?.phase_id) body.clear_phase = true; }
      if (!v.responsible_id) { delete body.responsible_id; if (ms?.responsible_id) body.clear_responsible = true; }
      return ms ? api.patch(`/milestones/${ms.id}`, body) : api.post(`/projects/${projectId}/milestones`, body);
    },
    { success: ms ? "Milestone updated" : "Milestone created", invalidate: [["project", projectId]], onSuccess: () => onOpenChange(false) },
  );
  const err = form.formState.errors;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={ms ? "Edit milestone" : "New milestone"}>
        <form onSubmit={form.handleSubmit((v) => save.mutate(v))} noValidate className="grid grid-cols-2 gap-4">
          <Field label="Title" htmlFor="m-title" error={err.title?.message} className="col-span-2"><Input id="m-title" {...form.register("title")} /></Field>
          <Field label="Target date" htmlFor="m-date" error={err.target_date?.message}><Input id="m-date" type="date" {...form.register("target_date")} /></Field>
          <Field label="Phase" htmlFor="m-phase">
            <Select id="m-phase" {...form.register("phase_id")}>
              <option value="">None</option>
              {(phases.data ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </Select>
          </Field>
          <Field label="Responsible person" htmlFor="m-resp" className="col-span-2">
            <Select id="m-resp" {...form.register("responsible_id")}>
              <option value="">Unassigned</option>
              {(members.data ?? []).map((m) => <option key={m.user_id} value={m.user_id}>{m.full_name}</option>)}
            </Select>
          </Field>
          <Field label="Description" htmlFor="m-desc" className="col-span-2"><Textarea id="m-desc" {...form.register("description")} /></Field>
          <label className="col-span-2 flex items-center gap-2 text-sm"><Switch checked={form.watch("client_visible")} onCheckedChange={(v) => form.setValue("client_visible", v)} /> Visible to the client</label>
          <label className="col-span-2 flex items-center gap-2 text-sm"><Switch checked={form.watch("requires_approval")} onCheckedChange={(v) => form.setValue("requires_approval", v)} disabled={ms?.status === "AWAITING_APPROVAL"} /> Requires client approval when completed</label>
          <DialogFooter className="col-span-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" loading={save.isPending}>Save milestone</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function ApprovalHistory({ id }: { id: string }) {
  const q = useQuery({ queryKey: ["milestone", id, "approvals"], queryFn: () => api.get<Approval[]>(`/milestones/${id}/approvals`) });
  if (!q.data?.length) return null;
  return (
    <ul className="mt-3 space-y-1.5 border-t pt-3 text-xs">
      {q.data.map((a) => (
        <li key={a.id} className="flex flex-wrap items-center gap-2">
          <StatusBadge status={a.status === "SUPERSEDED" ? "CANCELLED" : a.status} />
          <span className="text-muted-foreground">Requested {fmtDateTime(a.requested_at)}</span>
          {a.decided_at && <span>· {a.decided_by_name} on {fmtDateTime(a.decided_at)}</span>}
          {a.comments && <span className="text-slate-700">“{a.comments}”</span>}
        </li>
      ))}
    </ul>
  );
}

export default function MilestonesTab({ project, perms }: TabProps) {
  const { user } = useAuth();
  const q = useQuery({ queryKey: ["project", project.id, "milestones"], queryFn: () => api.get<Milestone[]>(`/projects/${project.id}/milestones`) });
  const [dlg, setDlg] = useState<{ open: boolean; ms?: Milestone }>({ open: false });
  const [complete, setComplete] = useState<Milestone | null>(null);
  const [notes, setNotes] = useState("");
  const setStatus = useAction((v: { id: string; status: string; completion_notes?: string }) => api.patch(`/milestones/${v.id}`, v), {
    success: "Milestone updated",
    invalidate: [["project", project.id], ["milestone"]],
    onSuccess: () => { setComplete(null); setNotes(""); },
  });

  return (
    <div>
      <div className="mb-4 flex justify-between">
        <p className="text-sm text-muted-foreground">Completion and client approval are separate events. Milestones that require approval move to “Awaiting approval” until the client decides in the portal.</p>
        {perms.manage && <Button onClick={() => setDlg({ open: true })}><Plus /> New milestone</Button>}
      </div>
      <QueryState q={q}>
        {(ms) =>
          ms.length === 0 ? (
            <EmptyState icon={Diamond} title="No milestones" description="Define key delivery points such as design approval, equipment on site or handover." />
          ) : (
            <div className="space-y-3">
              {ms.map((m) => {
                const canProgress = perms.manage || m.responsible_id === user?.id;
                const done = ["COMPLETED", "APPROVED", "AWAITING_APPROVAL"].includes(m.status);
                return (
                  <Card key={m.id} className="p-4">
                    <div className="flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
                      <div className="min-w-0">
                        <div className="flex flex-wrap items-center gap-2">
                          <Diamond className="h-4 w-4 text-slate-500" />
                          <span className="font-medium">{m.title}</span>
                          <StatusBadge status={m.status} />
                          {m.requires_approval && <Badge tone="violet">Client approval</Badge>}
                          {!m.client_visible && <Badge tone="outline">Internal</Badge>}
                        </div>
                        <p className="mt-1 text-sm text-muted-foreground">
                          Target {fmtDate(m.target_date)}{m.actual_completion_date && ` · achieved ${fmtDate(m.actual_completion_date)}`}{m.phase_name && ` · ${m.phase_name}`} · {m.responsible_name ?? "No owner"}
                        </p>
                        {m.description && <p className="mt-2 text-sm text-slate-700">{m.description}</p>}
                        {m.completion_notes && <p className="mt-2 rounded bg-slate-50 px-2 py-1 text-sm text-slate-700">Completion notes: {m.completion_notes}</p>}
                        {m.requires_approval && <ApprovalHistory id={m.id} />}
                      </div>
                      <div className="flex shrink-0 gap-2">
                        {canProgress && !done && (
                          <Button size="sm" onClick={() => setComplete(m)}><CheckCircle2 /> Mark complete</Button>
                        )}
                        {canProgress && (m.status === "REJECTED" || m.status === "AWAITING_APPROVAL" || m.status === "COMPLETED") && (
                          <Button size="sm" variant="outline" onClick={() => setStatus.mutate({ id: m.id, status: "IN_PROGRESS" })}><RotateCcw /> Reopen</Button>
                        )}
                        {perms.manage && <Button size="icon-sm" variant="ghost" aria-label="Edit milestone" onClick={() => setDlg({ open: true, ms: m })}><Pencil /></Button>}
                      </div>
                    </div>
                  </Card>
                );
              })}
            </div>
          )
        }
      </QueryState>
      <MilestoneDialog open={dlg.open} onOpenChange={(o) => setDlg((d) => ({ ...d, open: o }))} projectId={project.id} ms={dlg.ms} />
      <ConfirmDialog
        open={!!complete}
        onOpenChange={(o) => !o && setComplete(null)}
        title={`Complete “${complete?.title}”?`}
        description={complete?.requires_approval ? "The milestone will move to Awaiting approval and the client will be asked to review it in the portal. Attach deliverables in Documents (linked to this milestone) before completing." : "The milestone will be marked as completed today."}
        confirmLabel="Mark complete"
        loading={setStatus.isPending}
        onConfirm={() => complete && setStatus.mutate({ id: complete.id, status: "COMPLETED", completion_notes: notes })}
      >
        <Textarea className="mt-3" placeholder="Completion notes (shown to the client once completed)" value={notes} onChange={(e) => setNotes(e.target.value)} aria-label="Completion notes" />
      </ConfirmDialog>
    </div>
  );
}
