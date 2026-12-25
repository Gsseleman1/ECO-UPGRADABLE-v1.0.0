import type { Metadata } from "next";
import Link from "next/link";
import { LegalPage, LEGAL_CONTACT_EMAIL, type LegalSection } from "@/components/LegalPage";

export const metadata: Metadata = {
  title: "Terms of Service — PopDeploy",
  description:
    "The terms that govern use of PopDeploy, including accounts, platform services, plan quotas, acceptable use, content ownership, availability, and liability.",
};

const sections: LegalSection[] = [
  {
    id: "acceptance",
    title: "Acceptance & Eligibility",
    body: (
      <>
        <p>
          These Terms of Service (&ldquo;Terms&rdquo;) are a binding agreement between you and PopDeploy (&ldquo;PopDeploy&rdquo;, &ldquo;we&rdquo;,
          &ldquo;us&rdquo;) and govern your access to and use of <a href="https://popdeploy.dev">https://popdeploy.dev</a>, the PopDeploy console, API,
          CLI, and platform services (the &ldquo;Services&rdquo;). By creating an account, signing in, or using the Services, you agree to these Terms
          and to our <Link href="/privacy">Privacy Policy</Link>.
        </p>
        <p>
          You must be at least 13 years old (or the minimum age required in your country) to use the Services. If you use the Services on behalf of an
          organization, you represent that you have authority to bind that organization, and &ldquo;you&rdquo; includes that organization.
        </p>
      </>
    ),
  },
  {
    id: "accounts",
    title: "Account Security & OAuth Sign-In",
    body: (
      <ul>
        <li>You must provide accurate account information and keep it up to date, and verify your email address when asked.</li>
        <li>
          You may sign in with an email and password, or with <em>Continue with GitHub</em> or <em>Continue with Google</em>. You are responsible for
          keeping your password, linked GitHub or Google account, API tokens, and personal access tokens confidential.
        </li>
        <li>You are responsible for all activity that occurs under your account and organizations, including actions by members you invite.</li>
        <li>
          Notify us promptly at <a href={"mailto:" + LEGAL_CONTACT_EMAIL}>{LEGAL_CONTACT_EMAIL}</a> if you suspect unauthorized access to your account.
        </li>
      </ul>
    ),
  },
  {
    id: "services",
    title: "Platform Services",
    body: (
      <>
        <p>PopDeploy provides a unified, Cloudflare-first cloud platform that may include:</p>
        <ul>
          <li>
            <strong>Edge Workers</strong> — building and deploying your applications to Cloudflare&apos;s global edge network, with preview environments
            and deployment history.
          </li>
          <li>
            <strong>Managed Postgres</strong> — provisioning and managing Postgres databases for your projects.
          </li>
          <li>
            <strong>R2 Object Storage</strong> — S3-compatible buckets with access controls and presigned URLs.
          </li>
          <li>
            <strong>Custom Domains</strong> — connecting and routing your own domains to your deployed Workers.
          </li>
          <li>
            <strong>GitHub Auto-Deploy</strong> — automatically deploying from a GitHub repository you connect.
          </li>
          <li>
            <strong>Migration Wizard</strong> — guided tools to move applications, environment variables, databases, and storage from providers such as
            Vercel and Supabase.
          </li>
        </ul>
        <p>
          We may improve, change, or discontinue features. Where a change materially reduces core functionality of a paid plan, we will provide
          reasonable notice.
        </p>
      </>
    ),
  },
  {
    id: "plans",
    title: "Free-Tier Quotas, Paid Plans & Usage Limits",
    body: (
      <ul>
        <li>
          Each plan (Free, Pro, and Enterprise) includes published quotas, such as limits on projects, Postgres databases, R2 buckets, custom domains,
          and deployments per day. Current quotas and prices are shown on our{" "}
          <Link href="/welcome#pricing">pricing page</Link> and in the console under Usage &amp; Billing.
        </li>
        <li>When a quota is reached, the platform may block the creation of additional resources until usage is reduced or the plan is upgraded.</li>
        <li>
          Paid plans are billed in advance for each billing period using the payment methods offered (USD cards and supported East African mobile
          money). Fees are non-refundable except where required by law or expressly stated otherwise.
        </li>
        <li>We may change prices or quotas with reasonable prior notice; changes apply from your next billing period.</li>
        <li>You are responsible for any taxes that apply to your purchases, except taxes on our income.</li>
      </ul>
    ),
  },
  {
    id: "acceptable-use",
    title: "Acceptable Use Policy",
    body: (
      <>
        <p>You agree not to use the Services to:</p>
        <ul>
          <li>distribute, host, or operate malware, ransomware, viruses, or other harmful code;</li>
          <li>conduct phishing, fraud, impersonation, or credential harvesting;</li>
          <li>mine cryptocurrency or run other abusive compute workloads;</li>
          <li>launch or facilitate denial-of-service (DDoS) attacks, port scanning, or attacks against any system;</li>
          <li>perform abusive scraping or send spam or unsolicited bulk messages;</li>
          <li>host or distribute illegal content, including content that infringes intellectual property or exploits minors;</li>
          <li>attempt to gain unauthorized access to the Services, other customers&apos; data, or underlying infrastructure, or to bypass quotas, rate limits, or security controls.</li>
        </ul>
        <p>We may suspend or remove content or accounts that violate this policy, with or without notice depending on the severity and risk.</p>
      </>
    ),
  },
  {
    id: "content-ownership",
    title: "Customer Content Ownership",
    body: (
      <>
        <p>
          You retain <strong>100% ownership</strong> of your code, repositories, deployments, databases and their data, R2 objects, environment
          variables, and other content you upload or create on PopDeploy (&ldquo;Customer Content&rdquo;).
        </p>
        <p>
          You grant PopDeploy a limited, worldwide, non-exclusive license to host, copy, process, transmit, and display Customer Content solely as
          needed to provide, secure, and support the Services for you. This license ends when you delete the content or your account, except for
          residual copies in routine backups for a limited period.
        </p>
        <p>You are responsible for Customer Content and for having the rights needed to use and deploy it, and for maintaining your own backups of critical data.</p>
      </>
    ),
  },
  {
    id: "availability",
    title: "Service Availability",
    body: (
      <p>
        We work to keep the Services available and reliable, but they may be interrupted by maintenance, upgrades, failures of third-party
        infrastructure providers, or events beyond our control. Unless a separate written service-level agreement applies to your plan, the Services
        are provided without a guaranteed uptime commitment.
      </p>
    ),
  },
  {
    id: "disclaimers",
    title: "Disclaimers",
    body: (
      <p>
        Except as expressly stated in these Terms, the Services are provided <strong>&ldquo;as is&rdquo; and &ldquo;as available&rdquo;</strong>, without
        warranties of any kind, whether express, implied, or statutory, including implied warranties of merchantability, fitness for a particular
        purpose, and non-infringement. We do not warrant that the Services will be uninterrupted, error-free, or free of harmful components.
      </p>
    ),
  },
  {
    id: "liability",
    title: "Limitation of Liability",
    body: (
      <p>
        To the maximum extent permitted by law, PopDeploy will not be liable for any indirect, incidental, special, consequential, or punitive
        damages, or for any loss of profits, revenue, data, or goodwill, arising out of or related to your use of the Services. Our total liability
        for all claims relating to the Services will not exceed the greater of the amount you paid to PopDeploy for the Services in the twelve (12)
        months before the claim arose, or USD 100. Nothing in these Terms limits liability that cannot be limited under applicable law.
      </p>
    ),
  },
  {
    id: "termination",
    title: "Termination",
    body: (
      <ul>
        <li>You may stop using the Services and delete your account at any time.</li>
        <li>
          We may suspend or terminate your access if you materially breach these Terms, violate the Acceptable Use Policy, fail to pay fees when due,
          or if required to protect the Services or other users.
        </li>
        <li>
          Upon termination, your right to use the Services ends. You should export any Customer Content you wish to keep before termination; we may
          delete Customer Content after a reasonable period following account closure.
        </li>
      </ul>
    ),
  },
  {
    id: "governing-law",
    title: "Governing Law & Changes to These Terms",
    body: (
      <>
        <p>These Terms are governed by the laws of the United Republic of Tanzania, without regard to conflict-of-law rules.</p>
        <p>
          We may update these Terms from time to time. When we do, we will revise the effective date above and, for material changes, provide
          additional notice. Continued use of the Services after changes take effect constitutes acceptance of the updated Terms.
        </p>
      </>
    ),
  },
  {
    id: "contact",
    title: "Contact",
    body: (
      <>
        <p>Questions about these Terms can be sent to:</p>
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
          See also our <Link href="/privacy">Privacy Policy</Link>.
        </p>
      </>
    ),
  },
];

export default function TermsPage() {
  return (
    <LegalPage
      kind="terms"
      title="Terms of Service"
      summary="These terms explain the rules for using PopDeploy, what you can expect from the platform, what we expect from you, and how ownership, availability, and liability are handled."
      sections={sections}
    />
  );
}
