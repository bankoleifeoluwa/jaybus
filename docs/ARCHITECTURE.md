# Architecture & Implementation Plan

Project Execution, Monitoring & Client Reporting System — a modular monolith.

```
                 ┌──────────────────────────── Caddy (TLS, reverse proxy) ───────────────────────────┐
 browser ──────▶ │  /            → frontend (static React build, nginx)                               │
                 │  /api/*       → backend (Go)                                                        │
                 │  files.<dom>  → MinIO (S3-compatible; presigned URLs only, bucket is private)       │
                 └────────────────────────────────────────────────────────────────────────────────────┘
 backend (single Go binary)
   ├─ HTTP API  /api/v1   (chi router, middleware: request-id, logging, recover, security headers,
   │                       CORS allow-list, rate limit, session auth, CSRF, RBAC)
   ├─ Outbox worker        (goroutine; polls outbox_events FOR UPDATE SKIP LOCKED)
   ├─ Email worker         (goroutine; email_deliveries with exponential back-off)
   └─ Scheduler            (goroutine; marks overdue milestones, detects delayed projects, cleans sessions)
 PostgreSQL 17  ── authoritative data, migrations embedded in the binary (golang-migrate)
 MinIO / any S3 ── documents, photographs, generated PDF reports
```

## 1. Key decisions

| Area | Decision | Why |
|---|---|---|
| Architecture | Modular monolith, one Go binary that serves the API and runs the workers (`APP_RUN_WORKERS` toggles workers so a second API replica can be added later). | Required by brief; simplest to operate on one VPS. |
| Router | `go-chi/chi` | Idiomatic, `net/http` compatible, tiny. |
| DB access | `pgx/v5` with hand-written SQL in repositories; `pgx.RowToStructByName` for mapping. | Full control of SQL, no ORM magic, explicit transactions. |
| Migrations | `golang-migrate`, SQL files embedded with `embed.FS`; `server migrate up` subcommand and optional `MIGRATE_ON_START`. | No extra tooling on the VPS. |
| Logging | Go `log/slog` JSON handler. | Structured, stdlib. |
| Employee auth | Opaque random session token (256-bit) in an `HttpOnly; Secure; SameSite=Lax` cookie; only an HMAC-SHA256 of it is stored (`employee_sessions`). 12 h idle expiry, 7 day absolute expiry, `/auth/refresh` slides the idle window. CSRF: double-submit token (`pms_csrf` cookie + `X-CSRF-Token` header) on all mutating requests. | Server-side sessions are revocable instantly (deactivated user, logout, password change) which JWTs are not. Spec allows "JWT or secure session". |
| Passwords | Argon2id (m=64 MiB, t=3, p=2, 16-byte salt, 32-byte key), PHC string format. | OWASP recommendation. |
| Client sharing | 256-bit `crypto/rand` token, base64url, delivered in the URL **fragment** (`/share#token`) so it never reaches server logs or Referer headers. Stored as HMAC-SHA256(pepper, token). Exchanged for a short-lived portal session cookie (`pms_portal`, `HttpOnly; Secure; SameSite=Strict`, path `/api/v1/public`). Every portal request re-checks link revocation/expiry, so revocation is immediate even for open sessions. | Meets §12. |
| Rate limiting | In-process token buckets keyed by client IP (`golang.org/x/time/rate`) — strict on `/auth/login` and `/public/access/exchange`, relaxed globally. | Single-instance deployment; no Redis needed. Documented limitation if scaled horizontally. |
| Storage | `minio-go` against any S3 API. Random keys `projects/<project>/<uuid>`. Bucket is private; downloads are 5-minute presigned GET URLs issued only after an application permission check. | §14. |
| PDF | `go-pdf/fpdf` — pure Go, embeds JPEG/PNG photos. | No headless browser on the VPS. |
| Email | SMTP (`net/smtp`), Mailpit in development. Deliveries are persisted and retried. | §13. |
| Gantt | **Custom React/SVG Gantt component** (`frontend/src/components/gantt`). Frappe Gantt has no baseline bars or collapsible groups; SVAR React Gantt puts baselines in its paid PRO edition. Our component renders phases (collapsible), tasks, subtasks, milestones, FS/SS/FF/SF arrows, progress fill, overdue/complete styling, baseline ghost bars, day/week/month zoom, and drag-to-move / drag-to-resize. All changes are sent to `PATCH /projects/{id}/schedule`; the Go scheduler validates and returns the authoritative schedule. | §8 needs baseline + collapse; the backend is the source of truth anyway. |
| Real-time portal | REST polling (`refetchInterval` from the `portal_poll_seconds` setting, default 45 s). Domain events already flow through the outbox, so an SSE fan-out can subscribe later without touching business logic. | §13. |
| Redis | Not used. | No demonstrated need. |

