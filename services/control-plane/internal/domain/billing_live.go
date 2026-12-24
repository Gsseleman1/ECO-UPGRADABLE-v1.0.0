package domain

import "time"

// BillingProviderState is the live billing metadata for an organization (Milestone 3).
type BillingProviderState struct {
	OrgID                  string    `json:"org_id"`
	BillingProvider        string    `json:"billing_provider"` // stub | stripe | flutterwave
	ExternalCustomerID     string    `json:"external_customer_id"`
	ExternalSubscriptionID string    `json:"external_subscription_id"`
	PaymentChannel         string    `json:"payment_channel"` // card | mobile_money
	Currency               string    `json:"currency"`        // USD | TZS | KES | UGX
	UpdatedAt              time.Time `json:"updated_at"`
}

// BillingPayment is a plan payment initiated via Stripe, Flutterwave mobile money, or the stub simulator.
type BillingPayment struct {
	ID             string    `json:"id"`
	OrgID          string    `json:"org_id"`
	Provider       string    `json:"provider"`
	PaymentChannel string    `json:"payment_channel"`
	PlanID         string    `json:"plan_id"`
	AmountCents    int64     `json:"amount_cents"`
	Currency       string    `json:"currency"`
	Status         string    `json:"status"` // pending | succeeded | failed | canceled
	ExternalRef    string    `json:"external_ref"`
	CheckoutURL    string    `json:"checkout_url"`
	PhoneNumber    string    `json:"phone_number"`
	Network        string    `json:"network"`
	CreatedAt      time.Time `json:"created_at"`
	UpdatedAt      time.Time `json:"updated_at"`
}
