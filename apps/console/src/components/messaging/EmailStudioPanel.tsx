"use client";

import React, { useState } from "react";
import { Code2, Mail, Plus, Send, Trash2 } from "lucide-react";
import {
  messagingApi,
  renderTemplateVars,
  type EmailDelivery,
  type EmailTemplate,
} from "@/lib/messaging-api";

interface Props {
  projectId: string;
  templates: EmailTemplate[];
  deliveries: EmailDelivery[];
  onRefresh: () => Promise<void>;
}

export function EmailStudioPanel({ projectId, templates, deliveries, onRefresh }: Props) {
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);

  // Template builder
  const [slug, setSlug] = useState("");
  const [name, setName] = useState("");
  const [subjectTpl, setSubjectTpl] = useState("Welcome to PopDeploy, {{name}}!");
  const [htmlTpl, setHtmlTpl] = useState(
    "<div style='font-family:sans-serif;padding:16px'><h2>Hello {{name}}</h2><p>Your account is ready.</p></div>",
  );

  // Send test email
  const [toEmail, setToEmail] = useState("user@example.com");
  const [selectedSlug, setSelectedSlug] = useState("");
  const [varsJson, setVarsJson] = useState('{"name":"Amara","workspace":"Acme Cloud"}');

  const activeSlug = selectedSlug || templates[0]?.slug || "";
  const parsedVars: Record<string, string> = (() => {
    try {
      return JSON.parse(varsJson);
    } catch {
      return { name: "Amara" };
    }
  })();

  const handleCreateTemplate = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const res = await messagingApi.createEmailTemplate(projectId, {
        slug,
        name: name || slug,
        subject_template: subjectTpl,
        html_template: htmlTpl,
      });
      setNotice(`Saved email template "${res.template.slug}".`);
      setSelectedSlug(res.template.slug);
      setSlug("");
      setName("");
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to save template");
    } finally {
      setBusy(false);
    }
  };

  const handleSendTest = async (e: React.FormEvent) => {
    e.preventDefault();
    setError("");
    setNotice("");
    setBusy(true);
    try {
      const vars = JSON.parse(varsJson) as Record<string, string>;
      const res = await messagingApi.sendEmail(projectId, {
        to: toEmail,
        template_slug: activeSlug || undefined,
        variables: vars,
        subject: activeSlug ? undefined : subjectTpl,
        html: activeSlug ? undefined : htmlTpl,
      });
      setNotice(`Email ${res.delivery.status} (${res.delivery.provider}) to ${res.delivery.to_email}.`);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Failed to send email");
    } finally {
      setBusy(false);
    }
  };

  const handleDeleteTemplate = async (id: string) => {
    setError("");
    try {
      await messagingApi.deleteEmailTemplate(projectId, id);
      await onRefresh();
    } catch (err) {
      setError(err instanceof Error ? err.message : "Delete failed");
    }
  };

  const sdkSnippet = `import { createClient } from "@popdeploy/sdk";

const pop = createClient("${projectId}", process.env.POPDEPLOY_SERVICE_KEY!);

// 1. Enqueue a durable background job (HMAC-signed + exponential backoff + DLQ)
await pop.queues.enqueue("invoice-webhooks", { invoice_id: "inv_901" }, { delay_seconds: 0 });

// 2. Send a transactional email using a saved template
await pop.emails.send({
  to: "founder@acme.dev",
  template: "${activeSlug || "welcome-user"}",
  variables: { name: "Amara", workspace: "Acme Cloud" },
});`;

  return (
    <div data-testid="email-studio-panel" className="space-y-5">
      {notice && (
        <div data-testid="email-studio-notice" className="rounded-lg border border-emerald-500/40 bg-emerald-500/10 px-4 py-2.5 text-sm text-emerald-200">
          {notice}
        </div>
      )}
      {error && (
        <div className="rounded-lg border border-red-500/50 bg-red-600/15 px-4 py-2.5 text-sm text-red-200">
          {error}
        </div>
      )}

      <div className="grid gap-4 lg:grid-cols-12">
        {/* Create Template + Live Preview */}
        <form
          onSubmit={handleCreateTemplate}
          data-testid="create-email-template-form"
          className="space-y-3 rounded-xl border border-white/10 bg-[#0b0b0e] p-4 lg:col-span-7"
        >
          <div className="flex items-center gap-2 text-sm font-semibold text-white">
            <Plus className="h-4 w-4 text-red-500" /> Reusable Email Template Builder
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Template Slug</label>
              <input
                data-testid="email-tpl-slug-input"
                required
                value={slug}
                onChange={(e) => setSlug(e.target.value)}
                placeholder="order-confirmed"
                className="w-full rounded-lg border border-white/15 bg-black px-3 py-2 text-sm text-white"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Display Name</label>
              <input
                data-testid="email-tpl-name-input"
                value={name}
                onChange={(e) => setName(e.target.value)}
                placeholder="Order Confirmed"
                className="w-full rounded-lg border border-white/15 bg-black px-3 py-2 text-sm text-white"
              />
            </div>
          </div>
          <div>
            <label className="mb-1 block text-xs text-zinc-400">Subject Template (supports {"{{variable}}"})</label>
            <input
              data-testid="email-tpl-subject-input"
              required
              value={subjectTpl}
              onChange={(e) => setSubjectTpl(e.target.value)}
              className="w-full rounded-lg border border-white/15 bg-black px-3 py-2 text-sm text-white"
            />
          </div>
          <div>
            <label className="mb-1 block text-xs text-zinc-400">HTML Body Template</label>
            <textarea
              data-testid="email-tpl-html-input"
              rows={3}
              required
              value={htmlTpl}
              onChange={(e) => setHtmlTpl(e.target.value)}
              className="w-full rounded-lg border border-white/15 bg-black p-2.5 font-mono text-xs text-zinc-200"
            />
          </div>
          <div className="rounded-lg border border-white/10 bg-white p-3 text-black">
            <div className="mb-1 text-[10px] font-semibold uppercase tracking-wider text-zinc-500">
              Live Preview — Subject: {renderTemplateVars(subjectTpl, parsedVars)}
            </div>
            <div
              data-testid="email-live-preview"
              className="text-xs"
              dangerouslySetInnerHTML={{ __html: renderTemplateVars(htmlTpl, parsedVars) }}
            />
          </div>
          <div className="flex justify-end">
            <button
              type="submit"
              disabled={busy}
              data-testid="save-email-tpl-btn"
              className="rounded-lg bg-red-600 px-4 py-2 text-xs font-semibold text-white hover:bg-red-500 disabled:opacity-50"
            >
              Save Template
            </button>
          </div>
        </form>

        {/* Send Test Email + Saved Templates */}
        <div className="space-y-4 lg:col-span-5">
          <form
            onSubmit={handleSendTest}
            data-testid="send-test-email-form"
            className="space-y-3 rounded-xl border border-red-500/30 bg-[#0b0b0e] p-4"
          >
            <div className="flex items-center gap-2 text-sm font-semibold text-white">
              <Mail className="h-4 w-4 text-red-500" /> Send Transactional Email
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Recipient (To)</label>
              <input
                data-testid="send-email-to-input"
                type="email"
                required
                value={toEmail}
                onChange={(e) => setToEmail(e.target.value)}
                className="w-full rounded-lg border border-white/15 bg-black px-3 py-2 text-sm text-white"
              />
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Template</label>
              <select
                data-testid="send-email-tpl-select"
                value={activeSlug}
                onChange={(e) => setSelectedSlug(e.target.value)}
                className="w-full rounded-lg border border-white/15 bg-black px-3 py-2 text-sm text-white"
              >
                <option value="">(Use raw subject & HTML from editor)</option>
                {templates.map((t) => (
                  <option key={t.id} value={t.slug}>
                    {t.slug} — {t.name}
                  </option>
                ))}
              </select>
            </div>
            <div>
              <label className="mb-1 block text-xs text-zinc-400">Variables (JSON)</label>
              <textarea
                data-testid="send-email-vars-input"
                rows={2}
                value={varsJson}
                onChange={(e) => setVarsJson(e.target.value)}
                className="w-full rounded-lg border border-white/15 bg-black p-2 font-mono text-xs text-zinc-200"
              />
            </div>
            <button
              type="submit"
              disabled={busy}
              data-testid="send-test-email-btn"
              className="inline-flex w-full items-center justify-center gap-1.5 rounded-lg bg-white px-4 py-2 text-xs font-semibold text-black hover:bg-zinc-200"
            >
              <Send className="h-3.5 w-3.5" /> Send Test Email
            </button>
          </form>

          <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-4 space-y-2">
            <div className="text-xs font-semibold uppercase tracking-wider text-zinc-400">
              Saved Templates ({templates.length})
            </div>
            {templates.length === 0 ? (
              <div className="text-xs text-zinc-500">No templates saved yet.</div>
            ) : (
              templates.map((t) => (
                <div
                  key={t.id}
                  data-testid={"email-tpl-row-" + t.slug}
                  className="flex items-center justify-between rounded-lg border border-white/10 bg-black/50 px-3 py-2 text-xs"
                >
                  <div>
                    <div className="font-mono font-semibold text-white">{t.slug}</div>
                    <div className="text-zinc-400">{t.subject_template}</div>
                  </div>
                  <button
                    type="button"
                    onClick={() => handleDeleteTemplate(t.id)}
                    className="rounded border border-white/10 p-1 text-zinc-400 hover:border-red-500/40 hover:text-red-300"
                  >
                    <Trash2 className="h-3 w-3" />
                  </button>
                </div>
              ))
            )}
          </div>
        </div>
      </div>

      {/* Delivery Logs Table */}
      <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-4 space-y-3">
        <div className="text-sm font-semibold text-white">Per-Project Email Delivery Logs</div>
        {deliveries.length === 0 ? (
          <div className="text-xs text-zinc-500">No emails sent yet.</div>
        ) : (
          <div className="overflow-x-auto" data-testid="email-deliveries-table">
            <table className="w-full text-left text-xs">
              <thead className="border-b border-white/10 text-zinc-400">
                <tr>
                  <th className="py-2 pr-3">Recipient</th>
                  <th className="py-2 pr-3">Template</th>
                  <th className="py-2 pr-3">Rendered Subject</th>
                  <th className="py-2 pr-3">Provider</th>
                  <th className="py-2">Status</th>
                </tr>
              </thead>
              <tbody className="divide-y divide-white/5 text-zinc-200">
                {deliveries.map((d) => (
                  <tr key={d.id}>
                    <td className="py-2 pr-3 font-mono">{d.to_email}</td>
                    <td className="py-2 pr-3 font-mono text-zinc-400">{d.template_slug || "raw"}</td>
                    <td className="py-2 pr-3">{d.subject_rendered}</td>
                    <td className="py-2 pr-3 text-zinc-400">{d.provider}</td>
                    <td className="py-2">
                      <span className="rounded-full border border-emerald-500/40 bg-emerald-500/10 px-2 py-0.5 text-[10px] font-semibold text-emerald-300">
                        {d.status}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      {/* @popdeploy/sdk Snippet */}
      <div className="rounded-xl border border-white/10 bg-[#0b0b0e] p-4 space-y-2">
        <div className="flex items-center gap-2 text-xs font-semibold uppercase tracking-wider text-zinc-400">
          <Code2 className="h-3.5 w-3.5 text-red-500" /> @popdeploy/sdk Quickstart
        </div>
        <pre className="overflow-x-auto rounded-lg bg-black p-3 font-mono text-xs text-zinc-300">
          {sdkSnippet}
        </pre>
      </div>
    </div>
  );
}
