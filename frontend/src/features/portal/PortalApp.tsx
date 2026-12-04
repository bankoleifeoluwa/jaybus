import { useMemo, useState } from "react";
import { NavLink, Navigate, Route, Routes } from "react-router-dom";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { CalendarClock, CheckCircle2, Diamond, Download, FileText, Flag, Images, LayoutDashboard, LogOut, Megaphone, RefreshCw, ShieldAlert, Wallet, XCircle } from "lucide-react";
import { ApiError, errorMessage, portalApi } from "@/lib/api";
import { Gantt, GanttLegend, ZoomControl, type GanttData, type Zoom } from "@/components/gantt/Gantt";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Textarea } from "@/components/ui/input";
import { Badge, Card, CardContent, CardHeader, CardTitle } from "@/components/ui/misc";
import { EmptyState, LoadingBlock, ProgressBar, StatusBadge } from "@/components/common";
import { fmtBytes, fmtDate, fmtDateTime, fmtMoney, fmtPct, fmtRelative } from "@/lib/format";
import { cn } from "@/lib/utils";

// ---- Public DTO types (mirror service/portal.go) ----
interface Perms { overview: boolean; schedule: boolean; milestones: boolean; updates: boolean; documents: boolean; photos: boolean; reports: boolean; budget: boolean; approve: boolean }
interface PPhase { id: string; name: string; start_date: string | null; end_date: string | null; status: string; progress: number }
interface PDoc { id: string; title: string; description: string; category: string; filename: string; content_type: string; size_bytes: number; published_at: string | null; preview_url?: string }
interface PMilestone { id: string; phase_id: string | null; phase_name?: string | null; title: string; description: string; target_date: string; actual_completion_date: string | null; status: string; requires_approval: boolean; completion_notes: string; decision: { status: string; decided_at: string | null; decided_by: string | null; comments: string } | null; deliverables: PDoc[] }
interface PUpdate { id: string; title: string; summary: string; period_start: string; period_end: string; progress: number; completed_activities: string; ongoing_activities: string; upcoming_activities: string; challenges: string; corrective_actions: string; published_at: string | null; photos: PDoc[] }
interface Overview {
  company: { company_name: string; company_tagline: string; brand_color: string; portal_poll_seconds: number };
  permissions: Perms; link_expires_at: string | null; server_time: string;
  project: { name: string; reference: string; client_name: string };
  details?: { description: string; location: string; status: string; start_date: string; planned_end_date: string; forecast_end_date: string; actual_end_date: string | null; progress: number; planned_progress: number; progress_updated_at: string | null; phases: PPhase[]; milestones_total: number; milestones_done: number; next_milestone: PMilestone | null; awaiting_approval: number; latest_update: PUpdate | null };
}
interface PSchedule { start_date: string; planned_end_date: string; forecast_end_date: string; today: string; phases: PPhase[]; tasks: { id: string; phase_id: string; parent_task_id: string | null; title: string; status: string; start_date: string; due_date: string; completion_pct: number; is_overdue: boolean }[]; milestones: PMilestone[]; dependencies: { predecessor_id: string; successor_id: string; type: "FS" | "SS" | "FF" | "SF" }[]; baseline: { item_id: string; start_date: string | null; end_date: string | null }[] }
interface PReport { id: string; title: string; period_start: string; period_end: string; size_bytes: number; published_at: string | null }
interface PBudget { currency: string; approved_budget: number; spent: number; remaining: number; utilization_pct: number }

const STATUS_TEXT: Record<string, string> = { ACTIVE: "In progress", PLANNED: "Planned", DELAYED: "Behind schedule", ON_HOLD: "On hold", COMPLETED: "Completed", CANCELLED: "Cancelled", DRAFT: "Planning", CLOSED: "Closed" };

function usePortal<T>(key: string, path: string, poll: number, enabled = true) {
  return useQuery<T>({ queryKey: ["portal", key], queryFn: () => portalApi.get<T>(path), refetchInterval: poll * 1000, refetchIntervalInBackground: false, enabled, retry: false });
}

