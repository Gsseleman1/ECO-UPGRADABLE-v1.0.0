import type {
  CreateCronJobInput,
  CreateDBEventWebhookInput,
  CronJob,
  CronJobRun,
  DBEventWebhook,
  DBWebhookTestDelivery,
  UpdateCronJobInput,
} from "@eco/shared-types";
import { apiClient } from "./api";

const API_BASE = (
  process.env.NEXT_PUBLIC_API_BASE_URL || "http://localhost:8080"
).replace(/\/+$/, "");

let demoSeq = 100;
const demoCrons: Record<string, CronJob[]> = {};
const demoCronRuns: Record<string, CronJobRun[]> = {};
const demoWebhooks: Record<string, DBEventWebhook[]> = {};

function ensureDemo(projectId: string) {
  if (!demoCrons[projectId]) {
    const now = Date.now();
    const c1 = "cron_demo_billing";
    const c2 = "cron_demo_cleanup";
    demoCrons[projectId] = [
      {
        id: c1,
        project_id: projectId,
        name: "Hourly M-Pesa & Invoice Reconciliation",
        schedule_cron: "0 * * * *",
        timezone: "UTC",
        target_url: "https://edge-commerce.popdeploy.app/api/cron/reconcile",
        http_method: "POST",
        headers: {},
        payload_json: '{"batch_size":250}',
        signing_secret: "whsec_demo_reconcile_9f42a8c1",
        enabled: true,
        last_run_at: new Date(now - 18 * 60_000).toISOString(),
        last_status: "succeeded",
        next_run_at: new Date(now + 42 * 60_000).toISOString(),
        created_at: new Date(now - 86400_000).toISOString(),
      },
      {
        id: c2,
        project_id: projectId,
        name: "Nightly Expired Session Cleanup",
        schedule_cron: "0 0 * * *",
        timezone: "UTC",
        target_url: "https://edge-commerce.popdeploy.app/api/cron/cleanup",
        http_method: "POST",
        headers: {},
        payload_json: '{"older_than_days":14}',
        signing_secret: "whsec_demo_cleanup_4b81e2d9",
        enabled: true,
        last_run_at: new Date(now - 6 * 3600_000).toISOString(),
        last_status: "succeeded",
        next_run_at: new Date(now + 18 * 3600_000).toISOString(),
        created_at: new Date(now - 2 * 86400_000).toISOString(),
      },
    ];
    demoCronRuns[c1] = [
      {
        id: "crun_demo_1",
        cron_job_id: c1,
        project_id: projectId,
        trigger_source: "schedule",
        status: "succeeded",
        http_status: 200,
        duration_ms: 84,
        response_snippet: '{"reconciled":19,"status":"ok"}',
        started_at: new Date(now - 18 * 60_000).toISOString(),
        finished_at: new Date(now - 18 * 60_000 + 84).toISOString(),
      },
    ];
    demoCronRuns[c2] = [];
  }
  if (!demoWebhooks[projectId]) {
    const now = Date.now();
    demoWebhooks[projectId] = [
      {
        id: "dbwh_demo_orders",
        project_id: projectId,
        name: "Order Created Fulfillment Worker",
        table_name: "orders",
        events: ["INSERT", "UPDATE"],
        target_url: "https://edge-commerce.popdeploy.app/api/hooks/order-events",
        signing_secret: "whsec_demo_orders_7e3c91a4",
        enabled: true,
        last_triggered_at: new Date(now - 7 * 60_000).toISOString(),
        last_status: "delivered",
        total_deliveries: 14,
        created_at: new Date(now - 86400_000).toISOString(),
      },
    ];
  }
}

async function liveFetch<T>(path: string, init?: RequestInit): Promise<T> {
  const token = apiClient.getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(token ? { Authorization: `Bearer ${token}` } : {}),
  };
  const res = await fetch(`${API_BASE}${path}`, { ...init, headers });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const msg = data?.error?.message || data?.message || `Request failed (${res.status})`;
    throw new Error(msg);
  }
  return data as T;
}

