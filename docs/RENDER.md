# Deploying to Render

One Render **web service** (the Go API plus the web app on one address) and one Render **PostgreSQL** database,
described by [`render.yaml`](../render.yaml). Files are stored in an S3-compatible bucket, because Render has no
object storage. Everything is configured through environment variables — nothing is edited on a server.

```
 browser ──HTTPS──▶ Render (TLS, proxy) ──▶ project-system web service ──▶ projects-db (Render Postgres)
                                                   │
                                                   └──▶ your S3 bucket (Cloudflare R2 / B2 / S3)   └──▶ your SMTP provider
```

> **Verification status.** The container image was built and run locally exactly as Render runs it (empty database,
> `PORT`, `RENDER_EXTERNAL_URL`, production mode, bootstrap admin, health check, sign-in in a browser) and all tests
> pass. It has **not** been run on Render itself or against Cloudflare R2 — the first deployment is where those are
> confirmed. The checklist in step 5 does that. **Email is optional** and is not needed for the first deployment.

## What you need

| Item | Notes |
|---|---|
| GitHub account | Render deploys from a Git repository. A **private** repository is fine. |
| Render account | With a payment method (see "Plans and cost"). |
| S3-compatible bucket | Recommended: **Cloudflare R2** (generous free tier, no download fees). Backblaze B2 and AWS S3 also work. |
| SMTP account | **Optional — skip it for now.** Only needed to send emails (see "Turning on email later"). |
| Custom domain (optional) | e.g. `projects.yourcompany.com`. Without one you get `https://<name>.onrender.com`. |

## Plans and cost

`render.yaml` uses **paid** plans on purpose:

* **Web service `0.5c-512mb`.** A free web service sleeps after 15 minutes without traffic, which stops the
  background workers (overdue-milestone checks, delayed-project flags, email delivery), makes the first visit slow,
  and cannot use outbound SMTP ports 587/465.
* **Database `0.1c-256mb`.** A free Render database is deleted 30 days after creation (after a 14-day grace period).

To trial it for free, change both `plan:` lines to `free` — expect sleeping and a database that disappears after
30 days. Check Render's pricing page for current prices.

## Step 1 — Put the code on GitHub

Create an **empty private** repository on GitHub (no README), then from the project folder:

```bash
git remote add origin https://github.com/YOUR-ACCOUNT/YOUR-REPO.git
```

```bash
git push -u origin main
```

Nothing secret is in the repository: `.env` files are git-ignored and `render.yaml` only names the variables.

## Step 2 — Create the storage bucket (Cloudflare R2 example)

1. Cloudflare dashboard → **R2 Object Storage** → **Create bucket** (e.g. `project-files`). Keep it **private**
   (do not enable public access or a public domain).
2. **R2 → Manage API tokens → Create API token** → permission **Object Read & Write**, restricted to that bucket.
   Copy the **Access Key ID** and **Secret Access Key** (shown once).
3. Note your **Account ID**; the endpoint is `<ACCOUNT_ID>.r2.cloudflarestorage.com` (without `https://`).

You will enter these as `S3_ENDPOINT`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_BUCKET`, and `S3_REGION=auto`.
For AWS S3 or Backblaze B2 use their endpoint host and real region instead. The app never makes the bucket public:
every download is a short-lived signed link issued after a permission check.

## Step 3 — Create the Blueprint on Render

1. Render dashboard → **New + → Blueprint** → connect GitHub → choose the repository.
2. Render reads `render.yaml`, shows the web service and database, and **prompts for the values below**.
3. Click **Apply**. The first build takes several minutes (it builds the web app and the Go server).

| Prompt | Value |
|---|---|
| `BOOTSTRAP_ADMIN_EMAIL` | Your email — becomes the first administrator |
| `BOOTSTRAP_ADMIN_PASSWORD` | A strong temporary password (10+ chars, upper, lower, digit) |
| `S3_ENDPOINT`, `S3_ACCESS_KEY`, `S3_SECRET_KEY`, `S3_BUCKET`, `S3_REGION` | From step 2 |

Email settings are **not** requested — see "Turning on email later".

`SESSION_SECRET` is generated for you. `DATABASE_URL` is wired to the database automatically. If a prompt is left
empty you can add it later under the service's **Environment** tab (a redeploy follows).

If the deploy fails, the **Logs** tab shows a clear message — for example a missing storage key or a weak bootstrap
password — because the server refuses to start with unsafe or incomplete production settings.

## Step 4 — First sign-in and hardening

1. Open the service URL (e.g. `https://project-system.onrender.com`) and sign in with the bootstrap email/password.
2. **Settings → Account → Change password** (or keep the strong one), then in Render delete the
   `BOOTSTRAP_ADMIN_PASSWORD` variable. The bootstrap only creates an admin while the database has no users, so
   leaving it is harmless but it is best not to keep a password in the environment.
3. **Settings → System:** the company name is already **Jaybus** and the Jaybus logo is built in (sidebar, sign-in page,
   client portal, browser tab and PDF reports). Adjust the tagline and brand colour here if you like.
4. **Team:** create project managers and staff.

The production database starts **empty** — demo data is never loaded in production.

## Step 5 — Verify the deployment

Work through this once; it confirms the pieces that could not be tested before deploying.

- [ ] `https://<your-url>/healthz` returns `{"data":{"status":"ok"}}` and `/readyz` returns `ready`
      (`ready` means the database **and** the storage bucket are reachable).
- [ ] You can sign in, and creating a client (with a contact person) and a project works.
- [ ] **Storage:** upload a document and a photo in a project's **Documents** tab, then download/preview it. If this
      fails, re-check the `S3_*` values and that the keys can read and write the bucket.