function SessionEnded({ error }: { error: unknown }) {
  const code = error instanceof ApiError ? error.code : "";
  const msg = code === "LINK_REVOKED" ? "Access to this project has been revoked." : code === "LINK_EXPIRED" ? "This project link has expired." : "Your session has ended. Please reopen the project link you were sent.";
  return (
    <div className="grid min-h-full place-items-center bg-slate-50 p-6">
      <div className="max-w-sm rounded-2xl border bg-white p-8 text-center shadow-sm">
        <ShieldAlert className="mx-auto h-8 w-8 text-slate-400" />
        <h1 className="mt-3 text-lg font-semibold">Portal unavailable</h1>
        <p className="mt-2 text-sm text-muted-foreground">{msg}</p>
      </div>
    </div>
  );
}

export default function PortalApp() {
  const ov = useQuery<Overview>({ queryKey: ["portal", "overview"], queryFn: () => portalApi.get<Overview>("/project/overview"), retry: false, refetchInterval: (q) => (q.state.data?.company.portal_poll_seconds ?? 45) * 1000 });
  const qc = useQueryClient();
  if (ov.isLoading) return <div className="p-10"><LoadingBlock rows={6} /></div>;
  if (ov.isError || !ov.data) return <SessionEnded error={ov.error} />;
  const d = ov.data;
  const p = d.permissions;
  const poll = d.company.portal_poll_seconds;
  const brand = d.company.brand_color;

  const nav = [
    { to: "", label: "Overview", icon: LayoutDashboard, show: p.overview },
    { to: "timeline", label: "Timeline", icon: CalendarClock, show: p.schedule },
    { to: "milestones", label: "Milestones", icon: Flag, show: p.milestones },
    { to: "updates", label: "Updates", icon: Megaphone, show: p.updates },
    { to: "photos", label: "Photographs", icon: Images, show: p.photos },
    { to: "documents", label: "Documents", icon: FileText, show: p.documents },
    { to: "reports", label: "Reports", icon: Download, show: p.reports },
    { to: "budget", label: "Budget", icon: Wallet, show: p.budget },
  ].filter((n) => n.show);

  const logout = async () => {
    await portalApi.post("/access/logout").catch(() => undefined);
    qc.removeQueries({ queryKey: ["portal"] });
    window.location.replace("/share");
  };

  return (
    <div className="min-h-full bg-[#f6f7f9]">
      <header className="border-b bg-white">
        <div className="mx-auto flex max-w-6xl items-center gap-3 px-4 py-3">
          <div className="grid h-8 w-8 place-items-center rounded-md text-sm font-bold text-white" style={{ background: brand }}>{d.company.company_name[0]}</div>
          <div className="min-w-0 flex-1 leading-tight">
            <div className="truncate text-sm font-semibold">{d.company.company_name}</div>
            <div className="truncate text-xs text-muted-foreground">Client project portal</div>
          </div>
          <span className="hidden items-center gap-1.5 text-xs text-muted-foreground sm:flex">
            <RefreshCw className={cn("h-3 w-3", ov.isFetching && "animate-spin")} /> Live · updated {fmtRelative(new Date(ov.dataUpdatedAt).toISOString())}
          </span>
          <Button variant="ghost" size="sm" onClick={logout}><LogOut /> Close</Button>
        </div>
        <div className="mx-auto max-w-6xl px-4 pb-4 pt-2">
          <div className="text-xs font-medium uppercase tracking-wider text-muted-foreground">{d.project.client_name} · {d.project.reference}</div>
          <h1 className="mt-1 text-2xl font-semibold tracking-tight text-slate-900">{d.project.name}</h1>
        </div>
        <nav className="mx-auto flex max-w-6xl gap-1 overflow-x-auto px-4" aria-label="Portal sections">
          {nav.map((n) => (
            <NavLink key={n.to} to={n.to === "" ? "/portal" : `/portal/${n.to}`} end className={({ isActive }) => cn("flex items-center gap-1.5 whitespace-nowrap border-b-2 px-3 py-2.5 text-sm font-medium", isActive ? "text-slate-900" : "border-transparent text-muted-foreground hover:text-slate-900")} style={({ isActive }) => (isActive ? { borderColor: brand } : undefined)}>
              <n.icon className="h-4 w-4" /> {n.label}
            </NavLink>
          ))}
        </nav>
      </header>
      <main className="mx-auto max-w-6xl px-4 py-6">
        <Routes>
          <Route index element={p.overview ? <PortalOverview d={d} brand={brand} /> : <Navigate to={nav[0] ? `/portal/${nav[0].to}` : "/portal"} replace />} />
          {p.schedule && <Route path="timeline" element={<PortalTimeline poll={poll} />} />}
          {p.milestones && <Route path="milestones" element={<PortalMilestones poll={poll} canApprove={p.approve} />} />}
          {p.updates && <Route path="updates" element={<PortalUpdates poll={poll} />} />}
          {p.photos && <Route path="photos" element={<PortalPhotos poll={poll} />} />}
          {p.documents && <Route path="documents" element={<PortalDocuments poll={poll} />} />}
          {p.reports && <Route path="reports" element={<PortalReports poll={poll} />} />}
          {p.budget && <Route path="budget" element={<PortalBudget poll={poll} />} />}
          <Route path="*" element={<Navigate to="/portal" replace />} />
        </Routes>
        {nav.length === 0 && <EmptyState title="No sections are shared on this link" />}
      </main>
      <footer className="mx-auto max-w-6xl px-4 pb-8 text-xs text-muted-foreground">
        Read-only view shared by {d.company.company_name}. Information refreshes automatically every {poll} seconds.{d.link_expires_at && ` Access expires ${fmtDateTime(d.link_expires_at)}.`}
      </footer>
    </div>
  );
}

