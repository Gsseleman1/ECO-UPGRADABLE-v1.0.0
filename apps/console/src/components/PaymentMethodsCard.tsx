"use client";

import React, { useCallback, useEffect, useState } from "react";
import { CreditCard, ExternalLink, Smartphone, Wallet } from "lucide-react";
import type { BillingCurrency, BillingPayment, BillingProvidersResponse } from "@eco/shared-types";
import { apiClient } from "@/lib/api";
import { useConsole } from "@/components/ConsoleProvider";
import { ActionButton, ErrorBanner } from "@/components/ui";

type Method = "card" | "mobile_money";

const COUNTRIES: { code: string; label: string; currency: BillingCurrency; prefix: string }[] = [
  { code: "TZ", label: "Tanzania", currency: "TZS", prefix: "+255" },
  { code: "KE", label: "Kenya", currency: "KES", prefix: "+254" },
  { code: "UG", label: "Uganda", currency: "UGX", prefix: "+256" },
];

function formatAmount(minor: number, currency: string): string {
  const major = minor / 100;
  if (currency === "USD") return "$" + major.toFixed(2);
  return currency + " " + Math.round(major).toLocaleString("en-US");
}

function paymentTone(status: string): string {
  if (status === "succeeded") return "border-emerald-500/30 bg-emerald-500/10 text-emerald-300";
  if (status === "pending") return "border-amber-500/30 bg-amber-500/10 text-amber-300";
  return "border-red-500/30 bg-red-500/10 text-red-300";
}

