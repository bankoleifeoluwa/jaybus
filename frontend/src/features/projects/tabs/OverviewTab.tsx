import { useState } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Info, SlidersHorizontal, Stamp, UserPlus, X } from "lucide-react";
import { api } from "@/lib/api";
import type { Adjustment, ProjectOverview } from "@/lib/types";
import { useAction, useUsers } from "@/lib/hooks";
import { Card, CardContent, CardDescription, CardHeader, CardTitle, Badge, Avatar, Tooltip } from "@/components/ui/misc";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter, ConfirmDialog } from "@/components/ui/dialog";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { DefinitionList, ProgressBar, QueryState, StatusBadge } from "@/components/common";
import { describeAction, fmtDate, fmtDateTime, fmtMoney, fmtPct, fmtPts, fmtRelative, humanize } from "@/lib/format";
import type { TabProps } from "../ProjectWorkspace";

export const adjustmentSchema = (max: number) =>
  z.object({
    adjustment: z.coerce.number({ message: "Enter a number" }).min(-max, `Minimum −${max}`).max(max, `Maximum +${max}`),
    reason: z.string().trim().min(10, "Explain the adjustment (at least 10 characters)").max(2000),
  });

function AdjustDialog({ projectId, open, onOpenChange, calculated }: { projectId: string; open: boolean; onOpenChange: (o: boolean) => void; calculated: number }) {
  const settings = useQuery({ queryKey: ["settings"], queryFn: () => api.get<{ max_progress_adjustment: number }>("/settings"), enabled: open });
  const max = settings.data?.max_progress_adjustment ?? 20;
  const schema = adjustmentSchema(max);
  const form = useForm<z.input<typeof schema>, unknown, z.output<typeof schema>>({ resolver: zodResolver(schema), defaultValues: { adjustment: 0, reason: "" } });
  const adj = Number(form.watch("adjustment")) || 0;
  const save = useAction((v: z.output<typeof schema>) => api.post(`/projects/${projectId}/progress-adjustments`, v), {
    success: "Adjustment recorded",
    invalidate: [["project", projectId]],
    onSuccess: () => {
      onOpenChange(false);
      form.reset();
    },
  });
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Adjust published progress" description="Adjustments are applied on top of the calculated value. Task values are never changed and every adjustment is kept in the history.">
        <form onSubmit={form.handleSubmit((v) => save.mutate(v))} className="space-y-4" noValidate>
          <div className="grid grid-cols-3 gap-3 rounded-lg bg-slate-50 p-3 text-center text-sm">
            <div>
              <div className="text-xs text-muted-foreground">Calculated</div>
              <div className="font-semibold tabular">{fmtPct(calculated)}</div>
            </div>
            <div>
              <div className="text-xs text-muted-foreground">Adjustment</div>
              <div className="font-semibold tabular">{fmtPts(adj)}</div>
            </div>
            <div>
              <div className="text-xs text-muted-foreground">Published</div>
              <div className="font-semibold tabular text-primary">{fmtPct(Math.max(0, Math.min(100, calculated + adj)))}</div>
            </div>
          </div>
          <Field label={`Adjustment (percentage points, ±${max})`} htmlFor="adj" error={form.formState.errors.adjustment?.message}>
            <Input id="adj" type="number" step="0.5" {...form.register("adjustment")} />
          </Field>
          <Field label="Justification" htmlFor="adj-reason" error={form.formState.errors.reason?.message} hint="Shown in the audit history. Be specific about the work not captured by tasks.">
            <Textarea id="adj-reason" rows={3} {...form.register("reason")} />
          </Field>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" loading={save.isPending}>Record adjustment</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function AdjustmentHistory({ projectId, canManage }: { projectId: string; canManage: boolean }) {
  const q = useQuery({ queryKey: ["project", projectId, "adjustments"], queryFn: () => api.get<Adjustment[]>(`/projects/${projectId}/progress-adjustments`) });
  const [reverse, setReverse] = useState<Adjustment | null>(null);
  const [reason, setReason] = useState("");
  const rev = useAction((id: string) => api.post(`/progress-adjustments/${id}/reverse`, { reason }), {
    success: "Adjustment reversed",
    invalidate: [["project", projectId]],
    onSuccess: () => {
      setReverse(null);
      setReason("");
    },
  });
  if (!q.data?.length) return <p className="text-xs text-muted-foreground">No adjustments recorded. Published progress equals calculated progress.</p>;
  const activeId = q.data.find((a) => !a.reversed_at)?.id;
  return (
    <>
      <ul className="space-y-2">
        {q.data.map((a) => (
          <li key={a.id} className="rounded-md border px-3 py-2 text-sm">
            <div className="flex items-center justify-between gap-2">
              <span className="font-medium tabular">{fmtPts(a.adjustment)} on {fmtPct(a.calculated_progress)}</span>
              <span className="flex items-center gap-2">
                {a.reversed_at ? <Badge>Reversed</Badge> : a.id === activeId ? <Badge tone="blue">Active</Badge> : <Badge tone="outline">Superseded</Badge>}
                {canManage && !a.reversed_at && (
                  <button className="text-xs text-muted-foreground hover:text-destructive cursor-pointer" onClick={() => setReverse(a)}>Reverse</button>
                )}
              </span>
            </div>
            <p className="mt-1 text-slate-600">{a.reason}</p>
            <p className="mt-1 text-xs text-muted-foreground">{a.created_by_name} · {fmtDateTime(a.created_at)}{a.reversal_reason && ` · Reversed: ${a.reversal_reason}`}</p>
          </li>
        ))}
      </ul>
      <ConfirmDialog
        open={!!reverse}
        onOpenChange={(o) => !o && setReverse(null)}
        title="Reverse adjustment?"
        description="The previous adjustment (if any) becomes active again. The reversal is recorded in the audit history."
        confirmLabel="Reverse"
        loading={rev.isPending}
        onConfirm={() => reverse && rev.mutate(reverse.id)}
      >
        <div className="mt-3">
          <Textarea placeholder="Reason for reversal (min. 10 characters)" value={reason} onChange={(e) => setReason(e.target.value)} aria-label="Reason for reversal" />
        </div>
      </ConfirmDialog>
    </>
  );
}

