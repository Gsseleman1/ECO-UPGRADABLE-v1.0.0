package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5"

	"github.com/eco-upgradable/control-plane/internal/domain"
)

// ---------- Milestone 3: real billing (Stripe + East Africa mobile money) ----------
// Tables: billing_subscriptions, billing_payments, billing_webhook_events (migrations/021_real_billing.sql).

const billingPaymentCols = `id, org_id, provider, payment_channel, plan_id, amount_cents, currency, status, external_ref, checkout_url, phone_number, network, created_at, updated_at`

func scanBillingPayment(row pgx.Row) (domain.BillingPayment, error) {
	var p domain.BillingPayment
	err := row.Scan(&p.ID, &p.OrgID, &p.Provider, &p.PaymentChannel, &p.PlanID, &p.AmountCents, &p.Currency, &p.Status,
		&p.ExternalRef, &p.CheckoutURL, &p.PhoneNumber, &p.Network, &p.CreatedAt, &p.UpdatedAt)
	return p, mapPGError(err)
}

func (s *PostgresStore) GetBillingProviderState(ctx context.Context, orgID string) (domain.BillingProviderState, error) {
	var st domain.BillingProviderState
	err := s.pool.QueryRow(ctx, `SELECT org_id, billing_provider, external_customer_id, external_subscription_id, payment_channel, currency, updated_at FROM billing_subscriptions WHERE org_id=$1`, orgID).
		Scan(&st.OrgID, &st.BillingProvider, &st.ExternalCustomerID, &st.ExternalSubscriptionID, &st.PaymentChannel, &st.Currency, &st.UpdatedAt)
	return st, mapPGError(err)
}

func (s *PostgresStore) UpsertBillingProviderState(ctx context.Context, st domain.BillingProviderState) (domain.BillingProviderState, error) {
	normalizeBillingState(&st)
	var out domain.BillingProviderState
	err := s.pool.QueryRow(ctx, `
		INSERT INTO billing_subscriptions (org_id, billing_provider, external_customer_id, external_subscription_id, payment_channel, currency)
		VALUES ($1,$2,$3,$4,$5,$6)
		ON CONFLICT (org_id) DO UPDATE SET
			billing_provider = EXCLUDED.billing_provider,
			external_customer_id = CASE WHEN EXCLUDED.external_customer_id <> '' THEN EXCLUDED.external_customer_id ELSE billing_subscriptions.external_customer_id END,
			external_subscription_id = CASE WHEN EXCLUDED.external_subscription_id <> '' THEN EXCLUDED.external_subscription_id ELSE billing_subscriptions.external_subscription_id END,
			payment_channel = EXCLUDED.payment_channel,
			currency = EXCLUDED.currency,
			updated_at = NOW()
		RETURNING org_id, billing_provider, external_customer_id, external_subscription_id, payment_channel, currency, updated_at`,
		st.OrgID, st.BillingProvider, st.ExternalCustomerID, st.ExternalSubscriptionID, st.PaymentChannel, st.Currency).
		Scan(&out.OrgID, &out.BillingProvider, &out.ExternalCustomerID, &out.ExternalSubscriptionID, &out.PaymentChannel, &out.Currency, &out.UpdatedAt)
	if err != nil {
		var mapped = mapPGError(err)
		// FK violation on organizations -> org not found
		if mapped != nil && !errors.Is(mapped, ErrNotFound) && isFKViolation(err) {
			return domain.BillingProviderState{}, ErrNotFound
		}
		return domain.BillingProviderState{}, mapped
	}
	return out, nil
}

func isFKViolation(err error) bool {
	var pgErr interface{ SQLState() string }
	if errors.As(err, &pgErr) {
		return pgErr.SQLState() == "23503"
	}
	return false
}

func (s *PostgresStore) FindOrgByBillingExternalID(ctx context.Context, provider, customerID, subscriptionID string) (string, error) {
	var orgID string
	if subscriptionID != "" {
		err := s.pool.QueryRow(ctx, `SELECT org_id FROM billing_subscriptions WHERE billing_provider=$1 AND external_subscription_id=$2 LIMIT 1`, provider, subscriptionID).Scan(&orgID)
		if err == nil {
			return orgID, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return "", mapPGError(err)
		}
	}
	if customerID != "" {
		err := s.pool.QueryRow(ctx, `SELECT org_id FROM billing_subscriptions WHERE billing_provider=$1 AND external_customer_id=$2 LIMIT 1`, provider, customerID).Scan(&orgID)
		if err == nil {
			return orgID, nil
		}
		return "", mapPGError(err)
	}
	return "", ErrNotFound
}

