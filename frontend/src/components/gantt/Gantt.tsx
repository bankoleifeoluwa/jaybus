import { useEffect, useMemo, useRef, useState } from "react";
import { ChevronRight, Diamond } from "lucide-react";
import { cn } from "@/lib/utils";

// ---------------------------------------------------------------------------
// Data model (normalised so both the internal workspace and the client portal can use the chart)
// ---------------------------------------------------------------------------
export interface GanttPhase { id: string; name: string; start: string | null; end: string | null; progress: number }
export interface GanttTask { id: string; phaseId: string; parentId: string | null; title: string; start: string; end: string; progress: number; status: string; overdue: boolean; assignee?: string | null }
export interface GanttMilestone { id: string; phaseId: string | null; title: string; date: string; status: string }
export interface GanttDep { from: string; to: string; type: "FS" | "SS" | "FF" | "SF" }
export interface GanttBaseline { id: string; start: string | null; end: string | null }
export interface GanttData {
  start: string; end: string; today: string; plannedEnd: string;
  phases: GanttPhase[]; tasks: GanttTask[]; milestones: GanttMilestone[]; deps: GanttDep[]; baseline: GanttBaseline[];
}
export type Zoom = "day" | "week" | "month";

const DAY_PX: Record<Zoom, number> = { day: 30, week: 11, month: 3.6 };
const ROW = 36;
const HEADER = 48;
const LABEL_W = 300;
const MS_DAY = 86_400_000;

const toUTC = (s: string) => {
  const [y, m, d] = s.split("-").map(Number);
  return Date.UTC(y, m - 1, d);
};
const fromUTC = (t: number) => new Date(t).toISOString().slice(0, 10);
const addDays = (s: string, n: number) => fromUTC(toUTC(s) + n * MS_DAY);
const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

type Row =
  | { kind: "phase"; id: string; phase: GanttPhase; count: number }
  | { kind: "task"; id: string; task: GanttTask; depth: number }
  | { kind: "milestone"; id: string; ms: GanttMilestone };

interface Drag { id: string; mode: "move" | "start" | "end"; x0: number; delta: number }