function TeamCard({ ov, canManage }: { ov: ProjectOverview; canManage: boolean }) {
  const pid = ov.project.id;
  const [adding, setAdding] = useState(false);
  const [userId, setUserId] = useState("");
  const [role, setRole] = useState("");
  const users = useUsers(adding);
  const add = useAction(() => api.put(`/projects/${pid}/members/${userId}`, { project_role: role }), { success: "Team member added", invalidate: [["project", pid]], onSuccess: () => { setAdding(false); setUserId(""); setRole(""); } });
  const remove = useAction((uid: string) => api.del(`/projects/${pid}/members/${uid}`), { success: "Team member removed", invalidate: [["project", pid]] });
  const memberIds = new Set(ov.members.map((m) => m.user_id));
  return (
    <Card>
      <CardHeader>
        <CardTitle>Team</CardTitle>
        {canManage && (
          <Button size="sm" variant="outline" onClick={() => setAdding(true)}>
            <UserPlus /> Add
          </Button>
        )}
      </CardHeader>
      <CardContent>
        <ul className="space-y-2.5">
          {ov.project.manager_name && (
            <li className="flex items-center gap-2.5">
              <Avatar name={ov.project.manager_name} />
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm font-medium">{ov.project.manager_name}</div>
                <div className="text-xs text-muted-foreground">Project manager</div>
              </div>
            </li>
          )}
          {ov.members.map((m) => (
            <li key={m.user_id} className="flex items-center gap-2.5">
              <Avatar name={m.full_name} />
              <div className="min-w-0 flex-1">
                <div className="truncate text-sm font-medium">{m.full_name}</div>
                <div className="truncate text-xs text-muted-foreground">{m.project_role || m.job_title || humanize(m.role)}</div>
              </div>
              {canManage && (
                <Tooltip content="Remove from project">
                  <button className="rounded p-1 text-muted-foreground hover:bg-muted hover:text-destructive cursor-pointer" onClick={() => remove.mutate(m.user_id)} aria-label={`Remove ${m.full_name}`}>
                    <X className="h-3.5 w-3.5" />
                  </button>
                </Tooltip>
              )}
            </li>
          ))}
          {ov.members.length === 0 && <li className="text-sm text-muted-foreground">No team members yet.</li>}
        </ul>
      </CardContent>
      <Dialog open={adding} onOpenChange={setAdding}>
        <DialogContent title="Add team member" size="sm">
          <div className="space-y-4">
            <Field label="Employee" htmlFor="tm-user">
              <Select id="tm-user" value={userId} onChange={(e) => setUserId(e.target.value)}>
                <option value="">Select…</option>
                {(users.data ?? []).filter((u) => !memberIds.has(u.id)).map((u) => (
                  <option key={u.id} value={u.id}>{u.full_name} — {u.job_title || humanize(u.role)}</option>
                ))}
              </Select>
            </Field>
            <Field label="Role on project (optional)" htmlFor="tm-role">
              <Input id="tm-role" value={role} onChange={(e) => setRole(e.target.value)} placeholder="e.g. Site supervisor" />
            </Field>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setAdding(false)}>Cancel</Button>
            <Button disabled={!userId} loading={add.isPending} onClick={() => add.mutate(undefined)}>Add member</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  );
}