func (s *PostgresStore) CreateBillingPayment(ctx context.Context, p domain.BillingPayment) (domain.BillingPayment, error) {
	if p.ID == "" {
		p.ID = NewID("bpay")
	}
	if p.Provider == "" {
		p.Provider = "stub"
	}
	if p.PaymentChannel == "" {
		p.PaymentChannel = "card"
	}
	if p.Currency == "" {
		p.Currency = "USD"
	}
	if p.Status == "" {
		p.Status = "pending"
	}
	out, err := scanBillingPayment(s.pool.QueryRow(ctx, `INSERT INTO billing_payments (`+billingPaymentCols+`) VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,NOW(),NOW()) RETURNING `+billingPaymentCols,
		p.ID, p.OrgID, p.Provider, p.PaymentChannel, p.PlanID, p.AmountCents, p.Currency, p.Status, p.ExternalRef, p.CheckoutURL, p.PhoneNumber, p.Network))
	if err != nil && isFKViolation(err) {
		return domain.BillingPayment{}, ErrNotFound
	}
	return out, err
}

func (s *PostgresStore) GetBillingPayment(ctx context.Context, id string) (domain.BillingPayment, error) {
	return scanBillingPayment(s.pool.QueryRow(ctx, `SELECT `+billingPaymentCols+` FROM billing_payments WHERE id=$1`, id))
}

func (s *PostgresStore) GetBillingPaymentByExternalRef(ctx context.Context, provider, externalRef string) (domain.BillingPayment, error) {
	if externalRef == "" {
		return domain.BillingPayment{}, ErrNotFound
	}
	return scanBillingPayment(s.pool.QueryRow(ctx, `SELECT `+billingPaymentCols+` FROM billing_payments WHERE external_ref=$1 AND ($2='' OR provider=$2) ORDER BY created_at DESC LIMIT 1`, externalRef, provider))
}

func (s *PostgresStore) UpdateBillingPayment(ctx context.Context, p domain.BillingPayment) (domain.BillingPayment, error) {
	return scanBillingPayment(s.pool.QueryRow(ctx, `UPDATE billing_payments SET provider=$2, payment_channel=$3, plan_id=$4, amount_cents=$5, currency=$6, status=$7, external_ref=$8, checkout_url=$9, phone_number=$10, network=$11, updated_at=NOW() WHERE id=$1 RETURNING `+billingPaymentCols,
		p.ID, p.Provider, p.PaymentChannel, p.PlanID, p.AmountCents, p.Currency, p.Status, p.ExternalRef, p.CheckoutURL, p.PhoneNumber, p.Network))
}

func (s *PostgresStore) ListBillingPayments(ctx context.Context, orgID string) ([]domain.BillingPayment, error) {
	var exists bool
	if err := s.pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM organizations WHERE id=$1)`, orgID).Scan(&exists); err != nil {
		return nil, mapPGError(err)
	}
	if !exists {
		return nil, ErrNotFound
	}
	rows, err := s.pool.Query(ctx, `SELECT `+billingPaymentCols+` FROM billing_payments WHERE org_id=$1 ORDER BY created_at DESC, id DESC`, orgID)
	if err != nil {
		return nil, mapPGError(err)
	}
	defer rows.Close()
	out := make([]domain.BillingPayment, 0)
	for rows.Next() {
		p, err := scanBillingPayment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, mapPGError(rows.Err())
}

// RecordBillingWebhookEvent stores (provider, event_id); returns false when already recorded.
func (s *PostgresStore) RecordBillingWebhookEvent(ctx context.Context, provider, eventID string) (bool, error) {
	tag, err := s.pool.Exec(ctx, `INSERT INTO billing_webhook_events (provider, event_id) VALUES ($1,$2) ON CONFLICT (provider, event_id) DO NOTHING`, provider, eventID)
	if err != nil {
		return false, mapPGError(err)
	}
	return tag.RowsAffected() == 1, nil
}

// DeleteBillingWebhookEvent releases a recorded event so a provider retry can be processed
// after a transient processing failure.
func (s *PostgresStore) DeleteBillingWebhookEvent(ctx context.Context, provider, eventID string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM billing_webhook_events WHERE provider=$1 AND event_id=$2`, provider, eventID)
	return mapPGError(err)
}
