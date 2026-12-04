import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Megaphone, Pencil, Plus, Send } from "lucide-react";
import { api } from "@/lib/api";
import type { DocumentItem, ProjectUpdate } from "@/lib/types";
import { useAction } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Textarea } from "@/components/ui/input";
import { Badge, Card, Switch } from "@/components/ui/misc";
import { EmptyState, QueryState, StatusBadge } from "@/components/common";
import { fmtDate, fmtDateTime, fmtPct, todayISO } from "@/lib/format";
import type { TabProps } from "../ProjectWorkspace";

export const updateSchema = z
  .object({
    title: z.string().trim().min(1, "Title is required").max(300),
    summary: z.string().max(10000).optional(),
    period_start: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, "Select a date"),
    period_end: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, "Select a date"),
    completed_activities: z.string().max(10000).optional(),
    ongoing_activities: z.string().max(10000).optional(),
    upcoming_activities: z.string().max(10000).optional(),
    challenges: z.string().max(10000).optional(),
    corrective_actions: z.string().max(10000).optional(),
    client_visible: z.boolean(),
  })
  .refine((v) => v.period_end >= v.period_start, { path: ["period_end"], message: "Must be on or after the period start" });
type Out = z.output<typeof updateSchema>;

function UpdateDialog({ open, onOpenChange, projectId, upd }: { open: boolean; onOpenChange: (o: boolean) => void; projectId: string; upd?: ProjectUpdate }) {
  const form = useForm<Out>({ resolver: zodResolver(updateSchema) });
  const [photos, setPhotos] = useState<string[]>([]);
  const imgs = useQuery({ queryKey: ["project", projectId, "documents", "images"], queryFn: () => api.get<DocumentItem[]>(`/projects/${projectId}/documents?images=true`), enabled: open });
  useEffect(() => {
    if (!open) return;
    const d = new Date();
    const start = new Date(d.getTime() - 13 * 86400000).toISOString().slice(0, 10);
    form.reset(upd ? { ...upd } : { title: "", summary: "", period_start: start, period_end: todayISO(), completed_activities: "", ongoing_activities: "", upcoming_activities: "", challenges: "", corrective_actions: "", client_visible: true });
    setPhotos(upd?.photo_ids ?? []);
  }, [open, upd, form]);
  const save = useAction(
    (v: Out & { publish: boolean }) => (upd ? api.patch(`/updates/${upd.id}`, { ...v, photo_ids: photos }) : api.post(`/projects/${projectId}/updates`, { ...v, photo_ids: photos })),
    { success: "Update saved", invalidate: [["project", projectId]], onSuccess: () => onOpenChange(false) },
  );
  const err = form.formState.errors;
  const ta = (name: keyof Out, label: string) => (
    <Field label={label} htmlFor={"u-" + name} className="col-span-2"><Textarea id={"u-" + name} rows={2} {...form.register(name)} /></Field>
  );
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={upd ? "Edit project update" : "New project update"} description="Progress at publication is captured automatically from the progress engine." size="lg">
        <form noValidate className="grid grid-cols-2 gap-4" onSubmit={(e) => e.preventDefault()}>
          <Field label="Title" htmlFor="u-title" error={err.title?.message} className="col-span-2"><Input id="u-title" {...form.register("title")} placeholder="e.g. Fortnightly update #4" /></Field>
          <Field label="Period start" htmlFor="u-ps" error={err.period_start?.message}><Input id="u-ps" type="date" {...form.register("period_start")} /></Field>
          <Field label="Period end" htmlFor="u-pe" error={err.period_end?.message}><Input id="u-pe" type="date" {...form.register("period_end")} /></Field>
          {ta("summary", "Summary")}
          {ta("completed_activities", "Completed activities")}
          {ta("ongoing_activities", "Ongoing activities")}
          {ta("upcoming_activities", "Upcoming activities")}
          {ta("challenges", "Challenges")}
          {ta("corrective_actions", "Corrective actions")}
          <div className="col-span-2">
            <div className="mb-2 text-sm font-medium">Photographs</div>
            {(imgs.data ?? []).length === 0 ? <p className="text-xs text-muted-foreground">Upload photographs in the Documents tab to attach them.</p> : (
              <div className="grid grid-cols-4 gap-2 sm:grid-cols-6">
                {imgs.data!.map((d) => {
                  const on = photos.includes(d.id);
                  return (
                    <button type="button" key={d.id} onClick={() => setPhotos((p) => (on ? p.filter((x) => x !== d.id) : [...p, d.id]))} className={"relative aspect-square overflow-hidden rounded-md ring-2 cursor-pointer " + (on ? "ring-primary" : "ring-transparent opacity-70 hover:opacity-100")} aria-pressed={on} title={d.title}>
                      {d.preview_url && <img src={d.preview_url} alt={d.title} className="h-full w-full object-cover" />}
                    </button>
                  );
                })}
              </div>
            )}
            <p className="mt-1 text-xs text-muted-foreground">Selected photos are published to the client with a client-visible update.</p>
          </div>
          <label className="col-span-2 flex items-center gap-2 text-sm"><Switch checked={form.watch("client_visible")} onCheckedChange={(v) => form.setValue("client_visible", v)} /> Client-facing update (shown in the portal when published)</label>
          <DialogFooter className="col-span-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            {upd?.status !== "PUBLISHED" && <Button type="button" variant="secondary" loading={save.isPending} onClick={form.handleSubmit((v) => save.mutate({ ...v, publish: false }))}>Save draft</Button>}
            <Button type="button" loading={save.isPending} onClick={form.handleSubmit((v) => save.mutate({ ...v, publish: true }))}>{upd?.status === "PUBLISHED" ? "Save changes" : <><Send /> Publish</>}</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export default function UpdatesTab({ project, perms }: TabProps) {
  const q = useQuery({ queryKey: ["project", project.id, "updates"], queryFn: () => api.get<ProjectUpdate[]>(`/projects/${project.id}/updates`) });
  const [dlg, setDlg] = useState<{ open: boolean; upd?: ProjectUpdate }>({ open: false });
  const section = (label: string, v: string) => v && (
    <div>
      <div className="text-xs font-semibold uppercase tracking-wide text-muted-foreground">{label}</div>
      <p className="mt-0.5 whitespace-pre-line text-sm text-slate-700">{v}</p>
    </div>
  );
  return (
    <div>
      <div className="mb-4 flex justify-end">{perms.manage && <Button onClick={() => setDlg({ open: true })}><Plus /> New update</Button>}</div>
      <QueryState q={q}>
        {(ups) =>
          ups.length === 0 ? (
            <EmptyState icon={Megaphone} title="No project updates" description="Publish periodic updates describing progress, challenges and next steps." />
          ) : (
            <div className="space-y-4">
              {ups.map((u) => (
                <Card key={u.id} className="p-5">
                  <div className="flex items-start justify-between gap-3">
                    <div>
                      <div className="flex flex-wrap items-center gap-2">
                        <h3 className="font-semibold">{u.title}</h3>
                        <StatusBadge status={u.status} />
                        {u.client_visible ? <Badge tone="blue">Client-facing</Badge> : <Badge tone="outline">Internal</Badge>}
                      </div>
                      <p className="mt-0.5 text-xs text-muted-foreground">{fmtDate(u.period_start)} – {fmtDate(u.period_end)} · {u.author_name} · progress {fmtPct(u.progress_snapshot)}{u.published_at && ` · published ${fmtDateTime(u.published_at)}`}</p>
                    </div>
                    {perms.manage && <Button size="sm" variant="outline" onClick={() => setDlg({ open: true, upd: u })}><Pencil /> {u.status === "DRAFT" ? "Edit / publish" : "Edit"}</Button>}
                  </div>
                  <div className="mt-4 grid gap-4 md:grid-cols-2">
                    {section("Summary", u.summary)}
                    {section("Completed", u.completed_activities)}
                    {section("Ongoing", u.ongoing_activities)}
                    {section("Upcoming", u.upcoming_activities)}
                    {section("Challenges", u.challenges)}
                    {section("Corrective actions", u.corrective_actions)}
                  </div>
                  {(u.photos ?? []).length > 0 && (
                    <div className="mt-4 flex gap-2 overflow-x-auto">
                      {u.photos!.map((p) => p.preview_url && <img key={p.id} src={p.preview_url} alt={p.title} className="h-24 w-32 shrink-0 rounded-md object-cover" />)}
                    </div>
                  )}
                </Card>
              ))}
            </div>
          )
        }
      </QueryState>
      <UpdateDialog open={dlg.open} onOpenChange={(o) => setDlg((d) => ({ ...d, open: o }))} projectId={project.id} upd={dlg.upd} />
    </div>
  );
}
