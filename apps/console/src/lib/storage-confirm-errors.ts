type ErrorRecord = Record<string, unknown>;

function record(value: unknown): ErrorRecord | null {
  return value !== null && typeof value === "object" && !Array.isArray(value) ? (value as ErrorRecord) : null;
}

function text(value: unknown): string {
  return typeof value === "string" ? value.trim() : "";
}

/** Parse confirm failures, including nested API errors, flat errors, and proxy responses. */
export function parseStorageConfirmError(status: number, body: string): {
  code: string;
  message: string;
  requestId?: string;
  details?: unknown;
} {
  let parsed: unknown = null;
  try {
    parsed = body ? JSON.parse(body) : null;
  } catch {
    parsed = null;
  }
  const root = record(parsed);
  const nested = record(root?.error);
  const flatError = text(root?.error);
  const code = text(nested?.code) || text(root?.code) || (flatError && /^[a-z0-9_]+$/i.test(flatError) ? flatError : "") || "api_error";
  const raw = body.trim();
  const plain = !parsed && raw && !raw.startsWith("<") && raw.length <= 500 ? raw : "";
  const message =
    text(nested?.message) ||
    text(root?.message) ||
    flatError ||
    text(root?.detail) ||
    plain ||
    `Request failed with status ${status}`;
  return {
    code,
    message,
    requestId: text(nested?.request_id) || text(root?.request_id) || undefined,
    details: nested?.details ?? root?.details,
  };
}

export interface ConfirmErrorView {
  title: string;
  message: string;
  detail?: string;
}

export function describeStorageConfirmError(err: unknown): ConfirmErrorView {
  const e = record(err);
  const code = text(e?.code);
  const status = typeof e?.status === "number" ? e.status : 0;
  const message = err instanceof Error ? err.message.trim() : text(err) || text(e?.message);

  if (code === "upload_not_complete" || (status === 409 && /not landed in R2/i.test(message))) {
    return {
      title: "Upload is not complete yet",
      message: "This file hasn't finished uploading to Cloudflare R2 yet. Upload the file using the PUT URL above, then record it again.",
      detail: message || undefined,
    };
  }
  if (status === 502 || status === 503 || status === 504) {
    return {
      title: "Could not verify the upload",
      message: message || `Storage verification failed (HTTP ${status}). Please try again.`,
    };
  }
  return {
    title: "Could not record uploaded object",
    message: message || (status ? `Request failed with status ${status}` : "Confirmation failed. Please try again."),
  };
}

/** Display the stored MIME type, falling back only when it is unknown. */
export function displayObjectContentType(object: { content_type?: string | null }): string {
  const ct = typeof object.content_type === "string" ? object.content_type.trim() : "";
  return ct || "application/octet-stream";
}
