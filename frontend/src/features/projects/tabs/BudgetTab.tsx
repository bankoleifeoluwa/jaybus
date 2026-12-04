import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { useForm } from "react-hook-form";
import { zodResolver } from "@hookform/resolvers/zod";
import { z } from "zod";
import { Bar, BarChart, ResponsiveContainer, Tooltip as RTooltip, XAxis, YAxis } from "recharts";
import { Ban, Plus, Wallet } from "lucide-react";
import { api } from "@/lib/api";
import type { BudgetSummary, Expense } from "@/lib/types";
import { useAction } from "@/lib/hooks";
import { Button } from "@/components/ui/button";
import { ConfirmDialog, Dialog, DialogContent, DialogFooter } from "@/components/ui/dialog";
import { Field, Input, Select, Textarea } from "@/components/ui/input";
import { Badge, Card, CardContent, CardHeader, CardTitle, Table, TBody, TD, TH, THead, TR } from "@/components/ui/misc";
import { EmptyState, ProgressBar, QueryState, StatCard } from "@/components/common";
import { fmtDate, fmtMoney, fmtPct, humanize, todayISO } from "@/lib/format";
import type { TabProps } from "../ProjectWorkspace";

const CATS = ["LABOUR", "MATERIALS", "EQUIPMENT", "SUBCONTRACTOR", "TRANSPORT", "PERMITS", "OVERHEAD", "OTHER"];
export const expenseSchema = z.object({
  category: z.enum(CATS as [string, ...string[]], { message: "Select a category" }),
  description: z.string().trim().min(1, "Description is required").max(1000),
  amount: z.coerce.number({ message: "Enter an amount" }).positive("Amount must be greater than zero"),
  transaction_date: z.string().regex(/^\d{4}-\d{2}-\d{2}$/, "Select a date").refine((d) => d <= todayISO(), "Cannot be in the future"),
});
type In = z.input<typeof expenseSchema>;
type Out = z.output<typeof expenseSchema>;

