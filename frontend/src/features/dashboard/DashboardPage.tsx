import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Bar, BarChart, CartesianGrid, Cell, Legend, Pie, PieChart, ResponsiveContainer, Tooltip as RTooltip, XAxis, YAxis } from "recharts";
import { AlertTriangle, CheckCircle2, Clock, FolderKanban, Hourglass, PauseCircle, TrendingDown, Wallet } from "lucide-react";
import { api } from "@/lib/api";
import type { Dashboard, ProjectStatus } from "@/lib/types";
import { useAuth } from "@/features/auth/auth";
import { useClients, useUsers } from "@/lib/hooks";
import { Card, CardContent, CardDescription, CardHeader, CardTitle, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { Input, Select } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { EmptyState, PageHeader, ProgressBar, QueryState, StatCard, StatusBadge } from "@/components/common";
import { describeAction, fmtDate, fmtMoney, fmtPct, fmtPts, fmtRelative, humanize } from "@/lib/format";

const STATUS_COLORS: Record<string, string> = {
  DRAFT: "#cbd5e1", PLANNED: "#94a3b8", ACTIVE: "#2563eb", ON_HOLD: "#f59e0b", DELAYED: "#dc2626", COMPLETED: "#16a34a", CANCELLED: "#64748b", ARCHIVED: "#475569",
};

function money(map?: Record<string, number>) {
  const entries = Object.entries(map ?? {});
  if (entries.length === 0) return "—";
  return entries.map(([c, v]) => fmtMoney(v, c, true)).join(" · ");
}

export default function DashboardPage() {
  const { user, can } = useAuth();
  const isMgmt = can("SUPER_ADMIN", "PROJECT_MANAGER");
  const [f, setF] = useState({ manager_id: "", client_id: "", status: "", priority: "", from: "", to: "" });
  const qs = useMemo(() => new URLSearchParams(Object.entries(f).filter(([, v]) => v)).toString(), [f]);
  const q = useQuery({ queryKey: ["dashboard", qs], queryFn: () => api.get<Dashboard>(`/dashboard${qs ? "?" + qs : ""}`), refetchInterval: 60_000 });
  const users = useUsers(isMgmt);
  const clients = useClients(isMgmt);
  const managers = (users.data ?? []).filter((u) => u.role !== "STAFF");
  const set = (k: keyof typeof f) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement>) => setF((s) => ({ ...s, [k]: e.target.value }));

  return (
    <div>
      <PageHeader title={isMgmt ? "Executive dashboard" : `Welcome, ${user?.full_name.split(" ")[0]}`} description="Live portfolio health computed from project records." />
      {isMgmt && (
        <Card className="mb-6 p-3">
          <div className="grid grid-cols-2 gap-2 md:grid-cols-3 xl:grid-cols-7">
            <Select aria-label="Project manager" value={f.manager_id} onChange={set("manager_id")}>
              <option value="">All managers</option>
              {managers.map((u) => (
                <option key={u.id} value={u.id}>{u.full_name}</option>
              ))}
            </Select>
            <Select aria-label="Client" value={f.client_id} onChange={set("client_id")}>
              <option value="">All clients</option>
              {(clients.data ?? []).map((c) => (
                <option key={c.id} value={c.id}>{c.name}</option>
              ))}
            </Select>
            <Select aria-label="Status" value={f.status} onChange={set("status")}>
              <option value="">All statuses</option>
              {["DRAFT", "PLANNED", "ACTIVE", "ON_HOLD", "DELAYED", "COMPLETED", "CANCELLED"].map((s) => (
                <option key={s} value={s}>{humanize(s)}</option>
              ))}
            </Select>
            <Select aria-label="Priority" value={f.priority} onChange={set("priority")}>
              <option value="">All priorities</option>
              {["LOW", "NORMAL", "HIGH", "CRITICAL"].map((s) => (
                <option key={s} value={s}>{humanize(s)}</option>
              ))}
            </Select>
            <Input type="date" aria-label="From" value={f.from} onChange={set("from")} />
            <Input type="date" aria-label="To" value={f.to} onChange={set("to")} />
            <Button variant="ghost" onClick={() => setF({ manager_id: "", client_id: "", status: "", priority: "", from: "", to: "" })}>Reset filters</Button>
          </div>
        </Card>
      )}
      <QueryState q={q} rows={8}>
        {(d) => <DashboardBody d={d} />}
      </QueryState>
    </div>
  );
}

