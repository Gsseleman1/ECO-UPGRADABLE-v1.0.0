#!/usr/bin/env bash
# hello-eco-worker — end-to-end deploy helper for PopDeploy.
#
# Usage:
#   ./deploy.sh [--dry-run]
#
# Environment:
#   ECO_API_URL      Control plane URL          (default: http://localhost:8080)
#   ECO_PROJECT_ID   Target ECO project ID      (default: prj_edge_01 demo project)
#   ECO_EMAIL        Login email for popdeploy   (default: gidion@acmecloud.dev demo owner)
#   ECO_CLI          Path to the popdeploy (or legacy eco-cli) binary (default: popdeploy/eco-cli on PATH, then the monorepo build)
#   ECO_CONFIG_PATH  CLI config file            (default: ~/.eco/config.json)
#   GREETING         Value for API_GREETING     (default: "Hello from PopDeploy!")
#
# --dry-run prints every command without contacting the control plane.
set -euo pipefail

HERE="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
DRY_RUN=0
USE_BUNDLE=0
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
for arg in "$@"; do
  case "$arg" in
    --dry-run|-n) DRY_RUN=1 ;;
    -h|--help) sed -n '2,16p' "$0"; exit 0 ;;
    *) echo "unknown argument: $arg (use --dry-run)" >&2; exit 2 ;;
  esac
done

ECO_API_URL="${ECO_API_URL:-http://localhost:8080}"
ECO_PROJECT_ID="${ECO_PROJECT_ID:-prj_edge_01}"
ECO_EMAIL="${ECO_EMAIL:-gidion@acmecloud.dev}"
GREETING="${GREETING:-Hello from PopDeploy!}"
export ECO_API_URL

# Locate the PopDeploy CLI (popdeploy), falling back to the legacy eco-cli binary
if [[ -z "${ECO_CLI:-}" ]]; then
  if command -v popdeploy >/dev/null 2>&1; then
    ECO_CLI="$(command -v popdeploy)"
  elif [[ -x "$HERE/../../services/control-plane/bin/popdeploy" ]]; then
    ECO_CLI="$HERE/../../services/control-plane/bin/popdeploy"
  elif command -v eco-cli >/dev/null 2>&1; then
    ECO_CLI="$(command -v eco-cli)"
  elif [[ -x "$HERE/../../services/control-plane/bin/eco-cli" ]]; then
    ECO_CLI="$HERE/../../services/control-plane/bin/eco-cli"
  else
    ECO_CLI="popdeploy"
  fi
fi

echo "== hello-eco-worker deploy =="
echo "   manifest:   $HERE/eco.json"
echo "   api:        $ECO_API_URL"
echo "   project:    $ECO_PROJECT_ID"
echo "   popdeploy:  $ECO_CLI"
[[ $DRY_RUN -eq 1 ]] && echo "   mode:       DRY RUN (commands are printed, not executed)"
echo

quote() { printf '%q ' "$@"; }

# run <allow-exists:0|1> <args...>
run() {
  local allow_exists="$1"; shift
  echo "+ $(quote "$ECO_CLI" "$@")"
  [[ $DRY_RUN -eq 1 ]] && return 0
  local out rc
  set +e
  out="$("$ECO_CLI" "$@" 2>&1)"; rc=$?
  set -e
  if [[ $rc -ne 0 ]]; then
    if [[ $allow_exists -eq 1 ]] && grep -qiE 'already exists|_exists|conflict' <<<"$out"; then
      echo "  (already provisioned — skipping)"
      return 0
    fi
    echo "$out" >&2
    return $rc
  fi
  sed 's/^/  /' <<<"$out"
}

if [[ $DRY_RUN -eq 0 ]]; then
  if [[ ! -x "$ECO_CLI" ]] && ! command -v "$ECO_CLI" >/dev/null 2>&1; then
    echo "popdeploy not found. Build it with: make build-cli" >&2
    exit 1
  fi
  if ! curl -fsS --max-time 5 "$ECO_API_URL/healthz" >/dev/null 2>&1; then
    echo "control plane not reachable at $ECO_API_URL (start it with: cd services/control-plane && go run ./cmd/server)" >&2
    exit 1
  fi
fi

echo "[1/6] Authenticate"
run 0 login --email "$ECO_EMAIL" --api "$ECO_API_URL"

echo "[2/6] Set encrypted env var API_GREETING"
run 0 env set --project "$ECO_PROJECT_ID" --key API_GREETING --value "$GREETING" --description "Greeting returned by hello-eco-worker"

echo "[3/6] Provision R2 bucket 'assets'"
run 1 storage bucket create --project "$ECO_PROJECT_ID" --name assets

echo "[4/6] Provision Postgres 17 database 'primary'"
run 1 db create --project "$ECO_PROJECT_ID" --name primary --wait

echo "[5/6] Deploy to Cloudflare Workers"
if [[ $USE_BUNDLE -eq 1 ]]; then
  run 0 deploy --project "$ECO_PROJECT_ID" --bundle "$SCRIPT_DIR" --branch main --wait
else
  run 0 deploy --project "$ECO_PROJECT_ID" --target workers --branch main --wait
fi

echo "[6/6] Verify"
run 0 logs --project "$ECO_PROJECT_ID" --limit 5

echo
if [[ $DRY_RUN -eq 1 ]]; then
  echo "Dry run complete. Re-run without --dry-run to execute against $ECO_API_URL."
else
  echo "Done. Inspect with: popdeploy logs --project $ECO_PROJECT_ID   |   console: http://localhost:3000/deployments"
fi
