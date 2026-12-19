#!/usr/bin/env bash
# Run ECO UPGRADABLE integration tests against the local Docker Compose stack
# (Postgres 17, Redis 7, NATS 2 JetStream). Usage:
#   ./scripts/test-integration.sh            # uses an already running stack
#   ./scripts/test-integration.sh --up        # docker compose up -d first, leaves it running
set -euo pipefail

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"

if [[ "${1:-}" == "--up" ]]; then
  if ! command -v docker >/dev/null 2>&1; then
    echo "docker not found. Start Postgres 17 / Redis 7 / NATS 2 JetStream natively, or install Docker." >&2
    exit 1
  fi
  docker compose up -d --wait || docker compose up -d
fi

export ECO_INTEGRATION=1
export ECO_REPO_ROOT="$ROOT"
export DATABASE_URL="${DATABASE_URL:-postgres://eco:eco_dev_password@localhost:5432/eco_upgradable?sslmode=disable}"
export NATS_URL="${NATS_URL:-nats://localhost:4222}"
export REDIS_URL="${REDIS_URL:-redis://localhost:6379}"

echo "Integration targets:"
echo "  DATABASE_URL=${DATABASE_URL}"
echo "  NATS_URL=${NATS_URL}"
echo "  REDIS_URL=${REDIS_URL}"

cd services/control-plane
go test -v -count=1 ./internal/integration/...
