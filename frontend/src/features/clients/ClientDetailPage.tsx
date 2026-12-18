import { useState } from "react";
import { Link, useParams } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { ChevronLeft, Pencil } from "lucide-react";
import { api } from "@/lib/api";
import type { Client, Project } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Badge, Card, CardContent, CardHeader, CardTitle, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { DefinitionList, EmptyState, PageHeader, ProgressBar, QueryState, StatusBadge } from "@/components/common";
import { fmtDate, fmtPct } from "@/lib/format";
import { ClientDialog } from "./ClientsPage";

export default function ClientDetailPage() {
  const { id = "" } = useParams();
  const [edit, setEdit] = useState(false);
  const q = useQuery({ queryKey: ["client", id], queryFn: () => api.get<Client>(`/clients/${id}`) });
  const pq = useQuery({ queryKey: ["client", id, "projects"], queryFn: async () => (await api.list<Project>(`/clients/${id}/projects`)).items });
  return (
    <QueryState q={q}>
      {(c) => (
        <div>
          <Link to="/clients" className="mb-3 inline-flex items-center gap-1 text-xs font-medium text-muted-foreground hover:text-foreground"><ChevronLeft className="h-3.5 w-3.5" /> Clients</Link>
          <PageHeader title={c.name} actions={<Button variant="outline" onClick={() => setEdit(true)}><Pencil /> Edit</Button>} />
          <div className="grid gap-6 lg:grid-cols-3">
            <Card>
              <CardHeader><CardTitle>Contact persons</CardTitle></CardHeader>
              <CardContent>
                {(c.contacts ?? []).length === 0 ? (
                  <p className="mb-4 text-sm text-muted-foreground">This client has no contact person yet. Use Edit to add one (at least one is required).</p>
                ) : (
                  <ul className="mb-5 divide-y rounded-lg border">
                    {c.contacts!.map((k, i) => (
                      <li key={k.id ?? i} className="px-3 py-2.5 text-sm">
                        <div className="flex items-center gap-2 font-medium">{k.name}{k.is_primary && <Badge tone="blue">Primary</Badge>}</div>
                        {k.role && <div className="text-xs text-muted-foreground">{k.role}</div>}
                        {k.email && <div><a className="text-primary hover:underline" href={`mailto:${k.email}`}>{k.email}</a></div>}
                        {k.phone && <div className="text-slate-600">{k.phone}</div>}
                      </li>
                    ))}
                  </ul>
                )}
                <DefinitionList className="sm:grid-cols-1" items={[["Address", c.address], ["Internal notes", c.notes]]} />
              </CardContent>
            </Card>
            <Card className="lg:col-span-2">
              <CardHeader><CardTitle>Projects</CardTitle></CardHeader>
              <QueryState q={pq}>
                {(ps) => ps.length === 0 ? <CardContent><EmptyState title="No projects for this client yet" /></CardContent> : (
                  <Table>
                    <THead><TR><TH>Project</TH><TH>Status</TH><TH className="w-44">Progress</TH><TH>Planned finish</TH></TR></THead>
                    <TBody>
                      {ps.map((p) => (
                        <TR key={p.id}>
                          <TD><Link to={`/projects/${p.id}`} className="font-medium hover:underline">{p.name}</Link><div className="text-xs text-muted-foreground">{p.reference}</div></TD>
                          <TD><StatusBadge status={p.status} /></TD>
                          <TD><div className="flex items-center gap-2"><ProgressBar value={p.published_progress} size="sm" /><span className="text-xs tabular">{fmtPct(p.published_progress, 0)}</span></div></TD>
                          <TD className="text-sm">{fmtDate(p.planned_end_date)}</TD>
                        </TR>
                      ))}
                    </TBody>
                  </Table>
                )}
              </QueryState>
            </Card>
          </div>
          <ClientDialog open={edit} onOpenChange={setEdit} client={c} />
        </div>
      )}
    </QueryState>
  );
}
