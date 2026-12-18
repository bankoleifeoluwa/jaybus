import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AuthProvider } from "@/features/auth/auth";
import PhasesTab from "@/features/projects/tabs/PhasesTab";
import ProjectWorkspace from "@/features/projects/ProjectWorkspace";
import { ClientDialog } from "@/features/clients/ClientsPage";
import type { Project } from "@/lib/types";

const json = (body: unknown, status = 200) => Promise.resolve(new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }));

function wrap(ui: React.ReactNode, path = "/") {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[path]}>
        <AuthProvider>{ui}</AuthProvider>
      </MemoryRouter>
    </QueryClientProvider>,
  );
}

afterEach(() => vi.restoreAllMocks());

const project = { id: "p1", name: "Pump Station" } as Project;
const phase = (id: string, name: string, weight: number, progress: number) => ({ id, project_id: "p1", name, description: "", sequence: 1, start_date: null, end_date: null, weight, status: "IN_PROGRESS", progress });
const task = (id: string, phase_id: string, title: string) => ({
  id, project_id: "p1", phase_id, parent_task_id: null, title, description: "", assignee_id: null, assignee_name: null, priority: "NORMAL", status: "TODO",
  start_date: "2026-01-05", due_date: "2026-01-10", estimated_hours: null, actual_completion_date: null, completion_pct: 0, weight: 1, client_visible: true,
  project_name: "Pump Station", phase_name: "", is_overdue: false, updated_at: "2026-01-01T00:00:00Z",
});

function mockApi(phases: unknown[], tasks: unknown[], requests: string[] = [], bodies: Record<string, unknown>[] = []) {
  vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
    const url = String(input).replace("/api/v1", "");
    requests.push(`${init?.method ?? "GET"} ${url}`);
    if (init?.method === "POST" && init.body) bodies.push(JSON.parse(String(init.body)));
    if (url === "/projects/p1") {
      return json({ data: { project: { ...project, reference: "PRJ-1", client_name: "Acme", manager_name: "Pat", status: "ACTIVE", priority: "NORMAL", start_date: "2026-01-01", planned_end_date: "2026-06-01", archived_at: null },
        permissions: { manage: true, finance: true, archive: true } } });
    }
    if (url === "/users/me") return json({ data: { id: "u1", role: "SUPER_ADMIN", full_name: "Admin" } });
    if (url === "/projects/p1/phases") return json({ data: phases });
    if (url === "/projects/p1/tasks") return json({ data: tasks, dependencies: [] });
    return json({ data: [] });
  });
}

describe("Tasks and phases have their own tabs again", () => {
  it("the project workspace shows separate Tasks and Phases tabs, and the Phases tab opens", async () => {
    mockApi([phase("a", "Procurement", 30, 50)], [task("t1", "a", "Order switchgear")]);
    wrap(
      <Routes>
        <Route path="/projects/:id/*" element={<ProjectWorkspace />} />
      </Routes>,
      "/projects/p1/phases",
    );
    const nav = await screen.findByRole("navigation", { name: "Project sections" });
    expect(within(nav).getByRole("link", { name: "Tasks" })).toHaveAttribute("href", "/projects/p1/tasks");
    expect(within(nav).getByRole("link", { name: "Phases" })).toHaveAttribute("href", "/projects/p1/phases");
    expect(within(nav).queryByText(/Tasks & phases/)).not.toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /New phase/ })).toBeInTheDocument(); // the Phases tab content
  });
});

