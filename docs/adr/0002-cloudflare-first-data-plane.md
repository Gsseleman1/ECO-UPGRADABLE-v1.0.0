# ADR 0002: Cloudflare-First Data Plane

## Status
Accepted

## Context
Developers want Vercel-style global edge deployments combined with Supabase-style storage and Postgres without egress tax surprises.

## Decision
Standardize the data plane on Cloudflare primitives:
- **Compute**: Cloudflare Workers & Pages for project deployments with preview URLs and instant rollback.
- **Object Storage**: Cloudflare R2 behind an S3-compatible adapter supporting `auto`, `eu`, and `fedramp` jurisdictions plus presigned URLs.
- **Databases**: Managed Postgres 17 instances with connection pooling ready for Cloudflare Hyperdrive.

## Consequences
- Zero-egress object storage and globally distributed edge compute by default.
- Control plane abstracts provider credentials via an adapter interface so local dev runs cleanly with deterministic stubs.
