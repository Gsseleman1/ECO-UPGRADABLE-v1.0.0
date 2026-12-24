"use client";

import React, { useCallback, useEffect, useState } from "react";
import { CheckCircle2, ChevronDown, ChevronRight, CreditCard, FileText, Sparkles, AlertTriangle } from "lucide-react";
import type { BillingPlan, CheckoutSession, Invoice, OrgSubscriptionResponse } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton, ErrorBanner, StatusPill } from "@/components/ui";
import { PaymentMethodsCard } from "@/components/PaymentMethodsCard";

function formatMoney(cents: number): string {
  return "$" + (cents / 100).toFixed(2);
}

function invoiceStatusTone(status: string): string {
  if (status === "paid") return "border-emerald-500/30 bg-emerald-500/10 text-emerald-300";
  if (status === "issued") return "border-sky-500/30 bg-sky-500/10 text-sky-300";
  if (status === "void") return "border-zinc-700 bg-zinc-800/80 text-zinc-400";
  return "border-amber-500/30 bg-amber-500/10 text-amber-300";
}

export function BillingPanel({ orgId, canAdmin }: { orgId: string; canAdmin: boolean }) {
  const { notify, handleError } = useConsole();
  const [plans, setPlans] = useState<BillingPlan[]>([]);
  const [sub, setSub] = useState<OrgSubscriptionResponse | null>(null);
  const [invoices, setInvoices] = useState<Invoice[]>([]);
  const [loading, setLoading] = useState(true);
  const [error, setError] = useState<string | null>(null);
  const [switchingPlan, setSwitchingPlan] = useState<string | null>(null);
  const [generating, setGenerating] = useState(false);
  const [markingId, setMarkingId] = useState<string | null>(null);
  const [checkoutLoadingId, setCheckoutLoadingId] = useState<string | null>(null);
  const [activeCheckout, setActiveCheckout] = useState<{ session: CheckoutSession; invoiceNumber: string } | null>(null);
  const [completingStub, setCompletingStub] = useState(false);
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [billingEmail, setBillingEmail] = useState("");
  const [billingRefresh, setBillingRefresh] = useState(0);

  const load = useCallback(async () => {
    if (!orgId) return;
    try {
      const [pRes, sRes, iRes] = await Promise.all([
        apiClient.listBillingPlans(),
        apiClient.getOrgSubscription(orgId),
        apiClient.listInvoices(orgId),
      ]);
      setPlans(pRes.plans || []);
      setSub(sRes);
      setBillingEmail((prev) => prev || sRes.subscription.billing_email || "");
      setInvoices(iRes.invoices || []);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load billing");
    } finally {
      setLoading(false);
    }
  }, [orgId]);

  useEffect(() => {
    setLoading(true);
    load();
  }, [load, billingRefresh]);

  const switchPlan = async (planId: string) => {
    setSwitchingPlan(planId);
    try {
      const updated = await apiClient.updateOrgSubscription(orgId, {
        plan_id: planId,
        billing_email: billingEmail.trim() || undefined,
      });
      setSub(updated);
      notify("Organization switched to " + updated.plan.name + " plan.", "success");
    } catch (err) {
      handleError(err, "Failed to switch plan");
    } finally {
      setSwitchingPlan(null);
    }
  };

  const generateInvoice = async () => {
    setGenerating(true);
    try {
      const inv = await apiClient.generateInvoice(orgId);
      setInvoices((prev) => [inv, ...prev]);
      setExpandedId(inv.id);
      notify(inv.invoice_number + " issued for " + formatMoney(inv.total_cents), "success");
    } catch (err) {
      handleError(err, "Failed to generate invoice");
    } finally {
      setGenerating(false);
    }
  };

  const startCheckout = async (inv: Invoice) => {
    setCheckoutLoadingId(inv.id);
    try {
      const res = await apiClient.createCheckoutSession(orgId, { invoice_id: inv.id });
      setActiveCheckout({ session: res.session, invoiceNumber: inv.invoice_number });
      notify("Checkout session created (" + res.session.external_session_id + ")", "success");
    } catch (err) {
      handleError(err, "Failed to create checkout session");
    } finally {
      setCheckoutLoadingId(null);
    }
  };

  const completeStubCheckout = async () => {
    if (!activeCheckout) return;
    setCompletingStub(true);
    try {
      const res = await apiClient.completeStubCheckout(orgId, activeCheckout.session.id);
      setInvoices((prev) => prev.map((i) => (i.id === res.invoice.id ? res.invoice : i)));
      setActiveCheckout({ ...activeCheckout, session: res.session });
      notify(res.invoice.invoice_number + " paid via Stripe stub webhook!", "success");
    } catch (err) {
      handleError(err, "Failed to complete stub checkout");
    } finally {
      setCompletingStub(false);
    }
  };

  const markPaid = async (invoiceId: string) => {
    setMarkingId(invoiceId);
    try {
      const paid = await apiClient.markInvoicePaid(orgId, invoiceId);
      setInvoices((prev) => prev.map((i) => (i.id === paid.id ? paid : i)));
      notify(paid.invoice_number + " marked as paid.", "success");
    } catch (err) {
      handleError(err, "Failed to mark invoice paid");
    } finally {
      setMarkingId(null);
    }
  };

  if (loading && !sub) {
    return (
      <div className="rounded-xl border border-[#27272a] bg-[#111113] p-5 text-xs text-zinc-400">
        Loading billing plan, quota utilization, and invoices…
      </div>
    );
  }

  return (
    <div className="space-y-5">
      {error && <ErrorBanner message={error} onRetry={load} />}

      {/* Current Plan & Quota Utilization */}
      <section className="rounded-xl border border-[#27272a] bg-[#111113] p-5">
        <div className="flex flex-wrap items-start justify-between gap-4 border-b border-[#18181b] pb-4">
          <div className="flex items-start gap-3">
            <div className="rounded-lg border border-red-500/30 bg-red-500/10 p-2 text-red-300">
              <CreditCard className="h-4 w-4" />
            </div>
            <div>
              <div className="flex flex-wrap items-center gap-2">
                <h2 className="text-sm font-semibold text-zinc-100">Current Plan &amp; Quota Utilization</h2>
                {sub && (
                  <span className="rounded-full border border-red-500/30 bg-red-500/10 px-2.5 py-0.5 font-mono text-[11px] font-medium text-red-300">
                    {sub.plan.name} · {formatMoney(sub.plan.monthly_base_cents)}/mo
                  </span>
                )}
              </div>
              <p className="mt-1 text-xs text-zinc-400">
                Active subscription for <span className="font-mono text-zinc-300">{orgId}</span>
                {sub && (
                  <>
                    {" "}
                    · Est. overage <span className="font-mono text-zinc-200">{formatMoney(sub.estimated_overage_cents)}</span> · Est. period total{" "}
                    <span className="font-mono text-red-300">{formatMoney(sub.estimated_total_cents)}</span>
                  </>
                )}
              </p>
            </div>
          </div>

          <div className="flex flex-wrap items-center gap-2">
            <input
              type="email"
              value={billingEmail}
              onChange={(e) => setBillingEmail(e.target.value)}
              placeholder="billing@company.com"
              disabled={!canAdmin}
              className="rounded-lg border border-[#27272a] bg-zinc-950 px-2.5 py-1.5 font-mono text-[11px] text-zinc-200 focus:border-red-500 focus:outline-none disabled:opacity-60"
            />
            {plans.map((p) => {
              const isCurrent = sub?.plan.id === p.id;
              return (
                <ActionButton
                  key={p.id}
                  variant={isCurrent ? "primary" : "secondary"}
                  disabled={!canAdmin || isCurrent || switchingPlan !== null}
                  loading={switchingPlan === p.id}
                  onClick={() => switchPlan(p.id)}
                >
                  {isCurrent ? p.name + " (Active)" : "Switch to " + p.name + " (" + formatMoney(p.monthly_base_cents) + ")"}
                </ActionButton>
              );
            })}
          </div>
        </div>

        {/* Soft quota warnings */}
        {sub?.warnings && sub.warnings.length > 0 && (
          <div className="mt-4 flex items-start gap-2 rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">
            <AlertTriangle className="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-400" />
            <div>
              <span className="font-medium">Quota alerts: </span>
              {sub.warnings.join(" · ")}
            </div>
          </div>
        )}

        {/* Quota utilization bars */}
        <div className="mt-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          {(sub?.quotas || []).map((q) => {
            const pct = Math.min(100, q.utilization_pct);
            const barCls =
              q.status === "exceeded"
                ? "bg-rose-500"
                : q.status === "warning"
                ? "bg-amber-400"
                : "bg-red-500";
            const badgeCls =
              q.status === "exceeded"
                ? "text-rose-300"
                : q.status === "warning"
                ? "text-amber-300"
                : "text-red-300";
            return (
              <div key={q.meter} className="rounded-lg border border-[#27272a] bg-zinc-950/70 p-3">
                <div className="flex items-center justify-between gap-2">
                  <span className="truncate font-mono text-[11px] text-zinc-200">{q.meter}</span>
                  <span className={"font-mono text-[11px] font-medium " + badgeCls}>{q.utilization_pct.toFixed(1)}%</span>
                </div>
                <div className="mt-2 h-1.5 w-full overflow-hidden rounded-full bg-zinc-800">
                  <div className={"h-full rounded-full transition-all " + barCls} style={{ width: pct + "%" }} />
                </div>
                <div className="mt-1.5 flex items-center justify-between font-mono text-[10px] text-zinc-500">
                  <span>
                    {q.used.toLocaleString()} / {q.included.toLocaleString()} included
                  </span>
                  {q.overage > 0 ? (
                    <span className="text-rose-300">+{q.overage.toLocaleString()} overage ({formatMoney(Math.round(q.overage_cost_cents))})</span>
                  ) : (
                    <span>within quota</span>
                  )}
                </div>
              </div>
            );
          })}
        </div>
      </section>

      {/* Invoices */}
      <section className="rounded-xl border border-[#27272a] bg-[#111113]">
        <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#18181b] px-5 py-3.5">
          <div className="flex items-center gap-2.5">
            <FileText className="h-4 w-4 text-sky-400" />
            <div>
              <h2 className="text-sm font-semibold text-zinc-100">Invoices</h2>
              <p className="text-xs text-zinc-400">Itemized period invoices combining plan base and metered overages.</p>
            </div>
          </div>
          <ActionButton
            variant="primary"
            disabled={!canAdmin}
            loading={generating}
            onClick={generateInvoice}
          >
            <Sparkles className="h-3.5 w-3.5" />
            Generate Invoice
          </ActionButton>
        </div>

        {activeCheckout && (
          <div className="mb-4 rounded-lg border border-red-500/40 bg-red-500/10 p-4 text-xs space-y-2.5">
            <div className="flex flex-wrap items-center justify-between gap-2">
              <div className="flex items-center gap-2">
                <CreditCard className="h-4 w-4 text-red-400" />
                <span className="font-semibold text-red-200">
                  Stripe-Stub Checkout for {activeCheckout.invoiceNumber}
                </span>
                <StatusPill status={activeCheckout.session.status === "completed" ? "ready" : "pending"} />
              </div>
              <button
                type="button"
                onClick={() => setActiveCheckout(null)}
                className="text-[11px] text-zinc-400 hover:text-zinc-200"
              >
                Dismiss
              </button>
            </div>
            <div className="grid gap-1.5 font-mono text-[11px] text-zinc-300 sm:grid-cols-2">
              <div>
                <span className="text-zinc-500">Session ID: </span>
                {activeCheckout.session.external_session_id}
              </div>
              <div>
                <span className="text-zinc-500">Amount: </span>
                {formatMoney(activeCheckout.session.amount_cents)} {activeCheckout.session.currency}
              </div>
              <div className="sm:col-span-2 truncate">
                <span className="text-zinc-500">Checkout URL: </span>
                <span className="text-red-300">{activeCheckout.session.checkout_url}</span>
              </div>
            </div>
            {activeCheckout.session.status === "open" ? (
              <div className="flex items-center gap-2 pt-1">
                <ActionButton loading={completingStub} onClick={completeStubCheckout}>
                  <CheckCircle2 className="h-3.5 w-3.5" />
                  Complete Stub Checkout
                </ActionButton>
                <span className="text-[11px] text-zinc-400">
                  Signs &amp; delivers a <code className="font-mono text-zinc-300">checkout.session.completed</code> HMAC webhook.
                </span>
              </div>
            ) : (
              <p className="text-[11px] text-red-300">
                Checkout settled — invoice marked <code className="font-mono">paid</code>.
              </p>
            )}
          </div>
        )}

        {invoices.length === 0 ? (
          <div className="px-5 py-8 text-center text-xs text-zinc-500">
            No invoices generated yet. Click <span className="font-medium text-zinc-300">Generate Invoice</span> to bill the current period.
          </div>
        ) : (
          <div className="overflow-x-auto">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-[#18181b] bg-zinc-950/60 font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                <tr>
                  <th className="w-8 px-3 py-2.5" />
                  <th className="px-3 py-2.5">Invoice #</th>
                  <th className="px-3 py-2.5">Status</th>
                  <th className="px-3 py-2.5">Period</th>
                  <th className="px-3 py-2.5 text-right">Base</th>
                  <th className="px-3 py-2.5 text-right">Overage</th>
                  <th className="px-3 py-2.5 text-right">Total</th>
                  <th className="px-5 py-2.5 text-right">Action</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-[#18181b]">
                {invoices.map((inv) => {
                  const expanded = expandedId === inv.id;
                  return (
                    <React.Fragment key={inv.id}>
                      <tr className="hover:bg-zinc-900/40">
                        <td className="px-3 py-2.5">
                          <button
                            type="button"
                            onClick={() => setExpandedId(expanded ? null : inv.id)}
                            className="text-zinc-400 hover:text-zinc-100"
                            aria-label="Toggle invoice line items"
                          >
                            {expanded ? <ChevronDown className="h-3.5 w-3.5" /> : <ChevronRight className="h-3.5 w-3.5" />}
                          </button>
                        </td>
                        <td className="px-3 py-2.5 font-mono text-zinc-100">{inv.invoice_number}</td>
                        <td className="px-3 py-2.5">
                          <span className={"rounded-full border px-2 py-0.5 font-mono text-[10px] uppercase " + invoiceStatusTone(inv.status)}>
                            {inv.status}
                          </span>
                        </td>
                        <td className="px-3 py-2.5 font-mono text-[11px] text-zinc-400">
                          {new Date(inv.period_start).toLocaleDateString()} – {new Date(inv.period_end).toLocaleDateString()}
                        </td>
                        <td className="px-3 py-2.5 text-right font-mono text-zinc-300">{formatMoney(inv.subtotal_cents)}</td>
                        <td className="px-3 py-2.5 text-right font-mono text-amber-300">{formatMoney(inv.overage_cents)}</td>
                        <td className="px-3 py-2.5 text-right font-mono font-medium text-red-300">{formatMoney(inv.total_cents)}</td>
                        <td className="px-5 py-2.5 text-right">
                          {inv.status === "issued" || inv.status === "draft" ? (
                            <div className="flex items-center justify-end gap-1.5">
                              {inv.status === "issued" && (
                                <ActionButton
                                  disabled={!canAdmin || checkoutLoadingId !== null}
                                  loading={checkoutLoadingId === inv.id}
                                  onClick={() => startCheckout(inv)}
                                >
                                  <CreditCard className="h-3 w-3" />
                                  Pay via Checkout
                                </ActionButton>
                              )}
                              <ActionButton
                                variant="secondary"
                                disabled={!canAdmin || markingId !== null}
                                loading={markingId === inv.id}
                                onClick={() => markPaid(inv.id)}
                              >
                                <CheckCircle2 className="h-3 w-3" />
                                Mark Paid
                              </ActionButton>
                            </div>
                          ) : (
                            <span className="font-mono text-[10px] text-zinc-500">
                              {inv.paid_at ? "Paid " + new Date(inv.paid_at).toLocaleDateString() : "Settled"}
                            </span>
                          )}
                        </td>
                      </tr>
                      {expanded && (
                        <tr className="bg-zinc-950/60">
                          <td colSpan={8} className="px-6 py-3">
                            <p className="mb-2 font-mono text-[10px] uppercase tracking-wider text-zinc-500">Line Items</p>
                            <div className="space-y-1.5">
                              {(inv.line_items || []).map((li, idx) => (
                                <div key={li.code + "-" + idx} className="flex items-center justify-between border-b border-zinc-900 pb-1 font-mono text-[11px]">
                                  <span className="text-zinc-300">{li.description}</span>
                                  <span className="text-zinc-400">
                                    {li.billable_units} × {formatMoney(Math.round(li.unit_price_cents))} ={" "}
                                    <span className="text-zinc-100">{formatMoney(li.amount_cents)}</span>
                                  </span>
                                </div>
                              ))}
                            </div>
                          </td>
                        </tr>
                      )}
                    </React.Fragment>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </section>

      {/* Milestone 3: card (Stripe) & East Africa mobile money checkout */}
      <PaymentMethodsCard orgId={orgId} canAdmin={canAdmin} onPlanChanged={() => setBillingRefresh((n) => n + 1)} />
    </div>
  );
}
