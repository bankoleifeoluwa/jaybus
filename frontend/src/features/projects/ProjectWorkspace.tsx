import { lazy, Suspense, useState } from "react";
import { Link, NavLink, Navigate, Route, Routes, useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Archive, ArchiveRestore, ChevronLeft, MoreHorizontal, Pencil } from "lucide-react";
import { api } from "@/lib/api";
import type { Permissions, Project } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuTrigger } from "@/components/ui/dialog";
import { ErrorState, LoadingBlock, StatusBadge } from "@/components/common";
import { useAction } from "@/lib/hooks";
import { fmtDate } from "@/lib/format";
import { cn } from "@/lib/utils";
import { ProjectFormDialog } from "./ProjectFormDialog";

const OverviewTab = lazy(() => import("./tabs/OverviewTab"));
const TasksTab = lazy(() => import("./tabs/TasksTab"));
const PhasesTab = lazy(() => import("./tabs/PhasesTab"));
const GanttTab = lazy(() => import("./tabs/GanttTab"));
const MilestonesTab = lazy(() => import("./tabs/MilestonesTab"));
const DocumentsTab = lazy(() => import("./tabs/DocumentsTab"));
const UpdatesTab = lazy(() => import("./tabs/UpdatesTab"));
const ReportsTab = lazy(() => import("./tabs/ReportsTab"));
const BudgetTab = lazy(() => import("./tabs/BudgetTab"));
const ActivityTab = lazy(() => import("./tabs/ActivityTab"));
const SharingTab = lazy(() => import("./tabs/SharingTab"));

export interface TabProps {
  project: Project;
  perms: Permissions;
}

export default function ProjectWorkspace() {
  const { id = "" } = useParams();
  const [edit, setEdit] = useState(false);
  const [confirmArchive, setConfirmArchive] = useState(false);
  const q = useQuery({ queryKey: ["project", id], queryFn: () => api.get<{ project: Project; permissions: Permissions }>(`/projects/${id}`) });
  const archive = useAction((archived: boolean) => api.post<Project>(`/projects/${id}/${archived ? "archive" : "unarchive"}`), {
    success: "Project updated",
    invalidate: [["project", id], ["projects"]],
    onSuccess: () => setConfirmArchive(false),
  });

  if (q.isLoading) return <LoadingBlock rows={6} />;
  if (q.isError || !q.data) return <ErrorState error={q.error} onRetry={() => q.refetch()} />;
  const { project: p, permissions: perms } = q.data;
  const archived = !!p.archived_at;

  const tabs: { to: string; label: string; show: boolean }[] = [
    { to: "", label: "Overview", show: true },
    { to: "tasks", label: "Tasks", show: true },
    { to: "phases", label: "Phases", show: true },
    { to: "gantt", label: "Gantt chart", show: true },
    { to: "milestones", label: "Milestones", show: true },
    { to: "documents", label: "Documents", show: true },
    { to: "updates", label: "Updates", show: true },
    { to: "reports", label: "Reports", show: true },
    { to: "budget", label: "Budget", show: perms.finance },
    { to: "activity", label: "Activity", show: true },
    { to: "sharing", label: "Client sharing", show: perms.archive },
  ];
  const props: TabProps = { project: p, perms };

  return (
    <div>
      <Link to="/projects" className="mb-3 inline-flex items-center gap-1 text-xs font-medium text-muted-foreground hover:text-foreground">
        <ChevronLeft className="h-3.5 w-3.5" /> Projects
      </Link>
      <div className="mb-4 flex flex-col gap-3 sm:flex-row sm:items-start sm:justify-between">
        <div className="min-w-0">
          <div className="flex flex-wrap items-center gap-2">
            <h1 className="text-xl font-semibold tracking-tight">{p.name}</h1>
            <StatusBadge status={p.status} />
            {p.priority !== "NORMAL" && <StatusBadge status={p.priority} />}
          </div>
          <p className="mt-1 text-sm text-muted-foreground">
            {p.reference} · {p.client_name} · {p.manager_name ?? "No manager"} · {fmtDate(p.start_date)} – {fmtDate(p.planned_end_date)}
          </p>
        </div>
        {perms.archive && (
          <div className="flex gap-2">
            {perms.manage && (
              <Button variant="outline" onClick={() => setEdit(true)}>
                <Pencil /> Edit
              </Button>
            )}
            <DropdownMenu>
              <DropdownMenuTrigger asChild>
                <Button variant="outline" size="icon" aria-label="More actions">
                  <MoreHorizontal />
                </Button>
              </DropdownMenuTrigger>
              <DropdownMenuContent>
                {archived ? (
                  <DropdownMenuItem onSelect={() => archive.mutate(false)}>
                    <ArchiveRestore /> Restore project
                  </DropdownMenuItem>
                ) : (
                  <DropdownMenuItem destructive onSelect={() => setConfirmArchive(true)}>
                    <Archive /> Archive project
                  </DropdownMenuItem>
                )}
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        )}
      </div>
      {archived && (
        <div className="mb-4 rounded-lg border border-amber-200 bg-amber-50 px-4 py-2.5 text-sm text-amber-900">
          This project is archived and read-only. All history is preserved. Restore it to make changes.
        </div>
      )}
      <nav className="mb-6 -mx-1 flex gap-1 overflow-x-auto border-b px-1" aria-label="Project sections">
        {tabs.filter((t) => t.show).map((t) => (
          <NavLink
            key={t.to}
            to={t.to === "" ? `/projects/${id}` : `/projects/${id}/${t.to}`}
            end
            className={({ isActive }) => cn("-mb-px whitespace-nowrap border-b-2 px-3 py-2 text-sm font-medium transition-colors", isActive ? "border-primary text-primary" : "border-transparent text-muted-foreground hover:text-foreground")}
          >
            {t.label}
          </NavLink>
        ))}
      </nav>
      <Suspense fallback={<LoadingBlock />}>
        <Routes>
          <Route index element={<OverviewTab {...props} />} />
          <Route path="tasks" element={<TasksTab {...props} />} />
          <Route path="phases" element={<PhasesTab {...props} />} />
          <Route path="gantt" element={<GanttTab {...props} />} />
          <Route path="milestones" element={<MilestonesTab {...props} />} />
          <Route path="documents" element={<DocumentsTab {...props} />} />
          <Route path="updates" element={<UpdatesTab {...props} />} />
          <Route path="reports" element={<ReportsTab {...props} />} />
          <Route path="budget" element={perms.finance ? <BudgetTab {...props} /> : <Navigate to=".." />} />
          <Route path="activity" element={<ActivityTab {...props} />} />
          <Route path="sharing" element={perms.archive ? <SharingTab {...props} /> : <Navigate to=".." />} />
          <Route path="*" element={<Navigate to={`/projects/${id}`} replace />} />
        </Routes>
      </Suspense>
      <ProjectFormDialog open={edit} onOpenChange={setEdit} project={p} canFinance={perms.finance} />
      <ConfirmDialog
        open={confirmArchive}
        onOpenChange={setConfirmArchive}
        title="Archive this project?"
        description="The project becomes read-only and is hidden from active lists. Nothing is deleted; you can restore it at any time. Client links keep working until you revoke them."
        confirmLabel="Archive project"
        destructive
        loading={archive.isPending}
        onConfirm={() => archive.mutate(true)}
      />
    </div>
  );
}
