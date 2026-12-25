import type {
  ImageOptSettings,
  ImageTransformEvent,
  ImageTransformSummary,
  IssuedSignedUrlResponse,
  StorageSignedToken,
  TransformTestResult,
} from "./mediaopt-api";

const demoSettings: Record<string, ImageOptSettings> = {};
const demoTokens: Record<string, StorageSignedToken[]> = {};
const demoEvents: Record<string, ImageTransformEvent[]> = {};
const demoCacheKeys = new Set<string>();
const demoUploadedSizes = new Map<string, number>();

export function ensureDemoSettings(orgId: string, projectId: string): ImageOptSettings {
  if (!demoSettings[projectId]) {
    demoSettings[projectId] = {
      project_id: projectId,
      org_id: orgId,
      enabled: true,
      allowed_widths: [320, 640, 768, 1024, 1280, 1920],
      default_quality: 80,
      auto_webp: true,
      auto_avif: true,
      max_file_size_mb: 25,
      cache_ttl_seconds: 86400,
      updated_at: new Date().toISOString(),
    };
  }
  return demoSettings[projectId];
}

export function saveDemoSettings(orgId: string, projectId: string, patch: Partial<ImageOptSettings>): ImageOptSettings {
  const next: ImageOptSettings = {
    ...ensureDemoSettings(orgId, projectId),
    ...patch,
    updated_at: new Date().toISOString(),
  };
  demoSettings[projectId] = next;
  return { ...next };
}

export function ensureDemoTokens(orgId: string, projectId: string): StorageSignedToken[] {
  if (!demoTokens[projectId]) {
    demoTokens[projectId] = [
      {
        id: "stok_demo_01",
        org_id: orgId,
        project_id: projectId,
        bucket_name: "media-assets",
        object_key: "hero/landing-banner.png",
        action: "upload",
        content_type: "image/png",
        max_bytes: 10 * 1024 * 1024,
        expires_at: new Date(Date.now() + 900_000).toISOString(),
        used_at: new Date(Date.now() - 120_000).toISOString(),
        created_by: "gidion@acmecloud.dev",
        created_at: new Date(Date.now() - 180_000).toISOString(),
      },
    ];
  }
  return demoTokens[projectId];
}

export function ensureDemoEvents(orgId: string, projectId: string): ImageTransformEvent[] {
  if (!demoEvents[projectId]) {
    demoEvents[projectId] = [
      {
        id: "imgev_demo_01",
        org_id: orgId,
        project_id: projectId,
        bucket_name: "media-assets",
        object_key: "hero/landing-banner.png",
        requested_width: 640,
        requested_height: 427,
        quality: 80,
        output_format: "jpeg",
        original_bytes: 184320,
        transformed_bytes: 28640,
        cache_status: "MISS",
        latency_ms: 19,
        created_at: new Date(Date.now() - 90_000).toISOString(),
      },
      {
        id: "imgev_demo_02",
        org_id: orgId,
        project_id: projectId,
        bucket_name: "media-assets",
        object_key: "hero/landing-banner.png",
        requested_width: 640,
        requested_height: 427,
        quality: 80,
        output_format: "jpeg",
        original_bytes: 184320,
        transformed_bytes: 28640,
        cache_status: "HIT",
        latency_ms: 2,
        created_at: new Date(Date.now() - 30_000).toISOString(),
      },
    ];
  }
  return demoEvents[projectId];
}

export function getDemoTransformSummary(orgId: string, projectId: string): ImageTransformSummary {
  const evs = ensureDemoEvents(orgId, projectId);
  const hits = evs.filter((e) => e.cache_status === "HIT").length;
  const orig = evs.reduce((a, e) => a + e.original_bytes, 0);
  const trans = evs.reduce((a, e) => a + e.transformed_bytes, 0);
  const saved = Math.max(0, orig - trans);
  const avgLat = evs.length ? evs.reduce((a, e) => a + e.latency_ms, 0) / evs.length : 0;
  return {
    project_id: projectId,
    total_transforms: evs.length,
    cache_hits: hits,
    cache_misses: evs.length - hits,
    cache_hit_rate_pct: evs.length ? (hits * 100) / evs.length : 0,
    original_bytes_total: orig,
    transformed_bytes_total: trans,
    bandwidth_saved_bytes: saved,
    bandwidth_saved_pct: orig > 0 ? (saved * 100) / orig : 0,
    avg_latency_ms: avgLat,
  };
}

export function createDemoSignedUrl(
  apiBase: string,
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
): IssuedSignedUrlResponse {
  const id = "stok_" + Math.random().toString(16).slice(2, 14);
  const rawTok = id + "." + Math.random().toString(16).slice(2, 18);
  const exp = new Date(Date.now() + input.expires_seconds * 1000).toISOString();
  const rec: StorageSignedToken = {
    id,
    org_id: orgId,
    project_id: projectId,
    bucket_name: input.bucket_name,
    object_key: input.object_key,
    action: input.action,
    content_type: input.content_type,
    max_bytes: input.max_bytes,
    expires_at: exp,
    used_at: null,
    created_by: "gidion@acmecloud.dev",
    created_at: new Date().toISOString(),
  };
  ensureDemoTokens(orgId, projectId).unshift(rec);
  const kind = input.action === "upload" ? "signed-upload" : "signed-download";
  const signedUrl = `${apiBase}/api/v1/storage/${projectId}/${kind}/${rawTok}`;
  const imgUrl = `${apiBase}/api/v1/img/${projectId}/${input.bucket_name}/${input.object_key}?w=640&q=80&fmt=auto`;
  return {
    token: rec,
    signed_token: rawTok,
    signed_url: signedUrl,
    method: input.action === "upload" ? "PUT" : "GET",
    expires_at: exp,
    image_url: imgUrl,
    edge_image_url: `/_popdeploy/img/${input.bucket_name}/${input.object_key}?w=640&q=80&fmt=auto`,
    curl_snippet:
      input.action === "upload"
        ? `curl -X PUT "${signedUrl}" -H 'Content-Type: ${input.content_type}' --data-binary @./image.png`
        : `curl -L "${signedUrl}" -o ./downloaded-file`,
    sdk_snippet: `const { data } = await pop.storage.${
      input.action === "upload" ? "createSignedUploadUrl" : "createSignedUrl"
    }("${input.bucket_name}", "${input.object_key}");`,
  };
}