- [ ] **Email (only if you turned it on):** create a client link with a notification email address, publish a
      project update, and confirm the email arrives. Failures are retried automatically; see Logs.
- [ ] **Client portal:** create a client link (Client sharing tab), open it in a private window, then revoke it and
      confirm it stops working.
- [ ] **Client IP address** (rate limiting and audit accuracy): open **Audit log**, find your `auth.login` entry,
      click **Changes**, and read `ip` in the metadata. It should be **your own public IP**. If it shows a
      Render-internal or CDN address (the same value for everyone), set `TRUST_PROXY_HOPS` to `2` and redeploy, and
      check again. A too-low value is safe (users share one limit bucket); never set it higher than the real number of
      proxies, or a visitor could spoof their address.

## Turning on email later

Email is **off until you set `SMTP_HOST`**. While it is off:

* no emails are queued or sent — nothing piles up to be sent later;
* **in-app notifications** (the bell and the Notifications page) work as normal;
* the **client portal** still updates automatically every 30–60 seconds, and clients can still approve milestones;
* the app shows a notice wherever email would matter (Settings → Notifications, and the client link form), and
  greys out the per-person email options.

To enable it, create an account with an SMTP provider (Brevo, Postmark, Mailgun, Amazon SES, …), verify a sender
address, then in Render open the service → **Environment** and add:

| Variable | Example |
|---|---|
| `SMTP_HOST` | `smtp.yourprovider.com` |
| `SMTP_PORT` | `587` |
| `SMTP_USERNAME` / `SMTP_PASSWORD` | from the provider |
| `SMTP_FROM` | `Project Delivery <projects@yourcompany.com>` |

Save; Render redeploys. Only events that happen **after** that are emailed (earlier ones are not sent
retroactively). Outbound SMTP requires a paid Render instance.

## Custom domain

1. Render → the service → **Settings → Custom Domains** → add `projects.yourcompany.com` and create the DNS record
   Render shows. TLS is issued automatically.
2. Add an environment variable `PUBLIC_BASE_URL=https://projects.yourcompany.com`. Client links and emails use it.
   (Existing client links created before this keep the old address in the text you already sent; create or regenerate
   links afterwards.)

## Updating the application

Push to `main`; Render rebuilds and deploys automatically (`autoDeploy: true`). Database migrations run on start-up.
To roll back, use **Deploys → Rollback** on Render. If a release added a database migration, the older code is
compatible with additive changes, but check the release before rolling back across a migration.

## Backups

* **Database:** paid Render Postgres plans include automatic backups / point-in-time recovery — confirm the
  retention for your plan on the database's **Recovery** tab. For your own copies, run `pg_dump` against the
  database's **External Database URL** on a schedule and store the dump somewhere other than Render.
* **Files:** enable versioning or a replication/backup rule on the bucket with your storage provider.
* Test a restore at least once.

## Scaling and limits

* One instance is plenty for a company team. If you run more than one, background jobs stay correct (they use row
  locks), but the login/API rate limits are **per instance** (they apply per instance, not across all).
* Uploads are limited by `MAX_UPLOAD_MB` (25 by default).
* The server is stateless; everything lives in Postgres and the bucket, so redeploys lose nothing.

## Troubleshooting

| Symptom | Cause / fix |
|---|---|
| Deploy fails at start with `invalid configuration: …` | Read the message: missing/short `SESSION_SECRET`, non-HTTPS `PUBLIC_BASE_URL`, or missing `S3_ACCESS_KEY`/`S3_SECRET_KEY`. |
| Deploy fails with `bootstrap administrator: …` | `BOOTSTRAP_ADMIN_PASSWORD` is too weak (needs 10+ chars with upper, lower and a number). |
| Health check never passes | Check Logs for database errors. Make sure the web service and database are in the same region. |
| `/readyz` says storage unavailable | Wrong `S3_ENDPOINT`/keys/bucket, or the keys lack access to that bucket. |
| Uploads fail but everything else works | Storage keys lack write permission, or the file is over `MAX_UPLOAD_MB`. |
| Emails not arriving | Email is off unless `SMTP_HOST` is set (the app says so in Settings → Notifications). If it is set: free plan (SMTP blocked) — use a paid instance; wrong credentials; unverified sender address. Check Logs and the `email_deliveries` table. |
| Everyone gets "Too many requests" on login | Client IP is read from the wrong proxy hop — see the client IP check in step 5. |
| Images don't show in the app but downloads work | The signed-URL host isn't allowed by the page's content-security policy. It is derived from `S3_ENDPOINT`; make sure that value is the host actually used in signed links. |
| Signed in, but each page reload logs you out | `COOKIE_SECURE` must stay on (default in production) and the site must be opened over `https://`. |

## Environment variable reference (Render)

| Variable | Set by | Purpose |
|---|---|---|
| `PORT` | Render | Port the server binds to (default 10000) |
| `RENDER_EXTERNAL_URL` | Render | Public URL; default for `PUBLIC_BASE_URL` |
| `DATABASE_URL` | Blueprint | Render Postgres connection string |
| `SESSION_SECRET` | Blueprint (generated) | Keys session and client-link hashing |
| `APP_ENV`, `MIGRATE_ON_START`, `TRUST_PROXY`, `TRUST_PROXY_HOPS`, `RATE_LIMIT_LOGIN_PER_MIN`, `MAX_UPLOAD_MB` | Blueprint | Behaviour |
| `WEB_DIR` | Docker image | Folder the server serves the web app from |
| `PUBLIC_BASE_URL` | You (optional) | Custom domain |
| `BOOTSTRAP_ADMIN_*` | You | First administrator |
| `S3_*` | You | Object storage |
| `SMTP_*` | You (optional) | Email — off unless `SMTP_HOST` is set |