function PortalOverview({ d, brand }: { d: Overview; brand: string }) {
  const x = d.details!;
  const behind = x.progress < x.planned_progress - 5 || x.forecast_end_date > x.planned_end_date;
  return (
    <div className="space-y-6">
      <div className="grid gap-6 lg:grid-cols-3">
        <Card className="lg:col-span-2">
          <CardContent className="pt-5">
            <div className="flex flex-wrap items-start justify-between gap-4">
              <div>
                <div className="text-xs font-medium uppercase tracking-wide text-muted-foreground">Overall progress</div>
                <div className="mt-1 text-5xl font-semibold tracking-tight tabular" style={{ color: brand }}>{fmtPct(x.progress, 0)}</div>
                <div className="mt-1 text-sm text-muted-foreground">Planned for today: {fmtPct(x.planned_progress, 0)}</div>
              </div>
              <Badge tone={x.status === "COMPLETED" ? "green" : behind || x.status === "DELAYED" ? "amber" : "blue"} className="text-sm">{STATUS_TEXT[x.status] ?? x.status}</Badge>
            </div>
            <div className="mt-5">
              <div className="relative h-3 w-full rounded-full bg-slate-200">
                <div className="h-full rounded-full" style={{ width: `${x.progress}%`, background: brand }} />
                <div className="absolute -top-1 h-5 w-0.5 bg-slate-700" style={{ left: `${x.planned_progress}%` }} title="Planned" />
              </div>
              <div className="mt-1.5 text-xs text-muted-foreground">Bar shows work completed; marker shows where the schedule expected the project to be today.{x.progress_updated_at && ` Updated ${fmtRelative(x.progress_updated_at)}.`}</div>
            </div>
            <div className="mt-6 grid grid-cols-2 gap-4 border-t pt-5 sm:grid-cols-4">
              {[["Start", fmtDate(x.start_date)], ["Planned completion", fmtDate(x.planned_end_date)], [x.actual_end_date ? "Completed" : "Forecast completion", fmtDate(x.actual_end_date ?? x.forecast_end_date)], ["Milestones", `${x.milestones_done} of ${x.milestones_total}`]].map(([k, v]) => (
                <div key={k}><div className="text-xs text-muted-foreground">{k}</div><div className="mt-0.5 text-sm font-semibold">{v}</div></div>
              ))}
            </div>
          </CardContent>
        </Card>
        <Card>
          <CardHeader><CardTitle>Next milestone</CardTitle></CardHeader>
          <CardContent>
            {x.next_milestone ? (
              <div>
                <div className="flex items-center gap-2 font-medium"><Diamond className="h-4 w-4" style={{ color: brand }} /> {x.next_milestone.title}</div>
                <div className="mt-1 text-sm text-muted-foreground">Target {fmtDate(x.next_milestone.target_date)}</div>
                <StatusBadge status={x.next_milestone.status} className="mt-2" />
              </div>
            ) : <p className="text-sm text-muted-foreground">All milestones achieved.</p>}
            {x.awaiting_approval > 0 && (
              <div className="mt-4 rounded-lg border border-amber-200 bg-amber-50 p-3 text-sm text-amber-900">
                {x.awaiting_approval} milestone(s) awaiting your review. <NavLink to="/portal/milestones" className="font-medium underline">Review now</NavLink>
              </div>
            )}
          </CardContent>
        </Card>
      </div>
      {x.phases.length > 0 && (
        <Card>
          <CardHeader><CardTitle>Progress by phase</CardTitle></CardHeader>
          <CardContent className="space-y-3">
            {x.phases.map((ph) => (
              <div key={ph.id} className="grid grid-cols-[minmax(0,1fr)_3.5rem] items-center gap-x-4 gap-y-1 sm:grid-cols-[16rem_minmax(0,1fr)_3.5rem]">
                <div className="truncate text-sm">{ph.name}<span className="ml-2 text-xs text-muted-foreground">{ph.start_date ? `${fmtDate(ph.start_date, "d MMM")} – ${fmtDate(ph.end_date, "d MMM")}` : ""}</span></div>
                <div className="hidden h-2 rounded-full bg-slate-200 sm:block"><div className="h-full rounded-full" style={{ width: `${ph.progress}%`, background: brand }} /></div>
                <div className="text-right text-sm tabular">{fmtPct(ph.progress, 0)}</div>
              </div>
            ))}
          </CardContent>
        </Card>
      )}
      {x.description && <Card><CardHeader><CardTitle>About this project</CardTitle></CardHeader><CardContent><p className="whitespace-pre-line text-sm text-slate-700">{x.description}</p>{x.location && <p className="mt-2 text-sm text-muted-foreground">Location: {x.location}</p>}</CardContent></Card>}
      {x.latest_update && <UpdateCard u={x.latest_update} heading="Latest update" />}
    </div>
  );
}

