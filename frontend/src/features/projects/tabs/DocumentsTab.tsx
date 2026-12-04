import { useRef, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Download, Eye, EyeOff, FileText, ImageIcon, LayoutGrid, List, Trash2, Upload } from "lucide-react";
import { api } from "@/lib/api";
import type { DocumentItem, Milestone } from "@/lib/types";
import { useAction } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { Badge, Card, Switch, Table, TBody, TD, TH, THead, TR, Tooltip } from "@/components/ui/misc";
import { EmptyState, QueryState } from "@/components/common";
import { fmtBytes, fmtDate, humanize } from "@/lib/format";
import { useProjectTasks, usePhases } from "./TasksTab";
import type { TabProps } from "../ProjectWorkspace";

const CATEGORIES = ["CONTRACT", "PROPOSAL", "TECHNICAL_DOCUMENT", "INVOICE", "REPORT", "DRAWING", "PHOTOGRAPH", "COMPLETION_CERTIFICATE", "OTHER"];
const ACCEPT = ".pdf,.jpg,.jpeg,.png,.webp,.gif,.docx,.xlsx,.pptx,.doc,.xls,.txt,.csv,.dwg,.dxf,.zip";

export async function openDocument(id: string, inline = true) {
  const r = await api.get<{ url: string }>(`/documents/${id}/download${inline ? "?inline=true" : ""}`);
  window.open(r.url, "_blank", "noopener,noreferrer");
}

