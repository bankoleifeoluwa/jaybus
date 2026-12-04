import { useState } from "react";
import { Link, NavLink, Outlet, useNavigate } from "react-router-dom";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { Bell, Building2, CalendarDays, ChevronDown, ClipboardList, FileText, FolderKanban, LayoutDashboard, LogOut, Menu, ScrollText, Settings, Users, X } from "lucide-react";
import { useAuth } from "@/features/auth/auth";
import { Avatar, Badge } from "@/components/ui/misc";
import { Button } from "@/components/ui/button";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuLabel, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dialog";
import { api, request } from "@/lib/api";
import { fmtRelative, ROLE_LABEL } from "@/lib/format";
import type { Notification, Role, Settings as S } from "@/lib/types";
import { cn } from "@/lib/utils";

const NAV: { to: string; label: string; icon: React.ElementType; roles?: Role[] }[] = [
  { to: "/", label: "Dashboard", icon: LayoutDashboard },
  { to: "/projects", label: "Projects", icon: FolderKanban },
  { to: "/tasks", label: "My tasks", icon: ClipboardList },
  { to: "/calendar", label: "Calendar", icon: CalendarDays },
  { to: "/clients", label: "Clients", icon: Building2, roles: ["SUPER_ADMIN", "PROJECT_MANAGER"] },
  { to: "/team", label: "Team", icon: Users, roles: ["SUPER_ADMIN", "PROJECT_MANAGER"] },
  { to: "/reports", label: "Reports", icon: FileText },
  { to: "/notifications", label: "Notifications", icon: Bell },
  { to: "/audit", label: "Audit log", icon: ScrollText, roles: ["SUPER_ADMIN"] },
  { to: "/settings", label: "Settings", icon: Settings },
];

