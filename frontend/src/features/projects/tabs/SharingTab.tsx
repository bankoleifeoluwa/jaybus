import { useEffect, useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { toast } from "sonner";
import { Ban, Check, Copy, History, KeyRound, Link2, Plus, RefreshCw, Settings2, ShieldCheck } from "lucide-react";
import { api } from "@/lib/api";
import type { AccessLog, ShareLink } from "@/lib/types";
import { EMAIL_OFF_NOTICE, useAction, useEmailEnabled } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input } from "@/components/ui/input";
import { Badge, Card, SwitchRow, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, QueryState } from "@/components/common";
import { fmtDateTime, fmtRelative, humanize } from "@/lib/format";
import type { TabProps } from "../ProjectWorkspace";

const PERMS: [keyof ShareLink, string, string][] = [
  ["can_view_overview", "Project overview", "Status, dates and overall progress"],
  ["can_view_schedule", "Gantt chart & timeline", "Client-visible tasks, dependencies and baseline"],
  ["can_view_milestones", "Milestones", "Client-visible milestones and deliverables"],
  ["can_approve_milestones", "Approve milestones", "Allow this link to approve or reject milestones awaiting approval"],
  ["can_view_updates", "Project updates", "Published client-facing updates"],
  ["can_view_photos", "Photographs", "Client-visible site photographs"],
  ["can_view_documents", "Documents", "Published documents (downloads use short-lived signed links)"],
  ["can_view_reports", "Progress reports", "Published PDF reports"],
  ["can_view_budget", "Budget", "Approved budget, spend and utilisation (off by default)"],
];
const NOTIFY: [keyof ShareLink, string][] = [
  ["notify_milestones", "Milestones completed / awaiting approval"],
  ["notify_progress", "Significant progress changes"],
  ["notify_delays", "Project delays"],
  ["notify_updates", "New project updates"],
  ["notify_documents", "New documents and photographs"],
  ["notify_reports", "New reports"],
];
const DEFAULTS: Partial<ShareLink> = {
  label: "", notify_email: "", can_view_overview: true, can_view_schedule: true, can_view_milestones: true, can_approve_milestones: false, can_view_updates: true,
  can_view_photos: true, can_view_documents: true, can_view_reports: true, can_view_budget: false, notify_milestones: true, notify_progress: true, notify_delays: true,
  notify_updates: true, notify_documents: true, notify_reports: true,
};