## 2. Backend module boundaries (`backend/internal`)

```
cmd/server          main: serve | migrate up|down|version | seed
internal/config     env config + validation
internal/database   pgx pool, WithTx helper, embedded migrations
internal/models     domain types and enums (no behaviour beyond small helpers)
internal/repository SQL per aggregate; functions accept a DBTX (pool or tx)
internal/service    business rules; one file per domain:
                      auth, users, clients, projects, members, phases, tasks, dependencies,
                      scheduling (pure scheduling engine), progress (pure progress engine + recalculation),
                      baselines, milestones, approvals, sharing, portal, documents, updates,
                      reports, expenses, dashboard, notifications, settings, audit, access (RBAC policy)
internal/handler    HTTP decoding/encoding only; calls services
internal/middleware auth, csrf, rate limit, security headers, cors, logging, recover
internal/security   argon2id, token generation and hashing
internal/storage    ObjectStore interface + S3 impl + in-memory impl (tests)
internal/mailer     Mailer interface + SMTP + log impl
internal/worker     outbox dispatcher, email sender, periodic scheduler
internal/pdf        report renderer
internal/httpx      JSON responses, error envelope, pagination, validation helpers
```

Rules: handlers never contain business logic; services own transactions (`database.WithTx`);
every state-changing service call writes its **audit record and outbox event in the same transaction**
as the domain change (transactional outbox).

## 3. Authorization model

| Capability | SUPER_ADMIN | PROJECT_MANAGER | STAFF |
|---|---|---|---|
| Users, roles, system settings, global audit log | ✔ | – | – |
| Clients: create/edit | ✔ | ✔ (create/edit) | view names only via projects |
| Create project | ✔ | ✔ when setting `pm_can_create_projects` | – |
| See project | all | managed or member | member or has assigned task |
| Manage project (phases, tasks, milestones, schedule, baseline, adjustments, updates, reports, links, publishing) | ✔ | only projects they manage | – |
| Update task status / % / comments / evidence | ✔ | managed projects | **assigned tasks only** (status, %, comment, evidence) |
| Budget & expenses | ✔ | managed projects | never |
| Client portal | per-link permissions enforced in `service/portal.go` | | |

## 4. Progress engine (§10)

* Leaf unit = task. Subtasks are one level deep. A top-level task with ≥1 non-cancelled subtask takes the weighted
  average of its subtasks; otherwise its own `completion_pct`. A task in status `COMPLETED` counts as 100.
* **Cancelled tasks are excluded from both numerator and denominator.** Cancelling therefore redistributes weight
  across remaining work instead of counting as 0 % or 100 %.
* Phase progress = Σ(task weight × task %) / Σ(task weight) over eligible top-level tasks.
  A phase with no eligible tasks counts as 0 % (or 100 % if the phase is marked COMPLETED) — empty planned scope is
  not progress. Phases with weight 0 or status CANCELLED are excluded.
* Project calculated progress = Σ(phase weight × phase %) / Σ(phase weight). Zero total weight → 0 %, never NaN.
* **Manager adjustment**: the most recent non-reversed `progress_adjustments` row is the active adjustment
  (percentage points, |value| ≤ setting `max_progress_adjustment`, default 20; reason ≥ 10 chars).
  Published progress = clamp(calculated + adjustment, 0, 100). Calculated progress is never overwritten and task
  values are never touched. Reversing an adjustment re-activates the previous one.
* `projects.calculated_progress` is a cache rebuilt by `ProgressService.Recalculate(tx, projectID)` inside every
  transaction that changes tasks, phases or weights. It can be fully rebuilt at any time (`server recalc`).
* **Planned (schedule) progress** at date *d* uses the current baseline (or the live plan if no baseline):
  each task contributes weight × elapsed fraction of its planned duration. Shown next to actual work progress,
  labelled distinctly ("Planned by schedule" vs "Work completed").

## 5. Scheduling engine (§8)

Pure Go (`service/scheduling.go`), unit tested. Dates are inclusive calendar days.

| Type | Constraint on successor S given predecessor P and lag L |
|---|---|
| FS | S.start ≥ P.end + 1 + L |
| SS | S.start ≥ P.start + L |
| FF | S.end ≥ P.end + L |
| SF | S.end ≥ P.start + L |

* New dependencies are rejected if they create a cycle (DFS reachability from successor to predecessor).
* `PATCH /projects/{id}/schedule` takes a set of changes and `cascade` flag. With cascade, successors are pushed
  forward in topological order preserving their duration; without it violations are returned as 422.
* Subtasks must stay within their parent's dates (when cascading, the parent is extended).
* Forecast completion = max over non-cancelled tasks of (actual completion date | max(due date, today when overdue)).

