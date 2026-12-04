import { useMemo, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { toast } from "sonner";
import { GanttChartSquare } from "lucide-react";
import { api, errorMessage } from "@/lib/api";
import type { Schedule } from "@/lib/types";
import { Gantt, GanttLegend, ZoomControl, type GanttData, type Zoom } from "@/components/gantt/Gantt";
import { EmptyState, QueryState } from "@/components/common";
import { Switch } from "@/components/ui/misc";
import { TaskDetailDialog } from "@/features/tasks/TaskComponents";
import { fmtDate } from "@/lib/format";
import type { TabProps } from "../ProjectWorkspace";

export function scheduleToGantt(s: Schedule): GanttData {
  return {
    start: s.start_date, end: s.planned_end_date, today: s.today, plannedEnd: s.planned_end_date,
    phases: s.phases.map((p) => ({ id: p.id, name: p.name, start: p.start_date, end: p.end_date, progress: p.progress })),
    tasks: s.tasks.map((t) => ({ id: t.id, phaseId: t.phase_id, parentId: t.parent_task_id, title: t.title, start: t.start_date, end: t.due_date, progress: t.completion_pct, status: t.status, overdue: t.is_overdue, assignee: t.assignee_name })),
    milestones: s.milestones.map((m) => ({ id: m.id, phaseId: m.phase_id, title: m.title, date: m.target_date, status: m.status })),
    deps: s.dependencies.map((d) => ({ from: d.predecessor_id, to: d.successor_id, type: d.type })),
    baseline: (s.baseline?.items ?? []).map((i) => ({ id: i.item_id, start: i.start_date, end: i.end_date })),
  };
}

export default function GanttTab({ project }: TabProps) {
  const qc = useQueryClient();
  const q = useQuery({ queryKey: ["project", project.id, "schedule"], queryFn: () => api.get<Schedule>(`/projects/${project.id}/schedule`) });
  const [zoom, setZoom] = useState<Zoom>("week");
  const [cascade, setCascade] = useState(true);
  const [showBaseline, setShowBaseline] = useState(true);
  const [selected, setSelected] = useState<string | null>(null);
  const data = useMemo(() => (q.data ? scheduleToGantt(q.data) : null), [q.data]);

  // The Go scheduler is authoritative: we send the requested change and render whatever it returns.
  const reschedule = async (taskId: string, start: string, end: string) => {
    try {
      const r = await api.patch<{ applied: { title: string; cascaded: boolean }[]; schedule: Schedule }>(`/projects/${project.id}/schedule`, {
        cascade,
        changes: [{ task_id: taskId, start_date: start, due_date: end }],
      });
      qc.setQueryData(["project", project.id, "schedule"], r.schedule);
      qc.invalidateQueries({ queryKey: ["project", project.id] });
      const moved = r.applied.filter((a) => a.cascaded);
      toast.success(moved.length ? `Rescheduled; ${moved.length} dependent task(s) shifted: ${moved.map((m) => m.title).join(", ")}` : "Task rescheduled");
    } catch (e) {
      toast.error(errorMessage(e), { duration: 8000 });
      qc.invalidateQueries({ queryKey: ["project", project.id, "schedule"] });
    }
  };

  return (
    <QueryState q={q} rows={8}>
      {(s) =>
        s.tasks.length === 0 && s.milestones.length === 0 ? (
          <EmptyState icon={GanttChartSquare} title="Nothing to schedule yet" description="Add phases, tasks and milestones to see the Gantt chart." />
        ) : (
          <div className="space-y-3">
            <div className="flex flex-wrap items-center gap-4">
              <ZoomControl zoom={zoom} onChange={setZoom} />
              <label className="flex items-center gap-2 text-sm">
                <Switch checked={showBaseline} onCheckedChange={setShowBaseline} disabled={!s.baseline} /> Show baseline {s.baseline ? `(v${s.baseline.version})` : "(none approved)"}
              </label>
              {s.can_edit && (
                <label className="flex items-center gap-2 text-sm">
                  <Switch checked={cascade} onCheckedChange={setCascade} /> Shift dependent tasks automatically
                </label>
              )}
              <div className="flex-1" />
              <span className="text-xs text-muted-foreground">Forecast finish {fmtDate(s.forecast_end_date)} · planned {fmtDate(s.planned_end_date)}</span>
            </div>
            {s.can_edit && <p className="text-xs text-muted-foreground">Drag a bar to move it, or drag its edges to change the duration. The server validates every change against task dependencies.</p>}
            <Gantt data={data!} zoom={zoom} editable={s.can_edit} onReschedule={reschedule} onSelectTask={setSelected} showBaseline={showBaseline && !!s.baseline} />
            <GanttLegend showBaseline={!!s.baseline} />
            <TaskDetailDialog taskId={selected} open={!!selected} onOpenChange={(o) => !o && setSelected(null)} />
          </div>
        )
      }
    </QueryState>
  );
}
