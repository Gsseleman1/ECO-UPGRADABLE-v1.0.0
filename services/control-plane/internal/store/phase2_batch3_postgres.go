package store

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

func (s *PostgresStore) GetPaymentCustomerByOrg(ctx context.Context, orgID string) (domain.PaymentCustomer, error) {
	var c domain.PaymentCustomer
	err := s.pool.QueryRow(ctx,
		`SELECT id, org_id, provider, external_customer_id, email, default_payment_method, created_at, updated_at
		 FROM payment_customers WHERE org_id=$1`, orgID,
	).Scan(&c.ID, &c.OrgID, &c.Provider, &c.ExternalCustomerID, &c.Email, &c.DefaultPaymentMethod, &c.CreatedAt, &c.UpdatedAt)
	return c, mapPGError(err)
}

func (s *PostgresStore) UpsertPaymentCustomer(ctx context.Context, c domain.PaymentCustomer) (domain.PaymentCustomer, error) {
	now := time.Now().UTC()
	if c.ID == "" {
		c.ID = NewID("pcus")
	}
	if c.Provider == "" {
		c.Provider = "stripe_stub"
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = now
	}
	c.UpdatedAt = now
	err := s.pool.QueryRow(ctx,
		`INSERT INTO payment_customers (id, org_id, provider, external_customer_id, email, default_payment_method, created_at, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
		 ON CONFLICT (org_id) DO UPDATE SET
		   provider = EXCLUDED.provider,
		   email = EXCLUDED.email,
		   default_payment_method = EXCLUDED.default_payment_method,
		   updated_at = EXCLUDED.updated_at
		 RETURNING id, org_id, provider, external_customer_id, email, default_payment_method, created_at, updated_at`,
		c.ID, c.OrgID, c.Provider, c.ExternalCustomerID, c.Email, c.DefaultPaymentMethod, c.CreatedAt, c.UpdatedAt,
	).Scan(&c.ID, &c.OrgID, &c.Provider, &c.ExternalCustomerID, &c.Email, &c.DefaultPaymentMethod, &c.CreatedAt, &c.UpdatedAt)
	return c, mapPGError(err)
}

func (s *PostgresStore) CreateCheckoutSession(ctx context.Context, cs domain.CheckoutSession) (domain.CheckoutSession, error) {
	if cs.ID == "" {
		cs.ID = NewID("chk")
	}
	if cs.Provider == "" {
		cs.Provider = "stripe_stub"
	}
	if cs.Status == "" {
		cs.Status = "open"
	}
	if cs.Currency == "" {
		cs.Currency = "USD"
	}
	if cs.CreatedAt.IsZero() {
		cs.CreatedAt = time.Now().UTC()
	}
	_, err := s.pool.Exec(ctx,
		`INSERT INTO checkout_sessions (id, org_id, invoice_id, provider, external_session_id, status, amount_cents, currency, checkout_url, completed_at, created_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)`,
		cs.ID, cs.OrgID, cs.InvoiceID, cs.Provider, cs.ExternalSessionID, cs.Status, cs.AmountCents, cs.Currency, cs.CheckoutURL, cs.CompletedAt, cs.CreatedAt,
	)
	return cs, mapPGError(err)
}

func (s *PostgresStore) GetCheckoutSession(ctx context.Context, orgID, sessionID string) (domain.CheckoutSession, error) {
	var cs domain.CheckoutSession
	err := s.pool.QueryRow(ctx,
		`SELECT id, org_id, invoice_id, provider, external_session_id, status, amount_cents, currency, checkout_url, completed_at, created_at
		 FROM checkout_sessions WHERE org_id=$1 AND (id=$2 OR external_session_id=$2)`,
		orgID, sessionID,
	).Scan(&cs.ID, &cs.OrgID, &cs.InvoiceID, &cs.Provider, &cs.ExternalSessionID, &cs.Status, &cs.AmountCents, &cs.Currency, &cs.CheckoutURL, &cs.CompletedAt, &cs.CreatedAt)
	return cs, mapPGError(err)
}

