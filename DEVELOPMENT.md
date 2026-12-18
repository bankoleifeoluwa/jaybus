# DEVELOPMENT.md

Living record of what is built, how it was verified, key decisions, and what remains.
Last updated: 2026-12-04.

## Repository layout

```
backend/                 Go modular monolith
  cmd/server/            entry point: serve | migrate | seed | create-admin | recalc
  api/openapi.yaml       OpenAPI 3 spec (embedded, served at /api/v1/openapi.yaml)
  internal/
    app/                 router wiring + integration tests (real PostgreSQL)
    config/ database/    env config; pgx pool, transactions, embedded migrations
    models/ repository/  domain types; all SQL
    service/             business logic (+ pure progress & scheduling engines with unit tests)
    handler/ middleware/ HTTP layer; auth, CSRF, rate limit, headers, CORS
    security/ storage/   Argon2id, tokens/HMAC; S3 (MinIO) + in-memory store
    mailer/ worker/ pdf/ SMTP; outbox/email/maintenance workers; PDF reports
    seed/                demo data (refuses to run in production)
frontend/                React + TS + Vite SPA (internal app and client portal)
  src/components/gantt/  custom SVG Gantt chart
  src/features/          auth, dashboard, projects (+ workspace tabs), tasks, calendar, clients,
                         team, reports, notifications, settings, audit, portal
deploy/                  Caddyfile, backup.sh, restore.sh
docs/                    ARCHITECTURE.md, DEPLOYMENT.md, SECURITY.md, sample-progress-report.pdf
docker-compose.yml       production stack · docker-compose.dev.yml: local Postgres/MinIO/Mailpit
```

## Status by phase

| Phase | Status | Notes |
|---|---|---|
| 1 Foundation — repo, migrations, auth, RBAC, users, clients, projects | ✅ Complete | Session auth (HttpOnly cookie + CSRF), Argon2id, roles enforced in services |
| 2 Execution — phases, tasks, subtasks, dependencies, milestones, scheduling, Gantt, baseline, progress engine | ✅ Complete | Go scheduling engine (FS/SS/FF/SF, lag, cascade, cycle detection); custom Gantt with drag/resize |
| 3 Client portal — links, exchange, expiry, revocation, permissions, portal UI | ✅ Complete | Whitelisted public DTOs; revocation immediate for open sessions |
| 4 Reporting & notifications — outbox, workers, polling, email, PDF, activity, approvals | ✅ Complete | Transactional outbox; email retries with back-off; milestone approval workflow |
| 5 Monitoring & deployment — dashboard, budget, analytics, Docker, docs, backups, tests | ✅ Complete | Images build; Compose & Caddy validated; deployment and security docs |

## Verification performed (2026-12-04)

| Check | Result |
|---|---|
| `go vet ./...` | clean |
| Backend unit tests (progress & scheduling engines, 12 tests) | pass |
| Backend integration tests on PostgreSQL 17 (8 suites, full HTTP stack) | pass |
| Migrations up → down → up | pass |
| Frontend `tsc` typecheck and `vite build` | pass |
| Frontend tests (Vitest + Testing Library, 17 tests: form schemas, login workflow, Gantt, share exchange) | pass |
| `docker build` backend (27 MB, distroless, non-root) and frontend | pass |
| `docker compose config`, `caddy validate` | pass |
| Manual end-to-end in a browser against real PostgreSQL + MinIO + Mailpit | pass (see below) |

Manual end-to-end run: signed in as admin → dashboard with live KPIs → project workspace (progress breakdown,
adjustment history, baseline, budget) → Gantt (baseline bars, dependencies, overdue styling) → reschedule rejected
without cascade (`SCHEDULE_CONFLICT`) and accepted with cascade (3 successors shifted) → client link created →
opened as a client without an account (token stripped from URL) → portal overview/timeline reflected the slip →
link revoked → open portal session cut off and link refused → client email delivered through SMTP after a published
update → PDF report generated into MinIO, downloaded via presigned URL; unsigned access returned 403.