export function markDemoUpload(
  orgId: string,
  projectId: string,
  issued: IssuedSignedUrlResponse,
  size: number
): { size_bytes: number; image_url: string } {
  const match = ensureDemoTokens(orgId, projectId).find((t) => t.id === issued.token.id);
  if (match) match.used_at = new Date().toISOString();
  demoUploadedSizes.set(`${projectId}|${issued.token.bucket_name}|${issued.token.object_key}`, Math.max(size, 64_000));
  return { size_bytes: size, image_url: issued.image_url };
}

export function runDemoImageTransform(
  orgId: string,
  projectId: string,
  bucket: string,
  cleanKey: string,
  requestUrl: string,
  opts: { width: number; quality: number; format: string; fit: string }
): TransformTestResult {
  const cKey = `${projectId}|${bucket}|${cleanKey}|${opts.width}|${opts.quality}|${opts.format}|${opts.fit}`;
  const isHit = demoCacheKeys.has(cKey);
  demoCacheKeys.add(cKey);
  const orig = demoUploadedSizes.get(`${projectId}|${bucket}|${cleanKey}`) || 148_200;
  const trans = Math.max(6_400, Math.round(orig * 0.18));
  const ev: ImageTransformEvent = {
    id: "imgev_" + Math.random().toString(16).slice(2, 10),
    org_id: orgId,
    project_id: projectId,
    bucket_name: bucket,
    object_key: cleanKey,
    requested_width: opts.width,
    requested_height: Math.round(opts.width * 0.65),
    quality: opts.quality,
    output_format: opts.format === "png" ? "png" : "jpeg",
    original_bytes: orig,
    transformed_bytes: trans,
    cache_status: isHit ? "HIT" : "MISS",
    latency_ms: isHit ? 2 : 16,
    created_at: new Date().toISOString(),
  };
  ensureDemoEvents(orgId, projectId).unshift(ev);
  return {
    cacheStatus: ev.cache_status,
    originalBytes: orig,
    transformedBytes: trans,
    width: ev.requested_width,
    height: ev.requested_height,
    contentType: ev.output_format === "png" ? "image/png" : "image/jpeg",
    etag: `"${ev.id}"`,
    previewUrl: buildDemoPngDataUrl(opts.width, ev.requested_height),
    requestUrl,
  };
}

export function buildDemoPngDataUrl(width = 320, height = 200): string {
  if (typeof document !== "undefined") {
    const canvas = document.createElement("canvas");
    canvas.width = Math.max(64, Math.min(width, 640));
    canvas.height = Math.max(64, Math.min(height, 480));
    const ctx = canvas.getContext("2d");
    if (ctx) {
      const grad = ctx.createLinearGradient(0, 0, canvas.width, canvas.height);
      grad.addColorStop(0, "#09090b");
      grad.addColorStop(0.5, "#e11d48");
      grad.addColorStop(1, "#18181b");
      ctx.fillStyle = grad;
      ctx.fillRect(0, 0, canvas.width, canvas.height);
      ctx.fillStyle = "#ffffff";
      ctx.font = "bold 18px monospace";
      ctx.fillText("PopDeploy Edge Image", 16, 40);
      ctx.font = "13px monospace";
      ctx.fillText(`${canvas.width}x${canvas.height} optimized`, 16, 66);
      return canvas.toDataURL("image/png");
    }
  }
  return "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==";
}

export async function generateSamplePngBlob(width = 800, height = 520): Promise<Blob> {
  if (typeof document !== "undefined") {
    const canvas = document.createElement("canvas");
    canvas.width = width;
    canvas.height = height;
    const ctx = canvas.getContext("2d");
    if (ctx) {
      const grad = ctx.createLinearGradient(0, 0, width, height);
      grad.addColorStop(0, "#09090b");
      grad.addColorStop(0.45, "#e11d48");
      grad.addColorStop(1, "#27272a");
      ctx.fillStyle = grad;
      ctx.fillRect(0, 0, width, height);
      for (let i = 0; i < 24; i++) {
        ctx.fillStyle = i % 2 === 0 ? "rgba(255,255,255,0.12)" : "rgba(225,29,72,0.18)";
        ctx.fillRect((i * 37) % width, (i * 53) % height, 90, 48);
      }
      ctx.fillStyle = "#ffffff";
      ctx.font = "bold 28px monospace";
      ctx.fillText("POPDEPLOY EDGE R2", 36, 80);
      const blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, "image/png"));
      if (blob && blob.size > 0) return blob;
    }
  }
  const fallback = Uint8Array.from(
    atob("iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="),
    (c) => c.charCodeAt(0)
  );
  return new Blob([fallback], { type: "image/png" });
}
