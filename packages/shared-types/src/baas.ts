// Upgrade 17: Project End-User Auth (BaaS), Auto-REST API, Visual RLS & Realtime

export type ProjectAPIKeyRole = "anon" | "service_role";

export interface ProjectAPIKey {
  id: string;
  project_id: string;
  name: string;
  role: ProjectAPIKeyRole;
  key_prefix: string;
  revoked_at?: string | null;
  expires_at?: string | null;
  rotated_from_key_id?: string;
  last_used_at?: string;
  created_by: string;
  created_at: string;
}

export interface ProjectEndUser {
  id: string;
  project_id: string;
  email: string;
  name: string;
  role: string;
  metadata?: Record<string, unknown>;
  email_confirmed: boolean;
  banned: boolean;
  last_sign_in_at?: string;
  created_at: string;
}

export type RLSPolicyCommand = "SELECT" | "INSERT" | "UPDATE" | "DELETE" | "ALL";

export interface ProjectRLSPolicy {
  id: string;
  project_id: string;
  schema_name: string;
  table_name: string;
  policy_name: string;
  command: RLSPolicyCommand;
  using_expr: string;
  check_expr: string;
  roles: string[];
  enabled: boolean;
  applied_sql: string;
  created_at: string;
}

export interface ProjectRealtimeEvent {
  id: number;
  project_id: string;
  schema_name: string;
  table_name: string;
  event_type: "INSERT" | "UPDATE" | "DELETE";
  record: Record<string, unknown>;
  old_record: Record<string, unknown>;
  actor_user_id?: string;
  created_at: string;
}

export interface BaaSRestResponse {
  table: string;
  mode: "live" | "memory" | "demo";
  count: number;
  data: Record<string, unknown>[];
}
