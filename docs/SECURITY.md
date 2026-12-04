# Security Checklist

Status of each control, where it is implemented, and how it is verified. ✅ implemented & tested · ☑ implemented ·
⚠ operator responsibility.

## Authentication & sessions

| Control | Status | Implementation | Verified by |
|---|---|---|---|
| Passwords hashed with Argon2id (m=64 MiB, t=3, p=2) | ✅ | `internal/security` | `TestAuthentication` |
| Password policy (10+ chars, upper/lower/digit) | ✅ | `security.ValidatePasswordStrength`, mirrored in Zod | schema tests |
| Timing-equalised login for unknown emails | ☑ | `security.VerifyDummy` | — |
| Opaque 256-bit session tokens; only HMAC-SHA256 stored | ✅ | `AuthService`, `employee_sessions` | `TestAuthentication` (raw token absent from DB) |
| Cookies `HttpOnly`, `Secure` (prod), `SameSite=Lax` (employee) / `Strict` (portal) | ☑ | `handler.setSessionCookies`, `PortalExchange` | — |
| Idle (12 h) and absolute (7 d) expiry; sliding refresh | ☑ | `AuthService.Authenticate` | — |
| Logout, password change and deactivation revoke sessions | ✅ | `RevokeUserSessions` | `TestAuthentication` |
| Login rate limit per IP | ✅ | `middleware.RateLimiter` (configurable) | `TestAuthentication` hit it before it was made configurable |
| CSRF double-submit token on all mutating employee requests | ✅ | `middleware.CSRF` | `TestAuthentication` |
| Portal mutations require custom header (CORS-preflighted) + SameSite=Strict | ✅ | `middleware.RequirePortal` | `TestClientSharingFlow` |

## Authorization

| Control | Status | Implementation | Verified by |
|---|---|---|---|
| Role-based access (SUPER_ADMIN / PROJECT_MANAGER / STAFF) | ✅ | `service/access.go` | `TestRolePermissions` |
| Project-level checks on every service call | ✅ | `requireView` / `requireManage` | `TestRolePermissions` |
| Invisible projects return 404 (no existence leak) | ✅ | `requireView` | `TestRolePermissions` |
| Staff limited to status/progress of own tasks; cannot cancel, reschedule or change weights | ✅ | `TaskService.Update` | `TestRolePermissions` |
| Staff uploads limited to own tasks, forced internal | ✅ | `DocumentService.Upload` | `TestDocumentPermissionsAndAudit` |
| Financial data (budget, expenses, invoices) restricted to admin + project manager | ✅ | `ProjectService`, `ExpenseService`, `isFinancialDoc` | `TestRolePermissions`, `TestDocumentPermissionsAndAudit` |
| Archived projects are read-only | ✅ | `requireManage` | `TestReportsDashboardAndArchive` |
| Last active admin cannot be removed; admins cannot demote themselves | ☑ | `UserService.Update` | — |

## Client sharing

| Control | Status | Implementation | Verified by |
|---|---|---|---|
| 256-bit `crypto/rand` tokens, never derived from IDs | ✅ | `security.NewToken` | `TestClientSharingFlow` |
| Only HMAC-SHA256(pepper, token) stored; raw token returned once | ✅ | `SharingService` | `TestClientSharingFlow` |
| Token carried in URL fragment and stripped from history immediately | ✅ | `SharePage.tsx` | frontend test |
| Exchange endpoint rate-limited per IP; per-link password lockout (10 / 15 min) | ☑ | router, `PortalService.Exchange` | — |
| Expiry and revocation checked on **every** portal request (revocation is immediate) | ✅ | `PortalService.Authenticate` | `TestClientSharingFlow`, `TestShareLinkExpiryPasswordAndRegeneration` |
| Regeneration invalidates old token and sessions | ✅ | `SharingService.Regenerate` | `TestShareLinkExpiryPasswordAndRegeneration` |
| Per-link section permissions enforced server-side (budget off by default) | ✅ | `PortalService.*` | `TestClientSharingFlow` |
| Public responses built from whitelisted DTOs (no employees, comments, audit, storage keys) | ✅ | `service/portal.go` | `TestClientSharingFlow` (leak scan) |
| Cross-project isolation | ✅ | project ID taken from the session, never from input | `TestClientSharingFlow` |
| Access logging (exchange, denials, password failures, downloads, decisions) | ✅ | `client_access_logs` | `TestClientSharingFlow` |

## Data & files

| Control | Status | Implementation | Verified by |
|---|---|---|---|
| Parameterised SQL only (pgx) — no string-built values | ☑ | `internal/repository` (dynamic WHERE uses placeholders) | code review |
| Input validation on every write (server) + Zod (client) | ✅ | `httpx.Validator`, services | integration + schema tests |
| JSON body limit 1 MiB; upload limit `MAX_UPLOAD_MB` | ☑ | `httpx.DecodeJSON`, upload handler, Caddy | — |
| Upload extension allow-list **and** magic-byte sniffing | ✅ | `detectType` | `TestClientSharingFlow` (disguised file rejected) |
| Random storage keys; original filename sanitised | ✅ | `DocumentService.Upload` | `TestDocumentPermissionsAndAudit` |
| Private bucket; 5-minute presigned URLs after permission check | ✅ | `storage.PresignGet` | integration tests |
| Malformed images cannot crash PDF generation | ✅ | `pdf.normaliseImage` | `TestReportsDashboardAndArchive` |
| Soft deletion; no hard deletes of project history through the UI | ☑ | documents, expenses (void), projects (archive) | `TestDocumentPermissionsAndAudit` |
| Audit log append-only (DB trigger blocks UPDATE/DELETE) | ✅ | migration `activity_logs_immutable` | `TestDocumentPermissionsAndAudit` |
| Password hashes and tokens never serialised (`json:"-"`) | ✅ | `models` | `TestAuthentication`, leak scan |

## Transport & headers

| Control | Status | Implementation |
|---|---|---|
| HTTPS with automatic certificates, HSTS | ☑ | Caddy |
| CSP, X-Frame-Options DENY, nosniff, Referrer-Policy no-referrer, Permissions-Policy | ☑ | Caddy (app) + `middleware.SecurityHeaders` (API) |
| CORS allow-list with credentials (same-origin by default) | ☑ | `middleware.CORS` |
| `Cache-Control: no-store` on API responses | ☑ | `middleware.SecurityHeaders` |
| Trusted proxy handling for client IPs | ☑ | `TRUST_PROXY` |

## Secrets & operations

| Control | Status |
|---|---|
| All secrets via environment variables; none in code | ✅ (config refuses weak/placeholder secrets in production) |
| Demo seed refuses to run in production; demo password random unless `SEED_PASSWORD` set | ✅ |
| Containers run as non-root (distroless backend) | ☑ |
| ⚠ Rotate `SESSION_SECRET` only deliberately (invalidates sessions and client links) | operator |
| ⚠ Off-site encrypted backups and restore drills | operator |
| ⚠ Keep host and images patched (`unattended-upgrades`, periodic `docker compose pull && up -d --build`) | operator |
| ⚠ Restrict SSH (keys only), firewall 22/80/443 only | operator |

## Known limitations

* Rate limiting is per process (sufficient for one VPS; move to the proxy when scaling out).
* No MFA for employees yet — recommended next step (TOTP).
* Antivirus scanning of uploads is not included; add ClamAV in front of `DocumentService.Upload` if required by policy.
