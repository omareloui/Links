# AWS deployment

Links runs on the shared **pantheon** host (one `t4g.small` ECS host in `eu-central-1`, see the `pantheon` repo), next to Tyche and Takt:

- **Task** `links-task` (`networkMode: host`): `links-container` on `127.0.0.1:3000`. Caddy (pantheon's `edge-task`) serves `https://links.omareloui.com` and `https://l.omareloui.com` (the short one) and proxies both to it.
- **Data**: `/srv/pantheon/links/data` on the pantheon data volume → `/app/data` (`links.db`). Pantheon's daily snapshot policy covers it.
- **Env**: `APP_ENV=production`, `ADDR`, `DB_PATH`, `TOKEN_EXPIRES_IN=30d`, `GOMEMLIMIT=40MiB`. **Secrets** (SSM SecureString, read by `ecsTaskExecutionRole` through its `links-ssm-secrets` policy): `/links/HASHED_KEY`, `/links/JWT_SECRET`.
- **Deploys**: pushing to `main` runs `.github/workflows/deploy.yml` (tests → arm64 runner → ECR `links` → new `links-task` revision) and waits until `/health` serves the new commit. The service runs a single task (`minimumHealthyPercent=0`): a few seconds of downtime.
- **Image**: `Dockerfile`, a static `CGO_ENABLED=0` binary in distroless, as uid 1001 (the owner of the data dir). `GIT_SHA` build arg → `/health`'s `commit`.

## Setup

Run pantheon's `host/up.sh` first (it creates the cluster and the data dirs), then:

```bash
# first image, by hand (CI pushes the next ones)
aws ecr get-login-password | docker login --username AWS --password-stdin <account>.dkr.ecr.eu-central-1.amazonaws.com
docker buildx build --platform linux/arm64 --build-arg GIT_SHA=$(git rev-parse HEAD) \
  -t <account>.dkr.ecr.eu-central-1.amazonaws.com/links:$(git rev-parse HEAD) --push .

set -a; . ./.env; set +a     # HASHED_KEY and JWT_SECRET, stored in SSM on the first run
aws/infra/up.sh <account>.dkr.ecr.eu-central-1.amazonaws.com/links:<sha>   # DESIRED=0 to create it stopped
```

(The ECR repository is created by `up.sh`: on a fresh account run it once without an image first; it stops after creating the repository, the log group, the secrets and the policy.)

GitHub `Production` environment: secrets `AWS_ACCESS_KEY_ID`, `AWS_SECRET_ACCESS_KEY`; vars `AWS_REGION=eu-central-1`, `ECR_REPOSITORY=links`, `ECS_TASK_DEFINITION=links-task`, `CONTAINER_NAME=links-container`, `ECS_SERVICE=links-service`, `ECS_CLUSTER=pantheon`.

## Change the admin key

```bash
make hashkey   # new key → hash
aws ssm put-parameter --overwrite --type SecureString --name /links/HASHED_KEY --value '<hash>'
aws ecs update-service --cluster pantheon --service links-service --force-new-deployment
```

Changing `HASHED_KEY` (or `/links/JWT_SECRET`) signs every session out.

## Restore

Restoring the whole data volume from a snapshot is in pantheon's README. For links alone, copy `links.db` out of a volume restored from a snapshot and put it back at `/srv/pantheon/links/data/links.db` (`chown 1001:1001`, service at 0 meanwhile, remove stale `-wal`/`-shm` files).