Bugs found and fixed during verification: login cache clear detached the auth observer (fixed + test strengthened);
fpdf panic on malformed PNG (images now normalised via Go decoders); chart entry animations stalled in background tabs
(animations disabled); login rate limit made configurable.

### Acceptance criteria traceability (spec §26)

| # | Criterion | Automated coverage |
|---|---|---|
| 1–4 | Admin logs in, creates client, project, assigns PM | `world()` helper used by every integration test; `TestAuthentication` |
| 5–7 | PM creates phases, tasks with assignees, weights, deadlines | `TestProgressEngineAndAdjustments`, `TestRolePermissions` |
| 8 | Weighted progress calculated (spec example = 60 %) | `TestComputeProgress_SpecExample`, `TestProgressEngineAndAdjustments` |
| 9 | Justified adjustment (+5 → 65 %, calculated untouched, bounds, history, reversal) | `TestProgressEngineAndAdjustments` |
| 10 | Planned vs actual | `TestPlannedProgress`; progress view `planned_progress`, dashboard |
| 11 | Gantt shows tasks, milestones, dependencies | `TestDependenciesSchedulingAndBaseline` (schedule payload); frontend Gantt test |
| 12–13 | Employee updates task → automatic recalculation | `TestProgressEngineAndAdjustments` (staff completes task → 80 %) |
| 14–15 | Uploads; choose client visibility | `TestClientSharingFlow`, `TestDocumentPermissionsAndAudit` |
| 16–19 | Secure link; client opens without account; dashboard, Gantt, milestones | `TestClientSharingFlow`; frontend share-exchange test |
| 20 | Client-visible changes appear automatically | `TestClientSharingFlow` (publish doc / staff progress → visible on next poll) |
| 21 | Client downloads authorised documents only | `TestClientSharingFlow` (private + cross-project → 404) |
| 22–23 | Revoke; revoked link no longer grants access | `TestClientSharingFlow`, `TestShareLinkExpiryPasswordAndRegeneration` |
| 24 | Auditable history (append-only) | `TestDocumentPermissionsAndAudit` |
| 25 | Executive dashboard across all projects (+ filters) | `TestReportsDashboardAndArchive` |

## Key decisions (details in docs/ARCHITECTURE.md)

* **Server-side sessions** instead of JWT — instant revocation (logout, deactivation, password change).
* **Custom SVG Gantt** — Frappe Gantt lacks baselines and collapsible groups; SVAR's baselines are a paid tier.
  The backend scheduler is authoritative; the chart only proposes changes.
* **Cancelled tasks are excluded** from numerator and denominator; empty phases count as 0 %; zero-weight or
  cancelled phases are excluded. Published progress = clamp(calculated + latest non-reversed adjustment).
* **Hidden (internal-only) tasks still count toward published progress** — clients see true overall progress even
  when some tasks are not listed on their timeline.
* **Completion ≠ approval** — milestones requiring approval move to `AWAITING_APPROVAL`; clients decide in the portal.
* **Publishing a client-facing update publishes its selected photos** (explicit PM choice).
* **Expenses are recorded in the project currency**; dashboard money totals are grouped per currency (no FX).
* **Reports are generated synchronously** (pure Go, ~10 ms + photo fetch); move to a worker if reports grow large.
* **ACTIVE projects whose forecast finish passes the plan are auto-flagged DELAYED** by the maintenance worker
  (system audit entry + notifications).
* **Tasks and phases have separate tabs, and every phase must have at least one task.** A phase is created
  together with its first task in one transaction (`first_task` is required; if the task is invalid nothing is
  created). The last task of a phase cannot be moved to another phase, and moving a task moves its subtasks too.
  Tasks cannot be deleted (cancel them), so a phase never becomes empty through normal use. Phases that were created
  empty before this rule existed are left alone but flagged in the Phases tab. The tab list was briefly merged into
  one "Tasks & phases" screen and then restored to the original two tabs by request.
* **Every client must have at least one contact person**, and can have several (`client_contacts`, migration
  000002). The first is the primary contact used in lists and PDF reports. Enforced in the service layer (create
  needs a non-empty `contacts` list; an update may not leave a client with none) and in the form, which starts with
  one contact that cannot be removed. Existing single contacts were migrated as primary contacts; an older client
  that has none must be given one the next time it is edited. On update, sending `contacts` replaces the whole list;
  omitting it leaves contacts unchanged.
