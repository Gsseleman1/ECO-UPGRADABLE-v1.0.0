# @popdeploy/cli

Official zero-dependency terminal CLI for **PopDeploy**.

## Quickstart

```bash
# 1. Authenticate with a Personal Access Token (popd_...) from Console -> Settings
popdeploy login --api https://api.popdeploy.dev --token popd_your_token_here

# 2. Verify identity
popdeploy whoami

# 3. List organizations & projects
popdeploy projects

# 4. Pull environment variable keys
popdeploy env pull --project prj_123 --out .env.local

# 5. Trigger a production or preview deployment
popdeploy deploy --project prj_123 --env production
```
