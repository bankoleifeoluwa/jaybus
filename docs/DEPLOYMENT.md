# Production Deployment Guide (Linux VPS)

> Deploying to **Render** instead? See [RENDER.md](RENDER.md).

Target: a single Ubuntu 24.04 LTS (or Debian 12) VPS, 2 vCPU / 4 GB RAM / 40 GB SSD minimum, running the
Docker Compose stack: **Caddy** (automatic HTTPS) → **frontend** (nginx, static SPA) + **backend** (Go API + workers)
→ **PostgreSQL 17** + **MinIO** (S3-compatible storage). No code changes are needed on the server — all
configuration is in `.env`.

---

## 1. VPS preparation

```bash
sudo apt update && sudo apt -y upgrade
sudo adduser deploy && sudo usermod -aG sudo deploy           # non-root operator account
sudo apt -y install ufw fail2ban unattended-upgrades
sudo ufw default deny incoming && sudo ufw default allow outgoing
sudo ufw allow OpenSSH && sudo ufw allow 80/tcp && sudo ufw allow 443/tcp && sudo ufw allow 443/udp
sudo ufw enable
sudo dpkg-reconfigure -plow unattended-upgrades
```

Harden SSH (`/etc/ssh/sshd_config`: `PasswordAuthentication no`, `PermitRootLogin no`) and restart `ssh`.

DNS: create two **A records** pointing to the VPS IP:

| Record | Purpose |
|---|---|
| `projects.example.com` (`APP_DOMAIN`) | Application and API |
| `files.projects.example.com` (`FILES_DOMAIN`) | Short-lived signed document downloads |

## 2. Docker installation

```bash
curl -fsSL https://get.docker.com | sudo sh
sudo usermod -aG docker deploy    # log out / in afterwards
docker --version && docker compose version
```

## 3. Environment configuration

```bash
sudo mkdir -p /opt/projectsystem && sudo chown deploy: /opt/projectsystem
cd /opt/projectsystem
git clone <your-repository-url> .          # or copy a release archive
cp .env.example .env && chmod 600 .env
```

Edit `.env` and replace **every** value. Generate secrets with `openssl rand -base64 48`:

| Variable | Notes |
|---|---|
| `APP_DOMAIN`, `FILES_DOMAIN`, `ACME_EMAIL` | Domains from step 1; email for Let's Encrypt |
| `POSTGRES_PASSWORD` | Strong random value |
| `SESSION_SECRET` | ≥ 32 random characters. Keys session/share-token hashes — changing it signs everyone out and invalidates all client links |
| `S3_ACCESS_KEY`, `S3_SECRET_KEY` | MinIO root credentials (or credentials of an external S3 provider, see below) |
| `SMTP_*` | Transactional email provider. Leave `SMTP_HOST` empty to log emails instead |

The backend refuses to start in production with weak/placeholder secrets, insecure cookies or a non-HTTPS public URL.

**Using external S3 instead of MinIO** (AWS S3, Backblaze B2, Wasabi, DigitalOcean Spaces): remove the `minio`
service from `docker-compose.yml`, set `S3_ENDPOINT`/`S3_PUBLIC_ENDPOINT` to the provider endpoint with
`S3_USE_SSL=true`/`S3_PUBLIC_USE_SSL=true`, and remove the `FILES_DOMAIN` block from `deploy/Caddyfile`
(update the CSP `img-src`/`frame-src` to the provider host). Keep the bucket **private**.

## 4. Database initialisation & 5. Migrations

Migrations are embedded in the backend binary and run automatically at start-up (`MIGRATE_ON_START=true`).
To run or inspect them manually:

```bash
docker compose run --rm backend migrate up        # apply all
docker compose run --rm backend migrate version   # show current version
docker compose run --rm backend migrate down      # roll back ONE migration (use with care)
```

Create the first administrator (production-safe; demo seed data is refused in production):

