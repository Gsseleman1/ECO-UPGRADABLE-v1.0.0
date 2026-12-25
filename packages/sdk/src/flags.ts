export interface FlagEvalSubject {
  subject_id: string;
  country?: string;
  device?: string;
  email?: string;
  lcp_ms?: number;
  record_exposure?: boolean;
}

export interface FlagEvaluation {
  key: string;
  variant: string;
  enabled: boolean;
  payload?: unknown;
  reason: string;
  bucket: number;
  version: number;
  flag_type: string;
}

export interface EvaluateFlagsResponse {
  project_id: string;
  subject_hash: string;
  flags: Record<string, FlagEvaluation>;
  evaluations: FlagEvaluation[];
}

export interface TrackConversionOptions {
  subject_id?: string;
  country?: string;
  device?: string;
  lcp_ms?: number;
  conversion_value?: number;
}

export interface FlagsResult<T> {
  data: T | null;
  error: { code: string; message: string; status?: number } | null;
}

export interface FlagsClient {
  evaluate: (subject: FlagEvalSubject, keys?: string[]) => Promise<FlagsResult<EvaluateFlagsResponse>>;
  isEnabled: (key: string, subject: FlagEvalSubject) => Promise<boolean>;
  trackConversion: (
    flagKey: string,
    variant: string,
    opts?: TrackConversionOptions,
  ) => Promise<FlagsResult<{ accepted: boolean; flag_key: string; variant: string }>>;
}

export function createFlagsClient(
  baseUrl: string,
  projectId: string,
  apiKey: string,
  fetchImpl: typeof fetch,
): FlagsClient {
  const root = `${baseUrl.replace(/\/+$/, "")}/api/v1/flags/${encodeURIComponent(projectId)}`;

  async function post<T>(path: string, body: unknown): Promise<FlagsResult<T>> {
    const resp = await fetchImpl(`${root}${path}`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        "X-PopDeploy-Key": apiKey,
      },
      body: JSON.stringify(body),
    });
    const json = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      const errObj = (json as { error?: { code?: string; message?: string } }).error;
      return {
        data: null,
        error: {
          code: errObj?.code ?? "flags_request_failed",
          message: errObj?.message ?? resp.statusText,
          status: resp.status,
        },
      };
    }
    return { data: json as T, error: null };
  }

  return {
    evaluate(subject: FlagEvalSubject, keys?: string[]) {
      return post<EvaluateFlagsResponse>("/evaluate", {
        subject_id: subject.subject_id,
        country: subject.country,
        device: subject.device,
        email: subject.email,
        lcp_ms: subject.lcp_ms,
        record_exposure: subject.record_exposure ?? true,
        keys: keys && keys.length > 0 ? keys : undefined,
      });
    },

    async isEnabled(key: string, subject: FlagEvalSubject): Promise<boolean> {
      const res = await post<EvaluateFlagsResponse>("/evaluate", {
        subject_id: subject.subject_id,
        country: subject.country,
        device: subject.device,
        email: subject.email,
        lcp_ms: subject.lcp_ms,
        record_exposure: subject.record_exposure ?? true,
        keys: [key],
      });
      if (res.error || !res.data) return false;
      return Boolean(res.data.flags?.[key]?.enabled);
    },

    trackConversion(flagKey: string, variant: string, opts?: TrackConversionOptions) {
      return post<{ accepted: boolean; flag_key: string; variant: string }>("/convert", {
        flag_key: flagKey,
        variant,
        subject_id: opts?.subject_id ?? "",
        country: opts?.country ?? "",
        device: opts?.device ?? "",
        lcp_ms: opts?.lcp_ms,
        conversion_value: opts?.conversion_value,
      });
    },
  };
}
