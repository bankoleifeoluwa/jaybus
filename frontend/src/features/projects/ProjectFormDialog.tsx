import { useEffect } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { useNavigate } from "react-router-dom";
import { Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { Button } from "@/components/ui/button";
import { api, ApiError } from "@/lib/api";
import { useAction, useClients, useUsers } from "@/lib/hooks";
import { humanize } from "@/lib/format";
import { useAuth } from "@/features/auth/auth";
import type { Project } from "@/lib/types";

const isoDate = z.string().regex(/^\d{4}-\d{2}-\d{2}$/, "Select a date");

export const projectSchema = z
  .object({
    name: z.string().trim().min(1, "Project name is required").max(200),
    reference: z.string().trim().max(50).optional(),
    client_id: z.string().uuid("Select a client"),
    manager_id: z.string().optional(),
    description: z.string().max(10000).optional(),
    start_date: isoDate,
    planned_end_date: isoDate,
    status: z.enum(["DRAFT", "PLANNED", "ACTIVE", "ON_HOLD", "DELAYED", "COMPLETED", "CANCELLED"]),
    priority: z.enum(["LOW", "NORMAL", "HIGH", "CRITICAL"]),
    location: z.string().max(300).optional(),
    budget: z.coerce.number({ message: "Enter an amount" }).min(0, "Budget cannot be negative"),
    currency: z.string().regex(/^[A-Z]{3}$/, "Use a 3-letter code, e.g. USD"),
  })
  .refine((v) => v.planned_end_date >= v.start_date, { path: ["planned_end_date"], message: "Must be on or after the start date" });

type FormIn = z.input<typeof projectSchema>;
type FormOut = z.output<typeof projectSchema>;

export function ProjectFormDialog({ open, onOpenChange, project, canFinance = true }: { open: boolean; onOpenChange: (o: boolean) => void; project?: Project; canFinance?: boolean }) {
  const { can } = useAuth();
  const isAdmin = can("SUPER_ADMIN");
  const clients = useClients(open);
  const users = useUsers(open && isAdmin);
  const navigate = useNavigate();
  const form = useForm<FormIn, unknown, FormOut>({ resolver: zodResolver(projectSchema) });

  useEffect(() => {
    if (!open) return;
    form.reset(
      project
        ? { name: project.name, reference: project.reference, client_id: project.client_id, manager_id: project.manager_id ?? "", description: project.description,
            start_date: project.start_date, planned_end_date: project.planned_end_date, status: project.status === "ARCHIVED" ? "COMPLETED" : project.status,
            priority: project.priority, location: project.location, budget: project.budget, currency: project.currency }
        : { name: "", reference: "", client_id: "", manager_id: "", description: "", start_date: "", planned_end_date: "", status: "PLANNED", priority: "NORMAL", location: "", budget: 0, currency: "USD" },
    );
  }, [open, project, form]);

  const save = useAction(
    async (v: FormOut) => {
      const body: Record<string, unknown> = { ...v };
      if (!v.manager_id) delete body.manager_id;
      if (!isAdmin && project) delete body.manager_id;
      if (!v.reference) delete body.reference;
      if (project) {
        delete body.reference;
        if (!canFinance) {
          delete body.budget;
          delete body.currency;
        }
        return api.patch<Project>(`/projects/${project.id}`, body);
      }
      return api.post<Project>("/projects", body);
    },
    {
      success: project ? "Project updated" : "Project created",
      invalidate: [["projects"], ["project", project?.id], ["dashboard"]],
      onSuccess: (p) => {
        onOpenChange(false);
        if (!project) navigate(`/projects/${p.id}`);
      },
      silentError: true,
    },
  );

  const onSubmit = form.handleSubmit(async (v) => {
    try {
      await save.mutateAsync(v);
    } catch (e) {
      if (e instanceof ApiError) {
        const fe = e.fieldErrors;
        Object.entries(fe).forEach(([k, msg]) => form.setError(k as keyof FormIn, { message: msg }));
        if (!Object.keys(fe).length) form.setError("root", { message: e.message });
      }
    }
  });
  const err = form.formState.errors;

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={project ? "Edit project" : "New project"} description={project ? project.reference : "Projects get a reference automatically if you leave it blank."} size="lg">
        <form onSubmit={onSubmit} noValidate className="grid grid-cols-1 gap-4 sm:grid-cols-2">
          {err.root && <div className="sm:col-span-2 rounded-md bg-red-50 px-3 py-2 text-sm text-red-700">{err.root.message}</div>}
          <Field label="Project name" htmlFor="p-name" error={err.name?.message} className="sm:col-span-2">
            <Input id="p-name" {...form.register("name")} aria-invalid={!!err.name} />
          </Field>
          {!project && (
            <Field label="Reference (optional)" htmlFor="p-ref" error={err.reference?.message} hint="e.g. PRJ-2026-0042">
              <Input id="p-ref" {...form.register("reference")} />
            </Field>
          )}
          <Field label="Client" htmlFor="p-client" error={err.client_id?.message}>
            <Select id="p-client" {...form.register("client_id")} aria-invalid={!!err.client_id}>
              <option value="">Select client…</option>
              {(clients.data ?? []).filter((c) => c.is_active || c.id === project?.client_id).map((c) => (
                <option key={c.id} value={c.id}>{c.name}</option>
              ))}
            </Select>
          </Field>
          {isAdmin && (
            <Field label="Project manager" htmlFor="p-pm" error={err.manager_id?.message}>
              <Select id="p-pm" {...form.register("manager_id")}>
                <option value="">Unassigned</option>
                {(users.data ?? []).filter((u) => u.role !== "STAFF").map((u) => (
                  <option key={u.id} value={u.id}>{u.full_name}</option>
                ))}
              </Select>
            </Field>
          )}
          <Field label="Start date" htmlFor="p-start" error={err.start_date?.message}>
            <Input id="p-start" type="date" {...form.register("start_date")} aria-invalid={!!err.start_date} />
          </Field>
          <Field label="Planned completion" htmlFor="p-end" error={err.planned_end_date?.message}>
            <Input id="p-end" type="date" {...form.register("planned_end_date")} aria-invalid={!!err.planned_end_date} />
          </Field>
          <Field label="Status" htmlFor="p-status">
            <Select id="p-status" {...form.register("status")}>
              {["DRAFT", "PLANNED", "ACTIVE", "ON_HOLD", "DELAYED", "COMPLETED", "CANCELLED"].map((s) => (
                <option key={s} value={s}>{humanize(s)}</option>
              ))}
            </Select>
          </Field>
          <Field label="Priority" htmlFor="p-priority">
            <Select id="p-priority" {...form.register("priority")}>
              {["LOW", "NORMAL", "HIGH", "CRITICAL"].map((s) => (
                <option key={s} value={s}>{humanize(s)}</option>
              ))}
            </Select>
          </Field>
          <Field label="Location" htmlFor="p-loc" className="sm:col-span-2">
            <Input id="p-loc" {...form.register("location")} />
          </Field>
          {canFinance && (
            <>
              <Field label="Approved budget" htmlFor="p-budget" error={err.budget?.message}>
                <Input id="p-budget" type="number" step="0.01" min="0" {...form.register("budget")} />
              </Field>
              <Field label="Currency" htmlFor="p-cur" error={err.currency?.message}>
                <Input id="p-cur" maxLength={3} className="uppercase" {...form.register("currency", { setValueAs: (v: string) => v.toUpperCase() })} />
              </Field>
            </>
          )}
          <Field label="Description" htmlFor="p-desc" className="sm:col-span-2">
            <Textarea id="p-desc" rows={4} {...form.register("description")} />
          </Field>
          <DialogFooter className="sm:col-span-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" loading={form.formState.isSubmitting}>{project ? "Save changes" : "Create project"}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