export const automationApi = {
  async listCrons(projectId: string): Promise<CronJob[]> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      return [...demoCrons[projectId]];
    }
    const res = await liveFetch<{ crons: CronJob[] }>(`/api/v1/projects/${projectId}/crons`);
    return res.crons || [];
  },

  async createCron(projectId: string, input: CreateCronJobInput): Promise<CronJob> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const id = `cron_demo_${++demoSeq}`;
      const now = new Date();
      const job: CronJob = {
        id,
        project_id: projectId,
        name: input.name,
        schedule_cron: input.schedule_cron,
        timezone: input.timezone || "UTC",
        target_url: input.target_url,
        http_method: input.http_method || "POST",
        headers: input.headers || {},
        payload_json: input.payload_json || "{}",
        signing_secret: input.signing_secret || `whsec_demo_${demoSeq}a9f2`,
        enabled: input.enabled ?? true,
        last_status: "idle",
        next_run_at: new Date(now.getTime() + 5 * 60_000).toISOString(),
        created_at: now.toISOString(),
      };
      demoCrons[projectId] = [job, ...demoCrons[projectId]];
      demoCronRuns[id] = [];
      return job;
    }
    const res = await liveFetch<{ cron: CronJob }>(`/api/v1/projects/${projectId}/crons`, {
      method: "POST",
      body: JSON.stringify(input),
    });
    return res.cron;
  },

  async updateCron(projectId: string, cronId: string, input: UpdateCronJobInput): Promise<CronJob> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const list = demoCrons[projectId];
      const idx = list.findIndex((j) => j.id === cronId);
      if (idx === -1) throw new Error("Cron job not found");
      const updated = { ...list[idx], ...input };
      list[idx] = updated;
      return updated;
    }
    const res = await liveFetch<{ cron: CronJob }>(`/api/v1/projects/${projectId}/crons/${cronId}`, {
      method: "PATCH",
      body: JSON.stringify(input),
    });
    return res.cron;
  },

  async deleteCron(projectId: string, cronId: string): Promise<void> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      demoCrons[projectId] = demoCrons[projectId].filter((j) => j.id !== cronId);
      delete demoCronRuns[cronId];
      return;
    }
    await liveFetch<{ deleted: boolean }>(`/api/v1/projects/${projectId}/crons/${cronId}`, {
      method: "DELETE",
    });
  },

  async runCronNow(projectId: string, cronId: string): Promise<{ run: CronJobRun; cron: CronJob }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const job = demoCrons[projectId].find((j) => j.id === cronId);
      if (!job) throw new Error("Cron job not found");
      const now = new Date();
      const run: CronJobRun = {
        id: `crun_demo_${++demoSeq}`,
        cron_job_id: cronId,
        project_id: projectId,
        trigger_source: "manual",
        status: "succeeded",
        http_status: 200,
        duration_ms: 63,
        response_snippet: '{"ok":true,"worker":"popdeploy-edge"}',
        started_at: now.toISOString(),
        finished_at: new Date(now.getTime() + 63).toISOString(),
      };
      demoCronRuns[cronId] = [run, ...(demoCronRuns[cronId] || [])];
      job.last_run_at = run.finished_at;
      job.last_status = "succeeded";
      return { run, cron: { ...job } };
    }
    return liveFetch<{ run: CronJobRun; cron: CronJob }>(
      `/api/v1/projects/${projectId}/crons/${cronId}/run`,
      { method: "POST" }
    );
  },

  async listCronRuns(projectId: string, cronId: string): Promise<CronJobRun[]> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      return [...(demoCronRuns[cronId] || [])];
    }
    const res = await liveFetch<{ runs: CronJobRun[] }>(
      `/api/v1/projects/${projectId}/crons/${cronId}/runs`
    );
    return res.runs || [];
  },

  async listDBWebhooks(projectId: string): Promise<DBEventWebhook[]> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      return [...demoWebhooks[projectId]];
    }
    const res = await liveFetch<{ webhooks: DBEventWebhook[] }>(
      `/api/v1/projects/${projectId}/db-webhooks`
    );
    return res.webhooks || [];
  },

  async createDBWebhook(projectId: string, input: CreateDBEventWebhookInput): Promise<DBEventWebhook> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const wh: DBEventWebhook = {
        id: `dbwh_demo_${++demoSeq}`,
        project_id: projectId,
        name: input.name,
        table_name: input.table_name,
        events: input.events,
        target_url: input.target_url,
        signing_secret: input.signing_secret || `whsec_demo_${demoSeq}d4c1`,
        enabled: input.enabled ?? true,
        last_status: "idle",
        total_deliveries: 0,
        created_at: new Date().toISOString(),
      };
      demoWebhooks[projectId] = [wh, ...demoWebhooks[projectId]];
      return wh;
    }
    const res = await liveFetch<{ webhook: DBEventWebhook }>(
      `/api/v1/projects/${projectId}/db-webhooks`,
      { method: "POST", body: JSON.stringify(input) }
    );
    return res.webhook;
  },

  async deleteDBWebhook(projectId: string, webhookId: string): Promise<void> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      demoWebhooks[projectId] = demoWebhooks[projectId].filter((w) => w.id !== webhookId);
      return;
    }
    await liveFetch<{ deleted: boolean }>(
      `/api/v1/projects/${projectId}/db-webhooks/${webhookId}`,
      { method: "DELETE" }
    );
  },

  async testDBWebhook(
    projectId: string,
    webhookId: string
  ): Promise<{ delivery: DBWebhookTestDelivery; webhook: DBEventWebhook }> {
    if (apiClient.isDemoMode()) {
      ensureDemo(projectId);
      const wh = demoWebhooks[projectId].find((w) => w.id === webhookId);
      if (!wh) throw new Error("Webhook not found");
      wh.last_triggered_at = new Date().toISOString();
      wh.last_status = "delivered";
      wh.total_deliveries += 1;
      return {
        delivery: {
          delivery_id: `dlv_demo_${++demoSeq}`,
          webhook_id: wh.id,
          event: "TEST",
          table: wh.table_name,
          status: "delivered",
          http_status: 200,
          duration_ms: 48,
          response_snippet: '{"received":true}',
        },
        webhook: { ...wh },
      };
    }
    return liveFetch<{ delivery: DBWebhookTestDelivery; webhook: DBEventWebhook }>(
      `/api/v1/projects/${projectId}/db-webhooks/${webhookId}/test`,
      { method: "POST" }
    );
  },
};
