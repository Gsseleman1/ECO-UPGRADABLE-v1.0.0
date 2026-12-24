package domain

import "time"

// CustomDomain is a customer hostname bound to a project (Milestone 4 + Upgrade 3 Worker routing).
type CustomDomain struct {
	ID                   string     `json:"id"`
	ProjectID            string     `json:"project_id"`
	Hostname             string     `json:"hostname"`
	TargetType           string     `json:"target_type"`
	VerificationToken    string     `json:"verification_token"`
	CNAMETarget          string     `json:"cname_target"`
	DNSVerified          bool       `json:"dns_verified"`
	SSLStatus            string     `json:"ssl_status"`
	CloudflareHostnameID string     `json:"cloudflare_hostname_id"`
	LastError            string     `json:"last_error"`
	LastCheckedAt        *time.Time `json:"last_checked_at"`
	WorkerScriptName     string     `json:"worker_script_name"`
	WorkerRouteStatus    string     `json:"worker_route_status"`
	WorkerDomainID       string     `json:"worker_domain_id"`
	WorkerRoutedAt       *time.Time `json:"worker_routed_at"`
	WorkerRouteError     string     `json:"worker_route_error"`
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}