function PortalTimeline({ poll }: { poll: number }) {
  const q = usePortal<PSchedule>("schedule", "/project/schedule", poll);
  const [zoom, setZoom] = useState<Zoom>("week");
  const data = useMemo<GanttData | null>(() => {
    const s = q.data;
    if (!s) return null;
    return {
      start: s.start_date, end: s.planned_end_date, today: s.today, plannedEnd: s.planned_end_date,
      phases: s.phases.map((p) => ({ id: p.id, name: p.name, start: p.start_date, end: p.end_date, progress: p.progress })),
      tasks: s.tasks.map((t) => ({ id: t.id, phaseId: t.phase_id, parentId: t.parent_task_id, title: t.title, start: t.start_date, end: t.due_date, progress: t.completion_pct, status: t.status, overdue: t.is_overdue })),
      milestones: s.milestones.map((m) => ({ id: m.id, phaseId: m.phase_id, title: m.title, date: m.target_date, status: m.status })),
      deps: s.dependencies.map((d) => ({ from: d.predecessor_id, to: d.successor_id, type: d.type })),
      baseline: s.baseline.map((b) => ({ id: b.item_id, start: b.start_date, end: b.end_date })),
    };
  }, [q.data]);
  if (q.isLoading) return <LoadingBlock rows={6} />;
  if (!data) return <EmptyState title="Timeline unavailable" />;
  if (data.tasks.length === 0 && data.milestones.length === 0) return <EmptyState icon={CalendarClock} title="The schedule is being prepared" />;
  return (
    <div className="space-y-3">
      <div className="flex flex-wrap items-center justify-between gap-3">
        <ZoomControl zoom={zoom} onChange={setZoom} />
        <span className="text-sm text-muted-foreground">Forecast completion {fmtDate(q.data!.forecast_end_date)}</span>
      </div>
      <Gantt data={data} zoom={zoom} showBaseline={data.baseline.length > 0} />
      <GanttLegend showBaseline={data.baseline.length > 0} />
    </div>
  );
}