export default function BudgetTab({ project, perms }: TabProps) {
  const q = useQuery({ queryKey: ["project", project.id, "budget"], queryFn: () => api.get<{ summary: BudgetSummary; expenses: Expense[] }>(`/projects/${project.id}/budget`) });
  const [open, setOpen] = useState(false);
  const [voiding, setVoiding] = useState<Expense | null>(null);
  const [reason, setReason] = useState("");
  const form = useForm<In, unknown, Out>({ resolver: zodResolver(expenseSchema), defaultValues: { category: "MATERIALS", description: "", amount: "" as unknown as number, transaction_date: todayISO() } });
  const add = useAction((v: Out) => api.post(`/projects/${project.id}/expenses`, v), { success: "Expense recorded", invalidate: [["project", project.id], ["dashboard"]], onSuccess: () => { setOpen(false); form.reset(); } });
  const voidExp = useAction((id: string) => api.post(`/expenses/${id}/void`, { reason }), { success: "Expense voided", invalidate: [["project", project.id]], onSuccess: () => { setVoiding(null); setReason(""); } });
  const err = form.formState.errors;

  return (
    <QueryState q={q}>
      {({ summary: s, expenses }) => {
        const cats = Object.entries(s.by_category).map(([k, v]) => ({ name: humanize(k), value: v }));
        return (
          <div className="space-y-6">
            <p className="text-sm text-muted-foreground">Financial tracking is kept separate from progress and is visible only to administrators and the project manager. It is not shared with clients unless budget visibility is enabled on a client link.</p>
            <div className="grid gap-4 sm:grid-cols-2 xl:grid-cols-4">
              <StatCard label="Approved budget" value={fmtMoney(s.approved_budget, s.currency)} hint={s.baseline_budget !== null ? `Baseline ${fmtMoney(s.baseline_budget, s.currency)}` : "No baseline"} icon={Wallet} />
              <StatCard label="Recorded expenditure" value={fmtMoney(s.spent, s.currency)} />
              <StatCard label="Remaining" value={fmtMoney(s.remaining, s.currency)} tone={s.remaining < 0 ? "red" : "green"} />
              <StatCard label="Utilisation" value={fmtPct(s.utilization_pct)} tone={s.utilization_pct > 90 ? "red" : s.utilization_pct > 75 ? "amber" : "green"} hint={<ProgressBar value={s.utilization_pct} size="sm" tone={s.utilization_pct > 90 ? "red" : "green"} className="mt-1" />} />
            </div>
            <div className="grid gap-6 xl:grid-cols-3">
              <Card className="xl:col-span-2">
                <CardHeader>
                  <CardTitle>Expenses</CardTitle>
                  {perms.manage && <Button size="sm" onClick={() => setOpen(true)}><Plus /> Record expense</Button>}
                </CardHeader>
                {expenses.length === 0 ? (
                  <CardContent><EmptyState icon={Wallet} title="No expenses recorded" /></CardContent>
                ) : (
                  <Table>
                    <THead><TR><TH>Date</TH><TH>Category</TH><TH>Description</TH><TH className="text-right">Amount</TH><TH /></TR></THead>
                    <TBody>
                      {expenses.map((e) => (
                        <TR key={e.id} className={e.voided_at ? "opacity-50" : ""}>
                          <TD className="text-sm whitespace-nowrap">{fmtDate(e.transaction_date)}</TD>
                          <TD className="text-sm">{humanize(e.category)}</TD>
                          <TD className="text-sm">
                            {e.description}
                            <div className="text-xs text-muted-foreground">{e.recorded_by_name}{e.voided_at && ` · voided: ${e.void_reason}`}</div>
                          </TD>
                          <TD className={"text-right text-sm tabular " + (e.voided_at ? "line-through" : "")}>{fmtMoney(e.amount, e.currency)}</TD>
                          <TD className="text-right">
                            {e.voided_at ? <Badge>Voided</Badge> : perms.manage && <Button size="icon-sm" variant="ghost" aria-label="Void expense" onClick={() => setVoiding(e)}><Ban /></Button>}
                          </TD>
                        </TR>
                      ))}
                    </TBody>
                  </Table>
                )}
              </Card>
              <Card>
                <CardHeader><CardTitle>By category</CardTitle></CardHeader>
                <CardContent className="h-64">
                  {cats.length === 0 ? <p className="text-sm text-muted-foreground">No data.</p> : (
                    <ResponsiveContainer width="100%" height="100%">
                      <BarChart data={cats} layout="vertical" margin={{ left: 20 }}>
                        <XAxis type="number" hide />
                        <YAxis type="category" dataKey="name" tick={{ fontSize: 11 }} width={90} tickLine={false} axisLine={false} />
                        <RTooltip formatter={(v) => fmtMoney(Number(v), s.currency)} />
                        <Bar isAnimationActive={false} dataKey="value" fill="#1d4ed8" radius={[0, 3, 3, 0]} />
                      </BarChart>
                    </ResponsiveContainer>
                  )}
                </CardContent>
              </Card>
            </div>
            <Dialog open={open} onOpenChange={setOpen}>
              <DialogContent title="Record expense" description={`Amounts are recorded in the project currency (${s.currency}).`}>
                <form onSubmit={form.handleSubmit((v) => add.mutate(v))} noValidate className="grid grid-cols-2 gap-4">
                  <Field label="Category" htmlFor="e-cat" error={err.category?.message}>
                    <Select id="e-cat" {...form.register("category")}>{CATS.map((c) => <option key={c} value={c}>{humanize(c)}</option>)}</Select>
                  </Field>
                  <Field label="Transaction date" htmlFor="e-date" error={err.transaction_date?.message}><Input id="e-date" type="date" max={todayISO()} {...form.register("transaction_date")} /></Field>
                  <Field label={`Amount (${s.currency})`} htmlFor="e-amt" error={err.amount?.message} className="col-span-2"><Input id="e-amt" type="number" step="0.01" min="0" {...form.register("amount")} /></Field>
                  <Field label="Description" htmlFor="e-desc" error={err.description?.message} className="col-span-2"><Textarea id="e-desc" rows={2} {...form.register("description")} /></Field>
                  <p className="col-span-2 text-xs text-muted-foreground">Attach receipts or invoices in Documents (category Invoice). Invoices are never visible to staff or clients without budget access.</p>
                  <DialogFooter className="col-span-2">
                    <Button type="button" variant="outline" onClick={() => setOpen(false)}>Cancel</Button>
                    <Button type="submit" loading={add.isPending}>Record expense</Button>
                  </DialogFooter>
                </form>
              </DialogContent>
            </Dialog>
            <ConfirmDialog open={!!voiding} onOpenChange={(o) => !o && setVoiding(null)} title="Void this expense?" description="Voided expenses remain in the record (struck through) but no longer count toward expenditure." confirmLabel="Void expense" destructive loading={voidExp.isPending} onConfirm={() => voiding && voidExp.mutate(voiding.id)}>
              <Textarea className="mt-3" placeholder="Reason (required)" value={reason} onChange={(e) => setReason(e.target.value)} aria-label="Reason" />
            </ConfirmDialog>
          </div>
        );
      }}
    </QueryState>
  );
}