func (s *PostgresStore) GetCheckoutSessionByExternalID(ctx context.Context, externalSessionID string) (domain.CheckoutSession, error) {
	var cs domain.CheckoutSession
	err := s.pool.QueryRow(ctx,
		`SELECT id, org_id, invoice_id, provider, external_session_id, status, amount_cents, currency, checkout_url, completed_at, created_at
		 FROM checkout_sessions WHERE external_session_id=$1 OR id=$1`,
		externalSessionID,
	).Scan(&cs.ID, &cs.OrgID, &cs.InvoiceID, &cs.Provider, &cs.ExternalSessionID, &cs.Status, &cs.AmountCents, &cs.Currency, &cs.CheckoutURL, &cs.CompletedAt, &cs.CreatedAt)
	return cs, mapPGError(err)
}

func (s *PostgresStore) UpdateCheckoutSession(ctx context.Context, cs domain.CheckoutSession) (domain.CheckoutSession, error) {
	tag, err := s.pool.Exec(ctx,
		`UPDATE checkout_sessions SET status=$1, completed_at=$2 WHERE id=$3`,
		cs.Status, cs.CompletedAt, cs.ID,
	)
	if err != nil {
		return cs, mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return cs, ErrNotFound
	}
	return cs, nil
}

func (s *PostgresStore) GetUserMFA(ctx context.Context, userID string) (domain.UserMFA, error) {
	var mfa domain.UserMFA
	var hashesRaw []byte
	err := s.pool.QueryRow(ctx,
		`SELECT user_id, secret_enc, enabled, recovery_hashes, enrolled_at, verified_at, updated_at
		 FROM user_mfa WHERE user_id=$1`, userID,
	).Scan(&mfa.UserID, &mfa.SecretEnc, &mfa.Enabled, &hashesRaw, &mfa.EnrolledAt, &mfa.VerifiedAt, &mfa.UpdatedAt)
	if err != nil {
		return mfa, mapPGError(err)
	}
	if len(hashesRaw) > 0 {
		_ = json.Unmarshal(hashesRaw, &mfa.RecoveryHashes)
	}
	return mfa, nil
}

func (s *PostgresStore) UpsertUserMFA(ctx context.Context, mfa domain.UserMFA) (domain.UserMFA, error) {
	now := time.Now().UTC()
	if mfa.EnrolledAt.IsZero() {
		mfa.EnrolledAt = now
	}
	mfa.UpdatedAt = now
	hashes := mfa.RecoveryHashes
	if hashes == nil {
		hashes = []string{}
	}
	hashesBytes, err := json.Marshal(hashes)
	if err != nil {
		return mfa, err
	}
	_, err = s.pool.Exec(ctx,
		`INSERT INTO user_mfa (user_id, secret_enc, enabled, recovery_hashes, enrolled_at, verified_at, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7)
		 ON CONFLICT (user_id) DO UPDATE SET
		   secret_enc = EXCLUDED.secret_enc,
		   enabled = EXCLUDED.enabled,
		   recovery_hashes = EXCLUDED.recovery_hashes,
		   enrolled_at = EXCLUDED.enrolled_at,
		   verified_at = EXCLUDED.verified_at,
		   updated_at = EXCLUDED.updated_at`,
		mfa.UserID, mfa.SecretEnc, mfa.Enabled, hashesBytes, mfa.EnrolledAt, mfa.VerifiedAt, mfa.UpdatedAt,
	)
	return mfa, mapPGError(err)
}

