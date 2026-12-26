import { apiClient, getApiBaseUrl } from "./api";
import {
  createDemoSignedUrl,
  ensureDemoEvents,
  ensureDemoSettings,
  ensureDemoTokens,
  getDemoTransformSummary,
  markDemoUpload,
  runDemoImageTransform,
  saveDemoSettings,
} from "./mediaopt-demo";
import { fetchWithTimeout } from "./request-policy";

export { generateSamplePngBlob } from "./mediaopt-demo";

export interface ImageOptSettings {
  project_id: string;
  org_id: string;
  enabled: boolean;
  allowed_widths: number[];
  default_quality: number;
  auto_webp: boolean;
  auto_avif: boolean;
  max_file_size_mb: number;
  cache_ttl_seconds: number;
  updated_at: string;
}

export interface StorageSignedToken {
  id: string;
  org_id: string;
  project_id: string;
  bucket_name: string;
  object_key: string;
  action: "upload" | "download";
  content_type: string;
  max_bytes: number;
  expires_at: string;
  used_at?: string | null;
  created_by: string;
  created_at: string;
}

export interface IssuedSignedUrlResponse {
  token: StorageSignedToken;
  signed_token: string;
  signed_url: string;
  method: "PUT" | "GET";
  expires_at: string;
  image_url: string;
  edge_image_url: string;
  curl_snippet: string;
  sdk_snippet: string;
}

export interface ImageTransformEvent {
  id: string;
  org_id: string;
  project_id: string;
  bucket_name: string;
  object_key: string;
  requested_width: number;
  requested_height: number;
  quality: number;
  output_format: string;
  original_bytes: number;
  transformed_bytes: number;
  cache_status: "HIT" | "MISS";
  latency_ms: number;
  created_at: string;
}

export interface ImageTransformSummary {
  project_id: string;
  total_transforms: number;
  cache_hits: number;
  cache_misses: number;
  cache_hit_rate_pct: number;
  original_bytes_total: number;
  transformed_bytes_total: number;
  bandwidth_saved_bytes: number;
  bandwidth_saved_pct: number;
  avg_latency_ms: number;
}

export interface TransformTestResult {
  cacheStatus: "HIT" | "MISS";
  originalBytes: number;
  transformedBytes: number;
  width: number;
  height: number;
  contentType: string;
  etag: string;
  previewUrl: string;
  requestUrl: string;
}


