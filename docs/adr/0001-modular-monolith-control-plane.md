# ADR 0001: Modular-Monolith Control Plane in Go

## Status
Accepted

## Context
ECO UPGRADABLE spans Identity/RBAC, Organizations, Projects, Deployments, Storage (R2), Database Provisioning, and the Upgrade Engine. Splitting into separate microservices prematurely introduces distributed transaction complexity, operational overhead, and slower iteration.

## Decision
Build `services/control-plane` as a single Go binary organized into strict internal domain modules (`internal/identity`, `internal/orgs`, `internal/projects`, `internal/deployments`, `internal/storage`, `internal/databases`, `internal/upgrades`) communicating through a unified `store.Store` interface.

## Consequences
- Single deployable artifact and single `go test ./...` suite.
- Clean module boundaries allow extracting any high-throughput worker (e.g., upgrade runner or R2 indexer) later without rewriting domain logic.
- In-memory store implementation enables deterministic integration tests and zero-dependency local previews.