function UploadDialog({ open, onOpenChange, projectId }: { open: boolean; onOpenChange: (o: boolean) => void; projectId: string }) {
  const [file, setFile] = useState<File | null>(null);
  const [meta, setMeta] = useState({ title: "", category: "", description: "", phase_id: "", task_id: "", milestone_id: "", client_visible: false });
  const phases = usePhases(projectId);
  const tasks = useProjectTasks(projectId);
  const ms = useQuery({ queryKey: ["project", projectId, "milestones"], queryFn: () => api.get<Milestone[]>(`/projects/${projectId}/milestones`), enabled: open });
  const input = useRef<HTMLInputElement>(null);
  const upload = useAction(
    () => {
      const fd = new FormData();
      Object.entries(meta).forEach(([k, v]) => v !== "" && fd.set(k, String(v)));
      fd.set("file", file!);
      return api.upload<DocumentItem>(`/projects/${projectId}/documents`, fd);
    },
    {
      success: "File uploaded",
      invalidate: [["project", projectId]],
      onSuccess: () => {
        onOpenChange(false);
        setFile(null);
        setMeta({ title: "", category: "", description: "", phase_id: "", task_id: "", milestone_id: "", client_visible: false });
      },
    },
  );
  const set = (k: keyof typeof meta) => (e: React.ChangeEvent<HTMLInputElement | HTMLSelectElement | HTMLTextAreaElement>) => setMeta((m) => ({ ...m, [k]: e.target.value }));
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title="Upload document or photograph" description="PDF, Office, images, drawings (DWG/DXF), CSV, TXT or ZIP. Files are checked for type and stored privately.">
        <div className="grid grid-cols-2 gap-4">
          <div className="col-span-2">
            <input ref={input} type="file" accept={ACCEPT} hidden onChange={(e) => { const f = e.target.files?.[0] ?? null; setFile(f); if (f && !meta.title) setMeta((m) => ({ ...m, title: f.name.replace(/\.[^.]+$/, "") })); }} />
            <button type="button" onClick={() => input.current?.click()} className="flex w-full flex-col items-center justify-center rounded-lg border-2 border-dashed px-4 py-6 text-sm text-muted-foreground hover:border-primary hover:bg-accent cursor-pointer">
              <Upload className="mb-2 h-5 w-5" />
              {file ? <span className="font-medium text-foreground">{file.name} · {fmtBytes(file.size)}</span> : "Choose a file"}
            </button>
          </div>
          <Field label="Title" htmlFor="u-title" className="col-span-2"><Input id="u-title" value={meta.title} onChange={set("title")} /></Field>
          <Field label="Category" htmlFor="u-cat">
            <Select id="u-cat" value={meta.category} onChange={set("category")}>
              <option value="">Auto (photo or other)</option>
              {CATEGORIES.map((c) => <option key={c} value={c}>{humanize(c)}</option>)}
            </Select>
          </Field>
          <Field label="Phase" htmlFor="u-phase">
            <Select id="u-phase" value={meta.phase_id} onChange={set("phase_id")}>
              <option value="">None</option>
              {(phases.data ?? []).map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}
            </Select>
          </Field>
          <Field label="Task" htmlFor="u-task">
            <Select id="u-task" value={meta.task_id} onChange={set("task_id")}>
              <option value="">None</option>
              {(tasks.data?.tasks ?? []).map((t) => <option key={t.id} value={t.id}>{t.title}</option>)}
            </Select>
          </Field>
          <Field label="Milestone deliverable" htmlFor="u-ms">
            <Select id="u-ms" value={meta.milestone_id} onChange={set("milestone_id")}>
              <option value="">None</option>
              {(ms.data ?? []).map((m) => <option key={m.id} value={m.id}>{m.title}</option>)}
            </Select>
          </Field>
          <Field label="Description" htmlFor="u-desc" className="col-span-2"><Textarea id="u-desc" rows={2} value={meta.description} onChange={set("description")} /></Field>
          <label className="col-span-2 flex items-center gap-2 text-sm">
            <Switch checked={meta.client_visible} onCheckedChange={(v) => setMeta((m) => ({ ...m, client_visible: v }))} /> Publish to the client portal now
          </label>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button disabled={!file} loading={upload.isPending} onClick={() => upload.mutate(undefined)}>Upload</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export default function DocumentsTab({ project, perms }: TabProps) {
  const [cat, setCat] = useState("");
  const [vis, setVis] = useState("");
  const [view, setView] = useState<"list" | "grid">("list");
  const [upload, setUpload] = useState(false);
  const [del, setDel] = useState<DocumentItem | null>(null);
  const qs = new URLSearchParams();
  if (cat) qs.set("category", cat);
  if (vis) qs.set("client_visible", vis);
  const q = useQuery({ queryKey: ["project", project.id, "documents", qs.toString()], queryFn: () => api.get<DocumentItem[]>(`/projects/${project.id}/documents?${qs}`) });
  const toggle = useAction((d: DocumentItem) => api.patch(`/documents/${d.id}`, { client_visible: !d.client_visible }), { success: "Visibility updated", invalidate: [["project", project.id]] });
  const remove = useAction((id: string) => api.del(`/documents/${id}`), { success: "Document removed", invalidate: [["project", project.id]], onSuccess: () => setDel(null) });

  return (
    <div>
      <div className="mb-4 flex flex-wrap items-center gap-2">
        <Select className="w-52" value={cat} onChange={(e) => setCat(e.target.value)} aria-label="Category">
          <option value="">All categories</option>
          {CATEGORIES.map((c) => <option key={c} value={c}>{humanize(c)}</option>)}
        </Select>
        <Select className="w-44" value={vis} onChange={(e) => setVis(e.target.value)} aria-label="Visibility">
          <option value="">Any visibility</option>
          <option value="true">Client-visible</option>
          <option value="false">Internal only</option>
        </Select>
        <div className="inline-flex rounded-md border bg-white p-0.5">
          <button aria-label="List view" aria-pressed={view === "list"} onClick={() => setView("list")} className={"rounded p-1.5 cursor-pointer " + (view === "list" ? "bg-muted" : "")}><List className="h-4 w-4" /></button>
          <button aria-label="Grid view" aria-pressed={view === "grid"} onClick={() => setView("grid")} className={"rounded p-1.5 cursor-pointer " + (view === "grid" ? "bg-muted" : "")}><LayoutGrid className="h-4 w-4" /></button>
        </div>
        <div className="flex-1" />
        {perms.manage && <Button onClick={() => setUpload(true)}><Upload /> Upload</Button>}
      </div>
      <QueryState q={q}>
        {(docs) =>
          docs.length === 0 ? (
            <EmptyState icon={FileText} title="No documents" description="Upload contracts, drawings, site photographs and certificates. You decide what the client can see." />
          ) : view === "grid" ? (
            <div className="grid grid-cols-2 gap-4 sm:grid-cols-3 lg:grid-cols-5">
              {docs.map((d) => (
                <Card key={d.id} className="overflow-hidden">
                  <button className="block aspect-[4/3] w-full bg-slate-100 cursor-pointer" onClick={() => openDocument(d.id)}>
                    {d.preview_url ? <img src={d.preview_url} alt={d.title} className="h-full w-full object-cover" loading="lazy" /> : <div className="grid h-full place-items-center text-xs font-semibold uppercase text-slate-400">{d.original_filename.split(".").pop()}</div>}
                  </button>
                  <div className="p-2.5">
                    <div className="truncate text-sm font-medium">{d.title}</div>
                    <div className="flex items-center justify-between text-xs text-muted-foreground">
                      <span>{fmtDate(d.created_at, "d MMM")}</span>
                      {d.client_visible ? <Badge tone="green">Client</Badge> : <Badge tone="outline">Internal</Badge>}
                    </div>
                  </div>
                </Card>
              ))}
            </div>
          ) : (
            <Card>
              <Table>
                <THead>
                  <TR><TH>Document</TH><TH>Category</TH><TH>Size</TH><TH>Uploaded</TH><TH>Visibility</TH><TH /></TR>
                </THead>
                <TBody>
                  {docs.map((d) => (
                    <TR key={d.id}>
                      <TD>
                        <div className="flex items-center gap-3">
                          {d.preview_url ? <img src={d.preview_url} alt="" className="h-9 w-9 rounded object-cover" /> : <div className="grid h-9 w-9 place-items-center rounded bg-slate-100 text-slate-500">{d.content_type.startsWith("image/") ? <ImageIcon className="h-4 w-4" /> : <FileText className="h-4 w-4" />}</div>}
                          <div className="min-w-0">
                            <div className="truncate font-medium">{d.title}</div>
                            <div className="truncate text-xs text-muted-foreground">{d.original_filename}</div>
                          </div>
                        </div>
                      </TD>
                      <TD className="text-sm">{humanize(d.category)}</TD>
                      <TD className="text-sm tabular">{fmtBytes(d.size_bytes)}</TD>
                      <TD className="text-sm">{fmtDate(d.created_at)}<div className="text-xs text-muted-foreground">{d.uploaded_by_name}</div></TD>
                      <TD>{d.client_visible ? <Badge tone="green">Client-visible</Badge> : <Badge tone="outline">Internal</Badge>}</TD>
                      <TD className="text-right whitespace-nowrap">
                        <Tooltip content="Download"><Button size="icon-sm" variant="ghost" aria-label="Download" onClick={() => openDocument(d.id, false)}><Download /></Button></Tooltip>
                        {perms.manage && (
                          <>
                            <Tooltip content={d.client_visible ? "Withdraw from client portal" : "Publish to client portal"}>
                              <Button size="icon-sm" variant="ghost" aria-label="Toggle client visibility" onClick={() => toggle.mutate(d)}>{d.client_visible ? <EyeOff /> : <Eye />}</Button>
                            </Tooltip>
                            <Tooltip content="Remove"><Button size="icon-sm" variant="ghost" aria-label="Remove" onClick={() => setDel(d)}><Trash2 /></Button></Tooltip>
                          </>
                        )}
                      </TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </Card>
          )
        }
      </QueryState>
      <UploadDialog open={upload} onOpenChange={setUpload} projectId={project.id} />
      <ConfirmDialog open={!!del} onOpenChange={(o) => !o && setDel(null)} title={`Remove “${del?.title}”?`} description="The document is removed from the project and the client portal. The file is retained in storage and the removal is recorded in the audit log." confirmLabel="Remove" destructive loading={remove.isPending} onConfirm={() => del && remove.mutate(del.id)} />
    </div>
  );
}
