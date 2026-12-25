export interface SiteAssetFile {
  path: string;
  sha256: string;
  size_bytes: number;
  content_type: string;
  cache_control: string;
  immutable: boolean;
}

export interface SiteAssetManifest {
  id: string;
  project_id: string;
  deployment_id: string;
  build_id: string;
  framework: string;
  spa_fallback: boolean;
  file_count: number;
  total_bytes: number;
  r2_prefix: string;
  preview_url: string;
  files: SiteAssetFile[];
  is_active: boolean;
  created_at: string;
}

export type SiteRoutingRuleType = "redirect" | "rewrite" | "header";

export interface SiteRoutingRule {
  id: string;
  project_id: string;
  rule_type: SiteRoutingRuleType;
  source_pattern: string;
  destination: string;
  status_code: number;
  header_name: string;
  header_value: string;
  priority: number;
  enabled: boolean;
  created_at: string;
}

export interface CreateSiteRoutingRuleInput {
  rule_type: SiteRoutingRuleType;
  source_pattern: string;
  destination?: string;
  status_code?: number;
  header_name?: string;
  header_value?: string;
  priority?: number;
  enabled?: boolean;
}

export interface PromoteManifestResponse {
  manifest: SiteAssetManifest;
  deployment?: {
    id: string;
    preview_url?: string;
    status: string;
  };
  worker_bytes: number;
}
