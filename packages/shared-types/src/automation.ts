// Upgrade 19: Scheduled Cron Workers & Database Event Webhooks

export interface CronJob {
  id: string;
  project_id: string;
  name: string;
  schedule_cron: string;
  timezone: string;
  target_url: string;
  http_method: "GET" | "POST" | "PUT" | string;
  headers: Record<string, string>;
  payload_json: string;
  signing_secret?: string;
  enabled: boolean;
  last_run_at?: string | null;
  last_status: string;
  next_run_at?: string | null;
  created_at: string;
}

export interface CronJobRun {
  id: string;
  cron_job_id: string;
  project_id: string;
  trigger_source: "schedule" | "manual" | string;
  status: "succeeded" | "failed" | string;
  http_status: number;
  duration_ms: number;
  response_snippet?: string;
  error_message?: string;
  started_at: string;
  finished_at?: string | null;
}

export interface DBEventWebhook {
  id: string;
  project_id: string;
  name: string;
  table_name: string;
  events: Array<"INSERT" | "UPDATE" | "DELETE" | string>;
  target_url: string;
  signing_secret?: string;
  enabled: boolean;
  last_triggered_at?: string | null;
  last_status: string;
  total_deliveries: number;
  created_at: string;
}

export interface CreateCronJobInput {
  name: string;
  schedule_cron: string;
  timezone?: string;
  target_url: string;
  http_method?: "GET" | "POST" | "PUT";
  headers?: Record<string, string>;
  payload_json?: string;
  signing_secret?: string;
  enabled?: boolean;
}

export interface UpdateCronJobInput {
  name?: string;
  schedule_cron?: string;
  timezone?: string;
  target_url?: string;
  http_method?: "GET" | "POST" | "PUT";
  headers?: Record<string, string>;
  payload_json?: string;
  enabled?: boolean;
}

export interface CreateDBEventWebhookInput {
  name: string;
  table_name: string;
  events: Array<"INSERT" | "UPDATE" | "DELETE">;
  target_url: string;
  signing_secret?: string;
  enabled?: boolean;
}

export interface DBWebhookTestDelivery {
  delivery_id: string;
  webhook_id: string;
  event: string;
  table: string;
  status: string;
  http_status: number;
  duration_ms: number;
  response_snippet?: string;
  error_message?: string;
}