function LinkDialog({ open, onOpenChange, projectId, link, onCreated }: { open: boolean; onOpenChange: (o: boolean) => void; projectId: string; link?: ShareLink; onCreated: (url: string) => void }) {
  const [v, setV] = useState<Partial<ShareLink>>(DEFAULTS);
  const [password, setPassword] = useState("");
  const [clearPassword, setClearPassword] = useState(false);
  const [expires, setExpires] = useState("");
  const emailEnabled = useEmailEnabled();
  useEffect(() => {
    if (!open) return;
    setV(link ? { ...link } : DEFAULTS);
    setPassword("");
    setClearPassword(false);
    setExpires(link?.expires_at ? link.expires_at.slice(0, 10) : "");
  }, [open, link]);
  const save = useAction(
    () => {
      const body: Record<string, unknown> = {};
      [...PERMS.map((p) => p[0]), ...NOTIFY.map((n) => n[0]), "label", "notify_email"].forEach((k) => (body[k] = v[k as keyof ShareLink]));
      if (password) body.password = password;
      if (clearPassword) body.clear_password = true;
      if (expires) body.expires_at = new Date(expires + "T23:59:59").toISOString();
      else if (link?.expires_at) body.clear_expiry = true;
      return link ? api.patch<unknown>(`/share-links/${link.id}`, body) : api.post<unknown>(`/projects/${projectId}/share-links`, body);
    },
    {
      success: link ? "Link updated" : "Link created",
      invalidate: [["project", projectId, "share-links"]],
      onSuccess: (r) => {
        onOpenChange(false);
        if (!link) onCreated((r as { url: string }).url);
      },
    },
  );
  const set = (k: keyof ShareLink) => (val: boolean) => setV((s) => ({ ...s, [k]: val, ...(k === "can_view_milestones" && !val ? { can_approve_milestones: false } : {}) }));
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={link ? "Client link settings" : "New client link"} description="Clients open the link without an account. The server enforces every permission below." size="lg">
        <div className="grid gap-6 md:grid-cols-2">
          <div className="space-y-4">
            <Field label="Label" htmlFor="l-label" hint="For your reference, e.g. “Client PMO”."><Input id="l-label" value={v.label ?? ""} onChange={(e) => setV((s) => ({ ...s, label: e.target.value }))} /></Field>
            <Field label="Expires on (optional)" htmlFor="l-exp"><Input id="l-exp" type="date" value={expires} min={new Date(Date.now() + 86400000).toISOString().slice(0, 10)} onChange={(e) => setExpires(e.target.value)} /></Field>
            <Field label={link?.has_password ? "Change password (optional)" : "Password (optional)"} htmlFor="l-pw" hint="8+ characters. Share it separately from the link.">
              <Input id="l-pw" type="password" autoComplete="new-password" value={password} onChange={(e) => setPassword(e.target.value)} />
            </Field>
            {link?.has_password && <label className="flex items-center gap-2 text-sm"><input type="checkbox" checked={clearPassword} onChange={(e) => setClearPassword(e.target.checked)} /> Remove password</label>}
            <Field label="Notification email (optional)" htmlFor="l-email" hint="Receives emails for the events selected below.">
              <Input id="l-email" type="email" value={v.notify_email ?? ""} onChange={(e) => setV((s) => ({ ...s, notify_email: e.target.value }))} />
            </Field>
            {!emailEnabled && <p role="status" className="rounded-md border border-amber-200 bg-amber-50 px-3 py-2 text-xs text-amber-900">{EMAIL_OFF_NOTICE}</p>}
            {v.notify_email && (
              <div className="divide-y rounded-lg border px-3">
                {NOTIFY.map(([k, label]) => <SwitchRow key={k} id={"n-" + k} label={label} checked={!!v[k]} onCheckedChange={set(k)} />)}
              </div>
            )}
          </div>
          <div>
            <div className="mb-1 text-sm font-medium">Visible sections</div>
            <div className="divide-y rounded-lg border px-3">
              {PERMS.map(([k, label, desc]) => (
                <SwitchRow key={k} id={"p-" + k} label={label} description={desc} checked={!!v[k]} onCheckedChange={set(k)} disabled={k === "can_approve_milestones" && !v.can_view_milestones} />
              ))}
            </div>
            <p className="mt-2 text-xs text-muted-foreground">Internal comments, employee details, audit history, private documents and unpublished content are never exposed through client links.</p>
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button loading={save.isPending} onClick={() => save.mutate(undefined)}>{link ? "Save settings" : "Create link"}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function CopyLink({ url, onClose }: { url: string | null; onClose: () => void }) {
  const [copied, setCopied] = useState(false);
  return (
    <Dialog open={!!url} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title="Client link ready" description="Copy it now — for security the full link is shown only once. You can regenerate it later, which invalidates this one.">
        <div className="flex gap-2">
          <Input readOnly value={url ?? ""} onFocus={(e) => e.target.select()} aria-label="Client link" className="font-mono text-xs" />
          <Button onClick={() => { navigator.clipboard.writeText(url ?? ""); setCopied(true); toast.success("Link copied"); }}>{copied ? <Check /> : <Copy />} Copy</Button>
        </div>
        <p className="mt-3 flex items-start gap-2 text-xs text-muted-foreground"><ShieldCheck className="h-4 w-4 shrink-0 text-emerald-600" /> The secret is in the part after “#”, which browsers never send to servers. Only a hash is stored on our side.</p>
        <DialogFooter><Button onClick={onClose}>Done</Button></DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function AccessLogDialog({ link, onClose }: { link: ShareLink | null; onClose: () => void }) {
  const q = useQuery({ queryKey: ["share-link", link?.id, "logs"], queryFn: () => api.get<AccessLog[]>(`/share-links/${link!.id}/access-logs`), enabled: !!link });
  return (
    <Dialog open={!!link} onOpenChange={(o) => !o && onClose()}>
      <DialogContent title="Access history" description={link?.label || "Client link"} size="lg">
        <QueryState q={q}>
          {(logs) => logs.length === 0 ? <p className="py-6 text-center text-sm text-muted-foreground">This link has not been used yet.</p> : (
            <Table>
              <THead><TR><TH>When</TH><TH>Event</TH><TH>Detail</TH><TH>IP</TH></TR></THead>
              <TBody>
                {logs.map((l) => (
                  <TR key={l.id}>
                    <TD className="text-sm whitespace-nowrap">{fmtDateTime(l.created_at)}</TD>
                    <TD><Badge tone={l.event.includes("FAIL") || l.event.includes("DENIED") ? "red" : l.event.includes("SUCCESS") || l.event.includes("APPROVED") ? "green" : "neutral"}>{humanize(l.event)}</Badge></TD>
                    <TD className="max-w-xs truncate text-sm" title={l.user_agent}>{l.detail || "—"}</TD>
                    <TD className="text-sm tabular">{l.ip}</TD>
                  </TR>
                ))}
              </TBody>
            </Table>
          )}
        </QueryState>
      </DialogContent>
    </Dialog>
  );
}

export default function SharingTab({ project, perms }: TabProps) {
  const q = useQuery({ queryKey: ["project", project.id, "share-links"], queryFn: () => api.get<ShareLink[]>(`/projects/${project.id}/share-links`) });
  const [dlg, setDlg] = useState<{ open: boolean; link?: ShareLink }>({ open: false });
  const [newUrl, setNewUrl] = useState<string | null>(null);
  const [revoke, setRevoke] = useState<ShareLink | null>(null);
  const [regen, setRegen] = useState<ShareLink | null>(null);
  const [logs, setLogs] = useState<ShareLink | null>(null);
  const inv = [["project", project.id, "share-links"]];
  const doRevoke = useAction((id: string) => api.del(`/share-links/${id}`), { success: "Link revoked — it no longer grants access", invalidate: inv, onSuccess: () => setRevoke(null) });
  const doRegen = useAction((id: string) => api.post<{ url: string }>(`/share-links/${id}/regenerate`), { invalidate: inv, onSuccess: (r) => { setRegen(null); setNewUrl(r.url); } });
  const enabled = (l: ShareLink) => PERMS.filter(([k]) => l[k]).map(([, label]) => label);

  return (
    <div>
      <div className="mb-4 flex items-start justify-between gap-4">
        <p className="max-w-2xl text-sm text-muted-foreground">Give clients secure, read-only access to this project without an account. Each link has its own permissions, optional password and expiry, and can be revoked instantly.</p>
        {perms.manage && <Button onClick={() => setDlg({ open: true })}><Plus /> New client link</Button>}
      </div>
      <QueryState q={q}>
        {(links) =>
          links.length === 0 ? (
            <EmptyState icon={Link2} title="No client links" description="Create a link to give the client a live project portal." />
          ) : (
            <div className="space-y-3">
              {links.map((l) => (
                <Card key={l.id} className={"p-4 " + (!l.active ? "bg-slate-50" : "")}>
                  <div className="flex flex-col gap-3 md:flex-row md:items-start md:justify-between">
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        <span className="font-medium">{l.label || "Client link"}</span>
                        {l.revoked_at ? <Badge tone="red">Revoked</Badge> : l.active ? <Badge tone="green">Active</Badge> : <Badge tone="amber">Expired</Badge>}
                        {l.has_password && <Badge tone="outline"><KeyRound className="h-3 w-3" /> Password</Badge>}
                        {l.notify_email && <Badge tone="outline">Emails {l.notify_email}</Badge>}
                      </div>
                      <p className="mt-1 text-xs text-muted-foreground">
                        Created {fmtDateTime(l.created_at)} · {l.expires_at ? `expires ${fmtDateTime(l.expires_at)}` : "no expiry"} · used {l.use_count} time(s){l.last_used_at && `, last ${fmtRelative(l.last_used_at)}`}
                        {l.revoked_at && ` · revoked ${fmtDateTime(l.revoked_at)}`}
                      </p>
                      <div className="mt-2 flex flex-wrap gap-1">{enabled(l).map((e) => <span key={e} className="rounded bg-slate-100 px-1.5 py-0.5 text-xs text-slate-600">{e}</span>)}</div>
                    </div>
                    <div className="flex shrink-0 flex-wrap gap-1.5">
                      <Button size="sm" variant="ghost" onClick={() => setLogs(l)}><History /> Access log</Button>
                      {perms.manage && !l.revoked_at && (
                        <>
                          <Button size="sm" variant="ghost" onClick={() => setDlg({ open: true, link: l })}><Settings2 /> Settings</Button>
                          <Button size="sm" variant="ghost" onClick={() => setRegen(l)}><RefreshCw /> Regenerate</Button>
                        </>
                      )}
                      {perms.archive && !l.revoked_at && <Button size="sm" variant="outline" className="text-destructive" onClick={() => setRevoke(l)}><Ban /> Revoke</Button>}
                    </div>
                  </div>
                </Card>
              ))}
            </div>
          )
        }
      </QueryState>
      <LinkDialog open={dlg.open} onOpenChange={(o) => setDlg((d) => ({ ...d, open: o }))} projectId={project.id} link={dlg.link} onCreated={setNewUrl} />
      <CopyLink url={newUrl} onClose={() => setNewUrl(null)} />
      <AccessLogDialog link={logs} onClose={() => setLogs(null)} />
      <ConfirmDialog open={!!revoke} onOpenChange={(o) => !o && setRevoke(null)} title="Revoke this client link?" description="Access stops immediately, including for anyone currently viewing the portal. This cannot be undone — create a new link to restore access." confirmLabel="Revoke link" destructive loading={doRevoke.isPending} onConfirm={() => revoke && doRevoke.mutate(revoke.id)} />
      <ConfirmDialog open={!!regen} onOpenChange={(o) => !o && setRegen(null)} title="Regenerate link?" description="A new secret link is issued with the same settings. The current link and any open portal sessions stop working." confirmLabel="Regenerate" loading={doRegen.isPending} onConfirm={() => regen && doRegen.mutate(regen.id)} />
    </div>
  );
}
