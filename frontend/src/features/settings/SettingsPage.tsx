import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { api } from "@/lib/api";
import type { Settings } from "@/lib/types";
import { EMAIL_OFF_NOTICE, useAction, useEmailEnabled } from "@/lib/hooks";
import { useAuth } from "@/features/auth/auth";
import { Button } from "@/components/ui/button";
import { Field, Input } from "@/components/ui/input";
import { Card, CardContent, CardDescription, CardHeader, CardTitle, Switch, Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/misc";
import { DefinitionList, PageHeader, QueryState } from "@/components/common";
import { humanize, ROLE_LABEL } from "@/lib/format";

export const passwordSchema = z
  .object({
    current_password: z.string().min(1, "Enter your current password"),
    new_password: z.string().min(10, "At least 10 characters").max(128).regex(/[a-z]/, "Needs a lower-case letter").regex(/[A-Z]/, "Needs an upper-case letter").regex(/[0-9]/, "Needs a number"),
    confirm: z.string(),
  })
  .refine((v) => v.new_password === v.confirm, { path: ["confirm"], message: "Passwords do not match" });

function Account() {
  const { user } = useAuth();
  const form = useForm<z.infer<typeof passwordSchema>>({ resolver: zodResolver(passwordSchema), defaultValues: { current_password: "", new_password: "", confirm: "" } });
  const change = useAction((v: z.infer<typeof passwordSchema>) => api.post("/users/me/password", v), { success: "Password changed. Other sessions were signed out.", onSuccess: () => form.reset() });
  const err = form.formState.errors;
  return (
    <div className="grid gap-6 lg:grid-cols-2">
      <Card>
        <CardHeader><CardTitle>Profile</CardTitle></CardHeader>
        <CardContent>
          <DefinitionList items={[["Name", user?.full_name], ["Email", user?.email], ["Role", ROLE_LABEL[user?.role ?? ""]], ["Job title", user?.job_title]]} />
          <p className="mt-4 text-xs text-muted-foreground">Contact an administrator to change your name, email or role.</p>
        </CardContent>
      </Card>
      <Card>
        <CardHeader><CardTitle>Change password</CardTitle></CardHeader>
        <CardContent>
          <form onSubmit={form.handleSubmit((v) => change.mutate(v))} className="space-y-4" noValidate>
            <Field label="Current password" htmlFor="cp" error={err.current_password?.message}><Input id="cp" type="password" autoComplete="current-password" {...form.register("current_password")} /></Field>
            <Field label="New password" htmlFor="np" error={err.new_password?.message} hint="10+ characters with upper, lower and a number."><Input id="np" type="password" autoComplete="new-password" {...form.register("new_password")} /></Field>
            <Field label="Confirm new password" htmlFor="np2" error={err.confirm?.message}><Input id="np2" type="password" autoComplete="new-password" {...form.register("confirm")} /></Field>
            <Button type="submit" loading={change.isPending}>Update password</Button>
          </form>
        </CardContent>
      </Card>
    </div>
  );
}

export function NotificationPrefs() {
  const q = useQuery({ queryKey: ["notification-prefs"], queryFn: () => api.get<{ type: string; in_app: boolean; email: boolean }[]>("/notifications/preferences") });
  const [prefs, setPrefs] = useState<{ type: string; in_app: boolean; email: boolean }[]>([]);
  const emailEnabled = useEmailEnabled();
  useEffect(() => { if (q.data) setPrefs(q.data); }, [q.data]);
  const save = useAction(() => api.put("/notifications/preferences", prefs), { success: "Preferences saved", invalidate: [["notification-prefs"]] });
  const set = (i: number, k: "in_app" | "email", v: boolean) => setPrefs((p) => p.map((x, j) => (j === i ? { ...x, [k]: v } : x)));
  return (
    <Card>
      <CardHeader>
        <div><CardTitle>Notification preferences</CardTitle><CardDescription>Choose how you hear about project events.</CardDescription></div>
        <Button size="sm" loading={save.isPending} onClick={() => save.mutate(undefined)}>Save</Button>
      </CardHeader>
      <CardContent>
        {!emailEnabled && <p role="status" className="mb-4 rounded-md border border-amber-200 bg-amber-50 px-3 py-2 text-sm text-amber-900">{EMAIL_OFF_NOTICE}</p>}
        <QueryState q={q}>
          {() => (
            <table className="w-full text-sm">
              <thead><tr className="text-left text-xs text-muted-foreground"><th className="pb-2 font-medium">Event</th><th className="pb-2 text-center font-medium">In app</th><th className="pb-2 text-center font-medium">Email</th></tr></thead>
              <tbody className="divide-y">
                {prefs.map((p, i) => (
                  <tr key={p.type}>
                    <td className="py-2.5">{humanize(p.type)}</td>
                    <td className="py-2.5 text-center"><Switch aria-label={`${humanize(p.type)} in app`} checked={p.in_app} onCheckedChange={(v) => set(i, "in_app", v)} /></td>
                    <td className="py-2.5 text-center"><Switch aria-label={`${humanize(p.type)} email`} checked={emailEnabled && p.email} disabled={!emailEnabled} onCheckedChange={(v) => set(i, "email", v)} /></td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </QueryState>
      </CardContent>
    </Card>
  );
}

export const settingsSchema = z.object({
  company_name: z.string().trim().min(1, "Required").max(200),
  company_tagline: z.string().max(200),
  brand_color: z.string().regex(/^#[0-9a-fA-F]{6}$/, "Use a hex colour like #1d4ed8"),
  portal_poll_seconds: z.coerce.number().int().min(15, "Minimum 15").max(600, "Maximum 600"),
  pm_can_create_projects: z.boolean(),
  significant_progress_threshold: z.coerce.number().min(1).max(100),
  max_progress_adjustment: z.coerce.number().min(0).max(50),
});
type SIn = z.input<typeof settingsSchema>;
type SOut = z.output<typeof settingsSchema>;

function SystemSettings() {
  const q = useQuery({ queryKey: ["settings"], queryFn: () => api.get<Settings>("/settings") });
  const form = useForm<SIn, unknown, SOut>({ resolver: zodResolver(settingsSchema) });
  useEffect(() => { if (q.data) form.reset(q.data); }, [q.data, form]);
  const save = useAction((v: SOut) => api.patch("/settings", v), { success: "Settings saved", invalidate: [["settings"], ["public-settings"]] });
  const err = form.formState.errors;
  return (
    <QueryState q={q}>
      {() => (
        <form onSubmit={form.handleSubmit((v) => save.mutate(v))} noValidate className="grid gap-6 lg:grid-cols-2">
          <Card>
            <CardHeader><div><CardTitle>Branding</CardTitle><CardDescription>Used in the app, client portal and PDF reports.</CardDescription></div></CardHeader>
            <CardContent className="space-y-4">
              <Field label="Company name" htmlFor="s-name" error={err.company_name?.message}><Input id="s-name" {...form.register("company_name")} /></Field>
              <Field label="Tagline" htmlFor="s-tag"><Input id="s-tag" {...form.register("company_tagline")} /></Field>
              <Field label="Brand colour" htmlFor="s-color" error={err.brand_color?.message}>
                <div className="flex gap-2"><input type="color" aria-label="Pick colour" className="h-9 w-12 rounded border" value={String(form.watch("brand_color") ?? "#1d4ed8")} onChange={(e) => form.setValue("brand_color", e.target.value)} /><Input id="s-color" {...form.register("brand_color")} /></div>
              </Field>
            </CardContent>
          </Card>
          <Card>
            <CardHeader><div><CardTitle>Policies</CardTitle><CardDescription>Company rules enforced by the server.</CardDescription></div></CardHeader>
            <CardContent className="space-y-4">
              <label className="flex items-center gap-2 text-sm"><Switch checked={!!form.watch("pm_can_create_projects")} onCheckedChange={(v) => form.setValue("pm_can_create_projects", v)} /> Project managers may create projects</label>
              <Field label="Maximum manager progress adjustment (± points)" htmlFor="s-adj" error={err.max_progress_adjustment?.message}><Input id="s-adj" type="number" {...form.register("max_progress_adjustment")} /></Field>
              <Field label="Client email on progress change of at least (points)" htmlFor="s-thr" error={err.significant_progress_threshold?.message}><Input id="s-thr" type="number" {...form.register("significant_progress_threshold")} /></Field>
              <Field label="Client portal refresh interval (seconds)" htmlFor="s-poll" error={err.portal_poll_seconds?.message}><Input id="s-poll" type="number" {...form.register("portal_poll_seconds")} /></Field>
            </CardContent>
          </Card>
          <div className="lg:col-span-2"><Button type="submit" loading={save.isPending}>Save settings</Button></div>
        </form>
      )}
    </QueryState>
  );
}

export default function SettingsPage() {
  const { can } = useAuth();
  return (
    <div>
      <PageHeader title="Settings" />
      <Tabs defaultValue="account">
        <TabsList className="mb-6">
          <TabsTrigger value="account">Account</TabsTrigger>
          <TabsTrigger value="notifications">Notifications</TabsTrigger>
          {can("SUPER_ADMIN") && <TabsTrigger value="system">System</TabsTrigger>}
        </TabsList>
        <TabsContent value="account"><Account /></TabsContent>
        <TabsContent value="notifications"><NotificationPrefs /></TabsContent>
        {can("SUPER_ADMIN") && <TabsContent value="system"><SystemSettings /></TabsContent>}
      </Tabs>
    </div>
  );
}