func (s *PostgresStore) DeleteUserMFA(ctx context.Context, userID string) error {
	tag, err := s.pool.Exec(ctx, `DELETE FROM user_mfa WHERE user_id=$1`, userID)
	if err != nil {
		return mapPGError(err)
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *PostgresStore) GetOrgSSOConfig(ctx context.Context, orgID string) (domain.OrgSSOConfig, error) {
	var cfg domain.OrgSSOConfig
	var domainsRaw []byte
	err := s.pool.QueryRow(ctx,
		`SELECT id, org_id, provider, issuer_url, client_id, client_secret_enc, sso_domains, enforced, enabled, created_at, updated_at
		 FROM org_sso_configs WHERE org_id=$1`, orgID,
	).Scan(&cfg.ID, &cfg.OrgID, &cfg.Provider, &cfg.IssuerURL, &cfg.ClientID, &cfg.ClientSecretEnc, &domainsRaw, &cfg.Enforced, &cfg.Enabled, &cfg.CreatedAt, &cfg.UpdatedAt)
	if err != nil {
		return cfg, mapPGError(err)
	}
	if len(domainsRaw) > 0 {
		_ = json.Unmarshal(domainsRaw, &cfg.SSODomains)
	}
	return cfg, nil
}

func (s *PostgresStore) UpsertOrgSSOConfig(ctx context.Context, cfg domain.OrgSSOConfig) (domain.OrgSSOConfig, error) {
	now := time.Now().UTC()
	if cfg.ID == "" {
		cfg.ID = NewID("sso")
	}
	if cfg.CreatedAt.IsZero() {
		cfg.CreatedAt = now
	}
	cfg.UpdatedAt = now
	domains := cfg.SSODomains
	if domains == nil {
		domains = []string{}
	}
	domainsBytes, err := json.Marshal(domains)
	if err != nil {
		return cfg, err
	}
	var outDomains []byte
	err = s.pool.QueryRow(ctx,
		`INSERT INTO org_sso_configs (id, org_id, provider, issuer_url, client_id, client_secret_enc, sso_domains, enforced, enabled, created_at, updated_at)
		 VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11)
		 ON CONFLICT (org_id) DO UPDATE SET
		   provider = EXCLUDED.provider,
		   issuer_url = EXCLUDED.issuer_url,
		   client_id = EXCLUDED.client_id,
		   client_secret_enc = EXCLUDED.client_secret_enc,
		   sso_domains = EXCLUDED.sso_domains,
		   enforced = EXCLUDED.enforced,
		   enabled = EXCLUDED.enabled,
		   updated_at = EXCLUDED.updated_at
		 RETURNING id, org_id, provider, issuer_url, client_id, client_secret_enc, sso_domains, enforced, enabled, created_at, updated_at`,
		cfg.ID, cfg.OrgID, cfg.Provider, cfg.IssuerURL, cfg.ClientID, cfg.ClientSecretEnc, domainsBytes, cfg.Enforced, cfg.Enabled, cfg.CreatedAt, cfg.UpdatedAt,
	).Scan(&cfg.ID, &cfg.OrgID, &cfg.Provider, &cfg.IssuerURL, &cfg.ClientID, &cfg.ClientSecretEnc, &outDomains, &cfg.Enforced, &cfg.Enabled, &cfg.CreatedAt, &cfg.UpdatedAt)
	if err != nil {
		return cfg, mapPGError(err)
	}
	if len(outDomains) > 0 {
		_ = json.Unmarshal(outDomains, &cfg.SSODomains)
	}
	return cfg, nil
}

func (s *PostgresStore) FindOrgSSOByDomain(ctx context.Context, emailDomain string) (domain.OrgSSOConfig, error) {
	target := strings.ToLower(strings.TrimSpace(emailDomain))
	rows, err := s.pool.Query(ctx,
		`SELECT id, org_id, provider, issuer_url, client_id, client_secret_enc, sso_domains, enforced, enabled, created_at, updated_at
		 FROM org_sso_configs WHERE enabled=TRUE`,
	)
	if err != nil {
		return domain.OrgSSOConfig{}, mapPGError(err)
	}
	defer rows.Close()
	for rows.Next() {
		var cfg domain.OrgSSOConfig
		var domainsRaw []byte
		if err := rows.Scan(&cfg.ID, &cfg.OrgID, &cfg.Provider, &cfg.IssuerURL, &cfg.ClientID, &cfg.ClientSecretEnc, &domainsRaw, &cfg.Enforced, &cfg.Enabled, &cfg.CreatedAt, &cfg.UpdatedAt); err != nil {
			return domain.OrgSSOConfig{}, mapPGError(err)
		}
		if len(domainsRaw) > 0 {
			_ = json.Unmarshal(domainsRaw, &cfg.SSODomains)
		}
		for _, d := range cfg.SSODomains {
			if strings.ToLower(strings.TrimSpace(d)) == target {
				return cfg, nil
			}
		}
	}
	return domain.OrgSSOConfig{}, ErrNotFound
}
