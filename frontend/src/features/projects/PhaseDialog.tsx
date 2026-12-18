import { useEffect } from "react";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { api } from "@/lib/api";
import type { Phase } from "@/lib/types";
import { useAction } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { humanize } from "@/lib/format";

export const phaseSchema = z
  .object({
    name: z.string().trim().min(1, "Name is required").max(200),
    description: z.string().max(5000).optional(),
    sequence: z.coerce.number().int(),
    start_date: z.string().optional(),
    end_date: z.string().optional(),
    weight: z.coerce.number({ message: "Enter a weight" }).min(0, "Weight cannot be negative").max(10000),
    status: z.enum(["NOT_STARTED", "IN_PROGRESS", "COMPLETED", "ON_HOLD", "CANCELLED"]),
  })
  .refine((v) => !v.start_date || !v.end_date || v.end_date >= v.start_date, { path: ["end_date"], message: "Must be on or after the start date" });
type In = z.input<typeof phaseSchema>;
type Out = z.output<typeof phaseSchema>;

export function PhaseDialog({ open, onOpenChange, projectId, phase, nextSeq }: { open: boolean; onOpenChange: (o: boolean) => void; projectId: string; phase?: Phase; nextSeq: number }) {
  const form = useForm<In, unknown, Out>({ resolver: zodResolver(phaseSchema) });
  useEffect(() => {
    if (open)
      form.reset(phase ? { ...phase, start_date: phase.start_date ?? "", end_date: phase.end_date ?? "", status: phase.status as Out["status"] } : { name: "", description: "", sequence: nextSeq, start_date: "", end_date: "", weight: 1, status: "NOT_STARTED" });
  }, [open, phase, nextSeq, form]);
  const save = useAction(
    (v: Out) => {
      const body: Record<string, unknown> = { ...v };
      if (!v.start_date) delete body.start_date;
      if (!v.end_date) delete body.end_date;
      if (phase && !v.start_date && !v.end_date && (phase.start_date || phase.end_date)) body.clear_dates = true;
      return phase ? api.patch(`/phases/${phase.id}`, body) : api.post(`/projects/${projectId}/phases`, body);
    },
    { success: phase ? "Phase updated" : "Phase created", invalidate: [["project", projectId]], onSuccess: () => onOpenChange(false) },
  );
  const err = form.formState.errors;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={phase ? "Edit phase" : "New phase"}>
        <form onSubmit={form.handleSubmit((v) => save.mutate(v))} noValidate className="grid grid-cols-2 gap-4">
          <Field label="Name" htmlFor="ph-name" error={err.name?.message} className="col-span-2">
            <Input id="ph-name" {...form.register("name")} />
          </Field>
          <Field label="Weight" htmlFor="ph-weight" error={err.weight?.message} hint="Influence on overall project progress.">
            <Input id="ph-weight" type="number" step="1" min={0} {...form.register("weight")} />
          </Field>
          <Field label="Order" htmlFor="ph-seq">
            <Input id="ph-seq" type="number" {...form.register("sequence")} />
          </Field>
          <Field label="Start date" htmlFor="ph-start">
            <Input id="ph-start" type="date" {...form.register("start_date")} />
          </Field>
          <Field label="End date" htmlFor="ph-end" error={err.end_date?.message}>
            <Input id="ph-end" type="date" {...form.register("end_date")} />
          </Field>
          <Field label="Status" htmlFor="ph-status" className="col-span-2">
            <Select id="ph-status" {...form.register("status")}>
              {["NOT_STARTED", "IN_PROGRESS", "COMPLETED", "ON_HOLD", "CANCELLED"].map((s) => (
                <option key={s} value={s}>{humanize(s)}</option>
              ))}
            </Select>
          </Field>
          <Field label="Description" htmlFor="ph-desc" className="col-span-2">
            <Textarea id="ph-desc" {...form.register("description")} />
          </Field>
          <DialogFooter className="col-span-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" loading={save.isPending}>Save phase</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