async function liveRequest<T>(path: string, init?: RequestInit): Promise<T> {
  const token = apiClient.getToken();
  const headers: Record<string, string> = {
    "Content-Type": "application/json",
    ...(token ? { Authorization: "Bearer " + token } : {}),
  };
  const res = await fetchWithTimeout(getApiBaseUrl() + path, {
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

export const mediaOptApi = {
  getApiBase: () => getApiBaseUrl(),

  async getImageSettings(orgId: string, projectId: string): Promise<ImageOptSettings> {
    if (apiClient.isDemoMode()) return { ...ensureDemoSettings(orgId, projectId) };
    const res = await liveRequest<{ settings: ImageOptSettings }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/media/image-settings`
    );
    return res.settings;
  },

  async updateImageSettings(orgId: string, projectId: string, patch: Partial<ImageOptSettings>): Promise<ImageOptSettings> {
    if (apiClient.isDemoMode()) return saveDemoSettings(orgId, projectId, patch);
    const res = await liveRequest<{ settings: ImageOptSettings }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/media/image-settings`,
      { method: "PUT", body: JSON.stringify(patch) }
    );
    return res.settings;
  },

  async getTransformSummary(orgId: string, projectId: string): Promise<ImageTransformSummary> {
    if (apiClient.isDemoMode()) return getDemoTransformSummary(orgId, projectId);
    const res = await liveRequest<{ summary: ImageTransformSummary }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/media/image-transforms/summary`
    );
    return res.summary;
  },

  async listTransformEvents(orgId: string, projectId: string): Promise<ImageTransformEvent[]> {
    if (apiClient.isDemoMode()) return [...ensureDemoEvents(orgId, projectId)];
    const res = await liveRequest<{ events: ImageTransformEvent[] }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/media/image-transforms/events?limit=25`
    );
    return res.events || [];
  },

  async listSignedTokens(orgId: string, projectId: string): Promise<StorageSignedToken[]> {
    if (apiClient.isDemoMode()) return [...ensureDemoTokens(orgId, projectId)];
    const res = await liveRequest<{ tokens: StorageSignedToken[] }>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/media/signed-tokens?limit=25`
    );
    return res.tokens || [];
  },

  async createSignedUrl(
    orgId: string,
    projectId: string,
    input: {
      bucket_name: string;
      object_key: string;
      action: "upload" | "download";
      content_type: string;
      max_bytes: number;
      expires_seconds: number;
    }
  ): Promise<IssuedSignedUrlResponse> {
    if (apiClient.isDemoMode()) return createDemoSignedUrl(getApiBaseUrl(), orgId, projectId, input);
    return liveRequest<IssuedSignedUrlResponse>(
      `/api/v1/orgs/${orgId}/projects/${projectId}/media/signed-urls`,
      { method: "POST", body: JSON.stringify(input) }
    );
  },

  async uploadSampleViaSignedUrl(
    orgId: string,
    projectId: string,
    issued: IssuedSignedUrlResponse,
    blob: Blob
  ): Promise<{ size_bytes: number; image_url: string }> {
    if (apiClient.isDemoMode()) return markDemoUpload(orgId, projectId, issued, blob.size);
    const resp = await fetchWithTimeout(issued.signed_url, {
      method: "PUT",
      headers: { "Content-Type": issued.token.content_type || "image/png" },
      body: blob,
    });
    const json = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      const msg = (json as { error?: { message?: string } })?.error?.message || "HTTP " + resp.status;
      throw new Error(msg);
    }
    return json as { size_bytes: number; image_url: string };
  },

  async testImageTransform(
    orgId: string,
    projectId: string,
    bucket: string,
    key: string,
    opts: { width: number; quality: number; format: string; fit: string }
  ): Promise<TransformTestResult> {
    const cleanKey = key.replace(/^\/+/, "");
    const qs = new URLSearchParams({
      w: String(opts.width),
      q: String(opts.quality),
      fmt: opts.format,
      fit: opts.fit,
    }).toString();
    const requestUrl = `${getApiBaseUrl()}/api/v1/img/${projectId}/${encodeURIComponent(bucket)}/${cleanKey}?${qs}`;
    if (apiClient.isDemoMode()) {
      return runDemoImageTransform(orgId, projectId, bucket, cleanKey, requestUrl, opts);
    }
    const resp = await fetchWithTimeout(requestUrl, { cache: "no-store" });
    if (!resp.ok) {
      const errJson = await resp.json().catch(() => ({}));
      const msg = (errJson as { error?: { message?: string } })?.error?.message || "HTTP " + resp.status;
      throw new Error(msg);
    }
    const blob = await resp.blob();
    const cacheHeader = (resp.headers.get("X-PopDeploy-Image-Cache") || "MISS").toUpperCase();
    return {
      cacheStatus: cacheHeader === "HIT" ? "HIT" : "MISS",
      originalBytes: Number(resp.headers.get("X-PopDeploy-Original-Bytes") || blob.size),
      transformedBytes: Number(resp.headers.get("X-PopDeploy-Transformed-Bytes") || blob.size),
      width: Number(resp.headers.get("X-PopDeploy-Width") || opts.width),
      height: Number(resp.headers.get("X-PopDeploy-Height") || 0),
      contentType: resp.headers.get("Content-Type") || "image/jpeg",
      etag: resp.headers.get("ETag") || "",
      previewUrl: URL.createObjectURL(blob),
      requestUrl,
    };
  },
};