function DocTile({ d, onOpen }: { d: PDoc; onOpen: (d: PDoc) => void }) {
  return (
    <button onClick={() => onOpen(d)} className="flex w-full items-center gap-3 rounded-lg border bg-white p-3 text-left hover:border-slate-300 hover:shadow-sm cursor-pointer">
      <div className="grid h-10 w-10 shrink-0 place-items-center rounded-md bg-slate-100 text-[10px] font-semibold uppercase text-slate-500">{d.filename.split(".").pop()}</div>
      <div className="min-w-0 flex-1">
        <div className="truncate text-sm font-medium">{d.title}</div>
        <div className="text-xs text-muted-foreground">{fmtBytes(d.size_bytes)} · {fmtDate(d.published_at)}</div>
      </div>
      <Download className="h-4 w-4 text-muted-foreground" />
    </button>
  );
}

async function openDoc(d: PDoc) {
  try {
    const r = await portalApi.get<{ url: string }>(`/project/documents/${d.id}/download?inline=true`);
    window.open(r.url, "_blank", "noopener,noreferrer");
  } catch (e) {
    toast.error(errorMessage(e));
  }
}

function PortalMilestones({ poll, canApprove }: { poll: number; canApprove: boolean }) {
  const q = usePortal<PMilestone[]>("milestones", "/project/milestones", poll);
  const qc = useQueryClient();
  const [decide, setDecide] = useState<{ m: PMilestone; decision: "APPROVED" | "REJECTED" } | null>(null);
  const [name, setName] = useState("");
  const [comments, setComments] = useState("");
  const [busy, setBusy] = useState(false);
  const submit = async () => {
    if (!decide) return;
    setBusy(true);
    try {
      await portalApi.post(`/project/milestones/${decide.m.id}/decision`, { decision: decide.decision, name, comments });
      toast.success(decide.decision === "APPROVED" ? "Milestone approved. Thank you." : "Your feedback has been sent to the project team.");
      setDecide(null);
      setComments("");
      qc.invalidateQueries({ queryKey: ["portal"] });
    } catch (e) {
      toast.error(errorMessage(e));
    } finally {
      setBusy(false);
    }
  };
  if (q.isLoading) return <LoadingBlock />;
  const ms = q.data ?? [];
  if (ms.length === 0) return <EmptyState icon={Flag} title="No milestones published yet" />;
  return (
    <div className="space-y-3">
      {ms.map((m) => {
        const done = ["COMPLETED", "APPROVED"].includes(m.status);
        return (
          <Card key={m.id} className={cn("p-5", m.status === "AWAITING_APPROVAL" && "border-amber-300 ring-1 ring-amber-200")}>
            <div className="flex flex-wrap items-start justify-between gap-3">
              <div className="flex items-start gap-3">
                <div className={cn("mt-0.5 grid h-8 w-8 shrink-0 place-items-center rounded-full", done ? "bg-emerald-50 text-emerald-600" : "bg-slate-100 text-slate-500")}>{done ? <CheckCircle2 className="h-4 w-4" /> : <Diamond className="h-4 w-4" />}</div>
                <div>
                  <div className="font-medium">{m.title}</div>
                  <div className="text-sm text-muted-foreground">Target {fmtDate(m.target_date)}{m.actual_completion_date && ` · achieved ${fmtDate(m.actual_completion_date)}`}{m.phase_name && ` · ${m.phase_name}`}</div>
                  {m.description && <p className="mt-2 text-sm text-slate-700">{m.description}</p>}
                  {m.completion_notes && <p className="mt-2 text-sm text-slate-700">{m.completion_notes}</p>}
                </div>
              </div>
              <StatusBadge status={m.status} />
            </div>
            {m.deliverables.length > 0 && (
              <div className="mt-4 grid gap-2 sm:grid-cols-2">{m.deliverables.map((d) => <DocTile key={d.id} d={d} onOpen={openDoc} />)}</div>
            )}
            {m.decision && m.decision.status !== "PENDING" && (
              <p className="mt-3 text-sm text-muted-foreground">{m.decision.status === "APPROVED" ? "Approved" : "Not accepted"} by {m.decision.decided_by} on {fmtDateTime(m.decision.decided_at)}{m.decision.comments && ` — “${m.decision.comments}”`}</p>
            )}
            {m.status === "AWAITING_APPROVAL" && (
              <div className="mt-4 flex flex-wrap items-center gap-2 rounded-lg bg-amber-50 p-3">
                <span className="flex-1 text-sm text-amber-900">This milestone is complete and awaiting your review.</span>
                {canApprove ? (
                  <>
                    <Button size="sm" variant="outline" onClick={() => setDecide({ m, decision: "REJECTED" })}><XCircle /> Request changes</Button>
                    <Button size="sm" onClick={() => setDecide({ m, decision: "APPROVED" })}><CheckCircle2 /> Approve</Button>
                  </>
                ) : <span className="text-xs text-amber-800">Contact your project manager to record approval.</span>}
              </div>
            )}
          </Card>
        );
      })}
      <Dialog open={!!decide} onOpenChange={(o) => !o && setDecide(null)}>
        <DialogContent title={decide?.decision === "APPROVED" ? `Approve “${decide?.m.title}”` : `Request changes to “${decide?.m.title}”`} description="Your decision is recorded with your name and the time.">
          <div className="space-y-4">
            <Field label="Your full name" htmlFor="dn"><Input id="dn" value={name} onChange={(e) => setName(e.target.value)} autoComplete="name" /></Field>
            <Field label={decide?.decision === "REJECTED" ? "What needs to change? (required)" : "Comments (optional)"} htmlFor="dc"><Textarea id="dc" value={comments} onChange={(e) => setComments(e.target.value)} /></Field>
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setDecide(null)}>Cancel</Button>
            <Button loading={busy} disabled={!name.trim() || (decide?.decision === "REJECTED" && comments.trim().length < 5)} onClick={submit}>{decide?.decision === "APPROVED" ? "Confirm approval" : "Send feedback"}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

function UpdateCard({ u, heading }: { u: PUpdate; heading?: string }) {
  const sec = (l: string, v: string) => v && <div><div className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">{l}</div><p className="mt-1 whitespace-pre-line text-sm text-slate-700">{v}</p></div>;
  return (
    <Card className="p-5">
      {heading && <div className="mb-2 text-xs font-medium uppercase tracking-wide text-muted-foreground">{heading}</div>}
      <div className="flex flex-wrap items-baseline justify-between gap-2">
        <h3 className="text-base font-semibold">{u.title}</h3>
        <span className="text-xs text-muted-foreground">{fmtDate(u.period_start)} – {fmtDate(u.period_end)} · {fmtPct(u.progress, 0)} complete</span>
      </div>
      {u.summary && <p className="mt-2 text-sm text-slate-700">{u.summary}</p>}
      <div className="mt-4 grid gap-4 md:grid-cols-2">
        {sec("Completed", u.completed_activities)}
        {sec("In progress", u.ongoing_activities)}
        {sec("Coming up", u.upcoming_activities)}
        {sec("Challenges", u.challenges)}
        {sec("Actions taken", u.corrective_actions)}
      </div>
      {u.photos.length > 0 && <div className="mt-4 flex gap-2 overflow-x-auto">{u.photos.map((p) => p.preview_url && <img key={p.id} src={p.preview_url} alt={p.title} className="h-28 w-40 shrink-0 rounded-md object-cover" />)}</div>}
    </Card>
  );
}

function PortalUpdates({ poll }: { poll: number }) {
  const q = usePortal<PUpdate[]>("updates", "/project/updates", poll);
  if (q.isLoading) return <LoadingBlock />;
  if (!q.data?.length) return <EmptyState icon={Megaphone} title="No updates published yet" />;
  return <div className="space-y-4">{q.data.map((u) => <UpdateCard key={u.id} u={u} />)}</div>;
}

function PortalPhotos({ poll }: { poll: number }) {
  const q = usePortal<PDoc[]>("photos", "/project/photos", poll);
  const [view, setView] = useState<PDoc | null>(null);
  if (q.isLoading) return <LoadingBlock />;
  if (!q.data?.length) return <EmptyState icon={Images} title="No photographs published yet" />;
  return (
    <>
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-3 lg:grid-cols-4">
        {q.data.map((d) => (
          <button key={d.id} onClick={() => setView(d)} className="group overflow-hidden rounded-lg border bg-white text-left cursor-pointer">
            <div className="aspect-[4/3] bg-slate-100">{d.preview_url && <img src={d.preview_url} alt={d.title} loading="lazy" className="h-full w-full object-cover transition-transform group-hover:scale-[1.02]" />}</div>
            <div className="p-2"><div className="truncate text-sm font-medium">{d.title}</div><div className="text-xs text-muted-foreground">{fmtDate(d.published_at)}</div></div>
          </button>
        ))}
      </div>
      <Dialog open={!!view} onOpenChange={(o) => !o && setView(null)}>
        <DialogContent title={view?.title ?? ""} description={view?.description || fmtDate(view?.published_at)} size="xl">
          {view?.preview_url && <img src={view.preview_url} alt={view.title} className="max-h-[70vh] w-full rounded object-contain" />}
        </DialogContent>
      </Dialog>
    </>
  );
}

function PortalDocuments({ poll }: { poll: number }) {
  const q = usePortal<PDoc[]>("documents", "/project/documents", poll);
  if (q.isLoading) return <LoadingBlock />;
  if (!q.data?.length) return <EmptyState icon={FileText} title="No documents published yet" />;
  return <div className="grid gap-3 sm:grid-cols-2">{q.data.map((d) => <DocTile key={d.id} d={d} onOpen={openDoc} />)}</div>;
}

function PortalReports({ poll }: { poll: number }) {
  const q = usePortal<PReport[]>("reports", "/project/reports", poll);
  const open = async (r: PReport) => {
    try {
      const res = await portalApi.get<{ url: string }>(`/project/reports/${r.id}/download`);
      window.open(res.url, "_blank", "noopener,noreferrer");
    } catch (e) {
      toast.error(errorMessage(e));
    }
  };
  if (q.isLoading) return <LoadingBlock />;
  if (!q.data?.length) return <EmptyState icon={Download} title="No reports published yet" />;
  return (
    <Card className="divide-y">
      {q.data.map((r) => (
        <div key={r.id} className="flex items-center justify-between gap-3 px-4 py-3">
          <div><div className="font-medium">{r.title}</div><div className="text-xs text-muted-foreground">{fmtDate(r.period_start)} – {fmtDate(r.period_end)} · PDF {fmtBytes(r.size_bytes)}</div></div>
          <Button size="sm" variant="outline" onClick={() => open(r)}><Download /> Download</Button>
        </div>
      ))}
    </Card>
  );
}

function PortalBudget({ poll }: { poll: number }) {
  const q = usePortal<PBudget>("budget", "/project/budget", poll);
  if (q.isLoading) return <LoadingBlock />;
  if (!q.data) return <EmptyState title="Budget unavailable" />;
  const b = q.data;
  return (
    <Card className="p-6">
      <div className="grid gap-6 sm:grid-cols-3">
        <div><div className="text-xs text-muted-foreground">Approved budget</div><div className="text-xl font-semibold tabular">{fmtMoney(b.approved_budget, b.currency)}</div></div>
        <div><div className="text-xs text-muted-foreground">Spent to date</div><div className="text-xl font-semibold tabular">{fmtMoney(b.spent, b.currency)}</div></div>
        <div><div className="text-xs text-muted-foreground">Remaining</div><div className="text-xl font-semibold tabular">{fmtMoney(b.remaining, b.currency)}</div></div>
      </div>
      <ProgressBar value={b.utilization_pct} className="mt-6" tone={b.utilization_pct > 90 ? "red" : "primary"} />
      <div className="mt-1.5 text-sm text-muted-foreground">{fmtPct(b.utilization_pct)} of the approved budget used</div>
    </Card>
  );
}
