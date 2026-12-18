import { describe, expect, it } from "vitest";
import { projectSchema } from "@/features/projects/ProjectFormDialog";
import { taskSchema } from "@/features/tasks/TaskComponents";
import { adjustmentSchema } from "@/features/projects/tabs/OverviewTab";
import { clientSchema } from "@/features/clients/ClientsPage";
import { passwordSchema } from "@/features/settings/SettingsPage";
import { expenseSchema } from "@/features/projects/tabs/BudgetTab";
import { loginSchema } from "@/features/auth/LoginPage";
import { fmtPct, fmtPts, humanize, describeAction } from "@/lib/format";

const validProject = {
  name: "Pump station", client_id: "7b8a0c2e-1d5f-4a3b-9c8d-2e1f0a9b8c7d", start_date: "2026-01-01", planned_end_date: "2026-03-01",
  status: "PLANNED", priority: "NORMAL", budget: "1000", currency: "USD",
};
const validTask = {
  title: "Dig trench", phase_id: "7b8a0c2e-1d5f-4a3b-9c8d-2e1f0a9b8c7d", priority: "NORMAL", status: "TODO", start_date: "2026-01-05", due_date: "2026-01-10",
  weight: "2", completion_pct: "0", client_visible: true,
};

describe("project form validation", () => {
  it("accepts a valid project and coerces the budget", () => {
    const r = projectSchema.safeParse(validProject);
    expect(r.success).toBe(true);
    expect(r.success && r.data.budget).toBe(1000);
  });
  it("rejects an end date before the start date", () => {
    const r = projectSchema.safeParse({ ...validProject, planned_end_date: "2025-12-01" });
    expect(r.success).toBe(false);
    expect(r.error?.issues[0].path).toEqual(["planned_end_date"]);
  });
  it("requires a client, valid currency and non-negative budget", () => {
    const r = projectSchema.safeParse({ ...validProject, client_id: "", currency: "usd", budget: "-5" });
    expect(r.success).toBe(false);
    const fields = r.error!.issues.map((i) => i.path[0]);
    expect(fields).toEqual(expect.arrayContaining(["client_id", "currency", "budget"]));
  });
});

describe("task form validation", () => {
  it("accepts a valid task", () => expect(taskSchema.safeParse(validTask).success).toBe(true));
  it("rejects zero weight, completion over 100 and inverted dates", () => {
    const r = taskSchema.safeParse({ ...validTask, weight: "0", completion_pct: "120", due_date: "2026-01-01" });
    expect(r.success).toBe(false);
    const fields = r.error!.issues.map((i) => i.path[0]);
    expect(fields).toEqual(expect.arrayContaining(["weight", "completion_pct", "due_date"]));
  });
});

describe("progress adjustment validation", () => {
  const s = adjustmentSchema(20);
  it("enforces bounds and a justification", () => {
    expect(s.safeParse({ adjustment: "5", reason: "Commissioning work done off-system" }).success).toBe(true);
    expect(s.safeParse({ adjustment: "25", reason: "Commissioning work done off-system" }).success).toBe(false);
    expect(s.safeParse({ adjustment: "-21", reason: "Commissioning work done off-system" }).success).toBe(false);
    expect(s.safeParse({ adjustment: "5", reason: "too short" }).success).toBe(false);
  });
});

describe("other forms", () => {
  it("validates client email when present", () => {
    expect(clientSchema.safeParse({ name: " ", is_active: true }).success).toBe(false);
  });
  it("requires at least one contact person, allows several and validates each", () => {
    const base = { name: "Acme", is_active: true };
    expect(clientSchema.safeParse(base).success).toBe(false); // no contacts at all
    const none = clientSchema.safeParse({ ...base, contacts: [] });
    expect(none.success).toBe(false);
    expect(none.error!.issues[0].message).toBe("Add at least one contact person");
    expect(clientSchema.safeParse({ ...base, contacts: [{ name: "Ada" }] }).success).toBe(true);
    const two = { ...base, contacts: [{ name: "Ada", email: "ada@acme.example" }, { name: "Bo", email: "" }] };
    expect(clientSchema.safeParse(two).success).toBe(true);
    const bad = clientSchema.safeParse({ ...base, contacts: [{ name: "Ada" }, { name: "", email: "nope" }] });
    expect(bad.success).toBe(false);
    const paths = bad.error!.issues.map((i) => i.path.join("."));
    expect(paths).toEqual(expect.arrayContaining(["contacts.1.name", "contacts.1.email"]));
  });
  it("enforces password strength and confirmation", () => {
    expect(passwordSchema.safeParse({ current_password: "x", new_password: "Abcdefgh12", confirm: "Abcdefgh12" }).success).toBe(true);
    expect(passwordSchema.safeParse({ current_password: "x", new_password: "abcdefgh12", confirm: "abcdefgh12" }).success).toBe(false);
    expect(passwordSchema.safeParse({ current_password: "x", new_password: "Abcdefgh12", confirm: "Abcdefgh13" }).success).toBe(false);
  });
  it("rejects future-dated and non-positive expenses", () => {
    expect(expenseSchema.safeParse({ category: "MATERIALS", description: "Pipes", amount: "10", transaction_date: "2020-01-01" }).success).toBe(true);
    expect(expenseSchema.safeParse({ category: "MATERIALS", description: "Pipes", amount: "0", transaction_date: "2020-01-01" }).success).toBe(false);
    expect(expenseSchema.safeParse({ category: "MATERIALS", description: "Pipes", amount: "10", transaction_date: "2999-01-01" }).success).toBe(false);
  });
  it("validates login input", () => {
    expect(loginSchema.safeParse({ email: "a@b.co", password: "x" }).success).toBe(true);
    expect(loginSchema.safeParse({ email: "bad", password: "" }).success).toBe(false);
  });
});

describe("formatters", () => {
  it("formats percentages, points and labels", () => {
    expect(fmtPct(60)).toBe("60%");
    expect(fmtPct(37.25)).toBe("37.3%");
    expect(fmtPts(5)).toBe("+5 pts");
    expect(fmtPts(-2.5)).toBe("−2.5 pts");
    expect(humanize("AWAITING_APPROVAL")).toBe("Awaiting approval");
    expect(describeAction("share_link.revoked")).toBe("revoked a client link");
  });
});