describe("Every phase must have at least one task", () => {
  const manage = { manage: true, finance: true, archive: true };
  const openDialog = async (requests: string[], phases: unknown[] = [], tasks: unknown[] = []) => {
    mockApi(phases, tasks, requests);
    wrap(<PhasesTab project={project} perms={manage} />);
    await userEvent.click(await screen.findByRole("button", { name: /New phase/ }));
    return screen.findByLabelText("Name");
  };
  const posted = (requests: string[]) => requests.find((r) => r === "POST /projects/p1/phases");

  it("a new phase is created together with its first task", async () => {
    const requests: string[] = [];
    const bodies: Record<string, unknown>[] = [];
    mockApi([], [], requests, bodies);
    wrap(<PhasesTab project={project} perms={manage} />);
    await userEvent.click(await screen.findByRole("button", { name: /New phase/ }));
    expect(await screen.findByText("First task")).toBeInTheDocument();
    await userEvent.type(screen.getByLabelText("Name"), "Commissioning");
    await userEvent.type(screen.getByLabelText("Task title"), "Test protection relays");
    await userEvent.type(screen.getByLabelText("Task start date"), "2026-03-01");
    await userEvent.type(screen.getByLabelText("Task due date"), "2026-03-10");
    await userEvent.click(screen.getByRole("button", { name: "Create phase and task" }));
    await waitFor(() => expect(bodies).toHaveLength(1));
    expect(requests).toContain("POST /projects/p1/phases");
    expect(bodies[0].name).toBe("Commissioning");
    expect(bodies[0].first_task).toMatchObject({ title: "Test protection relays", start_date: "2026-03-01", due_date: "2026-03-10", weight: 1 });
    expect(bodies[0]).not.toHaveProperty("task_title"); // form-only fields are not sent as phase fields
  });

  it("will not create a phase until its first task is filled in", async () => {
    const requests: string[] = [];
    await openDialog(requests);
    await userEvent.type(screen.getByLabelText("Name"), "Commissioning");
    await userEvent.click(screen.getByRole("button", { name: "Create phase and task" }));
    expect(await screen.findByText("Every phase needs a first task — give it a title")).toBeInTheDocument();
    expect(screen.getAllByText("Select a date")).toHaveLength(2);
    expect(posted(requests)).toBeUndefined();
  });

  it("editing an existing phase does not ask for a task", async () => {
    mockApi([phase("a", "Procurement", 30, 50)], [task("t1", "a", "Order switchgear")]);
    wrap(<PhasesTab project={project} perms={manage} />);
    await userEvent.click(await screen.findByRole("button", { name: "Edit phase" }));
    await screen.findByDisplayValue("Procurement");
    expect(screen.queryByText("First task")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Save phase" })).toBeInTheDocument();
  });

  it("shows how many tasks each phase has and flags a phase that has none", async () => {
    mockApi([phase("a", "Procurement", 30, 50), phase("b", "Installation", 70, 0)], [task("t1", "a", "Order switchgear")]);
    wrap(<PhasesTab project={project} perms={manage} />);
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Every phase needs at least one task");
    expect(alert).toHaveTextContent("“Installation” has none");
    expect(alert).not.toHaveTextContent("Procurement");
    expect(screen.getByRole("link", { name: /Add a task in the Tasks tab/ })).toHaveAttribute("href", "/projects/p1/tasks");
  });

  it("shows no warning when every phase has a task", async () => {
    mockApi([phase("a", "Procurement", 30, 50)], [task("t1", "a", "Order switchgear")]);
    wrap(<PhasesTab project={project} perms={manage} />);
    await screen.findByText("Procurement");
    expect(screen.queryByRole("alert")).not.toBeInTheDocument();
  });
});

describe("Client contact persons: at least one, several allowed", () => {
  const open = (requests: string[]) => {
    vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
      requests.push(`${init?.method ?? "GET"} ${String(input)} ${init?.body ?? ""}`);
      return json({ data: { id: "c1" } });
    });
    wrap(<ClientDialog open onOpenChange={() => undefined} />);
  };
  const posted = (requests: string[]) => requests.find((r) => r.startsWith("POST"));

  it("starts with one primary contact that cannot be removed, and will not save without a contact name", async () => {
    const requests: string[] = [];
    open(requests);
    const first = await screen.findByTestId("contact-0");
    expect(within(first).getByText("Primary")).toBeInTheDocument();
    expect(screen.queryByText("No contact persons added.")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Remove contact 1" })).toBeDisabled(); // zero contacts is not allowed

    await userEvent.type(screen.getByLabelText("Client name"), "Acme Water");
    await userEvent.click(screen.getByRole("button", { name: "Save client" }));
    expect(await within(first).findByText("Name is required")).toBeInTheDocument();
    expect(posted(requests)).toBeUndefined();

    await userEvent.type(within(first).getByLabelText("Name"), "Ada Obi");
    await userEvent.click(screen.getByRole("button", { name: "Save client" }));
    await waitFor(() => expect(posted(requests)).toBeDefined());
    const body = JSON.parse(posted(requests)!.split("/api/v1/clients ")[1]);
    expect(body.contacts).toHaveLength(1);
    expect(body.contacts[0].name).toBe("Ada Obi");
  });

  it("supports several contacts and validates each; extra contacts can be removed but never the last one", async () => {
    const requests: string[] = [];
    open(requests);
    await userEvent.type(await screen.findByLabelText("Client name"), "Acme Water");
    await userEvent.type(within(screen.getByTestId("contact-0")).getByLabelText("Name"), "Ada Obi");
    await userEvent.click(screen.getByRole("button", { name: /Add contact person/ }));
    const second = screen.getByTestId("contact-1");
    expect(within(second).queryByText("Primary")).not.toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Remove contact 1" })).toBeEnabled();

    await userEvent.type(within(second).getByLabelText("Email"), "not-an-email");
    await userEvent.click(screen.getByRole("button", { name: "Save client" }));
    expect(await within(second).findByText("Name is required")).toBeInTheDocument();
    expect(within(second).getByText("Enter a valid email address")).toBeInTheDocument();
    expect(posted(requests)).toBeUndefined();

    await userEvent.click(screen.getByRole("button", { name: "Remove contact 2" }));
    expect(screen.getByRole("button", { name: "Remove contact 1" })).toBeDisabled();
    await userEvent.click(screen.getByRole("button", { name: "Save client" }));
    await waitFor(() => expect(posted(requests)).toBeDefined());
  });
});