* **Render deployment = one web service** serving the API and the built web app from the same origin (root
  `Dockerfile`, `WEB_DIR`), plus Render Postgres, plus an external S3-compatible bucket. A separate static site would
  proxy `/api` and hide the real client IP behind another hop. The binary honours `PORT`, defaults `PUBLIC_BASE_URL`
  to `RENDER_EXTERNAL_URL`, creates the first admin from `BOOTSTRAP_ADMIN_*` only while no users exist, and trusts a
  configurable number of proxy hops (`TRUST_PROXY_HOPS`, the Nth `X-Forwarded-For` entry from the right).
  Render's client-IP header layout is not documented, so the hop count must be confirmed after the first deploy
  (docs/RENDER.md, step 5). Not yet exercised against real Render or Cloudflare R2.
* **Email is optional**, off until `SMTP_HOST` is set (`Config.EmailEnabled`). When off, the dispatcher queues no
  emails (so none pile up or are falsely marked as sent), in-app notifications and the portal are unaffected, and
  `GET /settings/public` returns `email_enabled` so the UI can say emails will not be sent. Dev uses Mailpit
  (`SMTP_HOST=localhost`).
* **Branding: Jaybus.** The default company name is "Jaybus" (migration 000003 renames the original placeholder on
  existing databases and never overwrites a name set in Settings). The logo is a built-in asset, not an upload:
  `frontend/src/assets/jaybus-logo.jpg` (sidebar, sign-in page, client portal via `BrandLogo`),
  `frontend/public/favicon.png`, and `backend/internal/pdf/assets/logo.jpg` (embedded in PDF report headers).
  To change the logo, replace those three files. The source image is small (137x141); a larger or transparent
  version would look sharper.
* **Redis not used.** Rate limiting is in-process (documented limitation for multi-instance).

## Outstanding work / recommended next steps

Not required by the brief or deliberately deferred:

1. **Server-Sent Events** for the portal (architecture ready: subscribe to processed outbox events per project).
2. **MFA (TOTP)** for employee accounts.
3. **Upload antivirus scanning** (ClamAV) if required by company policy.
4. **Gantt keyboard-accessible rescheduling** (drag works with a pointer; editing dates via the task form is the
   accessible path today) and dependency creation by dragging between bars (currently via the task detail dialog).
5. **Frontend bundle splitting** — the main chunk is ~660 kB (≈206 kB gzip); split vendor chunks if portal load time
   matters on slow networks.
6. **End-to-end browser test automation** (Playwright) for the acceptance workflow — today it is covered by Go HTTP
   integration tests plus the manual browser run above.
7. **Multi-currency budgets** with exchange rates, if projects need mixed-currency expenses.
8. Data retention policy for `client_access_logs` and read notifications.

## How to continue development

```bash
docker compose -f docker-compose.dev.yml up -d
cd backend && cp .env.example .env && set -a && . ./.env && set +a
go run ./cmd/server seed        # demo data, prints accounts
go run ./cmd/server serve       # :8080
cd ../frontend && npm install && npm run dev   # :5173, proxies /api
```

Adding a feature (backend): migration in `internal/database/migrations/00000N_*.up.sql` + `.down.sql` → model →
repository SQL → service method (own the transaction; call `requireView`/`requireManage`; write `writeAudit` and
`enqueue` in the same tx; call `progress.Recalculate` if progress inputs change) → handler → route in
`internal/app/router.go` → OpenAPI entry → integration test in `internal/app/integration_test.go`.

Anything exposed to clients must go through a **public DTO in `service/portal.go`** — never serialise internal models
to the portal.

Running tests:

```bash
cd backend && go test ./...                                   # unit (integration tests skip without DB)
TEST_DATABASE_URL=postgres://projects:projects_dev_only@localhost:5432/projects_test?sslmode=disable go test ./... -count=1
TEST_LOG=1 ...                                                # print server error logs during integration tests
cd frontend && npm test && npm run build
```