export function Gantt({ data, zoom, editable, onReschedule, onSelectTask, showBaseline = true }: {
  data: GanttData; zoom: Zoom; editable?: boolean; showBaseline?: boolean;
  onReschedule?: (taskId: string, start: string, end: string) => Promise<unknown> | void;
  onSelectTask?: (taskId: string) => void;
}) {
  const [collapsed, setCollapsed] = useState<Record<string, boolean>>({});
  const [drag, setDrag] = useState<Drag | null>(null);
  const [pending, setPending] = useState<{ id: string; start: string; end: string } | null>(null);
  const svgRef = useRef<SVGSVGElement>(null);
  const scrollRef = useRef<HTMLDivElement>(null);
  const px = DAY_PX[zoom];

  const baselineById = useMemo(() => new Map(data.baseline.map((b) => [b.id, b])), [data.baseline]);

  // Timeline range covers plan, baseline, today and milestones with padding.
  const { origin, days } = useMemo(() => {
    const dates = [data.start, data.end, data.today, data.plannedEnd];
    data.tasks.forEach((t) => dates.push(t.start, t.end));
    data.milestones.forEach((m) => dates.push(m.date));
    data.baseline.forEach((b) => b.start && dates.push(b.start, b.end ?? b.start));
    const min = dates.reduce((a, b) => (a < b ? a : b));
    const max = dates.reduce((a, b) => (a > b ? a : b));
    const pad = zoom === "day" ? 3 : zoom === "week" ? 7 : 20;
    let o = addDays(min, -pad);
    if (zoom !== "day") o = o.slice(0, 8) + "01"; // align to month start
    const d = Math.round((toUTC(max) - toUTC(o)) / MS_DAY) + pad * 2;
    return { origin: o, days: Math.max(d, 30) };
  }, [data, zoom]);
  const x = (s: string) => ((toUTC(s) - toUTC(origin)) / MS_DAY) * px;
  const width = days * px;

  // Open with "today" in view (a third of the way into the visible timeline) whenever the zoom changes.
  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const visible = el.clientWidth - LABEL_W;
    el.scrollLeft = Math.max(0, x(data.today) - visible / 3);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [zoom, origin]);

  const rows = useMemo<Row[]>(() => {
    const out: Row[] = [];
    const byParent = new Map<string, GanttTask[]>();
    data.tasks.forEach((t) => t.parentId && byParent.set(t.parentId, [...(byParent.get(t.parentId) ?? []), t]));
    const taskIds = new Set(data.tasks.map((t) => t.id));
    const phaseIds = new Set(data.phases.map((p) => p.id));
    for (const ph of data.phases) {
      const top = data.tasks.filter((t) => t.phaseId === ph.id && (!t.parentId || !taskIds.has(t.parentId)));
      const ms = data.milestones.filter((m) => m.phaseId === ph.id);
      out.push({ kind: "phase", id: ph.id, phase: ph, count: top.length });
      if (collapsed[ph.id]) continue;
      for (const t of top) {
        out.push({ kind: "task", id: t.id, task: t, depth: 0 });
        for (const s of byParent.get(t.id) ?? []) out.push({ kind: "task", id: s.id, task: s, depth: 1 });
      }
      ms.forEach((m) => out.push({ kind: "milestone", id: m.id, ms: m }));
    }
    const loose = data.milestones.filter((m) => !m.phaseId || !phaseIds.has(m.phaseId));
    if (loose.length) {
      out.push({ kind: "phase", id: "__ms", phase: { id: "__ms", name: "Project milestones", start: null, end: null, progress: -1 }, count: 0 });
      if (!collapsed["__ms"]) loose.forEach((m) => out.push({ kind: "milestone", id: m.id, ms: m }));
    }
    return out;
  }, [data, collapsed]);
  const rowIndex = useMemo(() => new Map(rows.map((r, i) => [r.id, i])), [rows]);

  // Effective task dates including drag preview / pending server response.
  const dates = (t: GanttTask) => {
    if (pending?.id === t.id) return { start: pending.start, end: pending.end };
    if (drag?.id === t.id) {
      const dd = Math.round(drag.delta / px);
      if (drag.mode === "move") return { start: addDays(t.start, dd), end: addDays(t.end, dd) };
      if (drag.mode === "start") return { start: addDays(t.start, Math.min(dd, Math.round((toUTC(t.end) - toUTC(t.start)) / MS_DAY))), end: t.end };
      return { start: t.start, end: addDays(t.end, Math.max(dd, -Math.round((toUTC(t.end) - toUTC(t.start)) / MS_DAY))) };
    }
    return { start: t.start, end: t.end };
  };
  const taskById = useMemo(() => new Map(data.tasks.map((t) => [t.id, t])), [data.tasks]);

  const onPointerDown = (e: React.PointerEvent, t: GanttTask, mode: Drag["mode"]) => {
    if (!editable || t.status === "COMPLETED" || t.status === "CANCELLED" || pending) return;
    e.stopPropagation();
    (e.target as Element).setPointerCapture(e.pointerId);
    setDrag({ id: t.id, mode, x0: e.clientX, delta: 0 });
  };
  const onPointerMove = (e: React.PointerEvent) => {
    if (drag) setDrag({ ...drag, delta: e.clientX - drag.x0 });
  };
  const onPointerUp = async () => {
    if (!drag) return;
    const t = taskById.get(drag.id)!;
    const d = dates(t);
    setDrag(null);
    if (Math.abs(drag.delta) < 3) {
      onSelectTask?.(t.id);
      return;
    }
    if (d.start === t.start && d.end === t.end) return;
    setPending({ id: t.id, ...d });
    try {
      await onReschedule?.(t.id, d.start, d.end);
    } finally {
      setPending(null);
    }
  };

  // Header ticks
  const ticks = useMemo(() => {
    const top: { x: number; w: number; label: string }[] = [];
    const bottom: { x: number; label: string; weekend?: boolean }[] = [];
    const end = addDays(origin, days);
    if (zoom === "month") {
      let y = Number(origin.slice(0, 4));
      while (`${y}-01-01` < end) {
        const s = `${y}-01-01` < origin ? origin : `${y}-01-01`;
        const e = `${y + 1}-01-01` > end ? end : `${y + 1}-01-01`;
        top.push({ x: x(s), w: x(e) - x(s), label: String(y) });
        y++;
      }
      let m = origin.slice(0, 7) + "-01";
      while (m < end) {
        bottom.push({ x: x(m < origin ? origin : m), label: MONTHS[Number(m.slice(5, 7)) - 1] });
        const dt = new Date(toUTC(m));
        dt.setUTCMonth(dt.getUTCMonth() + 1);
        m = fromUTC(dt.getTime());
      }
    } else {
      let m = origin.slice(0, 7) + "-01";
      while (m < end) {
        const dt = new Date(toUTC(m));
        dt.setUTCMonth(dt.getUTCMonth() + 1);
        const next = fromUTC(dt.getTime());
        const s = m < origin ? origin : m;
        const e = next > end ? end : next;
        top.push({ x: x(s), w: x(e) - x(s), label: `${MONTHS[Number(m.slice(5, 7)) - 1]} ${m.slice(0, 4)}` });
        m = next;
      }
      for (let i = 0; i < days; i++) {
        const d = addDays(origin, i);
        const dow = new Date(toUTC(d)).getUTCDay();
        if (zoom === "day") bottom.push({ x: x(d), label: String(Number(d.slice(8))), weekend: dow === 0 || dow === 6 });
        else if (dow === 1) bottom.push({ x: x(d), label: `${Number(d.slice(8))}` });
      }
    }
    return { top, bottom };
  }, [origin, days, zoom, px]); // eslint-disable-line react-hooks/exhaustive-deps

  const height = rows.length * ROW;
  const barColor = (t: GanttTask) => (t.status === "COMPLETED" ? "#16a34a" : t.overdue ? "#dc2626" : t.status === "BLOCKED" ? "#d97706" : t.status === "CANCELLED" ? "#94a3b8" : "#2563eb");
  const msColor = (s: string) => (s === "APPROVED" || s === "COMPLETED" ? "#16a34a" : s === "OVERDUE" || s === "REJECTED" ? "#dc2626" : s === "AWAITING_APPROVAL" ? "#d97706" : "#475569");

  // Dependency arrows
  const arrows = data.deps.flatMap((d) => {
    const a = taskById.get(d.from), b = taskById.get(d.to);
    const ia = rowIndex.get(d.from), ib = rowIndex.get(d.to);
    if (!a || !b || ia === undefined || ib === undefined) return [];
    const da = dates(a), db = dates(b);
    const fromX = d.type === "SS" || d.type === "SF" ? x(da.start) : x(da.end) + px;
    const toX = d.type === "FS" || d.type === "SS" ? x(db.start) : x(db.end) + px;
    const y1 = ia * ROW + ROW / 2 - 2, y2 = ib * ROW + ROW / 2 - 2;
    const toRight = d.type === "FS" || d.type === "SS";
    const elbow = toRight ? Math.min(fromX + 8, toX - 8) : Math.max(fromX + 8, toX + 8);
    const path = toRight && toX - 8 >= fromX + 8
      ? `M${fromX},${y1} H${fromX + 8} V${y2} H${toX - 2}`
      : `M${fromX},${y1} H${fromX + 8} V${y1 + (y2 > y1 ? ROW / 2 : -ROW / 2)} H${toRight ? toX - 12 : elbow} V${y2} H${toRight ? toX - 2 : toX + 2}`;
    return [{ key: `${d.from}-${d.to}`, path, type: d.type }];
  });

  return (
    <div ref={scrollRef} className="flex overflow-auto rounded-xl border bg-white" style={{ maxHeight: "70vh" }}>
      {/* Label column */}
      <div className="sticky left-0 z-20 shrink-0 border-r bg-white" style={{ width: LABEL_W }}>
        <div className="sticky top-0 z-10 flex items-end border-b bg-slate-50 px-3 pb-2 text-xs font-medium uppercase tracking-wide text-muted-foreground" style={{ height: HEADER }}>
          Work breakdown
        </div>
        {rows.map((r) => (
          <div key={r.id} className={cn("flex items-center gap-1.5 border-b border-slate-100 px-2 text-sm", r.kind === "phase" && "bg-slate-50 font-semibold")} style={{ height: ROW }}>
            {r.kind === "phase" && (
              <button className="flex min-w-0 flex-1 items-center gap-1 text-left cursor-pointer" onClick={() => setCollapsed((c) => ({ ...c, [r.id]: !c[r.id] }))} aria-expanded={!collapsed[r.id]}>
                <ChevronRight className={cn("h-4 w-4 shrink-0 transition-transform", !collapsed[r.id] && "rotate-90")} />
                <span className="truncate">{r.phase.name}</span>
                {r.phase.progress >= 0 && <span className="ml-auto shrink-0 text-xs font-normal tabular text-muted-foreground">{Math.round(r.phase.progress)}%</span>}
              </button>
            )}
            {r.kind === "task" && (
              <button className={cn("flex min-w-0 flex-1 items-center gap-1.5 text-left", onSelectTask && "cursor-pointer hover:text-primary")} style={{ paddingLeft: 20 + r.depth * 16 }} onClick={() => onSelectTask?.(r.task.id)}>
                {r.depth > 0 && <span className="text-muted-foreground">↳</span>}
                <span className={cn("truncate", r.task.status === "CANCELLED" && "line-through text-muted-foreground", r.task.overdue && "text-red-700")}>{r.task.title}</span>
                <span className="ml-auto shrink-0 text-xs tabular text-muted-foreground">{r.task.progress}%</span>
              </button>
            )}
            {r.kind === "milestone" && (
              <div className="flex min-w-0 flex-1 items-center gap-1.5" style={{ paddingLeft: 20 }}>
                <Diamond className="h-3 w-3 shrink-0" style={{ color: msColor(r.ms.status), fill: msColor(r.ms.status) }} />
                <span className="truncate">{r.ms.title}</span>
              </div>
            )}
          </div>
        ))}
      </div>
      {/* Timeline */}
      <div className="relative" style={{ width }}>
        <svg width={width} height={HEADER} className="sticky top-0 z-10 block bg-slate-50" style={{ borderBottom: "1px solid #e2e8f0" }} aria-hidden>
          {ticks.top.map((t) => (
            <g key={"t" + t.x}>
              <line x1={t.x} x2={t.x} y1={0} y2={HEADER} stroke="#e2e8f0" />
              <text x={t.x + 6} y={18} fontSize={11} fontWeight={600} fill="#334155">{t.w > 40 ? t.label : ""}</text>
            </g>
          ))}
          <rect x={x(data.today) + px / 2 - 19} y={22} width={38} height={13} rx={3} fill="#dc2626" />
          <text x={x(data.today) + px / 2} y={32} fontSize={9} fontWeight={600} fill="#fff" textAnchor="middle">Today</text>
          {ticks.bottom.map((t) => (
            <text key={"b" + t.x} x={t.x + (zoom === "day" ? px / 2 : 3)} y={40} fontSize={10} textAnchor={zoom === "day" ? "middle" : "start"} fill={t.weekend ? "#94a3b8" : "#64748b"}>{t.label}</text>
          ))}
        </svg>
        <svg ref={svgRef} width={width} height={Math.max(height, 80)} className="block select-none" onPointerMove={onPointerMove} onPointerUp={onPointerUp} role="img" aria-label="Project schedule Gantt chart">
          <defs>
            <marker id="arrow" viewBox="0 0 8 8" refX="7" refY="4" markerWidth="6" markerHeight="6" orient="auto-start-reverse">
              <path d="M0,0 L8,4 L0,8 z" fill="#64748b" />
            </marker>
            <pattern id="hatch" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <line x1="0" y1="0" x2="0" y2="6" stroke="#fecaca" strokeWidth="3" />
            </pattern>
          </defs>
          {/* grid */}
          {zoom === "day" && ticks.bottom.filter((t) => t.weekend).map((t) => <rect key={"w" + t.x} x={t.x} y={0} width={px} height={height} fill="#f8fafc" />)}
          {ticks.bottom.map((t) => <line key={"g" + t.x} x1={t.x} x2={t.x} y1={0} y2={height} stroke="#f1f5f9" />)}
          {rows.map((r, i) => r.kind === "phase" && <rect key={"pr" + r.id} x={0} y={i * ROW} width={width} height={ROW} fill="#f8fafc" opacity={0.7} />)}
          {rows.map((_, i) => <line key={"rl" + i} x1={0} x2={width} y1={(i + 1) * ROW} y2={(i + 1) * ROW} stroke="#f1f5f9" />)}
          {/* planned end */}
          <line x1={x(data.plannedEnd) + px} x2={x(data.plannedEnd) + px} y1={0} y2={height} stroke="#0f172a" strokeDasharray="2 3" opacity={0.5} />
          {/* rows */}
          {rows.map((r, i) => {
            const y = i * ROW;
            if (r.kind === "phase") {
              if (!r.phase.start || !r.phase.end) return null;
              const x1 = x(r.phase.start), x2 = x(r.phase.end) + px;
              return (
                <g key={r.id}>
                  <rect x={x1} y={y + 13} width={x2 - x1} height={8} rx={2} fill="#cbd5e1" />
                  <rect x={x1} y={y + 13} width={((x2 - x1) * Math.max(0, r.phase.progress)) / 100} height={8} rx={2} fill="#334155" />
                  <path d={`M${x1},${y + 13} v12 l5,-4 z M${x2},${y + 13} v12 l-5,-4 z`} fill="#334155" />
                </g>
              );
            }
            if (r.kind === "milestone") {
              const cx = x(r.ms.date) + px / 2, cy = y + ROW / 2 - 2;
              const bl = baselineById.get(r.ms.id);
              return (
                <g key={r.id}>
                  {showBaseline && bl?.start && bl.start !== r.ms.date && <path d={`M${x(bl.start) + px / 2},${cy + 9} l4,4 l-4,4 l-4,-4 z`} fill="none" stroke="#94a3b8" />}
                  <path d={`M${cx},${cy - 7} l7,7 l-7,7 l-7,-7 z`} fill={msColor(r.ms.status)} stroke="#fff" strokeWidth={1.5}>
                    <title>{`${r.ms.title} — ${r.ms.date} (${r.ms.status.replace(/_/g, " ").toLowerCase()})`}</title>
                  </path>
                </g>
              );
            }
            const t = r.task;
            const d = dates(t);
            const x1 = x(d.start), x2 = x(d.end) + px;
            const w = Math.max(x2 - x1, 4);
            const color = barColor(t);
            const bl = baselineById.get(t.id);
            const canDrag = editable && t.status !== "COMPLETED" && t.status !== "CANCELLED";
            const isSub = r.depth > 0;
            const bh = isSub ? 12 : 16;
            const by = y + (isSub ? 9 : 7);
            return (
              <g key={r.id} opacity={pending?.id === t.id ? 0.6 : 1}>
                {showBaseline && bl?.start && bl.end && (
                  <rect x={x(bl.start)} y={y + 27} width={Math.max(x(bl.end) + px - x(bl.start), 3)} height={4} rx={1} fill="#94a3b8" opacity={0.75}>
                    <title>{`Baseline: ${bl.start} – ${bl.end}`}</title>
                  </rect>
                )}
                <rect x={x1} y={by} width={w} height={bh} rx={3} fill={color} opacity={0.22} />
                {t.overdue && <rect x={x1} y={by} width={w} height={bh} rx={3} fill="url(#hatch)" opacity={0.6} />}
                <rect x={x1} y={by} width={(w * t.progress) / 100} height={bh} rx={3} fill={color} />
                <rect
                  x={x1} y={by} width={w} height={bh} rx={3} fill="transparent" stroke={color} strokeWidth={1}
                  className={canDrag ? "cursor-grab active:cursor-grabbing" : onSelectTask ? "cursor-pointer" : ""}
                  onPointerDown={(e) => (canDrag ? onPointerDown(e, t, "move") : undefined)}
                  onClick={() => !canDrag && onSelectTask?.(t.id)}
                >
                  <title>{`${t.title}\n${d.start} → ${d.end} · ${t.progress}%${t.assignee ? " · " + t.assignee : ""}${t.overdue ? " · OVERDUE" : ""}`}</title>
                </rect>
                {canDrag && (
                  <>
                    <rect x={x1 - 3} y={by} width={7} height={bh} fill="transparent" className="cursor-ew-resize" onPointerDown={(e) => onPointerDown(e, t, "start")} />
                    <rect x={x1 + w - 4} y={by} width={7} height={bh} fill="transparent" className="cursor-ew-resize" onPointerDown={(e) => onPointerDown(e, t, "end")} />
                  </>
                )}
                {zoom !== "month" && w > 60 && (
                  <text x={x1 + w + 6} y={by + bh - 4} fontSize={11} fill="#475569" pointerEvents="none">{drag?.id === t.id || pending?.id === t.id ? `${d.start} → ${d.end}` : t.assignee ?? ""}</text>
                )}
              </g>
            );
          })}
          {/* dependencies */}
          {arrows.map((a) => (
            <path key={a.key} d={a.path} fill="none" stroke="#64748b" strokeWidth={1.2} markerEnd="url(#arrow)" opacity={0.8} />
          ))}
          {/* today */}
          <line x1={x(data.today) + px / 2} x2={x(data.today) + px / 2} y1={0} y2={height} stroke="#dc2626" strokeWidth={1.5} />
        </svg>
      </div>
    </div>
  );
}

