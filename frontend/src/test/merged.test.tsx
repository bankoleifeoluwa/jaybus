import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { AuthProvider } from "@/features/auth/auth";
import TasksTab from "@/features/projects/tabs/TasksTab";
import { ClientDialog } from "@/features/clients/ClientsPage";
import type { Project } from "@/lib/types";

const json = (body: unknown, status = 200) => Promise.resolve(new Response(JSON.stringify(body), { status, headers: { "Content-Type": "application/json" } }));

function wrap(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
  return render(
    <QueryClientProvider client={qc}>
      <MemoryRouter>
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

function mockApi(phases: unknown[], tasks: unknown[], requests: string[] = []) {
  vi.spyOn(globalThis, "fetch").mockImplementation((input, init) => {
    const url = String(input).replace("/api/v1", "");
    requests.push(`${init?.method ?? "GET"} ${url}`);
    if (url === "/users/me") return json({ data: { id: "u1", role: "SUPER_ADMIN", full_name: "Admin" } });
    if (url === "/projects/p1/phases") return json({ data: phases });
    if (url === "/projects/p1/tasks") return json({ data: tasks, dependencies: [] });
    return json({ data: [] });
  });
}

describe("Tasks and phases are managed in one tab", () => {
  it("shows phases as groups with their own weight, progress and actions next to their tasks", async () => {
    mockApi([phase("a", "Procurement", 30, 50), phase("b", "Installation", 70, 0)], [task("t1", "a", "Order switchgear")]);
    wrap(<TasksTab project={project} perms={{ manage: true, finance: true, archive: true }} />);

    const procurement = await screen.findByTestId("phase-a");
    expect(within(procurement).getByText("Procurement")).toBeInTheDocument();
    expect(within(procurement).getByText(/weight 30 \(30% of project\)/)).toBeInTheDocument();
    expect(within(procurement).getByRole("progressbar", { name: "Procurement progress" })).toHaveAttribute("aria-valuenow", "50");
    expect(screen.getByText("Order switchgear")).toBeInTheDocument();

    // Phase actions live on the phase row; a phase without tasks says so and offers to add one.
    expect(screen.getByRole("button", { name: "Edit phase Procurement" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Delete phase Installation" })).toBeInTheDocument();
    expect(screen.getByText("No tasks in this phase yet.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /New phase/ })).toBeEnabled();
    expect(screen.getByRole("button", { name: /New task/ })).toBeEnabled();
  });

  it("creates a phase from the same screen", async () => {
    const requests: string[] = [];
    mockApi([phase("a", "Procurement", 30, 0)], [], requests);
    wrap(<TasksTab project={project} perms={{ manage: true, finance: true, archive: true }} />);
    await userEvent.click(await screen.findByRole("button", { name: /New phase/ }));
    await userEvent.type(await screen.findByLabelText("Name"), "Commissioning");
    await userEvent.click(screen.getByRole("button", { name: "Save phase" }));
    await waitFor(() => expect(requests).toContain("POST /projects/p1/phases"));
  });

  it("guides an empty project to add its first phase, and hides management from read-only users", async () => {
    mockApi([], []);
    const { unmount } = wrap(<TasksTab project={project} perms={{ manage: true, finance: true, archive: true }} />);
    expect(await screen.findByText("Start by adding a phase")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Add first phase" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /New task/ })).toBeDisabled();
    unmount();

    mockApi([phase("a", "Procurement", 30, 0)], [task("t1", "a", "Order switchgear")]);
    wrap(<TasksTab project={project} perms={{ manage: false, finance: false, archive: false }} />);
    await screen.findByText("Order switchgear");
    expect(screen.queryByRole("button", { name: /New phase/ })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Edit phase Procurement" })).not.toBeInTheDocument();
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
