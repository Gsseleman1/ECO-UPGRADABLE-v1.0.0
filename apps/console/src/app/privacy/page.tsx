import type { Metadata } from "next";
import Link from "next/link";
import { LegalPage, LEGAL_CONTACT_EMAIL, type LegalSection } from "@/components/LegalPage";

export const metadata: Metadata = {
  title: "Privacy Policy — PopDeploy",
  description:
    "How PopDeploy collects, uses, protects, retains, and deletes personal information and customer data across deployments, Postgres, R2 storage, and OAuth sign-in.",
};

const sections: LegalSection[] = [
  {
    id: "overview",
    title: "Overview & Scope",
    body: (
      <>
        <p>
          This Privacy Policy explains how PopDeploy (&ldquo;PopDeploy&rdquo;, &ldquo;we&rdquo;, &ldquo;us&rdquo;) collects, uses, shares, and protects
          information when you visit <a href="https://popdeploy.dev">https://popdeploy.dev</a>, create an account, or use the PopDeploy console, API,
          CLI, and platform services (together, the &ldquo;Services&rdquo;).
        </p>
        <p>
          PopDeploy is operated from Dar es Salaam, Tanzania. We distinguish between <strong>account information</strong> about you as a PopDeploy
          customer, and <strong>customer content</strong> (your code, deployments, databases, stored objects, and environment variables), which you
          control and which we process only to provide the Services.
        </p>
      </>
    ),
  },
  {
    id: "information-we-collect",
    title: "Information We Collect",
    body: (
      <>
        <ul>
          <li>
            <strong>Account information:</strong> your email address, display name, organization/workspace name, and role within each organization.
          </li>
          <li>
            <strong>Passwords:</strong> if you sign up with email and password, we never store your plaintext password. Passwords are stored only as a
            one-way <strong>bcrypt</strong> hash, which cannot be reversed to recover the original password.
          </li>
          <li>
            <strong>OAuth sign-in (GitHub &amp; Google):</strong> when you choose <em>Continue with GitHub</em> or <em>Continue with Google</em>, we
            receive your provider account identifier, display name, profile picture URL (if provided), and your <strong>verified email address</strong>.
            GitHub access is requested with the <code>read:user user:email</code> scopes and Google access with the <code>openid email profile</code>{" "}
            scopes. We do not request access to your repositories, files, or contacts through sign-in, and we do not store your provider access tokens
            after sign-in completes.
          </li>
          <li>
            <strong>Billing &amp; usage metadata:</strong> your plan, subscription status, invoices, payment references, and metered usage (such as
            deployments, database storage, and R2 object counts and bytes). Card and mobile-money payment details are handled by the payment provider;
            PopDeploy stores only the references and status needed for billing.
          </li>
          <li>
            <strong>Audit logs &amp; security telemetry:</strong> records of important actions in your organizations (for example sign-ins, secret
            changes, deployments, and migrations), plus IP address, user agent, timestamps, and rate-limit counters used to prevent abuse.
          </li>
          <li>
            <strong>Operational data:</strong> deployment logs, build metadata, runtime request metrics, and health-probe results for your Workers.
          </li>
        </ul>
      </>
    ),
  },
  {
    id: "how-we-use",
    title: "How We Use Information",
    body: (
      <ul>
        <li>To create, authenticate, and secure your account, including email verification and password reset.</li>
        <li>To deploy, run, and monitor your applications, databases, storage buckets, and custom domains.</li>
        <li>To enforce plan quotas, calculate usage, and process billing.</li>
        <li>To send transactional emails such as verification, password reset, and security alerts. We do not sell your personal information.</li>
        <li>To detect, investigate, and prevent fraud, abuse, and security incidents, and to comply with legal obligations.</li>
      </ul>
    ),
  },
  {
    id: "subprocessors",
    title: "Customer Data & Infrastructure Subprocessors",
    body: (
      <>
        <p>We rely on the following infrastructure providers to operate PopDeploy. Each processes data only as needed to deliver its service:</p>
        <ul>
          <li>
            <strong>Cloudflare Workers &amp; R2</strong> — edge compute for your deployed applications and S3-compatible object storage for your buckets.
          </li>
          <li>
            <strong>Neon</strong> — managed Postgres databases provisioned for your projects, and the PopDeploy control-plane database.
          </li>
          <li>
            <strong>Resend</strong> — delivery of transactional emails such as email verification and password reset links.
          </li>
          <li>
            <strong>Upstash Redis</strong> — caching, rate limiting, and background job queues.
          </li>
          <li>
            <strong>Railway</strong> — hosting for the PopDeploy control-plane API.
          </li>
          <li>
            <strong>GitHub &amp; Google</strong> — optional OAuth identity providers when you choose to sign in with them, and GitHub for optional Git
            Auto-Deploy connections you configure.
          </li>
        </ul>
        <p>
          We may also disclose information if required by law, to protect the rights and safety of PopDeploy and its users, or as part of a merger or
          acquisition, in which case this policy will continue to apply.
        </p>
      </>
    ),
  },
  {
    id: "encryption-migration",
    title: "Encryption & Migration Privacy",
    body: (
      <ul>
        <li>
          <strong>Secrets at rest:</strong> environment variables and secrets are encrypted at rest with <strong>AES-256-GCM</strong> and are only
          decrypted to inject them into your deployments or to display them to authorized members of your organization.
        </li>
        <li>
          <strong>Encryption in transit:</strong> the console, API, and deployed applications are served over HTTPS/TLS.
        </li>
        <li>
          <strong>Migration Wizard:</strong> the Supabase Postgres parity check opens a short-lived, strictly <strong>read-only</strong> connection to
          the source database you provide. The source connection string and credentials are used only for that inspection and are{" "}
          <strong>never stored, logged, echoed back, or retained</strong> by PopDeploy. Only the resulting comparison summary (such as table names and
          counts) is shown to you and saved with your migration progress.
        </li>
      </ul>
    ),
  },
  {
    id: "cookies-sessions",
    title: "Cookies & Session Security",
    body: (
      <ul>
        <li>
          <strong>OAuth CSRF state cookie:</strong> when you start a GitHub or Google sign-in, we set a short-lived, cryptographically signed state
          cookie with the <code>HttpOnly</code>, <code>Secure</code>, and <code>SameSite=Lax</code> attributes to prevent cross-site request forgery.
          It is cleared when the sign-in completes.
        </li>
        <li>
          <strong>Signed session tokens:</strong> after sign-in, the console keeps a signed session token in your browser&apos;s local storage and sends
          it to the API over HTTPS. Signing out removes it, and we can revoke sessions server-side (for example after a password reset).
        </li>
        <li>We do not use third-party advertising or cross-site tracking cookies.</li>
      </ul>
    ),
  },
  {
    id: "retention-rights",
    title: "Data Retention, Deletion & Your Rights",
    body: (
      <>
        <p>
          We keep account information for as long as your account is active and as needed to provide the Services, meet legal obligations, resolve
          disputes, and enforce our agreements. Audit and security logs are retained for a limited operational period. Customer content is retained
          until you delete it or close your account.
        </p>
        <p>Depending on your location, you may have the right to:</p>
        <ul>
          <li>access the personal information we hold about you and receive an export of it;</li>
          <li>correct inaccurate information;</li>
          <li>request deletion of your account and associated personal data;</li>
          <li>object to or restrict certain processing.</li>
        </ul>
        <p>
          To request an export or deletion, email <a href={"mailto:" + LEGAL_CONTACT_EMAIL}>{LEGAL_CONTACT_EMAIL}</a> from the email address on your
          account. We will verify your request and respond within a reasonable time. Some records, such as billing records or security logs, may be
          kept where required by law.
        </p>
      </>
    ),
  },
  {
    id: "security",
    title: "Security",
    body: (
      <p>
        We use industry-standard safeguards including hashed passwords, encrypted secrets, signed tokens, role-based access control, audit logging,
        and rate limiting. No method of transmission or storage is completely secure, so please use a strong, unique password and enable multi-factor
        authentication where available.
      </p>
    ),
  },
  {
    id: "children",
    title: "Children",
    body: (
      <p>
        PopDeploy is not directed to children under 13, and we do not knowingly collect personal information from them. If you believe a child has
        provided us with personal information, contact us and we will delete it.
      </p>
    ),
  },
  {
    id: "changes",
    title: "Changes to This Policy",
    body: (
      <p>
        We may update this Privacy Policy from time to time. When we do, we will revise the effective date above and, for material changes, provide
        additional notice in the console or by email.
      </p>
    ),
  },
  {
    id: "contact",
    title: "Contact Us",
    body: (
      <>
        <p>If you have questions about this Privacy Policy or your data, contact us:</p>
        <ul>
          <li>
            Email: <a href={"mailto:" + LEGAL_CONTACT_EMAIL}>{LEGAL_CONTACT_EMAIL}</a>
          </li>
          <li>
            Website: <a href="https://popdeploy.dev">https://popdeploy.dev</a>
          </li>
          <li>Operator: PopDeploy, Dar es Salaam, Tanzania</li>
        </ul>
        <p>
          See also our <Link href="/terms">Terms of Service</Link>.
        </p>
      </>
    ),
  },
];

export default function PrivacyPage() {
  return (
    <LegalPage
      kind="privacy"
      title="Privacy Policy"
      summary="Your trust matters. This policy describes what information PopDeploy collects, how we protect it, which infrastructure providers help us run the platform, and the choices and rights you have over your data."
      sections={sections}
    />
  );
}