function NotificationBell() {
  const qc = useQueryClient();
  const navigate = useNavigate();
  const q = useQuery({
    queryKey: ["notifications", "bell"],
    queryFn: async () => {
      const r = await request<Notification[]>("/notifications?page_size=8");
      return { items: r.data ?? [], unread: r.meta?.unread ?? 0 };
    },
    refetchInterval: 60_000,
  });
  const readAll = useMutation({ mutationFn: () => api.post("/notifications/read-all"), onSuccess: () => qc.invalidateQueries({ queryKey: ["notifications"] }) });
  const unread = q.data?.unread ?? 0;
  return (
    <DropdownMenu>
      <DropdownMenuTrigger asChild>
        <Button variant="ghost" size="icon" aria-label={`Notifications (${unread} unread)`} className="relative">
          <Bell />
          {unread > 0 && <span className="absolute right-1.5 top-1.5 grid h-4 min-w-4 place-items-center rounded-full bg-red-600 px-1 text-[10px] font-semibold text-white">{unread > 9 ? "9+" : unread}</span>}
        </Button>
      </DropdownMenuTrigger>
      <DropdownMenuContent className="w-80">
        <div className="flex items-center justify-between px-2 py-1.5">
          <span className="text-sm font-semibold">Notifications</span>
          {unread > 0 && (
            <button className="text-xs text-primary hover:underline cursor-pointer" onClick={() => readAll.mutate()}>
              Mark all read
            </button>
          )}
        </div>
        <DropdownMenuSeparator />
        {(q.data?.items ?? []).length === 0 && <div className="px-2 py-6 text-center text-sm text-muted-foreground">You're all caught up.</div>}
        {(q.data?.items ?? []).map((n) => (
          <DropdownMenuItem
            key={n.id}
            className="items-start"
            onSelect={() => {
              api.post(`/notifications/${n.id}/read`).then(() => qc.invalidateQueries({ queryKey: ["notifications"] }));
              if (n.project_id) navigate(`/projects/${n.project_id}`);
            }}
          >
            <span className={cn("mt-1.5 h-2 w-2 shrink-0 rounded-full", n.read_at ? "bg-transparent" : "bg-primary")} />
            <span className="min-w-0">
              <span className="block truncate text-sm font-medium">{n.title}</span>
              <span className="block text-xs text-muted-foreground">{fmtRelative(n.created_at)}</span>
            </span>
          </DropdownMenuItem>
        ))}
        <DropdownMenuSeparator />
        <DropdownMenuItem onSelect={() => navigate("/notifications")} className="justify-center text-primary">
          View all
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function AppShell() {
  const { user, logout, can } = useAuth();
  const [open, setOpen] = useState(false);
  const navigate = useNavigate();
  const brand = useQuery({ queryKey: ["public-settings"], queryFn: () => api.get<Pick<S, "company_name" | "company_tagline">>("/settings/public"), staleTime: 10 * 60_000 });
  if (!user) return null;
  const items = NAV.filter((n) => !n.roles || can(...n.roles));

  const sidebar = (
    <nav className="flex h-full flex-col bg-sidebar text-sidebar-foreground" aria-label="Main">
      <Link to="/" className="flex h-14 items-center gap-2.5 px-5 text-white">
        <div className="grid h-7 w-7 place-items-center rounded-md bg-primary text-sm font-bold">{brand.data?.company_name?.[0] ?? "P"}</div>
        <div className="min-w-0 leading-tight">
          <div className="truncate text-sm font-semibold">{brand.data?.company_name ?? "Project Delivery"}</div>
          <div className="truncate text-[11px] text-slate-400">Project delivery</div>
        </div>
      </Link>
      <div className="flex-1 space-y-0.5 overflow-y-auto px-3 py-3">
        {items.map((n) => (
          <NavLink
            key={n.to}
            to={n.to}
            end={n.to === "/"}
            onClick={() => setOpen(false)}
            className={({ isActive }) => cn("flex items-center gap-3 rounded-md px-3 py-2 text-sm font-medium transition-colors", isActive ? "bg-white/10 text-white" : "text-slate-400 hover:bg-white/5 hover:text-slate-100")}
          >
            <n.icon className="h-4 w-4" />
            {n.label}
          </NavLink>
        ))}
      </div>
      <div className="border-t border-white/10 p-3 text-[11px] text-slate-500">Signed in as {ROLE_LABEL[user.role]}</div>
    </nav>
  );

  return (
    <div className="flex h-full">
      <aside className="hidden w-60 shrink-0 lg:block">{sidebar}</aside>
      {open && (
        <div className="fixed inset-0 z-40 lg:hidden">
          <div className="absolute inset-0 bg-slate-900/50" onClick={() => setOpen(false)} />
          <aside className="absolute inset-y-0 left-0 w-64">{sidebar}</aside>
          <button className="absolute left-66 top-3 rounded-md bg-white p-1.5" onClick={() => setOpen(false)} aria-label="Close menu">
            <X className="h-4 w-4" />
          </button>
        </div>
      )}
      <div className="flex min-w-0 flex-1 flex-col">
        <header className="flex h-14 shrink-0 items-center gap-3 border-b bg-white px-4 lg:px-8">
          <Button variant="ghost" size="icon" className="lg:hidden" onClick={() => setOpen(true)} aria-label="Open menu">
            <Menu />
          </Button>
          <div className="flex-1" />
          <NotificationBell />
          <DropdownMenu>
            <DropdownMenuTrigger asChild>
              <button className="flex items-center gap-2 rounded-md px-1.5 py-1 hover:bg-muted cursor-pointer">
                <Avatar name={user.full_name} className="h-7 w-7" />
                <span className="hidden text-sm font-medium sm:inline">{user.full_name}</span>
                <ChevronDown className="h-3.5 w-3.5 text-muted-foreground" />
              </button>
            </DropdownMenuTrigger>
            <DropdownMenuContent>
              <DropdownMenuLabel>
                <div className="text-sm font-medium text-foreground">{user.full_name}</div>
                <div className="font-normal">{user.email}</div>
                <Badge tone="blue" className="mt-1">{ROLE_LABEL[user.role]}</Badge>
              </DropdownMenuLabel>
              <DropdownMenuSeparator />
              <DropdownMenuItem onSelect={() => navigate("/settings")}>
                <Settings /> Settings
              </DropdownMenuItem>
              <DropdownMenuItem onSelect={() => logout().then(() => navigate("/login"))}>
                <LogOut /> Sign out
              </DropdownMenuItem>
            </DropdownMenuContent>
          </DropdownMenu>
        </header>
        <main className="flex-1 overflow-y-auto">
          <div className="mx-auto max-w-[1400px] px-4 py-6 lg:px-8">
            <Outlet />
          </div>
        </main>
      </div>
    </div>
  );
}
