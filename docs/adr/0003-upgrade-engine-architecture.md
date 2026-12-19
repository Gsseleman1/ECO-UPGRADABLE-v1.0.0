# ADR 0003: Staged Upgrade Engine with Preflight & Rollback

## Status
Accepted

## Context
"UPGRADABLE" is a core platform promise: projects must move across runtime, schema, and binding versions safely without manual downtime windows.

## Decision
Implement an explicit Upgrade Engine (`internal/upgrades`) with:
1. **Release Catalog**: Semver releases with `min_compatible_version`, channel (`stable`, `canary`, `lts`), and `breaking` flags.
2. **Preflight Checks**: Non-destructive verification of version compatibility, schema drift, R2 bindings, Worker runtime compatibility, and rollback readiness.
3. **Staged Execution**: Deterministic pipeline `preflight -> snapshot -> migrate -> rollout -> verify -> completed` supporting `blue-green` and `canary` strategies.
4. **First-Class Rollback**: Every completed or failed upgrade run can be rolled back to `from_version`, recording an audit trail.

## Consequences
- Safe, repeatable upgrades across all ECO projects.
- Clear foundation for plugging in async NATS JetStream job orchestration in a future batch.
