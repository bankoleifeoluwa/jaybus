import * as React from "react";
import { AlertTriangle, Inbox, RefreshCw } from "lucide-react";
import { Badge, Card, Skeleton, type Tone } from "@/components/ui/misc";
import { Button } from "@/components/ui/button";
import { errorMessage } from "@/lib/api";
import { humanize } from "@/lib/format";
import { cn } from "@/lib/utils";

export function PageHeader({ title, description, actions, eyebrow }: { title: React.ReactNode; description?: React.ReactNode; actions?: React.ReactNode; eyebrow?: React.ReactNode }) {
  return (
    <div className="mb-6 flex flex-col gap-3 sm:flex-row sm:items-end sm:justify-between">
      <div className="min-w-0">
        {eyebrow && <div className="mb-1 text-xs font-medium text-muted-foreground">{eyebrow}</div>}
        <h1 className="text-xl font-semibold tracking-tight text-slate-900 truncate">{title}</h1>
        {description && <p className="mt-1 text-sm text-muted-foreground">{description}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}

export function EmptyState({ icon: Icon = Inbox, title, description, action, className }: { icon?: React.ElementType; title: string; description?: string; action?: React.ReactNode; className?: string }) {
  return (
    <div className={cn("flex flex-col items-center justify-center rounded-xl border border-dashed bg-white/60 px-6 py-12 text-center", className)}>
      <div className="mb-3 rounded-full bg-slate-100 p-3 text-slate-500">
        <Icon className="h-5 w-5" />
      </div>
      <h3 className="text-sm font-semibold text-slate-900">{title}</h3>
      {description && <p className="mt-1 max-w-sm text-sm text-muted-foreground">{description}</p>}
      {action && <div className="mt-4">{action}</div>}
    </div>
  );
}

export function ErrorState({ error, onRetry }: { error: unknown; onRetry?: () => void }) {
  return (
    <div className="flex flex-col items-center justify-center rounded-xl border border-red-200 bg-red-50/60 px-6 py-10 text-center" role="alert">
      <AlertTriangle className="mb-2 h-6 w-6 text-red-600" />
      <p className="text-sm font-medium text-red-800">Could not load this information</p>
      <p className="mt-1 text-sm text-red-700">{errorMessage(error)}</p>
      {onRetry && (
        <Button variant="outline" size="sm" className="mt-4" onClick={onRetry}>
          <RefreshCw /> Try again
        </Button>
      )}
    </div>
  );
}

export function LoadingBlock({ rows = 4 }: { rows?: number }) {
  return (
    <div className="space-y-3" aria-busy="true" aria-label="Loading">
      {Array.from({ length: rows }).map((_, i) => (
        <Skeleton key={i} className="h-10 w-full" />
      ))}
    </div>
  );
}

/** Render loading / error / content for a TanStack query result. */
export function QueryState<T>({ q, children, rows }: { q: { isLoading: boolean; isError: boolean; error: unknown; data: T | undefined; refetch: () => unknown }; children: (data: T) => React.ReactNode; rows?: number }) {
  if (q.isLoading) return <LoadingBlock rows={rows} />;
  if (q.isError) return <ErrorState error={q.error} onRetry={() => q.refetch()} />;
  if (q.data === undefined) return null;
  return <>{children(q.data)}</>;
}

const statusTone: Record<string, Tone> = {
  DRAFT: "outline", PLANNED: "neutral", ACTIVE: "blue", ON_HOLD: "amber", DELAYED: "red", COMPLETED: "green", CANCELLED: "neutral", ARCHIVED: "neutral",
  BACKLOG: "outline", TODO: "neutral", IN_PROGRESS: "blue", BLOCKED: "red", IN_REVIEW: "violet",
  PENDING: "neutral", OVERDUE: "red", AWAITING_APPROVAL: "amber", APPROVED: "green", REJECTED: "red",
  NOT_STARTED: "neutral", PUBLISHED: "green",
  LOW: "outline", NORMAL: "neutral", HIGH: "amber", CRITICAL: "red", URGENT: "red",
};

export function StatusBadge({ status, className }: { status: string; className?: string }) {
  return (
    <Badge tone={statusTone[status] ?? "neutral"} className={className}>
      {humanize(status)}
    </Badge>
  );
}

export function ProgressBar({ value, planned, className, tone = "primary", size = "md", label }: { value: number; planned?: number; className?: string; tone?: "primary" | "green" | "amber" | "red"; size?: "sm" | "md"; label?: string }) {
  const color = { primary: "bg-primary", green: "bg-emerald-600", amber: "bg-amber-500", red: "bg-red-600" }[tone];
  const v = Math.max(0, Math.min(100, value));
  return (
    <div className={cn("relative w-full rounded-full bg-slate-200", size === "sm" ? "h-1.5" : "h-2.5", className)} role="progressbar" aria-valuenow={Math.round(v)} aria-valuemin={0} aria-valuemax={100} aria-label={label ?? "Progress"}>
      <div className={cn("h-full rounded-full transition-all", color)} style={{ width: `${v}%` }} />
      {planned !== undefined && (
        <div className="absolute -top-1 h-[calc(100%+8px)] w-0.5 bg-slate-700" style={{ left: `calc(${Math.max(0, Math.min(100, planned))}% - 1px)` }} title={`Planned ${planned.toFixed(0)}%`} />
      )}
    </div>
  );
}

export function StatCard({ label, value, hint, icon: Icon, tone }: { label: string; value: React.ReactNode; hint?: React.ReactNode; icon?: React.ElementType; tone?: "red" | "amber" | "green" | "blue" }) {
  const toneCls = { red: "text-red-600 bg-red-50", amber: "text-amber-700 bg-amber-50", green: "text-emerald-700 bg-emerald-50", blue: "text-blue-700 bg-blue-50" }[tone ?? "blue"];
  return (
    <Card className="p-4">
      <div className="flex items-start justify-between">
        <div className="text-xs font-medium text-muted-foreground">{label}</div>
        {Icon && (
          <div className={cn("rounded-md p-1.5", toneCls)}>
            <Icon className="h-4 w-4" />
          </div>
        )}
      </div>
      <div className="mt-2 text-2xl font-semibold tracking-tight tabular">{value}</div>
      {hint && <div className="mt-1 text-xs text-muted-foreground">{hint}</div>}
    </Card>
  );
}

export function DefinitionList({ items, className }: { items: [string, React.ReactNode][]; className?: string }) {
  return (
    <dl className={cn("grid grid-cols-1 gap-x-6 gap-y-3 sm:grid-cols-2", className)}>
      {items.map(([k, v]) => (
        <div key={k}>
          <dt className="text-xs text-muted-foreground">{k}</dt>
          <dd className="mt-0.5 text-sm font-medium text-slate-800">{v || "—"}</dd>
        </div>
      ))}
    </dl>
  );
}
