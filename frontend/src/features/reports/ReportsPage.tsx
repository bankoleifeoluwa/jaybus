import { Link } from "react-router-dom";
import { useQuery } from "@tanstack/react-query";
import { Download, FileText } from "lucide-react";
import { api } from "@/lib/api";
import type { Project, Report } from "@/lib/types";
import { Button } from "@/components/ui/button";
import { Badge, Card, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, PageHeader, QueryState } from "@/components/common";
import { fmtBytes, fmtDate, fmtDateTime } from "@/lib/format";
import { downloadReport } from "@/features/projects/tabs/ReportsTab";

export default function ReportsPage() {
  const q = useQuery({ queryKey: ["reports"], queryFn: () => api.get<Report[]>("/reports") });
  const projects = useQuery({ queryKey: ["projects", "names"], queryFn: async () => (await api.list<Project>("/projects?page_size=200&include_archived=true")).items });
  const name = new Map((projects.data ?? []).map((p) => [p.id, p.name]));
  return (
    <div>
      <PageHeader title="Reports" description="Generated PDF progress reports across your projects. Generate new reports from a project's Reports tab." />
      <QueryState q={q}>
        {(rs) =>
          rs.length === 0 ? <EmptyState icon={FileText} title="No reports yet" description="Open a project and use Reports → Generate report." /> : (
            <Card>
              <Table>
                <THead><TR><TH>Report</TH><TH>Project</TH><TH>Period</TH><TH>Generated</TH><TH>Client</TH><TH /></TR></THead>
                <TBody>
                  {rs.map((r) => (
                    <TR key={r.id}>
                      <TD className="font-medium">{r.title}<div className="text-xs font-normal text-muted-foreground">{fmtBytes(r.size_bytes)}</div></TD>
                      <TD className="text-sm"><Link className="hover:underline" to={`/projects/${r.project_id}/reports`}>{name.get(r.project_id) ?? "Project"}</Link></TD>
                      <TD className="text-sm">{fmtDate(r.period_start)} – {fmtDate(r.period_end)}</TD>
                      <TD className="text-sm">{fmtDateTime(r.created_at)}<div className="text-xs text-muted-foreground">{r.generated_by_name}</div></TD>
                      <TD>{r.client_visible ? <Badge tone="green">Published</Badge> : <Badge tone="outline">Internal</Badge>}</TD>
                      <TD className="text-right"><Button size="sm" variant="ghost" onClick={() => downloadReport(r.id)}><Download /> PDF</Button></TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </Card>
          )
        }
      </QueryState>
    </div>
  );
}
