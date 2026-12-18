# Project Execution, Monitoring & Client Reporting System

Internal project delivery platform with a secure, account-free client portal.

* **Backend** — Go modular monolith (`backend/`): chi, pgx, PostgreSQL, golang-migrate, slog, S3 (MinIO), transactional
  outbox + workers, PDF reports.
* **Frontend** — React + TypeScript + Vite (`frontend/`): Tailwind, shadcn/ui-style components (Radix), TanStack Query,
  React Hook Form + Zod, Recharts, custom SVG Gantt chart.
* **Deployment** — Render (`render.yaml`, single container) or Docker Compose + Caddy on a Linux VPS.

| Document | Contents |
|---|---|
| [docs/ARCHITECTURE.md](docs/ARCHITECTURE.md) | Plan, decisions, module boundaries, progress & scheduling rules, API surface |
| [docs/RENDER.md](docs/RENDER.md) | Deploying to Render (blueprint, storage, email, checklist) |
| [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) | Self-hosting on a Linux VPS with Docker Compose + Caddy |
| [docs/SECURITY.md](docs/SECURITY.md) | Security checklist with test references |
| [DEVELOPMENT.md](DEVELOPMENT.md) | Status, decisions, how to continue development |
| `backend/api/openapi.yaml` | OpenAPI 3 spec (also served at `/api/v1/openapi.yaml`) |

## Quick start (local development)

Prerequisites: Go 1.26+, Node 22+, Docker.

```bash
docker compose -f docker-compose.dev.yml up -d          # PostgreSQL, MinIO, Mailpit
```

```bash
cd backend && cp .env.example .env && set -a && . ./.env && set +a && go run ./cmd/server seed && go run ./cmd/server serve
```

```bash
cd frontend && npm install && npm run dev               # http://localhost:5173 (proxies /api to :8080)
```

The seed prints the demo accounts (e.g. `admin@demo.local`) and uses `SEED_PASSWORD` from `.env`. Demo data is
labelled `[DEMO]`, is for local use only and refuses to load when `APP_ENV=production`. Emails are visible in
Mailpit at http://localhost:8025.

## Tests

```bash
cd backend && go test ./...                                                      # unit tests
TEST_DATABASE_URL=postgres://projects:projects_dev_only@localhost:5432/projects_test?sslmode=disable go test ./...   # + integration (DB is recreated)
cd frontend && npm test && npm run build
```

## Production

```bash
cp .env.example .env   # fill in every value
docker compose up -d --build
ADMIN_PASSWORD='…' docker compose run --rm -e ADMIN_PASSWORD backend create-admin -email you@example.com -name "Your Name"
```

See [docs/DEPLOYMENT.md](docs/DEPLOYMENT.md) for the full guide.
