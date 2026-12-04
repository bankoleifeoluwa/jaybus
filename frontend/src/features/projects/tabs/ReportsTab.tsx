import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Download, Eye, EyeOff, FileText, Plus } from "lucide-react";
import { api } from "@/lib/api";
import type { Report } from "@/lib/types";
import { useAction } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input } from "@/components/ui/input";
import { Badge, Card, Switch, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, QueryState } from "@/components/common";
import { fmtBytes, fmtDate, fmtDateTime, todayISO } from "@/lib/format";
import type { TabProps } from "../ProjectWorkspace";

export const reportSchema = z
  .object({
    title: z.string().max(300).optional(),
    period_start: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, "Select a date"),
    period_end: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, "Select a date"),
    client_visible: z.boolean(),
    include_budget: z.boolean(),
  })
  .refine((v) => v.period_end >= v.period_start, { path: ["period_end"], message: "Must be on or after the period start" });
type Out = z.output<typeof reportSchema>;

export async function downloadReport(id: string) {
  const r = await api.get<{ url: string }>(`/reports/${id}/download`);
  window.open(r.url, "_blank", "noopener,noreferrer");
}

export default function ReportsTab({ project, perms }: TabProps) {
  const q = useQuery({ queryKey: ["project", project.id, "reports"], queryFn: () => api.get<Report[]>(`/projects/${project.id}/reports`) });
  const [open, setOpen] = useState(false);
  const monthStart = todayISO().slice(0, 8) + "01";
  const form = useForm<Out>({ resolver: zodResolver(reportSchema), defaultValues: { title: "", period_start: monthStart, period_end: todayISO(), client_visible: false, include_budget: false } });
  const gen = useAction((v: Out) => api.post<Report>(`/projects/${project.id}/reports`, v), {
    success: "Report generated",
    invalidate: [["project", project.id], ["reports"]],
    onSuccess: () => setOpen(false),
  });
  const vis = useAction((r: Report) => api.patch(`/reports/${r.id}`, { client_visible: !r.client_visible }), { success: "Report visibility updated", invalidate: [["project", project.id], ["reports"]] });
  const err = form.formState.errors;
  const clientVisible = form.watch("client_visible");

  return (
    <div>
      <div className="mb-4 flex items-center justify-between">
        <p className="text-sm text-muted-foreground">PDF progress reports are generated from live project data — progress, milestones, completed and outstanding work, challenges and photographs.</p>
        {perms.manage && <Button onClick={() => setOpen(true)}><Plus /> Generate report</Button>}
      </div>
      <QueryState q={q}>
        {(rs) =>
          rs.length === 0 ? (
            <EmptyState icon={FileText} title="No reports yet" description="Generate a branded PDF progress report for any reporting period." />
          ) : (
            <Card>
              <Table>
                <THead><TR><TH>Report</TH><TH>Period</TH><TH>Generated</TH><TH>Size</TH><TH>Client</TH><TH /></TR></THead>
                <TBody>
                  {rs.map((r) => (
                    <TR key={r.id}>
                      <TD className="font-medium">{r.title}</TD>
                      <TD className="text-sm">{fmtDate(r.period_start)} – {fmtDate(r.period_end)}</TD>
                      <TD className="text-sm">{fmtDateTime(r.created_at)}<div className="text-xs text-muted-foreground">{r.generated_by_name}</div></TD>
                      <TD className="text-sm tabular">{fmtBytes(r.size_bytes)}</TD>
                      <TD>{r.client_visible ? <Badge tone="green">Published</Badge> : <Badge tone="outline">Internal</Badge>}</TD>
                      <TD className="text-right whitespace-nowrap">
                        <Button size="sm" variant="ghost" onClick={() => downloadReport(r.id)}><Download /> PDF</Button>
                        {perms.manage && <Button size="sm" variant="ghost" onClick={() => vis.mutate(r)}>{r.client_visible ? <><EyeOff /> Withdraw</> : <><Eye /> Publish</>}</Button>}
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </Card>
          )
        }
      </QueryState>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent title="Generate progress report">
          <form onSubmit={form.handleSubmit((v) => gen.mutate(v))} noValidate className="grid grid-cols-2 gap-4">
            <Field label="Title (optional)" htmlFor="r-title" className="col-span-2" hint="Defaults to “Progress Report — Month Year”."><Input id="r-title" {...form.register("title")} /></Field>
            <Field label="Period start" htmlFor="r-ps" error={err.period_start?.message}><Input id="r-ps" type="date" {...form.register("period_start")} /></Field>
            <Field label="Period end" htmlFor="r-pe" error={err.period_end?.message}><Input id="r-pe" type="date" {...form.register("period_end")} /></Field>
            <label className="col-span-2 flex items-center gap-2 text-sm"><Switch checked={clientVisible} onCheckedChange={(v) => { form.setValue("client_visible", v); if (v) form.setValue("include_budget", false); }} /> Client report (only client-visible content; published to the portal)</label>
            {perms.finance && !clientVisible && (
              <label className="col-span-2 flex items-center gap-2 text-sm"><Switch checked={form.watch("include_budget")} onCheckedChange={(v) => form.setValue("include_budget", v)} /> Include internal budget section</label>
            )}
            <DialogFooter className="col-span-2">
              <Button type="button" variant="outline" onClick={() => setOpen(false)}>Cancel</Button>
              <Button type="submit" loading={gen.isPending}>Generate PDF</Button>
            </DialogFooter>
          </form>
        </DialogContent>
      </Dialog>
    </div>
  );
}
