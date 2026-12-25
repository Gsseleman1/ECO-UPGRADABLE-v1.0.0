import { apiClient } from "./api";

export type QueueMessageStatus = "queued" | "processing" | "succeeded" | "retrying" | "dead_letter";

export interface JobQueue {
  id: string;
  project_id: string;
  name: string;
  target_url: string;
  signing_secret: string;
  max_retries: number;
  backoff_base_seconds: number;
  rate_limit_per_min: number;
  concurrency_limit: number;
  paused: boolean;
  created_at: string;
  updated_at: string;
}

export interface QueueMessage {
  id: string;
  queue_id: string;
  project_id: string;
  payload_json: unknown;
  status: QueueMessageStatus;
  attempts: number;
  max_retries: number;
  next_run_at: string;
  last_http_status: number;
  last_error: string;
  last_duration_ms: number;
  created_at: string;
  completed_at?: string;
}

export interface QueuesSummary {
  total_queues: number;
  queued: number;
  succeeded: number;
  dead_letter: number;
}

export interface EmailTemplate {
  id: string;
  project_id: string;
  slug: string;
  name: string;
  subject_template: string;
  html_template: string;
  text_template: string;
  from_name: string;
  updated_at: string;
  created_at: string;
}

export interface EmailDelivery {
  id: string;
  project_id: string;
  template_slug: string;
  to_email: string;
  subject_rendered: string;
  provider: "resend_live" | "sandbox";
  status: "sent" | "failed" | "sandbox_logged";
  provider_message_id: string;
  error_message: string;
  created_at: string;
}

const API_BASE = (process.env.NEXT_PUBLIC_API_BASE_URL || "http://localhost:8080").replace(/\/+$/, "");

async function liveRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const token = apiClient.getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(token ? { Authorization: "Bearer " + token } : {}),
  };
  const res = await fetch(API_BASE + path, {
    ...init,
    headers: { ...headers, ...(init?.headers as Record<string, string> | undefined) },
  });
  const json = await res.json().catch(() => ({}));
  if (!res.ok) {
    const msg = (json as { error?: { message?: string } })?.error?.message || "HTTP " + res.status;
    throw new Error(msg);
  }
  return json as T;
}

export function renderTemplateVars(tpl: string, vars: Record<string, string>): string {
  return tpl.replace(/\{\{\s*([a-zA-Z0-9_.-]+)\s*\}\}/g, (m, k) => (k in vars ? vars[k] : m));
}

// --- Isolated Demo Mode state (never used in Live Mode) ---
const demoQueues: Record<string, JobQueue[]> = {};
const demoMessages: Record<string, QueueMessage[]> = {};
const demoTemplates: Record<string, EmailTemplate[]> = {};
const demoDeliveries: Record<string, EmailDelivery[]> = {};

function ensureDemo(projectId: string) {
  const now = new Date().toISOString();
  if (!demoQueues[projectId]) {
    demoQueues[projectId] = [
      {
        id: "q_demo_invoices",
        project_id: projectId,
        name: "invoice-webhooks",
        target_url: "https://api.popdeploy.dev/healthz",
        signing_secret: "qsec_demo_9f8a7b6c5d4e3f2a",
        max_retries: 3,
        backoff_base_seconds: 5,
        rate_limit_per_min: 120,
        concurrency_limit: 5,
        paused: false,
        created_at: now,
        updated_at: now,
      },
    ];
    demoMessages[projectId] = [
      {
        id: "qmsg_demo_dlq_1",
        queue_id: "q_demo_invoices",
        project_id: projectId,
        payload_json: { invoice_id: "inv_901", amount_usd: 49 },
        status: "dead_letter",
        attempts: 3,
        max_retries: 3,
        next_run_at: now,
        last_http_status: 503,
        last_error: "HTTP 503: upstream billing timeout",
        last_duration_ms: 412,
        created_at: now,
        completed_at: now,
      },
      {
        id: "qmsg_demo_ok_1",
        queue_id: "q_demo_invoices",
        project_id: projectId,
        payload_json: { invoice_id: "inv_900", amount_usd: 29 },
        status: "succeeded",
        attempts: 1,
        max_retries: 3,
        next_run_at: now,
        last_http_status: 200,
        last_error: "",
        last_duration_ms: 48,
        created_at: now,
        completed_at: now,
      },
    ];
  }
  if (!demoTemplates[projectId]) {
    demoTemplates[projectId] = [
      {
        id: "etpl_demo_welcome",
        project_id: projectId,
        slug: "welcome-user",
        name: "Welcome Onboarding",
        subject_template: "Welcome to PopDeploy, {{name}}!",
        html_template: "<div style='font-family:sans-serif;padding:16px'><h2>Hi {{name}},</h2><p>Your workspace <strong>{{workspace}}</strong> is live on PopDeploy.</p></div>",
        text_template: "Hi {{name}}, your workspace {{workspace}} is live on PopDeploy.",
        from_name: "PopDeploy",
        created_at: now,
        updated_at: now,
      },
    ];
    demoDeliveries[projectId] = [
      {
        id: "edlv_demo_1",
        project_id: projectId,
        template_slug: "welcome-user",
        to_email: "founder@acme.dev",
        subject_rendered: "Welcome to PopDeploy, Amara!",
        provider: "sandbox",
        status: "sandbox_logged",
        provider_message_id: "sbx_demo_001",
        error_message: "",
        created_at: now,
      },
    ];
  }
}

