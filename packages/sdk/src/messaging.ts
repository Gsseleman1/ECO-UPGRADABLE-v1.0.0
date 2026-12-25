export interface EnqueueOptions {
  delay_seconds?: number;
  max_retries?: number;
}

export interface QueueMessageRecord {
  id: string;
  queue_id: string;
  project_id: string;
  payload_json: unknown;
  status: "queued" | "processing" | "succeeded" | "retrying" | "dead_letter";
  attempts: number;
  max_retries: number;
  next_run_at: string;
  last_http_status: number;
  last_error: string;
  last_duration_ms: number;
  created_at: string;
  completed_at?: string;
}

export interface SendEmailInput {
  to: string;
  template?: string;
  template_slug?: string;
  variables?: Record<string, string>;
  subject?: string;
  html?: string;
  text?: string;
  from_name?: string;
}

export interface EmailDeliveryRecord {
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

export interface MessagingResult<T> {
  data: T | null;
  error: { code: string; message: string; status?: number } | null;
}

export interface QueuesClient {
  enqueue: (
    queueName: string,
    payload: Record<string, unknown>,
    opts?: EnqueueOptions,
  ) => Promise<MessagingResult<{ message: QueueMessageRecord }>>;
}

export interface EmailsClient {
  send: (
    input: SendEmailInput,
  ) => Promise<MessagingResult<{ delivery: EmailDeliveryRecord; rendered_html: string }>>;
}

export function createMessagingClients(
  baseUrl: string,
  projectId: string,
  apiKey: string,
  fetchImpl: typeof fetch,
): { queues: QueuesClient; emails: EmailsClient } {
  const root = `${baseUrl.replace(/\/+$/, "")}/api/v1/messaging/${encodeURIComponent(projectId)}`;

  async function post<T>(path: string, body: unknown): Promise<MessagingResult<T>> {
    const resp = await fetchImpl(`${root}${path}`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        apikey: apiKey,
        Authorization: `Bearer ${apiKey}`,
      },
      body: JSON.stringify(body),
    });
    const json = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      const errObj = (json as { error?: { code?: string; message?: string } }).error;
      return {
        data: null,
        error: {
          code: errObj?.code ?? "messaging_error",
          message: errObj?.message ?? resp.statusText,
          status: resp.status,
        },
      };
    }
    return { data: json as T, error: null };
  }

  return {
    queues: {
      enqueue(queueName, payload, opts) {
        return post<{ message: QueueMessageRecord }>(
          `/queues/${encodeURIComponent(queueName)}/enqueue`,
          {
            payload,
            delay_seconds: opts?.delay_seconds ?? 0,
            max_retries: opts?.max_retries,
          },
        );
      },
    },
    emails: {
      send(input) {
        return post<{ delivery: EmailDeliveryRecord; rendered_html: string }>(
          "/emails/send",
          input,
        );
      },
    },
  };
}