## 6. API surface (`/api/v1`, full spec in `backend/api/openapi.yaml`, served at `/api/v1/openapi.yaml`)

Envelope: success `{"data": ...}` (+ `"meta": {page, page_size, total}` for lists);
error `{"error": {"code": "VALIDATION_FAILED", "message": "...", "details": {...}}}`.

Auth `POST /auth/login|logout|refresh`, `GET /users/me`, `POST /users/me/password` ·
Users `GET/POST /users`, `PATCH /users/{id}` · Clients `GET/POST /clients`, `GET/PATCH /clients/{id}`, `GET /clients/{id}/projects` ·
Projects `GET/POST /projects`, `GET/PATCH /projects/{id}`, `POST /projects/{id}/archive|unarchive`, `GET /projects/{id}/overview|activity`,
`GET/PUT/DELETE /projects/{id}/members[/{userId}]` ·
Phases `GET/POST /projects/{id}/phases`, `PATCH/DELETE /phases/{id}` ·
Tasks `GET/POST /projects/{id}/tasks`, `GET/PATCH /tasks/{id}`, `GET /tasks/mine`, `POST /tasks/{id}/dependencies`, `DELETE /dependencies/{id}`,
`GET/POST /tasks/{id}/comments` · Milestones `GET/POST /projects/{id}/milestones`, `PATCH /milestones/{id}`, `GET /milestones/{id}/approvals` ·
Schedule `GET/PATCH /projects/{id}/schedule` · Progress `GET /projects/{id}/progress`, `GET/POST /projects/{id}/progress-adjustments`,
`POST /progress-adjustments/{id}/reverse` · Baselines `GET/POST /projects/{id}/baseline`, `GET /projects/{id}/baselines` ·
Sharing `GET/POST /projects/{id}/share-links`, `PATCH/DELETE /share-links/{id}`, `POST /share-links/{id}/regenerate`, `GET /share-links/{id}/access-logs` ·
Documents `GET/POST /projects/{id}/documents`, `PATCH/DELETE /documents/{id}`, `GET /documents/{id}/download` ·
Updates `GET/POST /projects/{id}/updates`, `PATCH /updates/{id}`, `POST /updates/{id}/publish` ·
Reports `GET/POST /projects/{id}/reports`, `PATCH /reports/{id}`, `GET /reports/{id}/download` ·
Expenses `GET/POST /projects/{id}/expenses`, `POST /expenses/{id}/void`, `GET /projects/{id}/budget` ·
Dashboard `GET /dashboard` · Calendar `GET /calendar` · Notifications `GET /notifications`, `POST /notifications/{id}/read`, `POST /notifications/read-all`,
`GET/PUT /notifications/preferences` · Settings `GET/PATCH /settings`, `GET /settings/public` · Audit `GET /audit-logs` ·
Portal `POST /public/access/exchange`, `POST /public/access/logout`, `GET /public/project/overview|schedule|milestones|updates|documents|photos|reports|budget`,
`GET /public/project/documents/{id}/download`, `GET /public/project/reports/{id}/download`, `POST /public/project/milestones/{id}/decision` ·
Health `GET /healthz` (liveness), `GET /readyz` (DB check).

## 7. Frontend structure (`frontend/src`)

```
app/            router, providers (QueryClient, toaster), route guards
lib/            api client (CSRF + error envelope), formatters, zod schemas shared across forms
components/ui/  shadcn/ui primitives (button, card, dialog, tabs, table, select, …)
components/     AppShell (sidebar), PortalShell, PageHeader, EmptyState, StatusBadge, ProgressBar, gantt/
features/
  auth/         login
  dashboard/    executive dashboard (Recharts)
  projects/     list, create/edit, workspace + tabs (overview, tasks, phases, gantt, milestones,
                documents, updates, budget, activity, sharing, reports)
  clients/  team/  tasks/ (my tasks)  calendar/  reports/  notifications/  settings/  audit/
  portal/       share-link exchange page and client portal (separate layout, polling)
```

## 8. Risks & mitigations

| Risk | Mitigation |
|---|---|
| Presigned URLs must be reachable by browsers while backend talks to MinIO internally. | Separate `S3_PUBLIC_ENDPOINT` used only for presigning; Caddy exposes MinIO on its own host. |
| Progress cache drifting from inputs. | Recalculated in the same transaction as every input change; `server recalc` rebuilds all. Tests compare cache with fresh computation. |
| Rate limiter is per-process. | Acceptable for single VPS; documented. |
| Cookie auth + CORS. | Same-origin deployment behind Caddy; CORS allow-list from env; CSRF double-submit. |
| Large uploads exhausting memory. | `http.MaxBytesReader`, streaming multipart to S3, size limit from env. |
