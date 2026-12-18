import { afterEach, describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { NotificationPrefs } from "@/features/settings/SettingsPage";

const json = (body: unknown) => Promise.resolve(new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } }));

function mount(emailEnabled: boolean) {
  vi.spyOn(globalThis, "fetch").mockImplementation((input) => {
    const url = String(input);
    if (url.endsWith("/settings/public")) return json({ data: { company_name: "Acme", email_enabled: emailEnabled } });
    if (url.endsWith("/notifications/preferences")) return json({ data: [{ type: "TASK_ASSIGNED", in_app: true, email: true }] });
    return json({ data: null });
  });
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <NotificationPrefs />
    </QueryClientProvider>,
  );
}

afterEach(() => vi.restoreAllMocks());

describe("email is optional", () => {
  it("explains that email is off and disables the email switches when no email server is configured", async () => {
    mount(false);
    const emailSwitch = await screen.findByRole("switch", { name: "Task assigned email" });
    expect(await screen.findByText(/Email sending is not set up on this server yet/)).toBeInTheDocument();
    expect(emailSwitch).toBeDisabled();
    expect(emailSwitch).toHaveAttribute("aria-checked", "false"); // not shown as on even though the saved preference is true
    expect(screen.getByRole("switch", { name: "Task assigned in app" })).toBeEnabled(); // in-app still works
  });

  it("shows no notice and lets people choose email when an email server is configured", async () => {
    mount(true);
    const emailSwitch = await screen.findByRole("switch", { name: "Task assigned email" });
    expect(emailSwitch).toBeEnabled();
    expect(emailSwitch).toHaveAttribute("aria-checked", "true");
    expect(screen.queryByText(/Email sending is not set up/)).not.toBeInTheDocument();
  });
});
