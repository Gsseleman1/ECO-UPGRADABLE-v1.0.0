# SSO & MFA Production Setup Guide

ECO UPGRADABLE provides organization-level **OIDC / SAML SSO** configuration with optional **domain enforcement**, plus user-level **RFC 6238 TOTP MFA** with AES-256-GCM encrypted secrets and one-time recovery codes.

---

## 1. TOTP MFA Lifecycle & Login Enforcement

### Enrollment & Verification
1. Authenticated user calls `POST /api/v1/auth/mfa/enroll` (or clicks **Enroll TOTP MFA** on Console `/settings`).
2. The control plane generates a 20-byte random Base32 TOTP secret, encrypts it with `ECO_ENCRYPTION_KEY` / `KeyRing` (AES-256-GCM), and returns:
   - `secret` and `otpauth_uri` for 1Password, Google Authenticator, or Authy
   - **8 one-time recovery codes** (returned **once**; stored as salted SHA-256 hashes)
3. User confirms enrollment with `POST /api/v1/auth/mfa/verify` supplying a valid 6-digit TOTP code (`±1` 30-second clock skew window).

### Login-Time Enforcement
Once `user_mfa.enabled = true`:
- `POST /api/v1/auth/login` without `mfa_code` returns **HTTP `401`** with `code: "mfa_required"` and `details.mfa_required: true`.
- Console `/login` automatically reveals the inline **Two-Factor Authentication Code** input when `mfa_required` is received.
- Submitting a valid 6-digit TOTP code or one-time recovery code completes sign-in (consuming the recovery code if used).
- Invalid codes return **HTTP `401`** `code: "invalid_mfa_code"` and emit an `auth.mfa_failed` audit log.

### Recovery Code Regeneration
If a user loses their recovery sheet or has few codes left:
- Call `POST /api/v1/auth/mfa/recovery-codes/regenerate` with `{ "code": "<current-6-digit-totp>" }` (or use **Regenerate Recovery Codes** on `/settings`).
- All previous recovery hashes are immediately invalidated and replaced with 8 fresh one-time codes (returned once).
- Audits `auth.mfa_recovery_regenerated`.

---

## 2. Identity Provider (IdP) Setup

Configure per-organization SSO via `PUT /api/v1/orgs/{orgId}/sso` (admin+) or the **Organization SSO** card on Console `/settings`. Client secrets are encrypted at rest with `KeyRing`.

### Okta (OIDC)
1. In Okta Admin Console, go to **Applications → Create App Integration → OIDC - OpenID Connect → Web Application**.
2. Set **Sign-in redirect URI** to: `https://<your-console-domain>/auth/sso/callback`
3. Copy **Client ID**, **Client Secret**, and **Issuer URL** (e.g. `https://<tenant>.okta.com/oauth2/default`).
4. Configure in ECO:
   ```json
   {
     "provider": "oidc",
     "issuer_url": "https://<tenant>.okta.com/oauth2/default",
     "client_id": "<okta-client-id>",
     "client_secret": "<okta-client-secret>",
     "sso_domains": ["acme.com"],
     "enabled": true,
     "enforced": false
   }
   ```

### Microsoft Entra ID (Azure AD — OIDC)
1. Go to **Entra Admin Center → App registrations → New registration**.
2. Add Web Redirect URI: `https://<your-console-domain>/auth/sso/callback`.
3. Under **Certificates & secrets**, create a new client secret.
4. Set `issuer_url` to `https://login.microsoftonline.com/<tenant-id>/v2.0`, `provider: "oidc"`, and your verified `sso_domains`.

### Google Workspace (OIDC or SAML 2.0)
- **OIDC:** Create an OAuth 2.0 Web Client in Google Cloud Console with `issuer_url: "https://accounts.google.com"` and redirect URI `https://<your-console-domain>/auth/sso/callback`.
- **SAML 2.0:** In Google Admin (*Apps → Web and mobile apps → Add custom SAML app*), set ACS URL to `https://<your-api-domain>/api/v1/auth/sso/saml/acs`, Entity ID to `urn:eco-upgradable:<orgId>`, and configure `provider: "saml"` with the Google IdP SSO URL as `issuer_url`.

---

## 3. Safe Domain Enforcement Rollout

Enabling `enforced: true` blocks direct password/email logins on `POST /api/v1/auth/login` for any email matching `sso_domains` (returning **HTTP `403`** `code: "sso_enforced"` with the IdP authorize hint) unless an SSO assertion is present.

**Recommended 3-step rollout:**
1. **Configure & test (`enabled: true, enforced: false`):** Verify `POST /api/v1/auth/sso/authorize` returns the expected IdP redirect URL for your domain.
2. **Maintain a break-glass owner account:** Keep at least one `owner` account on an excluded domain (or with a hardware-backed TOTP MFA + emergency PAT) before flipping `enforced: true`.
3. **Flip `enforced: true`:** Audit `org.sso_updated` and confirm non-SSO logins receive `403 sso_enforced`.
