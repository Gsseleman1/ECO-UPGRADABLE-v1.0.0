// Upgrade 1: /billing is an alias of the Usage & Billing console view (includes the
// "Plan Quotas & Guardrails" card). It is also the upgrade_path returned by 429 quota_exceeded.
export { default } from "../usage/page";
