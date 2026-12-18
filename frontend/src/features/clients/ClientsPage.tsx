import { useEffect, useState } from "react";
import { Link } from "react-router-dom";
import { keepPreviousData, useQuery } from "@tanstack/react-query";
import { useFieldArray, useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Building2, Plus, Search, Trash2 } from "lucide-react";
import { api } from "@/lib/api";
import type { Client } from "@/lib/types";
import { useAction } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Textarea } from "@/components/ui/input";
import { Badge, Card, Switch, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, PageHeader, QueryState } from "@/components/common";

export const contactSchema = z.object({
  name: z.string().trim().min(1, "Name is required").max(200),
  role: z.string().max(200).optional(),
  email: z.union([z.literal(""), z.string().trim().email("Enter a valid email address")]).optional(),
  phone: z.string().max(50).optional(),
});

export const clientSchema = z.object({
  name: z.string().trim().min(1, "Client name is required").max(200),
  // At least one contact person is required; there can be several (the first is the primary contact).
  contacts: z.array(contactSchema).min(1, "Add at least one contact person").max(20, "At most 20 contact persons"),
  address: z.string().max(1000).optional(),
  notes: z.string().max(5000).optional(),
  is_active: z.boolean(),
});
type Out = z.output<typeof clientSchema>;

const blankContact = { name: "", role: "", email: "", phone: "" };

export function ClientDialog({ open, onOpenChange, client }: { open: boolean; onOpenChange: (o: boolean) => void; client?: Client }) {
  const form = useForm<Out>({ resolver: zodResolver(clientSchema) });
  const contacts = useFieldArray({ control: form.control, name: "contacts" });
  useEffect(() => {
    if (!open) return;
    form.reset(
      client
        ? {
            name: client.name, address: client.address, notes: client.notes, is_active: client.is_active,
            // Older clients may have no contact yet: show an empty one to fill in.
            contacts: (client.contacts ?? []).length ? client.contacts!.map((c) => ({ name: c.name, role: c.role, email: c.email, phone: c.phone })) : [{ ...blankContact }],
          }
        : { name: "", address: "", notes: "", is_active: true, contacts: [{ ...blankContact }] },
    );
  }, [open, client, form]);
  const save = useAction((v: Out) => (client ? api.patch(`/clients/${client.id}`, v) : api.post("/clients", v)), {
    success: client ? "Client updated" : "Client created",
    invalidate: [["clients"], ["client", client?.id]],
    onSuccess: () => onOpenChange(false),
  });
  const err = form.formState.errors;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent title={client ? "Edit client" : "New client"} size="lg">
        <form onSubmit={form.handleSubmit((v) => save.mutate(v))} noValidate className="grid grid-cols-2 gap-4">
          <Field label="Client name" htmlFor="c-name" error={err.name?.message} className="col-span-2"><Input id="c-name" {...form.register("name")} aria-invalid={!!err.name} /></Field>
          <Field label="Address" htmlFor="c-addr" className="col-span-2"><Input id="c-addr" {...form.register("address")} /></Field>

          <div className="col-span-2">
            <div className="mb-2 flex items-center justify-between">
              <div>
                <div className="text-sm font-medium text-slate-700">Contact persons</div>
                <p className="text-xs text-muted-foreground">At least one is required. Add more if needed; the first is the primary contact shown in lists and reports.</p>
              </div>
              <Button type="button" size="sm" variant="outline" onClick={() => contacts.append({ ...blankContact })}><Plus /> Add contact person</Button>
            </div>
            {typeof err.contacts?.message === "string" && <p className="mb-2 text-xs text-destructive" role="alert">{err.contacts.message}</p>}
            <div className="space-y-3">
              {contacts.fields.map((f, i) => {
                const ce = err.contacts?.[i];
                return (
                  <div key={f.id} className="rounded-lg border bg-slate-50/60 p-3" data-testid={`contact-${i}`}>
                    <div className="mb-2 flex items-center justify-between">
                      <span className="flex items-center gap-2 text-xs font-medium text-muted-foreground">Contact {i + 1}{i === 0 && <Badge tone="blue">Primary</Badge>}</span>
                      <Button type="button" size="icon-sm" variant="ghost" aria-label={`Remove contact ${i + 1}`} disabled={contacts.fields.length <= 1} title={contacts.fields.length <= 1 ? "A client needs at least one contact person" : undefined} onClick={() => contacts.remove(i)}><Trash2 /></Button>
                    </div>
                    <div className="grid grid-cols-2 gap-3">
                      <Field label="Name" htmlFor={`c-${i}-name`} error={ce?.name?.message}><Input id={`c-${i}-name`} {...form.register(`contacts.${i}.name`)} aria-invalid={!!ce?.name} /></Field>
                      <Field label="Role / position" htmlFor={`c-${i}-role`}><Input id={`c-${i}-role`} {...form.register(`contacts.${i}.role`)} /></Field>
                      <Field label="Email" htmlFor={`c-${i}-email`} error={ce?.email?.message}><Input id={`c-${i}-email`} type="email" {...form.register(`contacts.${i}.email`)} aria-invalid={!!ce?.email} /></Field>
                      <Field label="Phone" htmlFor={`c-${i}-phone`}><Input id={`c-${i}-phone`} {...form.register(`contacts.${i}.phone`)} /></Field>
                    </div>
                  </div>
                );
              })}
            </div>
          </div>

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
                <THead><TR><TH>Client</TH><TH>Primary contact</TH><TH>Email</TH><TH className="text-right">Active projects</TH><TH>Status</TH></TR></THead>
                <TBody>
                  {d.items.map((c) => (
                    <TR key={c.id}>
                      <TD><Link to={`/clients/${c.id}`} className="font-medium hover:underline">{c.name}</Link></TD>
                      <TD className="text-sm">
                        {c.contact_name || <span className="text-muted-foreground">No contact</span>}
                        {c.contact_count > 1 && <Badge tone="outline" className="ml-2">+{c.contact_count - 1} more</Badge>}
                      </TD>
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
