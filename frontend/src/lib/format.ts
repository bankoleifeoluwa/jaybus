import { format, formatDistanceToNowStrict, parseISO } from "date-fns";

export function fmtDate(d: string | null | undefined, pattern = "d MMM yyyy"): string {
  if (!d) return "—";
  try {
    return format(d.length === 10 ? parseISO(d + "T00:00:00") : parseISO(d), pattern);
  } catch {
    return d;
  }
}

export function fmtDateTime(d: string | null | undefined): string {
  return fmtDate(d, "d MMM yyyy, HH:mm");
}

export function fmtRelative(d: string | null | undefined): string {
  if (!d) return "—";
  return formatDistanceToNowStrict(parseISO(d), { addSuffix: true });
}

export function fmtPct(v: number | null | undefined, digits = 1): string {
  if (v === null || v === undefined || Number.isNaN(v)) return "—";
  const fixed = v.toFixed(digits);
  return (fixed.endsWith(".0") ? fixed.slice(0, -2) : fixed) + "%";
}

export function fmtPts(v: number): string {
  const s = Math.abs(v).toFixed(1).replace(/\.0$/, "");
  return (v > 0 ? "+" : v < 0 ? "−" : "±") + s + " pts";
}

export function fmtMoney(amount: number | null | undefined, currency = "USD", compact = false): string {
  if (amount === null || amount === undefined) return "—";
  try {
    return new Intl.NumberFormat(undefined, { style: "currency", currency, notation: compact ? "compact" : "standard", maximumFractionDigits: compact ? 1 : 2 }).format(amount);
  } catch {
    return `${currency} ${amount.toLocaleString()}`;
  }
}

export function fmtBytes(n: number): string {
  if (n < 1024) return `${n} B`;
  if (n < 1024 * 1024) return `${(n / 1024).toFixed(0)} KB`;
  return `${(n / 1024 / 1024).toFixed(1)} MB`;
}

export function humanize(s: string | null | undefined): string {
  if (!s) return "—";
  const t = s.replace(/[_.]/g, " ").toLowerCase();
  return t.charAt(0).toUpperCase() + t.slice(1);
}

export function todayISO(): string {
  return format(new Date(), "yyyy-MM-dd");
}

export const ROLE_LABEL: Record<string, string> = {
  SUPER_ADMIN: "Administrator",
  PROJECT_MANAGER: "Project manager",
  STAFF: "Staff",
};

/** Human description of an audit action. */
export function describeAction(action: string): string {
  const map: Record<string, string> = {
    "project.created": "created the project",
    "project.updated": "updated project details",
    "project.budget_changed": "changed the budget",
    "project.deadline_changed": "changed the project dates",
    "project.archived": "archived the project",
    "project.unarchived": "restored the project",
    "project.auto_delayed": "flagged the project as delayed",
    "project.member_added": "added a team member",
    "project.member_removed": "removed a team member",
    "phase.created": "added a phase",
    "phase.updated": "updated a phase",
    "phase.weight_changed": "changed a phase weight",
    "phase.deleted": "removed a phase",
    "task.created": "created a task",
    "task.updated": "updated a task",
    "task.assigned": "reassigned a task",
    "task.completed": "completed a task",
    "task.cancelled": "cancelled a task",
    "task.progress_updated": "updated task progress",
    "task.schedule_changed": "rescheduled a task",
    "task.commented": "commented on a task",
    "dependency.created": "linked tasks",
    "dependency.deleted": "removed a task link",
    "milestone.created": "added a milestone",
    "milestone.updated": "updated a milestone",
    "milestone.completed": "completed a milestone",
    "milestone.deadline_changed": "moved a milestone date",
    "milestone.overdue": "marked a milestone overdue",
    "milestone.client_approved": "approved a milestone",
    "milestone.client_rejected": "rejected a milestone",
    "baseline.created": "approved the baseline",
    "baseline.rebaselined": "re-baselined the project",
    "progress.adjusted": "adjusted published progress",
    "progress.adjustment_reversed": "reversed a progress adjustment",
    "share_link.created": "created a client link",
    "share_link.updated": "changed client link settings",
    "share_link.revoked": "revoked a client link",
    "share_link.regenerated": "regenerated a client link",
    "document.uploaded": "uploaded a document",
    "document.published": "published a document to the client",
    "document.unpublished": "withdrew a document from the client",
    "document.updated": "edited a document",
    "document.deleted": "removed a document",
    "update.created": "drafted a project update",
    "update.edited": "edited a project update",
    "update.published": "published a project update",
    "report.generated": "generated a report",
    "report.published": "published a report",
    "report.unpublished": "withdrew a report",
    "expense.recorded": "recorded an expense",
    "expense.voided": "voided an expense",
    "auth.login": "signed in",
    "user.created": "created a user",
    "user.updated": "updated a user",
    "client.created": "created a client",
    "client.updated": "updated a client",
    "settings.updated": "changed system settings",
  };
  return map[action] ?? humanize(action);
}
