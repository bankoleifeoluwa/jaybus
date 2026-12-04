import { useMemo, useState } from "react";
import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { addDays, addMonths, endOfMonth, endOfWeek, format, isSameMonth, startOfMonth, startOfWeek } from "date-fns";
import { ChevronLeft, ChevronRight } from "lucide-react";
import { api } from "@/lib/api";
import type { CalendarEvent } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/misc";
import { PageHeader, QueryState } from "@/components/common";
import { cn } from "@/lib/utils";

export default function CalendarPage() {
  const [month, setMonth] = useState(() => startOfMonth(new Date()));
  const [mine, setMine] = useState(false);
  const gridStart = startOfWeek(month, { weekStartsOn: 1 });
  const gridEnd = endOfWeek(endOfMonth(month), { weekStartsOn: 1 });
  const from = format(gridStart, "yyyy-MM-dd");
  const to = format(gridEnd, "yyyy-MM-dd");
  const q = useQuery({ queryKey: ["calendar", from, to, mine], queryFn: () => api.get<CalendarEvent[]>(`/calendar?from=${from}&to=${to}${mine ? "&mine=true" : ""}`) });
  const today = format(new Date(), "yyyy-MM-dd");

  // Tasks appear on their due date (deadline calendar); milestones on their target date.
  const byDay = useMemo(() => {
    const m = new Map<string, CalendarEvent[]>();
    (q.data ?? []).forEach((e) => {
      const d = e.kind === "TASK" ? e.end : e.start;
      m.set(d, [...(m.get(d) ?? []), e]);
    });
    return m;
  }, [q.data]);
  const days: Date[] = [];
  for (let d = gridStart; d <= gridEnd; d = addDays(d, 1)) days.push(d);

  return (
    <div>
      <PageHeader
        title="Calendar"
        description="Task deadlines and milestone dates across your projects."
        actions={
          <>
            <label className="mr-2 flex items-center gap-2 text-sm text-slate-600"><input type="checkbox" checked={mine} onChange={(e) => setMine(e.target.checked)} /> Only my tasks</label>
            <Button variant="outline" size="icon" aria-label="Previous month" onClick={() => setMonth((m) => addMonths(m, -1))}><ChevronLeft /></Button>
            <Button variant="outline" onClick={() => setMonth(startOfMonth(new Date()))}>Today</Button>
            <Button variant="outline" size="icon" aria-label="Next month" onClick={() => setMonth((m) => addMonths(m, 1))}><ChevronRight /></Button>
          </>
        }
      />
      <h2 className="mb-3 text-lg font-semibold">{format(month, "MMMM yyyy")}</h2>
      <QueryState q={q}>
        {() => (
          <Card className="overflow-hidden">
            <div className="grid grid-cols-7 border-b bg-slate-50 text-xs font-medium text-muted-foreground">
              {["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"].map((d) => <div key={d} className="px-2 py-2">{d}</div>)}
            </div>
            <div className="grid grid-cols-7">
              {days.map((d) => {
                const key = format(d, "yyyy-MM-dd");
                const ev = byDay.get(key) ?? [];
                return (
                  <div key={key} className={cn("min-h-28 border-b border-r p-1.5", !isSameMonth(d, month) && "bg-slate-50/60 text-muted-foreground")}>
                    <div className={cn("mb-1 inline-grid h-6 w-6 place-items-center rounded-full text-xs", key === today && "bg-primary font-semibold text-white")}>{format(d, "d")}</div>
                    <ul className="space-y-1">
                      {ev.slice(0, 4).map((e) => (
                        <li key={e.kind + e.id}>
                          <Link
                            to={`/projects/${e.project_id}${e.kind === "MILESTONE" ? "/milestones" : "/tasks"}`}
                            title={`${e.title} — ${e.project_name}`}
                            className={cn(
                              "block truncate rounded px-1.5 py-0.5 text-[11px] font-medium",
                              e.kind === "MILESTONE" ? "bg-violet-100 text-violet-800" : e.overdue ? "bg-red-100 text-red-800" : e.status === "COMPLETED" ? "bg-emerald-100 text-emerald-800 line-through" : e.mine ? "bg-blue-100 text-blue-800" : "bg-slate-100 text-slate-700",
                            )}
                          >
                            {e.kind === "MILESTONE" ? "◆ " : ""}{e.title}
                          </Link>
                        </li>
                      ))}
                      {ev.length > 4 && <li className="px-1 text-[11px] text-muted-foreground">+{ev.length - 4} more</li>}
                    </ul>
                  </div>
                );
              })}
            </div>
          </Card>
        )}
      </QueryState>
      <div className="mt-3 flex flex-wrap gap-4 text-xs text-muted-foreground">
        <span className="flex items-center gap-1.5"><span className="h-3 w-3 rounded bg-blue-100" /> My task</span>
        <span className="flex items-center gap-1.5"><span className="h-3 w-3 rounded bg-slate-100" /> Team task</span>
        <span className="flex items-center gap-1.5"><span className="h-3 w-3 rounded bg-red-100" /> Overdue</span>
        <span className="flex items-center gap-1.5"><span className="h-3 w-3 rounded bg-violet-100" /> Milestone</span>
      </div>
    </div>
  );
}
