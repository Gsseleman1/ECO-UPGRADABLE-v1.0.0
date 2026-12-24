package domain

import "time"

// CustomDomain is a customer hostname bound to a project (Milestone 4).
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
	CreatedAt            time.Time  `json:"created_at"`
	UpdatedAt            time.Time  `json:"updated_at"`
}
