import { lazy, Suspense } from "react";
import { BrowserRouter, Navigate, Outlet, Route, Routes, useLocation } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Toaster } from "sonner";
import { AuthProvider, useAuth } from "@/features/auth/auth";
import { LoginPage } from "@/features/auth/LoginPage";
import { AppShell } from "@/components/layout/AppShell";
import { TooltipProvider } from "@/components/ui/misc";
import { LoadingBlock } from "@/components/common";
import { ApiError } from "@/lib/api";

const DashboardPage = lazy(() => import("@/features/dashboard/DashboardPage"));
const ProjectsPage = lazy(() => import("@/features/projects/ProjectsPage"));
const ProjectWorkspace = lazy(() => import("@/features/projects/ProjectWorkspace"));
const MyTasksPage = lazy(() => import("@/features/tasks/MyTasksPage"));
const CalendarPage = lazy(() => import("@/features/calendar/CalendarPage"));
const ClientsPage = lazy(() => import("@/features/clients/ClientsPage"));
const ClientDetailPage = lazy(() => import("@/features/clients/ClientDetailPage"));
const TeamPage = lazy(() => import("@/features/team/TeamPage"));
const ReportsPage = lazy(() => import("@/features/reports/ReportsPage"));
const NotificationsPage = lazy(() => import("@/features/notifications/NotificationsPage"));
const SettingsPage = lazy(() => import("@/features/settings/SettingsPage"));
const AuditPage = lazy(() => import("@/features/audit/AuditPage"));
const SharePage = lazy(() => import("@/features/portal/SharePage"));
const PortalApp = lazy(() => import("@/features/portal/PortalApp"));

const queryClient = new QueryClient({
  defaultOptions: {
    queries: {
      staleTime: 15_000,
      refetchOnWindowFocus: true,
      retry: (count, err) => !(err instanceof ApiError && err.status >= 400 && err.status < 500) && count < 2,
    },
  },
});

function RequireAuth() {
  const { user, loading } = useAuth();
  const location = useLocation();
  if (loading)
    return (
      <div className="p-10">
        <LoadingBlock />
      </div>
    );
  if (!user) return <Navigate to="/login" state={{ from: location.pathname + location.search }} replace />;
  return <Outlet />;
}

function Fallback() {
  return (
    <div className="p-6">
      <LoadingBlock />
    </div>
  );
}

function NotFound() {
  return (
    <div className="py-20 text-center">
      <h1 className="text-xl font-semibold">Page not found</h1>
      <p className="mt-1 text-sm text-muted-foreground">The page you requested does not exist or you do not have access.</p>
    </div>
  );
}

export default function App() {
  return (
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        <BrowserRouter>
          <Suspense fallback={<Fallback />}>
            <Routes>
              {/* External client portal: separate layout, separate authorization (share-link session). */}
              <Route path="/share" element={<SharePage />} />
              <Route path="/portal/*" element={<PortalApp />} />
              <Route
                path="/*"
                element={
                  <AuthProvider>
                    <Routes>
                      <Route path="/login" element={<LoginPage />} />
                      <Route element={<RequireAuth />}>
                        <Route element={<AppShell />}>
                          <Route index element={<DashboardPage />} />
                          <Route path="projects" element={<ProjectsPage />} />
                          <Route path="projects/:id/*" element={<ProjectWorkspace />} />
                          <Route path="tasks" element={<MyTasksPage />} />
                          <Route path="calendar" element={<CalendarPage />} />
                          <Route path="clients" element={<ClientsPage />} />
                          <Route path="clients/:id" element={<ClientDetailPage />} />
                          <Route path="team" element={<TeamPage />} />
                          <Route path="reports" element={<ReportsPage />} />
                          <Route path="notifications" element={<NotificationsPage />} />
                          <Route path="settings" element={<SettingsPage />} />
                          <Route path="audit" element={<AuditPage />} />
                          <Route path="*" element={<NotFound />} />
                        </Route>
                      </Route>
                    </Routes>
                  </AuthProvider>
                }
              />
            </Routes>
          </Suspense>
        </BrowserRouter>
        <Toaster position="top-right" richColors closeButton />
      </TooltipProvider>
    </QueryClientProvider>
  );
}
