# Deploying Mauzo POS

One Linux server (2 vCPU / 4 GB RAM is enough for a few hundred tills) running
Docker Compose:

| Service | What it does |
|---|---|
| `db` | MariaDB 11, data on the `db` volume |
| `migrate` | applies migrations on every start, then exits; the API waits for it |
| `api` | the HTTP API (health-checked; one replica — see *Limits*) |
| `worker` | background jobs |
| `web` | nginx: TLS, back office, platform admin, `/api` proxy, M-Pesa SSE |
| `backup` | nightly database + images backup, each one restore-checked |
| `prometheus` | optional (`--profile monitoring`): metrics + alert rules |

Images are built from `deploy/Dockerfile`: static Go binaries on distroless
(non-root, no shell), nginx for the static apps. No secret is baked into an
image: everything comes from `deploy/.env.production` at run time.

## First install

```sh
# 1. Docker + compose plugin, a firewall allowing 22, 80, 443 only.
git clone <repo> /opt/mauzo && cd /opt/mauzo/deploy

# 2. Settings — fill in every empty value (openssl rand -base64 32 for secrets).
cp env.production.example .env.production && chmod 600 .env.production

# 3. TLS: one certificate whose names cover WEB_DOMAIN, PLATFORM_DOMAIN and
#    API_DOMAIN, as certs/fullchain.pem + certs/privkey.pem. For example:
#    certbot certonly --standalone -d app.x.co.ke -d admin.x.co.ke -d api.x.co.ke
#    then copy (or symlink) /etc/letsencrypt/live/app.x.co.ke/* into certs/.

# 4. Start, seed reference data, and create the first platform admin (it
#    asks for the password; no demo accounts exist in production).
docker compose --env-file .env.production up -d --build
docker compose --env-file .env.production run --rm migrate seed
docker compose --env-file .env.production run --rm migrate admin you@company.co.ke "Your Name"
```

The API refuses to start in production with a placeholder password, a short
`ENCRYPTION_KEY`, non-https URLs, `CORS_ALLOWED_ORIGINS=*` or debug logging —
the error lists every problem at once (`docker compose logs api`).

Point the tills at `https://API_DOMAIN` when activating them.

## Upgrading

```sh
cd /opt/mauzo && git pull && cd deploy && ./update.sh
```

`update.sh` backs up and restore-checks the database first, builds (or with
`IMAGE_PREFIX` set, pulls the images a `v*` tag published to GHCR), migrates,
restarts and waits for the API to be healthy. If it is not, it prints the
pre-update backup and the restore command.

## Backups

Every night at `BACKUP_AT` (UTC) the `backup` service writes to `BACKUP_DIR`:
`mauzo-<time>.sql.gz` (consistent `--single-transaction` dump), its `.sha256`,
a `.manifest` and `.uploads.tar.gz` (product images). It then **restores the
dump into a scratch database and checks it** (table count and row counts of
the key tables). Dumps older than `BACKUP_KEEP_DAYS` are deleted only after a
good backup. Set `BACKUP_COPY_CMD` (e.g. `rclone copy "$1" b2:mauzo`) — a
backup that only lives on the same server is not a backup.

```sh
# Back up now / check the newest backup restores:
docker compose --env-file .env.production run --rm --entrypoint /backup/backup.sh backup
docker compose --env-file .env.production run --rm --entrypoint /backup/verify-restore.sh backup

# Restore over the live database (stop the API and worker first):
docker compose --env-file .env.production stop api worker
docker compose --env-file .env.production run --rm -e RESTORE_FORCE=1 \
  --entrypoint /backup/restore.sh backup /backups/mauzo-<time>.sql.gz
docker compose --env-file .env.production start api worker
```

## Monitoring

- **Uptime**: point an external monitor (UptimeRobot, Better Stack…) at
  `https://API_DOMAIN/readyz` — it fails when the database is unreachable.
- **Logs**: every service logs JSON to stdout (`docker compose logs -f api`);
  each API line carries `request_id`, the real client IP and the duration.
  Panics are logged with their stack.
- **Metrics**: the API serves Prometheus metrics on `/metrics` inside the
  Docker network only (nginx answers 404 for it). `--profile monitoring`
  starts Prometheus with `monitoring/alerts.yml`: API down, 5xx rate, slow
  checkout, database pool waits, offline-sale backlog, refused offline sales.
  Prometheus listens on `127.0.0.1:9090` — open it over an SSH tunnel.

| Metric | Meaning |
|---|---|
| `http_requests_total{route,status}` / `http_request_duration_seconds` | traffic and latency per route |
| `mauzo_pos_terminals{state}` | tills that sent a heartbeat in the last 5 min |
| `mauzo_pos_offline_sales{state}` | sales waiting on tills / refused |
| `mauzo_sync_open_items{kind}` | conflicts and refused uploads awaiting review |
| `mauzo_db_*` | connection pool use and waits |

## Limits (read before scaling)

Run **one** API replica. PIN lockouts, supervisor approvals and rate limits
are kept in the API's memory; a second replica would not see them. Moving
them to Redis is the step before scaling out.