function DashboardBody({ d }: { d: Dashboard }) {
  const k = d.kpis;
  const statusData = Object.entries(d.status_distribution).map(([name, value]) => ({ name, value }));
  const progressData = d.projects
    .filter((p) => !["COMPLETED", "CANCELLED", "ARCHIVED"].includes(p.status))
    .slice(0, 12)
    .map((p) => ({ name: p.reference, label: p.name, Actual: p.progress, Planned: p.planned_progress }));

  if (k.total === 0) return <EmptyState icon={FolderKanban} title="No projects match" description="Create a project or adjust the filters to see portfolio metrics." action={<Button asChild><Link to="/projects">Go to projects</Link></Button>} />;

  return (
    <div className="space-y-6">
      <div className="grid grid-cols-2 gap-4 md:grid-cols-4 xl:grid-cols-8">
        <StatCard label="Total projects" value={k.total} icon={FolderKanban} />
        <StatCard label="Active" value={k.active} icon={Clock} />
        <StatCard label="Completed" value={k.completed} icon={CheckCircle2} tone="green" />
        <StatCard label="Delayed / behind" value={k.delayed} icon={TrendingDown} tone="red" hint={`${k.behind_schedule} behind schedule`} />
        <StatCard label="On hold" value={k.on_hold} icon={PauseCircle} tone="amber" />
        <StatCard label="Nearing completion" value={k.nearing_completion} icon={Hourglass} tone="green" hint="≥ 80% complete" />
        <StatCard label="Awaiting client approval" value={k.awaiting_approval} icon={AlertTriangle} tone="amber" />
        {d.show_financials ? <StatCard label="Budget · spent" value={<span className="text-base">{money(k.budget)}</span>} hint={`Spent ${money(k.spent)}`} icon={Wallet} /> : <StatCard label="Overdue tasks" value={d.overdue_tasks.length} tone="red" />}
      </div>

      <div className="grid gap-6 xl:grid-cols-3">
        <Card className="xl:col-span-2">
          <CardHeader>
            <div>
              <CardTitle>Planned vs actual progress</CardTitle>
              <CardDescription>Work completed (weighted tasks) against where the schedule says each project should be today.</CardDescription>
            </div>
          </CardHeader>
          <CardContent className="h-72">
            {progressData.length === 0 ? (
              <EmptyState title="No active projects" className="h-full" />
            ) : (
              <ResponsiveContainer width="100%" height="100%">
                <BarChart data={progressData} margin={{ left: -16 }}>
                  <CartesianGrid strokeDasharray="3 3" vertical={false} stroke="#e2e8f0" />
                  <XAxis dataKey="name" tick={{ fontSize: 11 }} tickLine={false} />
                  <YAxis domain={[0, 100]} tick={{ fontSize: 11 }} tickFormatter={(v) => v + "%"} tickLine={false} axisLine={false} />
                  <RTooltip formatter={(v) => fmtPct(Number(v))} labelFormatter={(_, p) => (p?.[0]?.payload as { label?: string })?.label ?? ""} />
                  <Legend wrapperStyle={{ fontSize: 12 }} />
                  <Bar isAnimationActive={false} dataKey="Planned" fill="#cbd5e1" radius={[3, 3, 0, 0]} />
                  <Bar isAnimationActive={false} dataKey="Actual" fill="#1d4ed8" radius={[3, 3, 0, 0]} />
                </BarChart>
              </ResponsiveContainer>
            )}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Status distribution</CardTitle>
          </CardHeader>
          <CardContent className="h-72">
            <ResponsiveContainer width="100%" height="100%">
              <PieChart>
                <Pie isAnimationActive={false} data={statusData} dataKey="value" nameKey="name" innerRadius={55} outerRadius={90} paddingAngle={2}>
                  {statusData.map((s) => (
                    <Cell key={s.name} fill={STATUS_COLORS[s.name] ?? "#94a3b8"} />
                  ))}
                </Pie>
                <RTooltip formatter={(v, n) => [v, humanize(String(n))]} />
                <Legend formatter={(v) => humanize(String(v))} wrapperStyle={{ fontSize: 12 }} />
              </PieChart>
            </ResponsiveContainer>
          </CardContent>
        </Card>
      </div>

      <div className="grid gap-6 xl:grid-cols-3">
        <Card className="xl:col-span-2">
          <CardHeader>
            <div>
              <CardTitle>Projects requiring attention</CardTitle>
              <CardDescription>Ranked by severity of schedule, milestone and budget signals.</CardDescription>
            </div>
          </CardHeader>
          <CardContent>
            {d.attention.length === 0 ? (
              <p className="py-6 text-center text-sm text-muted-foreground">No projects currently need management attention.</p>
            ) : (
              <ul className="divide-y">
                {d.attention.slice(0, 8).map((a) => (
                  <li key={a.project_id} className="flex items-start justify-between gap-4 py-3">
                    <div className="min-w-0">
                      <Link to={`/projects/${a.project_id}`} className="text-sm font-medium hover:underline">{a.name}</Link>
                      <div className="text-xs text-muted-foreground">{a.reference}</div>
                      <div className="mt-1 flex flex-wrap gap-1.5">
                        {a.reasons.map((r) => (
                          <span key={r} className="rounded bg-red-50 px-1.5 py-0.5 text-xs text-red-700">{r}</span>
                        ))}
                      </div>
                    </div>
                    <span className="shrink-0 text-xs font-medium text-red-700">Severity {a.severity}</span>
                  </li>
                ))}
              </ul>
            )}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Upcoming deadlines</CardTitle>
            <CardDescription>Next 30 days</CardDescription>
          </CardHeader>
          <CardContent>
            {d.upcoming_deadlines.length === 0 ? (
              <p className="py-6 text-center text-sm text-muted-foreground">Nothing due in the next 30 days.</p>
            ) : (
              <ul className="space-y-2.5">
                {d.upcoming_deadlines.slice(0, 10).map((x) => (
                  <li key={x.kind + x.id} className="flex items-start justify-between gap-3 text-sm">
                    <div className="min-w-0">
                      <div className="truncate font-medium">{x.kind === "MILESTONE" ? "◆ " : ""}{x.title}</div>
                      <Link to={`/projects/${x.project_id}`} className="block truncate text-xs text-muted-foreground hover:underline">{x.project_name}{x.assignee_name ? ` · ${x.assignee_name}` : ""}</Link>
                    </div>
                    <span className="shrink-0 text-xs tabular text-slate-600">{fmtDate(x.date, "d MMM")}</span>
                  </li>
                ))}
              </ul>
            )}
          </CardContent>
        </Card>
      </div>

      <Card>
        <CardHeader>
          <CardTitle>Project progress overview</CardTitle>
        </CardHeader>
        <Table>
          <THead>
            <TR>
              <TH>Project</TH>
              <TH>Manager</TH>
              <TH>Status</TH>
              <TH className="w-56">Progress (actual · planned)</TH>
              <TH>Variance</TH>
              <TH>Forecast finish</TH>
              {d.show_financials && <TH className="text-right">Budget used</TH>}
            </TR>
          </THead>
          <TBody>
            {d.projects.map((p) => (
              <TR key={p.id}>
                <TD>
                  <Link to={`/projects/${p.id}`} className="font-medium hover:underline">{p.name}</Link>
                  <div className="text-xs text-muted-foreground">{p.reference} · {p.client_name}</div>
                </TD>
                <TD className="text-sm">{p.manager_name ?? "—"}</TD>
                <TD><StatusBadge status={p.status} /></TD>
                <TD>
                  <div className="flex items-center gap-2">
                    <ProgressBar value={p.progress} planned={p.planned_progress} size="sm" tone={p.behind_schedule ? "red" : "primary"} />
                    <span className="w-24 text-right text-xs tabular">{fmtPct(p.progress, 0)} · {fmtPct(p.planned_progress, 0)}</span>
                  </div>
                </TD>
                <TD className={p.variance < -0.5 ? "text-red-700 text-sm tabular" : "text-sm tabular text-emerald-700"}>{fmtPts(p.variance)}</TD>
                <TD className="text-sm">
                  {fmtDate(p.forecast_end_date)}
                  {p.slip_days > 0 && <div className="text-xs text-red-700">{p.slip_days} days late</div>}
                </TD>
                {d.show_financials && (
                  <TD className="text-right text-sm tabular">{p.budget !== undefined && p.budget > 0 ? fmtPct(((p.spent ?? 0) / p.budget) * 100, 0) : "—"}</TD>
                )}
              </TR>
            ))}
          </TBody>
        </Table>
      </Card>

      <div className="grid gap-6 xl:grid-cols-3">
        <Card>
          <CardHeader>
            <CardTitle>Overdue tasks</CardTitle>
          </CardHeader>
          <CardContent>
            {d.overdue_tasks.length === 0 ? (
              <p className="py-4 text-center text-sm text-muted-foreground">No overdue tasks.</p>
            ) : (
              <ul className="space-y-2.5">
                {d.overdue_tasks.slice(0, 10).map((t) => (
                  <li key={t.id} className="text-sm">
                    <div className="flex justify-between gap-2">
                      <span className="truncate font-medium">{t.title}</span>
                      <span className="shrink-0 text-xs text-red-700">due {fmtDate(t.due_date, "d MMM")}</span>
                    </div>
                    <Link to={`/projects/${t.project_id}/tasks`} className="text-xs text-muted-foreground hover:underline">{t.project_name} · {t.assignee_name ?? "Unassigned"}</Link>
                  </li>
                ))}
              </ul>
            )}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Project manager workload</CardTitle>
          </CardHeader>
          <CardContent>
            {d.workload.length === 0 ? (
              <p className="py-4 text-center text-sm text-muted-foreground">No active assignments.</p>
            ) : (
              <table className="w-full text-sm">
                <thead>
                  <tr className="text-left text-xs text-muted-foreground">
                    <th className="pb-2 font-medium">Manager</th>
                    <th className="pb-2 text-right font-medium">Projects</th>
                    <th className="pb-2 text-right font-medium">Open tasks</th>
                    <th className="pb-2 text-right font-medium">Overdue</th>
                  </tr>
                </thead>
                <tbody className="divide-y">
                  {d.workload.map((w) => (
                    <tr key={w.manager_id}>
                      <td className="py-2">{w.manager_name}</td>
                      <td className="py-2 text-right tabular">{w.active_projects}{w.behind_projects > 0 && <span className="text-xs text-red-700"> ({w.behind_projects} behind)</span>}</td>
                      <td className="py-2 text-right tabular">{w.open_tasks}</td>
                      <td className={"py-2 text-right tabular " + (w.overdue_tasks ? "text-red-700" : "")}>{w.overdue_tasks}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
          </CardContent>
        </Card>
        <Card>
          <CardHeader>
            <CardTitle>Recent activity</CardTitle>
          </CardHeader>
          <CardContent>
            <ul className="space-y-2.5">
              {d.recent_activity.slice(0, 10).map((a) => (
                <li key={a.id} className="text-sm">
                  <span className="font-medium">{a.actor_name || "System"}</span> <span className="text-slate-600">{describeAction(a.action)}</span>
                  <div className="text-xs text-muted-foreground">
                    {(a.metadata as { project_name?: string } | null)?.project_name} · {fmtRelative(a.created_at)}
                  </div>
                </li>
              ))}
            </ul>
          </CardContent>
        </Card>
      </div>
    </div>
  );
}

export type { ProjectStatus };