```bash
ADMIN_PASSWORD='choose-a-strong-Passw0rd' docker compose run --rm -e ADMIN_PASSWORD backend create-admin -email you@example.com -name "Your Name"
```

## 6. Application deployment

```bash
docker compose up -d --build
docker compose ps                     # all services healthy
docker compose logs -f backend        # JSON structured logs
curl -fsS https://$APP_DOMAIN/healthz # liveness
curl -fsS https://$APP_DOMAIN/readyz  # DB + object storage readiness
```

Sign in at `https://projects.example.com`, then in **Settings → System** set the company name, brand colour and
policies.

## 7. Reverse proxy configuration

`deploy/Caddyfile` is ready to use:

* `APP_DOMAIN` serves the SPA and proxies `/api/*`, `/healthz`, `/readyz` to the backend (same origin → no CORS,
  first-party cookies). Adds HSTS, CSP, X-Frame-Options, nosniff, Referrer-Policy: no-referrer, and a 30 MB body
  limit for uploads.
* `FILES_DOMAIN` proxies MinIO for presigned URLs only (bucket private, MinIO console disabled). The `Host` header is
  preserved so signatures validate.

The backend sets `TRUST_PROXY=true` so client IPs (rate limiting, audit) come from `X-Forwarded-For` as set by Caddy.
Never expose the backend port directly when `TRUST_PROXY` is enabled.

**Using Nginx instead of Caddy:** proxy `/api/` to `backend:8080` with `proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;`
and `client_max_body_size 30m;`, add the same security headers, and obtain certificates with certbot.

## 8. SSL setup

Caddy obtains and renews Let's Encrypt certificates automatically for both domains once DNS resolves and ports
80/443 are open. Certificates persist in the `caddydata` volume. Check with `docker compose logs caddy`.
Behind Cloudflare, use "Full (strict)" mode.

## 9. Backup configuration

`deploy/backup.sh` creates a PostgreSQL custom-format dump and mirrors the object-storage bucket into
`deploy/backups/` (14-day retention by default).

```bash
chmod +x deploy/backup.sh deploy/restore.sh
crontab -e
# 15 2 * * * /opt/projectsystem/deploy/backup.sh >> /var/log/projectsystem-backup.log 2>&1
```

**Copy backups off the server** (the VPS is a single point of failure), e.g. with restic or rclone to a different
provider, and test restores regularly.

Restore:

```bash
./deploy/restore.sh deploy/backups/db-20260101T021500Z.dump --files
```

The restore script stops the backend, replaces the database (and optionally the bucket contents), then restarts it.

## 10. Updating the application

```bash
cd /opt/projectsystem
./deploy/backup.sh                     # always back up first
git pull                               # or unpack the new release
docker compose up -d --build           # migrations run automatically on start
docker compose ps && curl -fsS https://$APP_DOMAIN/readyz
```

Rollback: check out the previous release and `docker compose up -d --build`. If the new release applied a
migration that must be reverted, run `docker compose run --rm backend migrate down` **before** starting the old
version, or restore the pre-update backup.

## Operations reference

| Task | Command |
|---|---|
| Logs | `docker compose logs -f --tail=200 backend` |
| Rebuild progress caches | `docker compose run --rm backend recalc` |
| psql shell | `docker compose exec postgres psql -U projects projects` |
| Failed outbox events | `SELECT event_type, attempts, last_error FROM outbox_events WHERE status='FAILED';` |
| Failed emails | `SELECT to_address, subject, attempts, last_error FROM email_deliveries WHERE status='FAILED';` |
| Retry a failed email | `UPDATE email_deliveries SET status='PENDING', attempts=0, next_attempt_at=now() WHERE id='…';` |

Scaling note: the rate limiter is in-process. When running more than one backend replica, set
`APP_RUN_WORKERS=false` on all but one replica (or keep it on all — the outbox uses `FOR UPDATE SKIP LOCKED`) and move
rate limiting to the proxy.