export function GanttLegend({ showBaseline = true }: { showBaseline?: boolean }) {
  const item = (c: React.ReactNode, l: string) => (
    <span className="flex items-center gap-1.5">{c}{l}</span>
  );
  return (
    <div className="flex flex-wrap items-center gap-x-4 gap-y-1 text-xs text-muted-foreground">
      {item(<span className="h-2.5 w-5 rounded-sm bg-blue-600" />, "In progress")}
      {item(<span className="h-2.5 w-5 rounded-sm bg-green-600" />, "Completed")}
      {item(<span className="h-2.5 w-5 rounded-sm bg-red-600" />, "Overdue")}
      {item(<span className="h-2.5 w-5 rounded-sm bg-amber-600" />, "Blocked")}
      {showBaseline && item(<span className="h-1 w-5 rounded-sm bg-slate-400" />, "Baseline")}
      {item(<span className="h-3 w-0.5 bg-red-600" />, "Today")}
      {item(<span className="h-3 w-0 border-l border-dashed border-slate-700" />, "Planned finish")}
      {item(<Diamond className="h-3 w-3 fill-slate-600 text-slate-600" />, "Milestone")}
    </div>
  );
}

export function ZoomControl({ zoom, onChange }: { zoom: Zoom; onChange: (z: Zoom) => void }) {
  return (
    <div className="inline-flex rounded-md border bg-white p-0.5" role="group" aria-label="Zoom">
      {(["day", "week", "month"] as Zoom[]).map((z) => (
        <button key={z} onClick={() => onChange(z)} aria-pressed={zoom === z} className={cn("rounded px-3 py-1 text-xs font-medium capitalize cursor-pointer", zoom === z ? "bg-primary text-white" : "text-slate-600 hover:bg-muted")}>
          {z}
        </button>
      ))}
    </div>
  );
}