export default function OverviewTab({ project, perms }: TabProps) {
  const q = useQuery({ queryKey: ["project", project.id, "overview"], queryFn: () => api.get<ProjectOverview>(`/projects/${project.id}/overview`) });
  const [adjustOpen, setAdjustOpen] = useState(false);
  const [blOpen, setBlOpen] = useState(false);
  const [blReason, setBlReason] = useState("");
  const baseline = useAction(() => api.post(`/projects/${project.id}/baseline`, { reason: blReason }), {
    success: "Baseline approved",
    invalidate: [["project", project.id]],
    onSuccess: () => {
      setBlOpen(false);
      setBlReason("");
    },
  });

  return (
    <QueryState q={q} rows={6}>
      {(ov) => {
        const pv = ov.progress;
        const tone = pv.behind_schedule ? "red" : "primary";
        return (
          <div className="grid gap-6 xl:grid-cols-3">
            <div className="space-y-6 xl:col-span-2">
              <Card>
                <CardHeader>
                  <div>
                    <CardTitle>Progress</CardTitle>
                    <CardDescription>
                      Last calculated {pv.calculated_at ? fmtRelative(pv.calculated_at) : "—"}. Planned progress is based on the {pv.planned_basis === "BASELINE" ? "approved baseline" : "current plan (no baseline yet)"}.
                    </CardDescription>
                  </div>
                  {perms.manage && (
                    <Button size="sm" variant="outline" onClick={() => setAdjustOpen(true)}>
                      <SlidersHorizontal /> Adjust
                    </Button>
                  )}
                </CardHeader>
                <CardContent>
                  <div className="grid grid-cols-2 gap-4 md:grid-cols-4">
                    <div>
                      <div className="flex items-center gap-1 text-xs text-muted-foreground">
                        Calculated
                        <Tooltip content={pv.rules}>
                          <Info className="h-3 w-3 cursor-help" />
                        </Tooltip>
                      </div>
                      <div className="text-2xl font-semibold tabular">{fmtPct(pv.calculated_progress)}</div>
                      <div className="text-xs text-muted-foreground">from weighted tasks</div>
                    </div>
                    <div>
                      <div className="text-xs text-muted-foreground">Manager adjustment</div>
                      <div className="text-2xl font-semibold tabular">{fmtPts(pv.adjustment)}</div>
                      <div className="text-xs text-muted-foreground">{pv.adjustment_at ? fmtDate(pv.adjustment_at) : "none"}</div>
                    </div>
                    <div>
                      <div className="text-xs text-muted-foreground">Published (client-facing)</div>
                      <div className="text-2xl font-semibold tabular text-primary">{fmtPct(pv.published_progress)}</div>
                      <div className="text-xs text-muted-foreground">work completed</div>
                    </div>
                    <div>
                      <div className="text-xs text-muted-foreground">Planned by schedule</div>
                      <div className="text-2xl font-semibold tabular">{fmtPct(pv.planned_progress)}</div>
                      <div className={pv.schedule_variance < -0.5 ? "text-xs font-medium text-red-700" : "text-xs font-medium text-emerald-700"}>{fmtPts(pv.schedule_variance)} vs plan</div>
                    </div>
                  </div>
                  <div className="mt-5 space-y-1.5">
                    <ProgressBar value={pv.published_progress} planned={pv.planned_progress} tone={tone} label="Published progress" />
                    <div className="flex justify-between text-xs text-muted-foreground">
                      <span>Bar: work completed · Marker: where the schedule expects you today</span>
                      {pv.excluded_tasks > 0 && <span>{pv.excluded_tasks} cancelled task(s) excluded</span>}
                    </div>
                  </div>
                  <div className="mt-6 grid gap-4 rounded-lg border bg-slate-50/50 p-4 md:grid-cols-3">
                    <div>
                      <div className="text-xs text-muted-foreground">Planned completion</div>
                      <div className="text-sm font-medium">{fmtDate(pv.planned_end_date)}</div>
                      {pv.baseline_end_date && pv.baseline_end_date !== pv.planned_end_date && <div className="text-xs text-muted-foreground">Baseline: {fmtDate(pv.baseline_end_date)}</div>}
                    </div>
                    <div>
                      <div className="text-xs text-muted-foreground">Forecast completion</div>
                      <div className={pv.forecast_slip_days > 0 ? "text-sm font-medium text-red-700" : "text-sm font-medium"}>{fmtDate(pv.forecast_end_date)}</div>
                      {pv.forecast_slip_days > 0 && <div className="text-xs text-red-700">{pv.forecast_slip_days} days late</div>}
                    </div>
                    <div>
                      <div className="text-xs text-muted-foreground">Schedule health</div>
                      <div className="text-sm font-medium">{pv.behind_schedule ? <span className="text-red-700">Behind schedule</span> : <span className="text-emerald-700">On track</span>}</div>
                    </div>
                  </div>
                  <h4 className="mb-2 mt-6 text-xs font-semibold uppercase tracking-wide text-muted-foreground">By phase</h4>
                  <div className="space-y-2.5">
                    {pv.phases.length === 0 && <p className="text-sm text-muted-foreground">No phases yet. <Link to="tasks" className="text-primary hover:underline">Add phases and tasks</Link> to start tracking progress.</p>}
                    {pv.phases.map((ph) => (
                      <div key={ph.id} className="grid grid-cols-[minmax(0,1fr)_auto] items-center gap-x-4 gap-y-1 sm:grid-cols-[14rem_minmax(0,1fr)_5rem]">
                        <div className="truncate text-sm">
                          {ph.name} <span className="text-xs text-muted-foreground">· weight {ph.weight}{!ph.included && " (excluded)"}</span>
                        </div>
                        <ProgressBar value={ph.progress} size="sm" className="hidden sm:block" />
                        <div className="text-right text-sm tabular">{fmtPct(ph.progress, 0)}</div>
                      </div>
                    ))}
                  </div>
                  <h4 className="mb-2 mt-6 text-xs font-semibold uppercase tracking-wide text-muted-foreground">Adjustment history</h4>
                  <AdjustmentHistory projectId={project.id} canManage={perms.manage} />
                </CardContent>
              </Card>

              <Card>
                <CardHeader>
                  <CardTitle>Project details</CardTitle>
                </CardHeader>
                <CardContent>
                  <DefinitionList
                    items={[
                      ["Client", ov.project.client_name],
                      ["Location", ov.project.location],
                      ["Start date", fmtDate(ov.project.start_date)],
                      ["Planned completion", fmtDate(ov.project.planned_end_date)],
                      ["Actual completion", fmtDate(ov.project.actual_end_date)],
                      ["Priority", humanize(ov.project.priority)],
                    ]}
                  />
                  {ov.project.description && <p className="mt-4 whitespace-pre-line text-sm text-slate-700">{ov.project.description}</p>}
                </CardContent>
              </Card>

              <Card>
                <CardHeader>
                  <CardTitle>Overdue tasks</CardTitle>
                  <Link to="tasks" className="text-xs font-medium text-primary hover:underline">All tasks</Link>
                </CardHeader>
                <CardContent>
                  <div className="mb-3 flex flex-wrap gap-2">
                    {Object.entries(ov.task_counts).map(([s, n]) => (
                      <span key={s} className="flex items-center gap-1.5 text-xs"><StatusBadge status={s} /> {n}</span>
                    ))}
                  </div>
                  {ov.overdue_tasks.length === 0 ? (
                    <p className="text-sm text-muted-foreground">No overdue tasks.</p>
                  ) : (
                    <ul className="divide-y">
                      {ov.overdue_tasks.map((t) => (
                        <li key={t.id} className="flex justify-between gap-3 py-2 text-sm">
                          <span className="truncate">{t.title} <span className="text-xs text-muted-foreground">· {t.assignee_name ?? "Unassigned"}</span></span>
                          <span className="shrink-0 text-xs text-red-700">due {fmtDate(t.due_date)}</span>
                        </li>
                      ))}
                    </ul>
                  )}
                </CardContent>
              </Card>
            </div>

            <div className="space-y-6">
              <Card>
                <CardHeader>
                  <div>
                    <CardTitle>Baseline</CardTitle>
                    <CardDescription>The approved plan used to measure performance.</CardDescription>
                  </div>
                  {perms.manage && (
                    <Button size="sm" variant="outline" onClick={() => setBlOpen(true)}>
                      <Stamp /> {ov.baseline ? "Re-baseline" : "Approve"}
                    </Button>
                  )}
                </CardHeader>
                <CardContent>
                  {ov.baseline ? (
                    <DefinitionList
                      className="sm:grid-cols-1"
                      items={[
                        ["Version", `v${ov.baseline.version} · approved by ${ov.baseline.approved_by_name}`],
                        ["Approved", fmtDateTime(ov.baseline.created_at)],
                        ["Baseline finish", fmtDate(ov.baseline.planned_end_date)],
                        ...(perms.finance ? ([["Baseline budget", fmtMoney(ov.baseline.budget, ov.baseline.currency)]] as [string, string][]) : []),
                        ["Reason", ov.baseline.reason],
                      ]}
                    />
                  ) : (
                    <p className="text-sm text-muted-foreground">No baseline approved yet. Approve one once the plan is agreed so schedule variance can be tracked.</p>
                  )}
                </CardContent>
              </Card>
              {ov.budget && (
                <Card>
                  <CardHeader>
                    <CardTitle>Budget</CardTitle>
                    <Link to="budget" className="text-xs font-medium text-primary hover:underline">Details</Link>
                  </CardHeader>
                  <CardContent>
                    <div className="text-2xl font-semibold tabular">{fmtPct(ov.budget.utilization_pct, 0)} <span className="text-sm font-normal text-muted-foreground">used</span></div>
                    <ProgressBar value={ov.budget.utilization_pct} tone={ov.budget.utilization_pct > 90 ? "red" : ov.budget.utilization_pct > 75 ? "amber" : "green"} className="my-3" />
                    <DefinitionList className="sm:grid-cols-1" items={[["Approved", fmtMoney(ov.budget.approved_budget, ov.budget.currency)], ["Spent", fmtMoney(ov.budget.spent, ov.budget.currency)], ["Remaining", fmtMoney(ov.budget.remaining, ov.budget.currency)]]} />
                  </CardContent>
                </Card>
              )}
              <Card>
                <CardHeader>
                  <CardTitle>Upcoming milestones</CardTitle>
                  <Link to="milestones" className="text-xs font-medium text-primary hover:underline">All</Link>
                </CardHeader>
                <CardContent>
                  {ov.upcoming_milestones.length === 0 ? (
                    <p className="text-sm text-muted-foreground">No open milestones.</p>
                  ) : (
                    <ul className="space-y-2.5">
                      {ov.upcoming_milestones.map((m) => (
                        <li key={m.id} className="flex items-start justify-between gap-2 text-sm">
                          <div>
                            <div className="font-medium">◆ {m.title}</div>
                            <div className="text-xs text-muted-foreground">{fmtDate(m.target_date)}</div>
                          </div>
                          <StatusBadge status={m.status} />
                        </li>
                      ))}
                    </ul>
                  )}
                </CardContent>
              </Card>
              <TeamCard ov={ov} canManage={perms.manage} />
              <Card>
                <CardHeader>
                  <CardTitle>Recent activity</CardTitle>
                  <Link to="activity" className="text-xs font-medium text-primary hover:underline">All</Link>
                </CardHeader>
                <CardContent>
                  <ul className="space-y-2.5">
                    {ov.recent_activity.map((a) => (
                      <li key={a.id} className="text-sm">
                        <span className="font-medium">{a.actor_name || "System"}</span> {describeAction(a.action)}
                        <div className="text-xs text-muted-foreground">{fmtRelative(a.created_at)}</div>
                      </li>
                    ))}
                  </ul>
                </CardContent>
              </Card>
            </div>

            <AdjustDialog projectId={project.id} open={adjustOpen} onOpenChange={setAdjustOpen} calculated={pv.calculated_progress} />
            <ConfirmDialog
              open={blOpen}
              onOpenChange={setBlOpen}
              title={ov.baseline ? "Re-baseline project?" : "Approve baseline?"}
              description={ov.baseline ? "A new baseline version is created from the current plan. The previous baseline is kept for audit." : "The current project dates, phases, tasks, milestones and budget are captured as the approved baseline."}
              confirmLabel={ov.baseline ? "Create new baseline" : "Approve baseline"}
              loading={baseline.isPending}
              onConfirm={() => baseline.mutate(undefined)}
            >
              {ov.baseline && (
                <div className="mt-3">
                  <Textarea placeholder="Justification (required, min. 10 characters)" value={blReason} onChange={(e) => setBlReason(e.target.value)} aria-label="Justification" />
                </div>
              )}
            </ConfirmDialog>
          </div>
        );
      }}
    </QueryState>
  );
}
