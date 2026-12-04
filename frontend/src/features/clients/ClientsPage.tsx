import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Building2, Plus, Search } from "lucide-react";
import { api } from "@/lib/api";
import type { Client } from "@/lib/types";
import { useAction } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Textarea } from "@/components/ui/input";
import { Badge, Card, Switch, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, PageHeader, QueryState } from "@/components/common";

export const clientSchema = z.object({
  name: z.string().trim().min(1, "Client name is required").max(200),
  contact_name: z.string().max(200).optional(),
  contact_email: z.union([z.literal(""), z.string().email("Enter a valid email address")]).optional(),
  contact_phone: z.string().max(50).optional(),
  address: z.string().max(1000).optional(),
  notes: z.string().max(5000).optional(),
  is_active: z.boolean(),
});
type Out = z.output<typeof clientSchema>;

export function ClientDialog({ open, onOpenChange, client }: { open: boolean; onOpenChange: (o: boolean) => void; client?: Client }) {
  const form = useForm<Out>({ resolver: zodResolver(clientSchema) });
  useEffect(() => {
    if (open) form.reset(client ? { ...client } : { name: "", contact_name: "", contact_email: "", contact_phone: "", address: "", notes: "", is_active: true });
  }, [open, client, form]);
  const save = useAction((v: Out) => (client ? api.patch(`/clients/${client.id}`, v) : api.post("/clients", v)), {
    success: client ? "Client updated" : "Client created",
    invalidate: [["clients"], ["client", client?.id]],
    onSuccess: () => onOpenChange(false),
  });
  const err = form.formState.errors;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={client ? "Edit client" : "New client"}>
        <form onSubmit={form.handleSubmit((v) => save.mutate(v))} noValidate className="grid grid-cols-2 gap-4">
          <Field label="Client name" htmlFor="c-name" error={err.name?.message} className="col-span-2"><Input id="c-name" {...form.register("name")} aria-invalid={!!err.name} /></Field>
          <Field label="Contact person" htmlFor="c-cn"><Input id="c-cn" {...form.register("contact_name")} /></Field>
          <Field label="Contact email" htmlFor="c-ce" error={err.contact_email?.message}><Input id="c-ce" type="email" {...form.register("contact_email")} /></Field>
          <Field label="Phone" htmlFor="c-cp"><Input id="c-cp" {...form.register("contact_phone")} /></Field>
          <Field label="Address" htmlFor="c-addr"><Input id="c-addr" {...form.register("address")} /></Field>
          <Field label="Internal notes" htmlFor="c-notes" className="col-span-2"><Textarea id="c-notes" {...form.register("notes")} /></Field>
          {client && <label className="col-span-2 flex items-center gap-2 text-sm"><Switch checked={form.watch("is_active")} onCheckedChange={(v) => form.setValue("is_active", v)} /> Active client</label>}
          <DialogFooter className="col-span-2">
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
            <Button type="submit" loading={save.isPending}>Save client</Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

export default function ClientsPage() {
  const [search, setSearch] = useState("");
  const [open, setOpen] = useState(false);
  const q = useQuery({ queryKey: ["clients", search], queryFn: () => api.list<Client>(`/clients?page_size=100&search=${encodeURIComponent(search)}`), placeholderData: keepPreviousData });
  return (
    <div>
      <PageHeader title="Clients" description="Organisations you deliver projects for." actions={<Button onClick={() => setOpen(true)}><Plus /> New client</Button>} />
      <div className="relative mb-4 max-w-sm">
        <Search className="absolute left-2.5 top-2.5 h-4 w-4 text-muted-foreground" />
        <Input className="pl-8" placeholder="Search clients" value={search} onChange={(e) => setSearch(e.target.value)} aria-label="Search clients" />
      </div>
      <QueryState q={q}>
        {(d) =>
          d.items.length === 0 ? (
            <EmptyState icon={Building2} title="No clients" description="Add a client before creating their first project." action={<Button onClick={() => setOpen(true)}><Plus /> New client</Button>} />
          ) : (
            <Card>
              <Table>
                <THead><TR><TH>Client</TH><TH>Contact</TH><TH>Email</TH><TH className="text-right">Active projects</TH><TH>Status</TH></TR></THead>
                <TBody>
                  {d.items.map((c) => (
                    <TR key={c.id}>
                      <TD><Link to={`/clients/${c.id}`} className="font-medium hover:underline">{c.name}</Link></TD>
                      <TD className="text-sm">{c.contact_name || "—"}</TD>
                      <TD className="text-sm">{c.contact_email || "—"}</TD>
                      <TD className="text-right tabular">{c.project_count}</TD>
                      <TD>{c.is_active ? <Badge tone="green">Active</Badge> : <Badge>Inactive</Badge>}</TD>
                    </TR>
                  ))}
                </TBody>
              </Table>
            </Card>
          )
        }
      </QueryState>
      <ClientDialog open={open} onOpenChange={setOpen} />
    </div>
  );
}
