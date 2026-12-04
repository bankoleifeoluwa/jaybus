import { useEffect, useState } from "react";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Pencil, Plus, Search, Users } from "lucide-react";
import { api } from "@/lib/api";
import type { User } from "@/lib/types";
import { useAction } from "@/lib/hooks";
import { useAuth } from "@/features/auth/auth";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Select } from "@/components/ui/input";
import { Avatar, Badge, Card, Switch, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, PageHeader, QueryState } from "@/components/common";
import { fmtRelative, ROLE_LABEL } from "@/lib/format";

const strongPassword = z.string().min(10, "At least 10 characters").max(128).regex(/[a-z]/, "Needs a lower-case letter").regex(/[A-Z]/, "Needs an upper-case letter").regex(/[0-9]/, "Needs a number");
export const userSchema = (creating: boolean) =>
  z.object({
    full_name: z.string().trim().min(1, "Name is required").max(200),
    email: z.string().trim().email("Enter a valid email address"),
    role: z.enum(["SUPER_ADMIN", "PROJECT_MANAGER", "STAFF"]),
    job_title: z.string().max(200).optional(),
    phone: z.string().max(50).optional(),
    is_active: z.boolean(),
    password: creating ? strongPassword : z.union([z.literal(""), strongPassword]).optional(),
  });
type Out = z.output<ReturnType<typeof userSchema>>;

function UserDialog({ open, onOpenChange, user }: { open: boolean; onOpenChange: (o: boolean) => void; user?: User }) {
  const schema = userSchema(!user);
  const form = useForm<Out>({ resolver: zodResolver(schema) });
  useEffect(() => {
    if (open) form.reset(user ? { ...user, password: "" } : { full_name: "", email: "", role: "STAFF", job_title: "", phone: "", is_active: true, password: "" });
  }, [open, user, form]);
  const save = useAction(
    (v: Out) => {
      const body: Record<string, unknown> = { ...v };
      if (!v.password) delete body.password;
      return user ? api.patch(`/users/${user.id}`, body) : api.post("/users", body);
    },
    { success: user ? "Employee updated" : "Employee account created", invalidate: [["users"]], onSuccess: () => onOpenChange(false) },
  );
  const err = form.formState.errors;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={user ? "Edit employee" : "New employee"} description={user ? undefined : "Share the initial password securely; the employee can change it in Settings."}>
        <form onSubmit={form.handleSubmit((v) => save.mutate(v))} noValidate className="grid grid-cols-2 gap-4">
          <Field label="Full name" htmlFor="u-name" error={err.full_name?.message} className="col-span-2"><Input id="u-name" {...form.register("full_name")} /></Field>
          <Field label="Email" htmlFor="u-email" error={err.email?.message} className="col-span-2"><Input id="u-email" type="email" autoComplete="off" {...form.register("email")} /></Field>
          <Field label="Role" htmlFor="u-role">
            <Select id="u-role" {...form.register("role")}>
              <option value="STAFF">Staff</option>
              <option value="PROJECT_MANAGER">Project manager</option>
              <option value="SUPER_ADMIN">Administrator</option>
            </Select>
          </Field>
          <Field label="Job title" htmlFor="u-title"><Input id="u-title" {...form.register("job_title")} /></Field>
          <Field label="Phone" htmlFor="u-phone"><Input id="u-phone" {...form.register("phone")} /></Field>
          <Field label={user ? "Reset password (optional)" : "Initial password"} htmlFor="u-pw" error={err.password?.message} hint="10+ chars with upper, lower and a number.">
            <Input id="u-pw" type="password" autoComplete="new-password" {...form.register("password")} />
          </Field>
          {user && <label className="col-span-2 flex items-center gap-2 text-sm"><Switch checked={form.watch("is_active")} onCheckedChange={(v) => form.setValue("is_active", v)} /> Active (deactivating signs the user out everywhere)</label>}
          <DialogFooter className="col-span-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" loading={save.isPending}>Save</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export default function TeamPage() {
  const { can } = useAuth();
  const isAdmin = can("SUPER_ADMIN");
  const [search, setSearch] = useState("");
  const [role, setRole] = useState("");
  const [dlg, setDlg] = useState<{ open: boolean; user?: User }>({ open: false });
  const q = useQuery({ queryKey: ["users", search, role], queryFn: () => api.list<User>(`/users?page_size=200&search=${encodeURIComponent(search)}${role ? "&role=" + role : ""}`), placeholderData: keepPreviousData });
  return (
    <div>
      <PageHeader title="Team" description="Employee accounts and roles." actions={isAdmin && <Button onClick={() => setDlg({ open: true })}><Plus /> New employee</Button>} />
      <div className="mb-4 flex flex-col gap-2 sm:flex-row">
        <div className="relative max-w-sm flex-1">
          <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
          <Input className="pl-8" placeholder="Search name or email" value={search} onChange={(e) => setSearch(e.target.value)} aria-label="Search employees" />
        </div>
        <Select className="sm:w-48" value={role} onChange={(e) => setRole(e.target.value)} aria-label="Role">
          <option value="">All roles</option>
          <option value="SUPER_ADMIN">Administrators</option>
          <option value="PROJECT_MANAGER">Project managers</option>
          <option value="STAFF">Staff</option>
        </Select>
      </div>
      <QueryState q={q}>
        {(d) =>
          d.items.length === 0 ? <EmptyState icon={Users} title="No employees found" /> : (
            <Card>
              <Table>
                <THead><TR><TH>Employee</TH><TH>Role</TH><TH>Job title</TH><TH>Last sign-in</TH><TH>Status</TH><TH /></TR></THead>
                <TBody>
                  {d.items.map((u) => (
                    <TR key={u.id}>
                      <TD><div className="flex items-center gap-3"><Avatar name={u.full_name} /><div><div className="font-medium">{u.full_name}</div><div className="text-xs text-muted-foreground">{u.email}</div></div></div></TD>
                      <TD><Badge tone={u.role === "SUPER_ADMIN" ? "violet" : u.role === "PROJECT_MANAGER" ? "blue" : "neutral"}>{ROLE_LABEL[u.role]}</Badge></TD>
                      <TD className="text-sm">{u.job_title || "—"}</TD>
                      <TD className="text-sm">{u.last_login_at ? fmtRelative(u.last_login_at) : "Never"}</TD>
                      <TD>{u.is_active ? <Badge tone="green">Active</Badge> : <Badge>Deactivated</Badge>}</TD>
                      <TD className="text-right">{isAdmin && <Button size="icon-sm" variant="ghost" aria-label={`Edit ${u.full_name}`} onClick={() => setDlg({ open: true, user: u })}><Pencil /></Button>}</TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </Card>
          )
        }
      </QueryState>
      <UserDialog open={dlg.open} onOpenChange={(o) => setDlg((s) => ({ ...s, open: o }))} user={dlg.user} />
    </div>
  );
}
