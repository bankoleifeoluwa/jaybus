import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { Gantt, type GanttData } from "@/components/gantt/Gantt";
import { AuthProvider, useAuth } from "@/features/auth/auth";

function Guarded() {
  const { user } = useAuth();
  return user ? <div>Dashboard home</div> : <div>Not signed in</div>;
}
import { LoginPage } from "@/features/auth/LoginPage";
import SharePage from "@/features/portal/SharePage";

function json(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }));
}

function wrap(ui: React.ReactNode, path = "/") {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>{ui}</MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => vi.restoreAllMocks());

describe("Gantt chart", () => {
  const data: GanttData = {
    start: "2026-03-01", end: "2026-03-31", today: "2026-03-10", plannedEnd: "2026-03-31",
    phases: [{ id: "p1", name: "Installation", start: "2026-03-01", end: "2026-03-20", progress: 40 }],
    tasks: [
      { id: "a", phaseId: "p1", parentId: null, title: "Pull cables", start: "2026-03-01", end: "2026-03-05", progress: 100, status: "COMPLETED", overdue: false },
      { id: "b", phaseId: "p1", parentId: null, title: "Terminate panels", start: "2026-03-06", end: "2026-03-09", progress: 20, status: "IN_PROGRESS", overdue: true },
      { id: "c", phaseId: "p1", parentId: "b", title: "Label circuits", start: "2026-03-07", end: "2026-03-08", progress: 0, status: "TODO", overdue: false },
    ],
    milestones: [{ id: "m", phaseId: "p1", title: "Energised", date: "2026-03-20", status: "PENDING" }],
    deps: [{ from: "a", to: "b", type: "FS" }],
    baseline: [{ id: "b", start: "2026-03-04", end: "2026-03-07" }],
  };

  it("renders phases, tasks, subtasks, milestones, dependencies and baseline", () => {
    const { container } = render(<Gantt data={data} zoom="day" />);
    expect(screen.getByText("Installation")).toBeInTheDocument();
    expect(screen.getByText("Pull cables")).toBeInTheDocument();
    expect(screen.getByText("Label circuits")).toBeInTheDocument();
    expect(screen.getByText("Energised")).toBeInTheDocument();
    expect(screen.getByText("Today")).toBeInTheDocument();
    expect(container.querySelectorAll('path[marker-end="url(#arrow)"]').length).toBe(1);
    expect(Array.from(container.querySelectorAll("title")).some((t) => t.textContent?.startsWith("Baseline: 2026-03-04"))).toBe(true);
    expect(Array.from(container.querySelectorAll("title")).some((t) => t.textContent?.includes("OVERDUE"))).toBe(true);
  });

  it("collapses a phase", async () => {
    render(<Gantt data={data} zoom="week" />);
    await userEvent.click(screen.getByRole("button", { name: /Installation/ }));
    expect(screen.queryByText("Pull cables")).not.toBeInTheDocument();
  });
});

describe("Login workflow", () => {
  it("shows validation errors and signs in with valid credentials", async () => {
    const calls: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
      const url = String(input);
      calls.push(`${init?.method ?? "GET"} ${url}`);
      if (url.endsWith("/users/me")) return json({ error: { code: "UNAUTHORIZED", message: "Authentication required" } }, 401);
      if (url.endsWith("/settings/public")) return json({ data: { company_name: "Acme Ltd", company_tagline: "", brand_color: "#1d4ed8" } });
      if (url.endsWith("/auth/login")) return json({ data: { id: "1", email: "a@b.co", full_name: "Ada", role: "SUPER_ADMIN" } });
      return json({ data: null });
    });
    wrap(
      <AuthProvider>
        <Routes>
          <Route path="/login" element={<LoginPage />} />
          <Route path="/" element={<Guarded />} />
        </Routes>
      </AuthProvider>,
      "/login",
    );
    await userEvent.click(await screen.findByRole("button", { name: "Sign in" }));
    expect(await screen.findByText("Email is required")).toBeInTheDocument();
    expect(screen.getByText("Password is required")).toBeInTheDocument();
    expect(calls.some((c) => c.includes("/auth/login"))).toBe(false);

    await userEvent.type(screen.getByLabelText("Email"), "a@b.co");
    await userEvent.type(screen.getByLabelText("Password"), "secret");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByText("Dashboard home")).toBeInTheDocument();
    expect(calls).toContain("POST /api/v1/auth/login");
  });

  it("shows the server error for bad credentials", async () => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
      const url = String(input);
      if (url.endsWith("/users/me")) return json({ error: { code: "UNAUTHORIZED", message: "x" } }, 401);
      if (url.endsWith("/settings/public")) return json({ data: { company_name: "Acme" } });
      return json({ error: { code: "INVALID_CREDENTIALS", message: "Email or password is incorrect" } }, 401);
    });
    wrap(<AuthProvider><Routes><Route path="/login" element={<LoginPage />} /></Routes></AuthProvider>, "/login");
    await userEvent.type(await screen.findByLabelText("Email"), "a@b.co");
    await userEvent.type(screen.getByLabelText("Password"), "wrong");
    await userEvent.click(screen.getByRole("button", { name: "Sign in" }));
    expect(await screen.findByRole("alert")).toHaveTextContent("Email or password is incorrect");
  });
});

describe("Client share link exchange", () => {
  it("reads the token from the URL fragment, strips it, exchanges it and opens the portal", async () => {
    const token = "A".repeat(43);
    window.history.replaceState(null, "", "/share#" + token);
    let body: Record<string, string> = {};
    let headers: Record<string, string> = {};
    vi.spyOn(globalThis, "fetch").mockImplementation((_input, init) => {
      body = JSON.parse(String(init?.body ?? "{}"));
      headers = init?.headers as Record<string, string>;
      return json({ data: { expires_at: "2030-01-01T00:00:00Z" } });
    });
    wrap(<Routes><Route path="/share" element={<SharePage />} /><Route path="/portal" element={<div>Portal home</div>} /></Routes>, "/share");
    expect(await screen.findByText("Portal home")).toBeInTheDocument();
    expect(body.token).toBe(token);
    expect(headers["X-Portal-Request"]).toBe("1");
    expect(window.location.hash).toBe("");
  });

  it("asks for a password and explains revoked links", async () => {
    window.history.replaceState(null, "", "/share#" + "B".repeat(43));
    const fetchMock = vi.spyOn(globalThis, "fetch").mockImplementationOnce(() => json({ error: { code: "PASSWORD_REQUIRED", message: "x" } }, 401));
    wrap(<Routes><Route path="/share" element={<SharePage />} /></Routes>, "/share");
    expect(await screen.findByText("Password required")).toBeInTheDocument();
    fetchMock.mockImplementationOnce(() => json({ error: { code: "LINK_REVOKED", message: "x" } }, 401));
    await userEvent.type(screen.getByLabelText("Password"), "client-secret");
    await userEvent.click(screen.getByRole("button", { name: "Open project" }));
    await waitFor(() => expect(screen.getByText(/has been revoked/)).toBeInTheDocument());
  });
});
