# hello-eco-worker

A minimal, dependency-free Cloudflare Worker starter for **PopDeploy** (Developer Preview v0.9.0).
Deploy it to a local ECO control plane in **under 2 minutes**.

## What's inside

| File | Purpose |
|---|---|
| `eco.json` | Declarative project manifest (`target: workers`, `region: global-edge`, required env `API_GREETING`, bucket `assets`, database `primary`) |
| `src/index.ts` | Worker handler with `/`, `/health`, `/api/info` JSON routes |
| `wrangler.toml` | Optional local `wrangler dev` configuration |
| `deploy.sh` | End-to-end `popdeploy` helper (`login`, `env set`, `storage bucket create`, `db create`, `deploy --wait`) with `--dry-run` |
| `package.json`, `tsconfig.json` | Standalone package (not part of the root pnpm workspace, so it never affects the monorepo build) |

## Deploy in under 2 minutes

```bash
# 0. From the repo root: build the CLI and start the control plane (in-memory demo mode)
make build-cli
(cd services/control-plane && go run ./cmd/server) &        # listens on :8080

# 1. Inspect what the helper will do
cd examples/hello-eco-worker
./deploy.sh --dry-run

# 2. Run it for real against the local control plane
ECO_API_URL=http://localhost:8080 ECO_PROJECT_ID=prj_edge_01 ./deploy.sh
```

`deploy.sh` authenticates as the demo owner `gidion@acmecloud.dev` by default (override with `ECO_EMAIL`),
sets `API_GREETING`, provisions the `assets` R2 bucket and the `primary` Postgres 17 database
(both steps are skipped cleanly if they already exist), triggers a Workers deployment and waits for the job,
then prints the latest project logs.

## Step by step with popdeploy

```bash
export PATH="$PWD/services/control-plane/bin:$PATH"   # from the repo root
popdeploy login --email gidion@acmecloud.dev --api http://localhost:8080
popdeploy env set --project prj_edge_01 --key API_GREETING --value "Habari from Dar es Salaam"
popdeploy storage bucket create --project prj_edge_01 --name assets
popdeploy db create --project prj_edge_01 --name primary --wait
popdeploy deploy --project prj_edge_01 --target workers --wait
popdeploy logs --project prj_edge_01 --limit 10
```

Or track the same steps visually with the **Getting Started** checklist on the console Overview page (`http://localhost:3000`).

## Worker routes

| Route | Response |
|---|---|
| `GET /` | `message` (from `API_GREETING`, or a default), `greeting_source`, `routes`, `timestamp`, `region`, `project_id` |
| `GET /health` | `status: "ok"` plus app, version, timestamp and region metadata |
| `GET /api/info` | App metadata and binding summary (`API_GREETING` configured?, `assets` bound?, declared databases) |
| anything else | `404` JSON error envelope |

Optional bindings read by the Worker: `API_GREETING`, `ASSETS` (R2), `ECO_REGION`, `ECO_PROJECT_ID`.

## Type-check the Worker

```bash
cd examples/hello-eco-worker
../../node_modules/typescript/bin/tsc -p tsconfig.json
```

## Preview boundaries

In the Developer Preview, deployments run through the **stub** Cloudflare deployment adapter by default
(`CLOUDFLARE_DEPLOY_MODE=stub`): the control plane records the deployment, runs the async job and returns a
preview URL, but does not upload this Worker's source to Cloudflare. Set `CLOUDFLARE_DEPLOY_MODE=live` with
Cloudflare credentials for the live path (see the root `README.md`).
