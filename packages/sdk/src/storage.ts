export interface SignedUploadOptions {
  contentType?: string;
  maxBytes?: number;
  expiresSeconds?: number;
}

export interface SignedDownloadOptions {
  expiresSeconds?: number;
}

export interface SignedUrlResult {
  signed_token: string;
  signed_url: string;
  method: "PUT" | "GET";
  expires_at: string;
  image_url: string;
  edge_image_url: string;
  curl_snippet: string;
  sdk_snippet: string;
}

export interface UploadResult {
  bucket: string;
  key: string;
  size_bytes: number;
  content_type: string;
  image_url: string;
  edge_image_url: string;
}

export interface OptimizedImageOptions {
  width?: number;
  height?: number;
  quality?: number;
  format?: "auto" | "jpeg" | "png" | "webp";
  fit?: "scale-down" | "contain" | "cover";
  useEdgeProxy?: boolean;
}

export interface StorageResult<T> {
  data: T | null;
  error: { code: string; message: string; status?: number } | null;
}

export interface StorageClient {
  createSignedUploadUrl: (
    bucket: string,
    key: string,
    opts?: SignedUploadOptions,
  ) => Promise<StorageResult<SignedUrlResult>>;
  createSignedUrl: (
    bucket: string,
    key: string,
    opts?: SignedDownloadOptions,
  ) => Promise<StorageResult<SignedUrlResult>>;
  upload: (
    bucket: string,
    key: string,
    body: Blob | ArrayBuffer | Uint8Array | string,
    opts?: SignedUploadOptions,
  ) => Promise<StorageResult<UploadResult>>;
  getOptimizedImageUrl: (
    bucket: string,
    key: string,
    opts?: OptimizedImageOptions,
  ) => string;
}

export function createStorageClient(
  baseUrl: string,
  projectId: string,
  apiKey: string,
  fetchImpl: typeof fetch,
): StorageClient {
  const cleanBase = baseUrl.replace(/\/+$/, "");
  const storageRoot = `${cleanBase}/api/v1/storage/${encodeURIComponent(projectId)}`;

  async function requestSignedUrl(payload: Record<string, unknown>): Promise<StorageResult<SignedUrlResult>> {
    const resp = await fetchImpl(`${storageRoot}/signed-urls`, {
      method: "POST",
      headers: {
        "Content-Type": "application/json",
        apikey: apiKey,
        "X-PopDeploy-Key": apiKey,
        Authorization: `Bearer ${apiKey}`,
      },
      body: JSON.stringify(payload),
    });
    const json = await resp.json().catch(() => ({}));
    if (!resp.ok) {
      const errObj = (json as { error?: { code?: string; message?: string } }).error;
      return {
        data: null,
        error: {
          code: errObj?.code ?? "storage_error",
          message: errObj?.message ?? resp.statusText,
          status: resp.status,
        },
      };
    }
    return { data: json as SignedUrlResult, error: null };
  }

  return {
    createSignedUploadUrl: (bucket, key, opts) =>
      requestSignedUrl({
        bucket_name: bucket,
        object_key: key.replace(/^\/+/, ""),
        action: "upload",
        content_type: opts?.contentType ?? "application/octet-stream",
        max_bytes: opts?.maxBytes ?? 25 * 1024 * 1024,
        expires_seconds: opts?.expiresSeconds ?? 900,
      }),

    createSignedUrl: (bucket, key, opts) =>
      requestSignedUrl({
        bucket_name: bucket,
        object_key: key.replace(/^\/+/, ""),
        action: "download",
        expires_seconds: opts?.expiresSeconds ?? 900,
      }),

    upload: async (bucket, key, body, opts) => {
      const signed = await requestSignedUrl({
        bucket_name: bucket,
        object_key: key.replace(/^\/+/, ""),
        action: "upload",
        content_type: opts?.contentType ?? "application/octet-stream",
        max_bytes: opts?.maxBytes ?? 25 * 1024 * 1024,
        expires_seconds: opts?.expiresSeconds ?? 300,
      });
      if (signed.error || !signed.data) {
        return { data: null, error: signed.error ?? { code: "sign_failed", message: "failed to issue signed upload url" } };
      }
      const putResp = await fetchImpl(signed.data.signed_url, {
        method: "PUT",
        headers: {
          "Content-Type": opts?.contentType ?? "application/octet-stream",
        },
        body: body as BodyInit,
      });
      const json = await putResp.json().catch(() => ({}));
      if (!putResp.ok) {
        const errObj = (json as { error?: { code?: string; message?: string } }).error;
        return {
          data: null,
          error: {
            code: errObj?.code ?? "upload_failed",
            message: errObj?.message ?? putResp.statusText,
            status: putResp.status,
          },
        };
      }
      return { data: json as UploadResult, error: null };
    },

    getOptimizedImageUrl: (bucket, key, opts) => {
      const cleanKey = key
        .replace(/^\/+/, "")
        .split("/")
        .map((seg) => encodeURIComponent(seg))
        .join("/");
      const params = new URLSearchParams();
      if (opts?.width && opts.width > 0) params.set("w", String(Math.round(opts.width)));
      if (opts?.height && opts.height > 0) params.set("h", String(Math.round(opts.height)));
      if (opts?.quality && opts.quality > 0) params.set("q", String(Math.round(opts.quality)));
      if (opts?.format) params.set("fmt", opts.format);
      if (opts?.fit) params.set("fit", opts.fit);
      const qs = params.toString();
      const suffix = qs ? `?${qs}` : "";
      if (opts?.useEdgeProxy) {
        return `/_popdeploy/img/${encodeURIComponent(bucket)}/${cleanKey}${suffix}`;
      }
      return `${cleanBase}/api/v1/img/${encodeURIComponent(projectId)}/${encodeURIComponent(bucket)}/${cleanKey}${suffix}`;
    },
  };
}