export const messagingApi = {
  async listQueues(projectId: string): Promise<{ queues: JobQueue[]; summary: QueuesSummary }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const queues = demoQueues[projectId];
      const msgs = demoMessages[projectId];
      return {
        queues: [...queues],
        summary: {
          total_queues: queues.length,
          queued: msgs.filter((m) => m.status === "queued" || m.status === "retrying").length,
          succeeded: msgs.filter((m) => m.status === "succeeded").length,
          dead_letter: msgs.filter((m) => m.status === "dead_letter").length,
        },
      };
    }
    return liveRequest(`/api/v1/projects/${projectId}/queues`);
  },

  async createQueue(
    projectId: string,
    input: {
      name: string;
      target_url: string;
      max_retries?: number;
      backoff_base_seconds?: number;
      rate_limit_per_min?: number;
      concurrency_limit?: number;
    },
  ): Promise<{ queue: JobQueue }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const now = new Date().toISOString();
      const q: JobQueue = {
        id: "q_demo_" + Math.random().toString(36).slice(2, 8),
        project_id: projectId,
        name: input.name.trim().toLowerCase(),
        target_url: input.target_url.trim(),
        signing_secret: "qsec_demo_" + Math.random().toString(16).slice(2, 14),
        max_retries: input.max_retries ?? 5,
        backoff_base_seconds: input.backoff_base_seconds ?? 5,
        rate_limit_per_min: input.rate_limit_per_min ?? 60,
        concurrency_limit: input.concurrency_limit ?? 5,
        paused: false,
        created_at: now,
        updated_at: now,
      };
      demoQueues[projectId].unshift(q);
      return { queue: q };
    }
    return liveRequest(`/api/v1/projects/${projectId}/queues`, {
      method: "POST",
      body: JSON.stringify(input),
    });
  },

  async togglePauseQueue(projectId: string, queueId: string, paused: boolean): Promise<{ queue: JobQueue }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const q = demoQueues[projectId].find((x) => x.id === queueId);
      if (!q) throw new Error("queue not found");
      q.paused = paused;
      q.updated_at = new Date().toISOString();
      return { queue: { ...q } };
    }
    return liveRequest(`/api/v1/projects/${projectId}/queues/${queueId}`, {
      method: "PATCH",
      body: JSON.stringify({ paused }),
    });
  },

  async deleteQueue(projectId: string, queueId: string): Promise<void> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      demoQueues[projectId] = demoQueues[projectId].filter((x) => x.id !== queueId);
      demoMessages[projectId] = demoMessages[projectId].filter((m) => m.queue_id !== queueId);
      return;
    }
    await liveRequest(`/api/v1/projects/${projectId}/queues/${queueId}`, { method: "DELETE" });
  },

  async listMessages(projectId: string, queueId: string, status = ""): Promise<{ messages: QueueMessage[] }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const msgs = demoMessages[projectId].filter(
        (m) => m.queue_id === queueId && (!status || m.status === status),
      );
      return { messages: [...msgs] };
    }
    const qs = status ? `?status=${encodeURIComponent(status)}` : "";
    return liveRequest(`/api/v1/projects/${projectId}/queues/${queueId}/messages${qs}`);
  },

  async enqueueMessage(
    projectId: string,
    queueId: string,
    payload: unknown,
    delaySeconds = 0,
  ): Promise<{ message: QueueMessage }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const q = demoQueues[projectId].find((x) => x.id === queueId);
      const now = new Date().toISOString();
      const msg: QueueMessage = {
        id: "qmsg_demo_" + Math.random().toString(36).slice(2, 8),
        queue_id: queueId,
        project_id: projectId,
        payload_json: payload,
        status: "queued",
        attempts: 0,
        max_retries: q?.max_retries ?? 5,
        next_run_at: now,
        last_http_status: 0,
        last_error: "",
        last_duration_ms: 0,
        created_at: now,
      };
      demoMessages[projectId].unshift(msg);
      return { message: msg };
    }
    return liveRequest(`/api/v1/projects/${projectId}/queues/${queueId}/messages`, {
      method: "POST",
      body: JSON.stringify({ payload, delay_seconds: delaySeconds }),
    });
  },

  async dispatchNow(projectId: string, queueId: string): Promise<{ dispatched: number; messages: QueueMessage[] }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const now = new Date().toISOString();
      const due = demoMessages[projectId].filter(
        (m) => m.queue_id === queueId && (m.status === "queued" || m.status === "retrying"),
      );
      for (const m of due) {
        m.attempts += 1;
        m.status = "succeeded";
        m.last_http_status = 200;
        m.last_error = "";
        m.last_duration_ms = 42;
        m.completed_at = now;
      }
      return { dispatched: due.length, messages: due };
    }
    return liveRequest(`/api/v1/projects/${projectId}/queues/${queueId}/dispatch`, { method: "POST" });
  },

  async replayMessage(projectId: string, queueId: string, messageId: string, dispatchNow = true): Promise<{ message: QueueMessage }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const m = demoMessages[projectId].find((x) => x.id === messageId && x.queue_id === queueId);
      if (!m) throw new Error("message not found");
      m.attempts = dispatchNow ? 1 : 0;
      m.status = dispatchNow ? "succeeded" : "queued";
      m.last_http_status = dispatchNow ? 200 : 0;
      m.last_error = "";
      m.completed_at = dispatchNow ? new Date().toISOString() : undefined;
      return { message: { ...m } };
    }
    return liveRequest(`/api/v1/projects/${projectId}/queues/${queueId}/messages/${messageId}/replay`, {
      method: "POST",
      body: JSON.stringify({ dispatch_now: dispatchNow }),
    });
  },

  async listEmailTemplates(projectId: string): Promise<{ templates: EmailTemplate[] }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      return { templates: [...demoTemplates[projectId]] };
    }
    return liveRequest(`/api/v1/projects/${projectId}/email-templates`);
  },

  async createEmailTemplate(
    projectId: string,
    input: {
      slug: string;
      name: string;
      subject_template: string;
      html_template: string;
      text_template?: string;
      from_name?: string;
    },
  ): Promise<{ template: EmailTemplate }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const now = new Date().toISOString();
      const tpl: EmailTemplate = {
        id: "etpl_demo_" + Math.random().toString(36).slice(2, 8),
        project_id: projectId,
        slug: input.slug.trim().toLowerCase(),
        name: input.name.trim(),
        subject_template: input.subject_template,
        html_template: input.html_template,
        text_template: input.text_template ?? "",
        from_name: input.from_name || "PopDeploy",
        created_at: now,
        updated_at: now,
      };
      demoTemplates[projectId].unshift(tpl);
      return { template: tpl };
    }
    return liveRequest(`/api/v1/projects/${projectId}/email-templates`, {
      method: "POST",
      body: JSON.stringify(input),
    });
  },

  async deleteEmailTemplate(projectId: string, templateId: string): Promise<void> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      demoTemplates[projectId] = demoTemplates[projectId].filter((t) => t.id !== templateId);
      return;
    }
    await liveRequest(`/api/v1/projects/${projectId}/email-templates/${templateId}`, { method: "DELETE" });
  },

  async sendEmail(
    projectId: string,
    input: {
      to: string;
      template_slug?: string;
      variables?: Record<string, string>;
      subject?: string;
      html?: string;
    },
  ): Promise<{ delivery: EmailDelivery; rendered_html: string }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const tpl = input.template_slug
        ? demoTemplates[projectId].find((t) => t.slug === input.template_slug)
        : undefined;
      const vars = input.variables || {};
      const subjectRendered = renderTemplateVars(input.subject || tpl?.subject_template || "PopDeploy Notification", vars);
      const htmlRendered = renderTemplateVars(input.html || tpl?.html_template || "<p>Hello</p>", vars);
      const d: EmailDelivery = {
        id: "edlv_demo_" + Math.random().toString(36).slice(2, 8),
        project_id: projectId,
        template_slug: input.template_slug || "",
        to_email: input.to,
        subject_rendered: subjectRendered,
        provider: "sandbox",
        status: "sandbox_logged",
        provider_message_id: "sbx_" + Math.random().toString(36).slice(2, 8),
        error_message: "",
        created_at: new Date().toISOString(),
      };
      demoDeliveries[projectId].unshift(d);
      return { delivery: d, rendered_html: htmlRendered };
    }
    return liveRequest(`/api/v1/projects/${projectId}/emails/send`, {
      method: "POST",
      body: JSON.stringify(input),
    });
  },

  async listEmailDeliveries(projectId: string): Promise<{ deliveries: EmailDelivery[] }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      return { deliveries: [...demoDeliveries[projectId]] };
    }
    return liveRequest(`/api/v1/projects/${projectId}/emails/deliveries`);
  },
};