export function PaymentMethodsCard({ orgId, canAdmin, onPlanChanged }: { orgId: string; canAdmin: boolean; onPlanChanged?: () => void }) {
  const { notify, handleError } = useConsole();
  const [providers, setProviders] = useState<BillingProvidersResponse | null>(null);
  const [payments, setPayments] = useState<BillingPayment[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [method, setMethod] = useState<Method>("card");
  const [planId, setPlanId] = useState("pro");
  const [country, setCountry] = useState("TZ");
  const [network, setNetwork] = useState("MPESA");
  const [phone, setPhone] = useState("+255");
  const [paying, setPaying] = useState(false);
  const [portalLoading, setPortalLoading] = useState(false);
  const [pending, setPending] = useState<BillingPayment | null>(null);

  const load = useCallback(async () => {
    if (!orgId) return;
    try {
      const [prov, pays] = await Promise.all([apiClient.getBillingProviders(orgId), apiClient.listBillingPayments(orgId)]);
      setProviders(prov);
      setPayments(pays.payments || []);
      setError(null);
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to load payment options");
    }
  }, [orgId]);

  useEffect(() => {
    load();
  }, [load]);

  const selectedCountry = COUNTRIES.find((c) => c.code === country) || COUNTRIES[0];
  const networks = (providers?.mobile_money_networks || []).filter((n) => n.currency === selectedCountry.currency);
  const paidPlans = (providers?.plans || []).filter((p) => p.monthly_base_cents > 0);
  const selectedPlan = paidPlans.find((p) => p.plan_id === planId) || paidPlans[0];
  const currency: BillingCurrency = method === "card" ? "USD" : selectedCountry.currency;
  const price = selectedPlan?.prices?.[currency];

  const changeCountry = (code: string) => {
    setCountry(code);
    const c = COUNTRIES.find((x) => x.code === code) || COUNTRIES[0];
    const first = (providers?.mobile_money_networks || []).find((n) => n.currency === c.currency);
    setNetwork(first ? first.network : "MPESA");
    setPhone(c.prefix);
  };

  const pay = async () => {
    if (!selectedPlan) return;
    setPaying(true);
    try {
      const res = await apiClient.createPlanCheckout(orgId, {
        plan_id: selectedPlan.plan_id,
        provider: method === "card" ? "stripe" : "flutterwave",
        currency,
        network: method === "mobile_money" ? network : undefined,
        phone_number: method === "mobile_money" && phone.trim().length > 4 ? phone.trim() : undefined,
        success_url: typeof window !== "undefined" ? window.location.origin + "/usage?billing=success" : undefined,
        cancel_url: typeof window !== "undefined" ? window.location.origin + "/usage?billing=canceled" : undefined,
      });
      if (res.simulated) {
        notify(res.message || "Simulated checkout completed.", "success");
        setPending(null);
      } else if (res.checkout_url) {
        setPending(res.payment);
        notify("Redirecting to secure checkout…", "success");
        window.open(res.checkout_url, "_blank", "noopener,noreferrer");
      } else {
        setPending(res.payment);
        notify("Approve the mobile money prompt on " + (phone || "your phone") + " to complete payment.", "success");
      }
      await load();
      onPlanChanged?.();
    } catch (err) {
      handleError(err, "Checkout failed");
    } finally {
      setPaying(false);
    }
  };

  const openPortal = async () => {
    setPortalLoading(true);
    try {
      const res = await apiClient.createBillingPortal(orgId);
      if (res.available && res.portal_url) {
        window.open(res.portal_url, "_blank", "noopener,noreferrer");
      } else {
        notify(res.message || "Stripe Customer Portal is not available yet.", "success");
      }
    } catch (err) {
      handleError(err, "Failed to open billing portal");
    } finally {
      setPortalLoading(false);
    }
  };

  const live = providers?.billing_mode === "live";
  const inputCls =
    "w-full rounded-lg border border-[#27272a] bg-zinc-950 px-2.5 py-1.5 font-mono text-[11px] text-zinc-200 focus:border-red-500 focus:outline-none disabled:opacity-60";

  return (
    <section className="rounded-xl border border-[#27272a] bg-[#111113]" data-testid="payment-methods-card">
      <div className="flex flex-wrap items-center justify-between gap-3 border-b border-[#18181b] px-5 py-3.5">
        <div className="flex items-center gap-2.5">
          <Wallet className="h-4 w-4 text-red-400" />
          <div>
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-sm font-semibold text-zinc-100">Payment Methods &amp; Checkout</h2>
              {providers && (
                <span
                  className={
                    "rounded-full border px-2.5 py-0.5 font-mono text-[11px] font-medium " +
                    (live ? "border-emerald-500/30 bg-emerald-500/10 text-emerald-300" : "border-zinc-700 bg-zinc-800/80 text-zinc-300")
                  }
                >
                  Billing Mode: {live ? "Live" : "Stub"}
                </span>
              )}
            </div>
            <p className="text-xs text-zinc-400">
              Upgrade with a card (Stripe, USD) or East Africa mobile money (M-Pesa, Tigo Pesa, Airtel Money, Halopesa, MTN).
            </p>
          </div>
        </div>
        {providers?.stripe_customer_exists && (
          <ActionButton variant="secondary" disabled={!canAdmin} loading={portalLoading} onClick={openPortal}>
            <ExternalLink className="h-3.5 w-3.5" />
            Manage Subscription (Stripe Portal)
          </ActionButton>
        )}
      </div>

      <div className="space-y-4 p-5">
        {error && <ErrorBanner message={error} onRetry={load} />}

        <div className="grid gap-2 sm:grid-cols-2" role="tablist" aria-label="Payment method">
          <button
            type="button"
            role="tab"
            aria-selected={method === "card"}
            onClick={() => setMethod("card")}
            className={
              "flex items-center gap-2 rounded-lg border px-3 py-2 text-left text-xs transition " +
              (method === "card" ? "border-red-500/60 bg-red-500/10 text-red-200" : "border-[#27272a] bg-zinc-950/60 text-zinc-300 hover:border-zinc-600")
            }
          >
            <CreditCard className="h-4 w-4" />
            <span>
              <span className="block font-semibold">Card (Stripe — USD)</span>
              <span className="text-[11px] text-zinc-500">Visa, Mastercard · monthly subscription</span>
            </span>
          </button>
          <button
            type="button"
            role="tab"
            aria-selected={method === "mobile_money"}
            onClick={() => setMethod("mobile_money")}
            className={
              "flex items-center gap-2 rounded-lg border px-3 py-2 text-left text-xs transition " +
              (method === "mobile_money" ? "border-red-500/60 bg-red-500/10 text-red-200" : "border-[#27272a] bg-zinc-950/60 text-zinc-300 hover:border-zinc-600")
            }
          >
            <Smartphone className="h-4 w-4" />
            <span>
              <span className="block font-semibold">Mobile Money (Tanzania / Kenya / Uganda)</span>
              <span className="text-[11px] text-zinc-500">M-Pesa, Tigo Pesa, Airtel Money, Halopesa</span>
            </span>
          </button>
        </div>

        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <label className="text-[11px] text-zinc-400">
            Plan
            <select value={selectedPlan?.plan_id || planId} onChange={(e) => setPlanId(e.target.value)} disabled={!canAdmin} className={"mt-1 " + inputCls}>
              {paidPlans.map((p) => (
                <option key={p.plan_id} value={p.plan_id}>
                  {p.name}
                </option>
              ))}
            </select>
          </label>
          {method === "mobile_money" && (
            <>
              <label className="text-[11px] text-zinc-400">
                Country / Currency
                <select value={country} onChange={(e) => changeCountry(e.target.value)} disabled={!canAdmin} className={"mt-1 " + inputCls}>
                  {COUNTRIES.map((c) => (
                    <option key={c.code} value={c.code}>
                      {c.label} ({c.currency})
                    </option>
                  ))}
                </select>
              </label>
              <label className="text-[11px] text-zinc-400">
                Network
                <select value={network} onChange={(e) => setNetwork(e.target.value)} disabled={!canAdmin} className={"mt-1 " + inputCls}>
                  {networks.map((n) => (
                    <option key={n.network} value={n.network}>
                      {n.label}
                    </option>
                  ))}
                </select>
              </label>
              <label className="text-[11px] text-zinc-400">
                Phone number
                <input
                  type="tel"
                  value={phone}
                  onChange={(e) => setPhone(e.target.value)}
                  placeholder={selectedCountry.prefix + "…"}
                  disabled={!canAdmin}
                  className={"mt-1 " + inputCls}
                />
              </label>
            </>
          )}
        </div>

        <div className="flex flex-wrap items-center justify-between gap-3 rounded-lg border border-[#27272a] bg-zinc-950/60 px-3 py-2.5 text-xs">
          <div className="text-zinc-300">
            {selectedPlan ? (
              <>
                <span className="font-semibold text-zinc-100">{selectedPlan.name}</span> ·{" "}
                <span className="font-mono text-red-300">{price ? formatAmount(price.amount_minor, currency) : "—"}</span>
                <span className="text-zinc-500"> / month</span>
                {currency !== "USD" && selectedPlan.prices?.USD && (
                  <span className="ml-2 font-mono text-[11px] text-zinc-500">(≈ {formatAmount(selectedPlan.prices.USD.amount_minor, "USD")})</span>
                )}
              </>
            ) : (
              "Loading plans…"
            )}
            {!live && <span className="ml-2 text-[11px] text-zinc-500">Stub mode: checkout is simulated instantly.</span>}
          </div>
          <ActionButton variant="primary" disabled={!canAdmin || !selectedPlan} loading={paying} onClick={pay}>
            {method === "card" ? <CreditCard className="h-3.5 w-3.5" /> : <Smartphone className="h-3.5 w-3.5" />}
            {method === "card" ? "Pay with Card" : "Pay with Mobile Money"}
          </ActionButton>
        </div>

        {pending && pending.status === "pending" && (
          <div className="rounded-lg border border-amber-500/30 bg-amber-500/10 px-3 py-2 text-xs text-amber-200">
            Payment <span className="font-mono">{pending.id}</span> is pending. Your plan upgrades automatically once the provider confirms payment.
            {pending.checkout_url && (
              <>
                {" "}
                <a href={pending.checkout_url} target="_blank" rel="noreferrer" className="font-medium text-red-300 underline">
                  Open checkout
                </a>
              </>
            )}
          </div>
        )}

        <div>
          <p className="mb-2 font-mono text-[10px] uppercase tracking-wider text-zinc-500">Payment History</p>
          {payments.length === 0 ? (
            <p className="rounded-lg border border-dashed border-[#27272a] px-3 py-4 text-center text-xs text-zinc-500">No plan payments yet.</p>
          ) : (
            <div className="overflow-x-auto rounded-lg border border-[#27272a]">
              <table className="w-full text-left text-xs">
                <thead className="border-b border-[#18181b] bg-zinc-950/60 font-mono text-[10px] uppercase tracking-wider text-zinc-500">
                  <tr>
                    <th className="px-3 py-2">Date</th>
                    <th className="px-3 py-2">Plan</th>
                    <th className="px-3 py-2">Method</th>
                    <th className="px-3 py-2">Amount</th>
                    <th className="px-3 py-2">Reference</th>
                    <th className="px-3 py-2">Status</th>
                  </tr>
                </thead>
                <tbody>
                  {payments.map((p) => (
                    <tr key={p.id} className="border-b border-[#18181b] last:border-0">
                      <td className="px-3 py-2 font-mono text-[11px] text-zinc-400">{new Date(p.created_at).toLocaleString()}</td>
                      <td className="px-3 py-2 text-zinc-200">{p.plan_id}</td>
                      <td className="px-3 py-2 text-zinc-300">
                        {p.payment_channel === "mobile_money" ? "Mobile Money" : "Card"} · {p.provider}
                        {p.network ? " · " + p.network : ""}
                      </td>
                      <td className="px-3 py-2 font-mono text-zinc-100">{formatAmount(p.amount_cents, p.currency)}</td>
                      <td className="max-w-[180px] truncate px-3 py-2 font-mono text-[11px] text-zinc-500">{p.external_ref || p.id}</td>
                      <td className="px-3 py-2">
                        <span className={"rounded-full border px-2 py-0.5 font-mono text-[10px] " + paymentTone(p.status)}>{p.status}</span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </div>
    </section>
  );
}
