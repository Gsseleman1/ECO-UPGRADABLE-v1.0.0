package store

import (
	"context"

	"github.com/eco-upgradable/control-plane/internal/domain"
	"github.com/jackc/pgx/v5"
)

const customDomainCols = `id, project_id, hostname, target_type, verification_token, cname_target, dns_verified, ssl_status, cloudflare_hostname_id, last_error, last_checked_at, worker_script_name, worker_route_status, worker_domain_id, worker_routed_at, worker_route_error, created_at, updated_at`

func scanCustomDomain(row pgx.Row) (domain.CustomDomain, error) {
	var d domain.CustomDomain
	err := row.Scan(
		&d.ID, &d.ProjectID, &d.Hostname, &d.TargetType, &d.VerificationToken, &d.CNAMETarget,
		&d.DNSVerified, &d.SSLStatus, &d.CloudflareHostnameID, &d.LastError, &d.LastCheckedAt,
		&d.WorkerScriptName, &d.WorkerRouteStatus, &d.WorkerDomainID, &d.WorkerRoutedAt, &d.WorkerRouteError,
		&d.CreatedAt, &d.UpdatedAt,
	)
	if err != nil {
		return domain.CustomDomain{}, mapPGError(err)
	}
	return d, nil
}

func (s *PostgresStore) ListCustomDomains(ctx context.Context, projectID string) ([]domain.CustomDomain, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+customDomainCols+` FROM custom_domains WHERE project_id=$1 ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := []domain.CustomDomain{}
	for rows.Next() {
		d, err := scanCustomDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

func (s *PostgresStore) GetCustomDomain(ctx context.Context, projectID, domainID string) (domain.CustomDomain, error) {
	return scanCustomDomain(s.pool.QueryRow(ctx, `SELECT `+customDomainCols+` FROM custom_domains WHERE project_id=$1 AND id=$2`, projectID, domainID))
}

func (s *PostgresStore) FindCustomDomainByHostname(ctx context.Context, hostname string) (domain.CustomDomain, error) {
	return scanCustomDomain(s.pool.QueryRow(ctx, `SELECT `+customDomainCols+` FROM custom_domains WHERE LOWER(hostname)=LOWER($1)`, hostname))
}

func (s *PostgresStore) CreateCustomDomain(ctx context.Context, d domain.CustomDomain) (domain.CustomDomain, error) {
	if d.ID == "" {
		d.ID = NewID("dom")
	}
	normalizeCustomDomain(&d)
	created, err := scanCustomDomain(s.pool.QueryRow(ctx, `
		INSERT INTO custom_domains (
			id, project_id, hostname, target_type, verification_token, cname_target, dns_verified,
			ssl_status, cloudflare_hostname_id, last_error, last_checked_at,
			worker_script_name, worker_route_status, worker_domain_id, worker_routed_at, worker_route_error
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16)
		RETURNING `+customDomainCols,
		d.ID, d.ProjectID, d.Hostname, d.TargetType, d.VerificationToken, d.CNAMETarget, d.DNSVerified,
		d.SSLStatus, d.CloudflareHostnameID, d.LastError, d.LastCheckedAt,
		d.WorkerScriptName, d.WorkerRouteStatus, d.WorkerDomainID, d.WorkerRoutedAt, d.WorkerRouteError))
	if err != nil && isFKViolation(err) {
		return domain.CustomDomain{}, ErrNotFound
	}
	return created, err
}

func (s *PostgresStore) UpdateCustomDomain(ctx context.Context, d domain.CustomDomain) (domain.CustomDomain, error) {
	normalizeCustomDomain(&d)
	return scanCustomDomain(s.pool.QueryRow(ctx, `
		UPDATE custom_domains SET
			hostname=$3, target_type=$4, verification_token=$5, cname_target=$6, dns_verified=$7,
			ssl_status=$8, cloudflare_hostname_id=$9, last_error=$10, last_checked_at=$11,
			worker_script_name=$12, worker_route_status=$13, worker_domain_id=$14,
			worker_routed_at=$15, worker_route_error=$16, updated_at=NOW()
		WHERE project_id=$1 AND id=$2
		RETURNING `+customDomainCols,
		d.ProjectID, d.ID, d.Hostname, d.TargetType, d.VerificationToken, d.CNAMETarget, d.DNSVerified,
		d.SSLStatus, d.CloudflareHostnameID, d.LastError, d.LastCheckedAt,
		d.WorkerScriptName, d.WorkerRouteStatus, d.WorkerDomainID, d.WorkerRoutedAt, d.WorkerRouteError))
}

func (s *PostgresStore) DeleteCustomDomain(ctx context.Context, projectID, domainID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM custom_domains WHERE project_id=$1 AND id=$2`, projectID, domainID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListAllCustomDomains returns every custom domain across projects (Upgrade 38 background re-verification).
func (s *PostgresStore) ListAllCustomDomains(ctx context.Context) ([]domain.CustomDomain, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+customDomainCols+` FROM custom_domains ORDER BY created_at ASC`)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := []domain.CustomDomain{}
	for rows.Next() {
		d, err := scanCustomDomain(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}
