# Payment Processor Production Guide

ECO UPGRADABLE ships with a Stripe-compatible Checkout & Webhook settlement layer (`internal/payments`) that runs in safe `PAYMENT_MODE=stub` mode by default and enforces production-grade webhook signature verification, replay protection, and durable idempotency.

---

## 1. Environment Configuration

| Variable | Default | Production Value |
| --- | --- | --- |
| `PAYMENT_MODE` | `stub` | `live` (disables `POST .../complete-stub` with `403 stub_mode_disabled`) |
| `ECO_PAYMENT_WEBHOOK_SECRET` | `whsec_eco_dev_payment_placeholder` | Stripe Dashboard webhook signing secret (`whsec_...`) |

> **Important:** In production (`PAYMENT_MODE=live`), the dev helper endpoint `POST /api/v1/orgs/{orgId}/billing/checkout/{sessionId}/complete-stub` is automatically disabled (`403`).

---

## 2. Stripe Checkout Integration Mapping

| ECO Concept | Table / Endpoint | Stripe Equivalent |
| --- | --- | --- |
| Payment Customer | `payment_customers` (`external_customer_id`) | `cus_...` (Stripe Customer) |
| Checkout Session | `POST /api/v1/orgs/{orgId}/billing/checkout` | `POST /v1/checkout/sessions` (`cs_live_...`) |
| Webhook Receiver | `POST /api/v1/webhooks/payments` | Stripe Webhook Endpoint |
| Settlement Event | `checkout.session.completed` | `checkout.session.completed` |
| Expiration Event | `checkout.session.expired` | `checkout.session.expired` |
| Invoice Settlement | `invoices.status: issued -> paid` | Paid invoice & `billing.invoice_paid` usage event |

When wiring live Stripe SDK calls in `internal/payments`:
1. Create or reuse `payment_customers.external_customer_id` per `org_id`.
2. Pass `metadata[eco_org_id]` and `metadata[eco_invoice_id]` to Stripe Checkout Session creation.
3. Return Stripe's hosted `session.url` in `checkout_url`.

---

## 3. Webhook Security & Replay Protection

`POST /api/v1/webhooks/payments` verifies HMAC-SHA256 signatures before parsing or mutating state:

- **Stripe-Style Header (Recommended for Production):**
  ```http
  Stripe-Signature: t=<unix_timestamp>,v1=<hex_hmac_sha256(secret, "<unix_timestamp>.<raw_body>")>
  ```
  - Uses constant-time `hmac.Equal` comparison.
  - Enforces a **300-second (5-minute) replay window** (`DefaultWebhookTimestampTolerance`).
  - Requests older than 300s (or >300s in the future) are rejected with **HTTP `401`** and `code: "webhook_timestamp_expired"`.
  - Missing or forged signatures are rejected with **HTTP `401`** and `code: "invalid_signature"`.

- **ECO Header (Internal / Stub Testing):**
  ```http
  X-Eco-Payment-Signature: sha256=<hex_hmac_sha256(secret, raw_body)>
  ```

---

## 4. Durable Idempotency Guarantees

Stripe delivers webhooks with *at-least-once* semantics and may retry events for up to 72 hours.

- Every successfully processed webhook event ID (`ev.id`) is recorded in `payment_webhook_events` (`event_id TEXT PRIMARY KEY`, migration `017`).
- If the same `event_id` is delivered again (even after a control-plane restart):
  - The handler returns **HTTP `200`** with:
    ```json
    {
      "status": "already_processed",
      "idempotent_replay": true,
      "event_id": "evt_..."
    }
    ```
  - The invoice is **not** double-settled, and no duplicate `payments.webhook_settled` audit logs or `billing.invoice_paid` usage events are emitted.
- If processing fails due to a transient error (e.g., `500` database timeout) or invalid session lookup (`404`), the `event_id` is **not** recorded so Stripe's automatic retry can succeed once resolved.

---

## 5. Invoice Reconciliation Runbook

1. **List unpaid invoices:**
   ```bash
   eco-cli billing invoices --org <orgId>
   ```
2. **Inspect Stripe Dashboard** for the matching `cs_live_...` session and confirm whether `checkout.session.completed` was delivered.
3. **Verify webhook delivery logs** in `observability_logs` (`component=payments`) and `payment_webhook_events` table:
   ```sql
   SELECT event_id, event_type, checkout_session_id, invoice_id, processed_at
   FROM payment_webhook_events
   ORDER BY processed_at DESC
   LIMIT 20;
   ```
4. **Re-deliver missed webhook** from the Stripe Dashboard (idempotency guarantees safe replay), or for manual wire/offline settlement use `POST /api/v1/orgs/{orgId}/billing/invoices/{invoiceId}/mark-paid` (owner/admin, fully audited).
