-- 021_real_billing.sql: Real billing & payments (Stripe card subscriptions + East Africa mobile money via Flutterwave) (Milestone 3)
-- Idempotent: safe to run repeatedly.

-- Live billing metadata per organization (one row per org, created on first checkout / webhook).
--   billing_provider          'stub' | 'stripe' | 'flutterwave'
--   external_customer_id      Stripe customer id (cus_...) or Flutterwave customer id / email
--   external_subscription_id  Stripe subscription id (sub_...)
--   payment_channel           'card' | 'mobile_money'
--   currency                  'USD' | 'TZS' | 'KES' | 'UGX'
CREATE TABLE IF NOT EXISTS billing_subscriptions (
    org_id TEXT PRIMARY KEY REFERENCES organizations(id) ON DELETE CASCADE,
    billing_provider TEXT NOT NULL DEFAULT 'stub' CHECK (billing_provider IN ('stub', 'stripe', 'flutterwave')),
    external_customer_id TEXT NOT NULL DEFAULT '',
    external_subscription_id TEXT NOT NULL DEFAULT '',
    payment_channel TEXT NOT NULL DEFAULT 'card' CHECK (payment_channel IN ('card', 'mobile_money')),
    currency TEXT NOT NULL DEFAULT 'USD' CHECK (currency IN ('USD', 'TZS', 'KES', 'UGX')),
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_billing_subscriptions_external_customer
    ON billing_subscriptions(external_customer_id) WHERE external_customer_id <> '';
CREATE INDEX IF NOT EXISTS idx_billing_subscriptions_external_subscription
    ON billing_subscriptions(external_subscription_id) WHERE external_subscription_id <> '';

-- Plan payments initiated through Stripe Checkout, Flutterwave mobile money, or the stub simulator.
CREATE TABLE IF NOT EXISTS billing_payments (
    id TEXT PRIMARY KEY,
    org_id TEXT NOT NULL REFERENCES organizations(id) ON DELETE CASCADE,
    provider TEXT NOT NULL DEFAULT 'stub' CHECK (provider IN ('stub', 'stripe', 'flutterwave')),
    payment_channel TEXT NOT NULL DEFAULT 'card' CHECK (payment_channel IN ('card', 'mobile_money')),
    plan_id TEXT NOT NULL DEFAULT '',
    amount_cents BIGINT NOT NULL DEFAULT 0,
    currency TEXT NOT NULL DEFAULT 'USD' CHECK (currency IN ('USD', 'TZS', 'KES', 'UGX')),
    status TEXT NOT NULL DEFAULT 'pending' CHECK (status IN ('pending', 'succeeded', 'failed', 'canceled')),
    external_ref TEXT NOT NULL DEFAULT '',
    checkout_url TEXT NOT NULL DEFAULT '',
    phone_number TEXT NOT NULL DEFAULT '',
    network TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

CREATE INDEX IF NOT EXISTS idx_billing_payments_org_created ON billing_payments(org_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_billing_payments_external_ref ON billing_payments(external_ref) WHERE external_ref <> '';

-- Strict idempotency for provider webhook retries: one row per (provider, event_id).
CREATE TABLE IF NOT EXISTS billing_webhook_events (
    provider TEXT NOT NULL,
    event_id TEXT NOT NULL,
    received_at TIMESTAMPTZ NOT NULL DEFAULT NOW(),
    PRIMARY KEY (provider, event_id)
);
