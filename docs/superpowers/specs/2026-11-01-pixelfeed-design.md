# PixelFeed — Design

- **Date:** 2026-11-01
- **Status:** Draft for approval
- **Author:** Tuhin (product intent) + agent (technical design)
- **Repo (planned):** `/home/tuhin/Downloads/pixelfeed`

## 1. Why this exists

A real Instagram-like web app used as the workload for a first DevOps project. The
deliverable is two things:

1. A small but complete social app: sign up, post photos, follow people, see a feed,
   like, comment, search.
2. A repeatable path from laptop to a free Oracle Cloud VM: manual deployment first,
   then CI/CD, backups, monitoring, hardening and a runbook.

Success means a stranger can sign up and use the app, and the operator can deploy a
change, roll it back, and restore a backup using only documented steps.

## 2. Goals

- Complete the product scope in section 6 without paid services.
- Run on Oracle Cloud Always Free: Ampere A1, 2 OCPU / 12 GB, ARM64, Ubuntu 24.04.
- One VM, Docker Compose, Nginx, PostgreSQL, one Go binary.
- Manual deployment guide, then an automated GitHub Actions pipeline.
- Correct security basics: password hashing, server-side sessions, CSRF, upload
  validation, TLS, firewall, least-privilege containers.
- Observable: health endpoint, metrics, structured logs, alerts, external uptime.
- Backups with a tested restore, not just a cron job that nobody checked.
- A runbook for deploy, rollback, restore, secret rotation and common failures.

## 3. Non-goals

- Mobile apps, stories, reels, DMs, notifications, live video, recommendation feed.
- Email verification and password reset in v1 (no paid email provider).
- High availability, multi-region, horizontal scaling. One VM is intentional.
- Kubernetes, service mesh, microservices, message queues.
- Moderation, reporting, blocking, private accounts.
- HEIC/HEIF uploads. JPEG and PNG only.
- Real-time updates over WebSockets.

## 4. Anti-goals

- Paying for any resource.
- Secrets in git or in the container image.
- Publicly exposed PostgreSQL or app ports.
- Root SSH login or password SSH.
- Building images on the VM in the automated path.
- Copying Instagram's name, logo or assets. Original branding.

## 5. Users and flows

- **Visitor:** sees a landing page, browses explore, profiles and post pages, and
  signs up or logs in. Read-only; action controls are replaced by login prompts.
- **Member:** browses a feed of followed users plus their own posts, explores recent
  posts, searches users, opens profiles, creates a post with a photo and caption,
  likes/unlikes, comments, follows/unfollows, edits profile and avatar, deletes their
  own posts.
- **Operator (you):** provisions the VM, deploys, rolls back, backs up, restores,
  monitors, rotates secrets.

## 6. Product scope

Mobile-first, responsive, original visual design. Pages:

| Route | Purpose |
|---|---|
| `GET /` | Landing (logged out) or home feed (logged in) |
| `GET/POST /signup` | Create account |
| `GET/POST /login` | Log in |
| `POST /logout` | Log out |
| `GET /explore` | Recent posts grid |
| `GET /search?q=` | User search |
| `GET /users/{username}` | Profile: avatar, bio, counts, post grid, follow button |
| `GET/POST /settings/profile` | Edit display name, bio |
| `POST /settings/avatar` | Upload avatar |
| `GET/POST /posts/new` | Upload photo + caption + alt text |
| `GET /posts/{id}` | Post detail with comments |
| `POST /posts/{id}/delete` | Delete own post |
| `POST /posts/{id}/like` | Toggle like (HTMX partial) |
| `POST /posts/{id}/comments` | Add comment (HTMX partial) |
| `POST /users/{username}/follow` | Toggle follow (HTMX partial) |
| `GET /healthz` | Liveness/readiness for Docker and uptime checks |

Validation limits: username 3–30 chars `[a-z0-9_.]`, display name 1–50, bio ≤160,
caption ≤2200, comment 1–1000, alt text ≤500. All limits counted in runes.

Public read: logged-out visitors can view explore, user profiles, post detail and
search. The home feed, settings, uploads, likes, comments and follows require login;
logged-out pages show login/signup CTAs instead of action forms.

Out of scope for v1: password reset, email verification, account deletion, post
editing, comment deletion, user blocking, private profiles, pagination beyond the
first 20 feed posts plus "load more".

## 7. Architecture

```
                    Internet
                       │ 80/443
                 ┌─────▼─────┐
                 │   Nginx   │  TLS, security headers, static/media
                 └──┬─────┬──┘
        /media/     │     │ proxy_pass app:8080
   /srv/pixelfeed/media    │
                    ┌─────▼─────┐
                    │  Go app   │  HTML + HTMX, sessions, uploads
                    └─────┬─────┘
                          │ pgx (private network)
                    ┌─────▼─────┐
                    │ PostgreSQL│
                    └───────────┘
```

- One Oracle VM runs Docker Compose with three services: `nginx`, `app`, `db`.
- Docker networks: `edge` (nginx + app) and `internal` (app + db). Only nginx
  publishes host ports. Postgres is never exposed.
- Volumes: `pgdata` for Postgres, `media` shared into the app read-write and nginx
  read-only, `certs`/`certbot-webroot` for TLS.
- The app is stateless (sessions in Postgres). Media is on the shared volume.
- Nginx serves uploaded media directly and proxies everything else to the app.
- The Go binary embeds templates and static assets; no frontend build step.
- Healthchecks: db `pg_isready`, app `GET /healthz` (includes a DB ping), nginx
  depends on the app being healthy.

**Request flow:** browser → Nginx → Go handler → Postgres → HTML. HTMX swaps small
partials for likes, comments and follows; without JavaScript the same forms POST and
redirect normally.

**Upload flow:** multipart → size limit → decode config (dimensions) → decode →
auto-orient → re-encode display (max 1440 px) and thumbnail (400×400 crop) as JPEG,
stripping EXIF → atomic write to `media/` → insert row → redirect. Old avatar files
are deleted best-effort after the new row commits.

**Why a monolith:** one artifact, one deploy, one log stream. The learning value is in
the pipeline and infrastructure, not in splitting the app.

## 8. Stack

- **Go** latest stable (1.27 at time of writing), pinned in `go.mod`.
- **HTTP:** stdlib `net/http` with Go 1.22+ method/path patterns. No router library.
- **Templates:** stdlib `html/template` + `embed`. Auto-escaping, no user HTML.
- **HTMX** 2.x, vendored into `static/`. Hand-written CSS, no framework or bundler.
- **Postgres 18** (pin exact minor), `pgx/v5` + `pgxpool`.
- **Migrations:** `pressly/goose/v3`, SQL files embedded in the binary.
- **Auth:** `golang.org/x/crypto/bcrypt`, opaque server-side sessions.
- **Images:** `github.com/disintegration/imaging` (orientation + resize), stdlib JPEG.
- **IDs/filenames:** `github.com/google/uuid`.
- **Ops:** Docker Engine + Compose plugin, Nginx, Certbot, GitHub Actions, GHCR,
  Trivy, Prometheus + Grafana + Alertmanager + exporters, UFW, fail2ban,
  unattended-upgrades, rclone to OCI Object Storage.
- **Explicitly absent:** React/Next, ORM, Redis, Celery/worker, Kubernetes.

## 9. Data model

Postgres with `citext` extension for case-insensitive usernames and emails.

```sql
users (
  id            bigserial primary key,
  username      citext unique not null,
  email         citext unique not null,
  password_hash text not null,
  display_name  text not null,
  bio           text not null default '',
  avatar_path   text,
  created_at    timestamptz not null default now()
);

posts (
  id          bigserial primary key,
  user_id     bigint not null references users(id) on delete cascade,
  caption     text not null default '',
  alt_text    text not null default '',
  image_path  text not null,
  thumb_path  text not null,
  created_at  timestamptz not null default now()
);

likes (
  user_id    bigint not null references users(id) on delete cascade,
  post_id    bigint not null references posts(id) on delete cascade,
  created_at timestamptz not null default now(),
  primary key (user_id, post_id)
);

comments (
  id         bigserial primary key,
  post_id    bigint not null references posts(id) on delete cascade,
  user_id    bigint not null references users(id) on delete cascade,
  body       text not null,
  created_at timestamptz not null default now()
);

follows (
  follower_id bigint not null references users(id) on delete cascade,
  followee_id bigint not null references users(id) on delete cascade,
  created_at  timestamptz not null default now(),
  primary key (follower_id, followee_id),
  check (follower_id <> followee_id)
);

sessions (
  id         bigserial primary key,
  user_id    bigint not null references users(id) on delete cascade,
  token_hash bytea unique not null,          -- SHA-256 of the cookie token
  created_at timestamptz not null default now(),
  expires_at timestamptz not null,
  user_agent text,
  ip         inet
);
```

Indexes:

- `posts (user_id, created_at desc, id desc)` for profiles.
- `posts (created_at desc, id desc)` for explore and the home feed.
- `likes (post_id)`, `comments (post_id, created_at)`, `follows (followee_id)`.
- `sessions (expires_at)` for cleanup.

Feed query filters `user_id = me OR user_id IN (follows of me)` and uses keyset
pagination on `(created_at, id)`, page size 20. Like/comment counts are computed with
correlated subqueries for v1; denormalized counters are a later optimization, not a
premature one.

Migrations are forward-only SQL embedded via `goose`. A `pixelfeed migrate up`
subcommand is run explicitly during deploy. On startup the app compares the embedded
maximum version with `goose_db_version` and refuses to serve if migrations are pending.
Rollback safety follows expand/contract: add columns/tables first, deploy code, remove
old columns in a later release.

Connection pool: `pgxpool` with max 10, min 2, max lifetime 1 hour. `DATABASE_URL`
points at the `db` service over the internal Docker network with `sslmode=disable`
(traffic never leaves the host; documented as a single-host tradeoff).

## 10. Application design

Planned layout:

```
cmd/pixelfeed/main.go          config, subcommands (serve, migrate)
internal/config/               env parsing + validation
internal/store/                pgx queries and models
internal/auth/                 passwords, sessions, CSRF, rate limit
internal/media/                validation, decode, resize, storage
internal/web/                  handlers, middleware, routes, template renderer
migrations/                    goose SQL
templates/                     layouts, pages, partials
static/                        CSS, HTMX, small app.js
deploy/                        nginx, systemd, scripts
.github/workflows/             ci.yml, deploy.yml
```

**Auth.** Signup validates username/email uniqueness, hashes with bcrypt cost 12, and
creates a session. Login compares against a dummy bcrypt hash when the user does not
exist to avoid timing/user enumeration. Session token is 32 random bytes, returned in
an HttpOnly, Secure (in production), SameSite=Lax cookie, 30-day expiry; only its
SHA-256 is stored. Login rotates the session. Logout deletes it. Expired sessions are
cleaned on login and by a nightly SQL job.

**CSRF.** Double-submit cookie: every visitor gets a random `__Host-csrf` cookie
(HttpOnly, Secure, SameSite=Lax), and every form renders the same value as a hidden
field. HTMX sends it in `X-CSRF-Token` via `hx-headers`. Middleware verifies all
non-GET requests with `subtle.ConstantTimeCompare` and rejects with 403. This also
covers signup and login, which happen before a session exists; no anonymous session
rows are created.

**Rate limits.** In-memory token buckets per IP for login/signup (10/min) and per user
for posts/comments (30/min). Single instance makes this safe. Trusted client IP comes
from `X-Real-IP` set by Nginx; the app port is not published.

**Uploads.** Max 8 MiB and `client_max_body_size 10m` in Nginx. JPEG/PNG only. Decode
config first, reject >40 megapixels or >8000 px per side, then
`imaging.Decode(r, imaging.AutoOrientation(true))` (reads the EXIF orientation tag)
and resize. Display image max 1440 px long edge, thumbnail 400×400 centre crop, both
JPEG quality 85. Re-encoding strips EXIF. UUID filenames. Write to a temp file in the
media dir, fsync, rename. Reject non-decodable files. No SVG, GIF or HEIC.

**Feed and interactions.** `GET /` returns 20 posts with an opaque cursor. HTMX
endpoints return just the affected partial; the same handlers redirect for non-HTMX
requests. Comments are listed oldest-first on the detail page, capped at the latest
100; comment pagination is deferred to M2. User search uses `ILIKE` with escaped
wildcards and limit 20; `pg_trgm` is a later optimization if it gets slow.

**Config.** Environment variables: `APP_ENV`, `BASE_URL`, `LISTEN_ADDR`,
`DATABASE_URL`, `MEDIA_DIR`, `MAX_UPLOAD_BYTES`, `SESSION_TTL`, `LOG_LEVEL`,
`SIGNUPS_ENABLED`. Fail fast on missing/invalid values. No secret key is needed:
session and CSRF tokens are random and stored server-side.

**Health, logs, errors.** `/healthz` pings the DB with a 2 s timeout and returns JSON
200/503. Structured `slog` JSON to stdout, request ID on every request, access logs in
Nginx. Recover middleware returns a generic 500 page; no stack traces to users. Custom
404/500 pages.

**Security headers (Nginx):** HSTS after TLS is verified, `X-Content-Type-Options`,
`Referrer-Policy: strict-origin-when-cross-origin`, `X-Frame-Options: DENY`,
`Content-Security-Policy: default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'`.

**Accessibility.** Semantic HTML, labelled inputs, alt text for post images, visible
focus, keyboard-operable controls, no colour-only state. Mobile-first layout with a
bottom nav; desktop sidebar.

## 11. Deployment design

### 11.1 Oracle Cloud

- Create an Oracle Cloud account with **Hyderabad (`ap-hyderabad-1`)** as the home
  region. The home region cannot be changed later, and Always Free resources only
  exist there.
- Create one **VM.Standard.A1.Flex** instance: 2 OCPU, 12 GB RAM, Ubuntu 24.04,
  ~100 GB boot volume. That is the whole Always Free A1 allowance; use it all on one
  machine. 200 GB block storage and 20 GB object storage are also included.
- Reserve the public IPv4 address so DNS does not drift.
- VCN security list: during the manual phase, allow 22/tcp only from your home IP;
  80/tcp and 443/tcp from anywhere. The CD path (11.7) must not require a public port
  22 from GitHub; the chosen mechanism is recorded in section 16. Egress default.
- If A1 is out of capacity, retry in other availability domains or wait. A 1 GB AMD
  micro can run the app with swap and external monitoring, but it is a fallback, not
  the plan.
- **Idle reclamation (accepted):** Oracle may reclaim Always Free instances that stay
  under 20% CPU/network (and, for A1, memory) for 7 days. Stay on Always Free and
  mitigate with real usage, the monitoring stack, off-box backups and a documented
  rebuild. Do not run artificial CPU burners. Revisit Pay As You Go only if the
  instance is actually reclaimed.
- Set a $1 budget alert as a tripwire for accidental paid resources.

### 11.2 DNS and TLS

- DuckDNS subdomain (e.g. `pixelfeed-<name>.duckdns.org`) pointing at the reserved
  IP. Swap for a real domain later by changing one config value.
- Nginx + Certbot (webroot mode), HTTP→HTTPS redirect, HTTP/2, auto-renewal timer,
  deploy hook reloads Nginx. Add HSTS after the certificate works.

### 11.3 Filesystem and secrets

```
/srv/pixelfeed/
├── compose.yaml
├── .env                  # 600, deploy user
├── deploy/nginx/default.conf
├── media/                # app writes, nginx reads
├── backups/              # nightly dumps + media archives
└── certbot/www/          # ACME challenges
```

`.env` holds `POSTGRES_PASSWORD`, `DATABASE_URL`, `BASE_URL`, `GHCR_TOKEN` and the
rest. Never committed. The repo is **private**, so the VM also has:

- a read-only GitHub deploy key at `/home/deploy/.ssh/pixelfeed_deploy` for
  `git pull`;
- a fine-grained PAT with only `read:packages` to log in to GHCR (stored in
  `~/.docker/config.json`, 600) — rotate it before expiry;
- a Tailscale node identity (`tailscaled` state), joined once.

GitHub Actions gets `TS_OAUTH_CLIENT_ID`, `TS_OAUTH_CLIENT_SECRET`, `SSH_HOST`,
`SSH_USER`, `SSH_KEY` and pinned `known_hosts`. The DB password stays only on the
server.

### 11.4 Containers

- `nginx`: stable-alpine, ports 80/443, config + certs + media mounted read-only,
  depends on healthy app.
- `app`: image `ghcr.io/<owner>/pixelfeed:<sha>` (or locally built `pixelfeed:local`
  in the manual phase), non-root user, media volume read-write, no published ports,
  healthcheck, CPU/memory limits, log rotation.
- `db`: pinned Postgres alpine, `pgdata` volume, no published ports, healthcheck,
  log rotation, modest `shared_buffers` for the box.
- Networks: `edge` and `internal` as described. `restart: unless-stopped`.

### 11.5 Manual deployment sequence (phase 2)

1. Create the VM in `ap-hyderabad-1`, reserve the public IP, open 22/80/443
   temporarily.
2. Create a `deploy` user, add your SSH key, disable root/password SSH.
3. UFW allow 22 from your home IP plus 80/443; enable fail2ban,
   unattended-upgrades and 2 GB swap.
4. Install Docker Engine + Compose plugin from Docker's apt repo.
5. Install Tailscale, `tailscale up`, and confirm the VM appears in your tailnet.
   Then allow SSH only on `tailscale0` and remove the public 22 rule from UFW and
   the Oracle security list.
6. Install `certbot`, create `/srv/pixelfeed`, write `.env` (600), add the read-only
   deploy key and `docker login ghcr.io` with the read-only PAT.
7. Point DuckDNS at the reserved IP.
8. Clone the private repo to `/srv/pixelfeed` using the deploy key.
9. `docker compose build` on the VM (native ARM build) and `docker compose up -d db`.
10. Run migrations: `docker compose run --rm app /pixelfeed migrate up`.
11. Start app + nginx, issue the certificate with Certbot, reload Nginx, verify
    HTTPS and HSTS.
12. Sign up, upload a photo, like, comment, follow; check `/healthz` and logs.
13. Install the backup timer and take the first backup before calling it done.

### 11.6 CI (phase 3)

GitHub Actions on pull requests and `main`:

- `gofmt -l` + `go vet` + `golangci-lint`.
- `go test ./...` with a Postgres service container; migrations applied first.
- Build a `linux/arm64` image with Buildx, cache via GHA, push to GHCR on `main` and
  tags; tag with commit SHA and `latest`.
- Trivy scan (fail on HIGH/CRITICAL with fixes available) and a basic SBOM artifact.
- Branch protection: CI must pass before merge.
- Private repo notes: GitHub Free has a monthly Actions minute allowance and limited
  private package storage/transfer. Build once per merge, keep one small image plus
  three tags, and check billing. If transfer becomes tight, make only the GHCR
  package public (it contains no secrets) or add a self-hosted registry.

### 11.7 CD (phase 4)

`deploy.yml` runs after CI succeeds on `main`, in a protected `production`
environment. There is no public SSH; the runner joins the tailnet for the job:

1. `tailscale/github-action` joins the runner as an ephemeral `tag:ci` node using the
   OAuth client, then pings the VM's tailnet address.
2. SSH to `deploy@$SSH_HOST` over Tailscale with the deploy key and pinned
   `known_hosts`.
3. `cd /srv/pixelfeed && git pull --ff-only` (read-only deploy key) for
   compose/nginx changes.
4. Record the current image tag for rollback.
5. `docker compose pull app` (the VM is already logged in to GHCR with the
   read-only PAT).
6. `docker compose run --rm app /pixelfeed migrate up`.
7. `docker compose up -d --no-build app nginx`.
8. Poll `https://<domain>/healthz` for 60 s.
9. On failure: redeploy the previous tag and fail the workflow loudly.
10. Prune old images, keep the last three.

Migrations must be backward-compatible for one release so rollback is safe.
Deployment is brief-downtime, not zero-downtime; that is acceptable for this project.

### 11.8 Backups (phase 5)

- Systemd timer, nightly: `pg_dump -Fc`, tar of `media/`, SHA-256 checksums,
  timestamped directory. Retain 7 daily + 4 weekly.
- `rclone` the archives to an OCI Object Storage bucket (Always Free 20 GB) or another
  free off-site target. DB dumps are tiny; media is capped by the bucket.
- Monthly restore drill: restore the dump into a scratch database, verify row counts
  and a sample image, record the result in the runbook.
- RPO 24 h. RTO 1 h means **data restored onto a working host** (DB + media + the
  `.env` secrets). A full from-scratch VM rebuild is a separate target, documented in
  phase 1 and measured after phase 8 automation; do not claim 1 h for a bare-metal
  rebuild before then.

### 11.9 Monitoring (phase 6)

- `node_exporter`, `postgres_exporter`, Prometheus, Alertmanager, Grafana on the VM
  (12 GB is enough). Scrape the app's `/metrics` (added in this phase), Nginx stub
  status, and a blackbox probe for HTTPS/certificate expiry.
- Alerts to a Telegram bot (free): host down, disk >80%, certificate <14 days, 5xx
  rate high, backup older than 36 h, Postgres down.
- Grafana bound to localhost only, accessed through an SSH tunnel; not public.
- External dead-man check (UptimeRobot or healthchecks.io free) so a dead VM still
  alerts.
- Retention 15 days; logs via Docker `json-file` rotation (Loki is a later stretch).

### 11.10 Hardening (phase 7)

- SSH key only over Tailscale, no root, `AllowUsers deploy`, fail2ban. Public 22 is
  closed in both UFW and the Oracle security list; 80/443 stay public.
- Non-root app container, read-only root filesystem where practical, `no-new-privileges`,
  dropped capabilities, resource limits, no Docker socket mount.
- Trivy in CI; `docker compose` images pinned by version; log rotation.
- Disable public signups via `SIGNUPS_ENABLED=false` if abuse appears, or keep open
  with rate limits for the portfolio demo.
- Run the smoke checklist after every hardening change.

### 11.11 Optional phase 8

- Ansible for idempotent server bootstrap and config deployment.
- Terraform (OCI provider) for the VM/network, or OCI Resource Manager.
- A k3s migration only if the goal becomes Kubernetes practice; not part of v1.

## 12. DevOps learning path (what you actually do)

| Phase | You do | Done when |
|---|---|---|
| 0. Local | Run app + Postgres with Compose, run tests, make a post | App works locally, tests green |
| 1. Provision | Oracle account, VM, IP, DNS, SSH hardening, Tailscale, Docker | You can SSH in as `deploy` over Tailscale; only 80/443 are public |
| 2. Manual deploy | Build on VM, migrations, Nginx, Certbot | HTTPS site works; post/like/follow smoke test passes |
| 3. CI | GitHub Actions lint/test/build ARM64/push GHCR/Trivy | PR fails on bad code; `main` produces an image |
| 4. CD | SSH deploy workflow, health check, rollback | Push to `main` deploys; a bad image rolls back automatically |
| 5. Backups | Timer, off-site copy, restore drill | You restore into a scratch DB and prove it |
| 6. Monitoring | Exporters, Prometheus, Grafana, alerts, external uptime | You stop Postgres and get an alert; Grafana shows the app |
| 7. Hardening | Non-root, limits, firewalls, scans, runbook | Checklist passes; runbook is followed by someone else |
| 8. Automation | Ansible/Terraform (optional) | Rebuild the server from code, not memory |

Deliberate failure drills: deploy a broken image, delete a media file and restore it,
stop Postgres and watch the healthcheck fail, let a certificate near expiry and watch
the alert, fill the disk in a test and confirm the disk alert.

## 13. Testing and verification

- **Unit:** password hashing/verification, CSRF compare, cursor encode/decode,
  upload validation (size, dimensions, type), username/email validation, rate limiter.
- **Integration (real Postgres):** signup/login/logout, session rotation, post create
  and delete authz, feed visibility with follows, like toggle, comment create, search
  escaping, CSRF rejection, upload rejects non-images, migrations from empty DB.
- **HTTP smoke script:** `scripts/smoke.sh <base-url>` checks landing, signup, login,
  upload, feed, like, comment, follow, `/healthz`.
- **Manual UI checklist:** mobile and desktop, keyboard-only navigation, image alt
  text, no-JS fallback forms, 404/500 pages.
- **CI:** every PR runs unit + integration + lint + image build. CD runs the smoke
  script against the deployed URL.
- **Backup test:** restore drill is part of phase 5 acceptance, not optional.

No Playwright/browser automation in v1; the added Node toolchain is not worth it for
this scope.

## 14. Risks and limitations

- **Oracle signup/capacity:** card verification can fail; A1 capacity can be
  unavailable. Retry or wait; the AMD micro fallback is cramped.
- **Idle reclamation (accepted):** see 11.1. Off-box backups and a documented rebuild
  are the mitigation; the app may go down if Oracle reclaims the instance.
- **Single VM:** disk or host failure means downtime and possible data loss since the
  last backup. No HA in v1.
- **No email:** no verification, no password reset. A forgotten password means the
  account is lost; the demo account can be recreated by the operator.
- **Public signups:** rate limits help but do not stop determined abuse. Signups can
  be disabled by env var.
- **Media growth:** 8 MiB uploads, two derived JPEGs each. 100 GB disk is plenty for a
  portfolio, but disk usage is monitored.
- **EXIF/HEIC:** metadata is stripped by re-encoding; HEIC is rejected.
- **Internal DB traffic is unencrypted** on the host bridge. Acceptable on a single
  host; revisit if the DB ever moves off-box.
- **Monitoring on the same host** dies with the host; the external dead-man check
  covers total failure.
- **Object storage cap:** 20 GB total. Media backups may need rotation or a second
  free target if the app grows.
- **DuckDNS reliability:** free dynamic DNS; a real domain can replace it later.
- **Docker group is root-equivalent:** the `deploy` user is trusted; the VM runs only
  this app.
- **Private repo limits:** Actions minutes and private GHCR storage/transfer are
  finite; build once per merge, keep the image slim, and watch billing.
- **Tailscale dependency:** if the tailnet or OAuth client breaks, automated deploys
  fail (the running site stays up). Keep a documented manual break-glass path
  (temporarily allow your home IP on 22, or use the Oracle console).
- **Token rotation:** the GHCR read token and deploy key expire or can leak; put a
  rotation date in the runbook.
- **Trademark:** original name, logo, copy; not a clone of Instagram's assets.

## 15. Decisions made by the builder (your call to override)

- Project name **PixelFeed**; repo at `/home/tuhin/Downloads/pixelfeed`.
- Go monolith + `html/template` + HTMX; no SPA, no router/ORM.
- Postgres in Docker, local disk for media, not S3/MinIO in v1.
- JPEG/PNG only, 8 MiB, display + thumbnail derivatives; no background worker.
- Nginx + Certbot; DuckDNS for the hostname.
- Self-hosted Prometheus/Grafana on the 12 GB box; Telegram alerts.
- Manual deployment first; CI/CD, backups, monitoring in phases 3–6.
- No password reset/email verification in v1.
- Deploy brief-downtime, single replica.
- Public read for explore, profiles, posts and search; login required for the feed,
  settings and all write actions.
- CSRF uses a double-submit cookie, so signup and login are protected before a session
  exists.
- Upload auto-orientation uses imaging's EXIF support; no separate EXIF dependency.
- RTO is defined as data restore onto a working host; a full rebuild is measured after
  phase 8 automation.
- Signups are open with rate limits; `SIGNUPS_ENABLED=false` turns them off.
- Oracle home region is Hyderabad (`ap-hyderabad-1`); the account stays on Always
  Free and accepts the idle-reclamation risk with off-box backups.
- Deployment access is Tailscale-only; no public SSH.
- The GitHub repo and GHCR package are private; the VM uses a read-only deploy key
  and a read-only GHCR pull token.

## 16. Resolved choices (from the human)

- **Home region:** Hyderabad (`ap-hyderabad-1`).
- **Account:** stay on Oracle Always Free; accept idle-reclamation risk, keep off-box
  backups.
- **CD access:** Tailscale; no public SSH.
- **Repo:** private; private GHCR package with a read-only pull token on the VM and a
  read-only deploy key for `git pull`.

No open questions remain.

## 17. Milestones

- **M1 — Local app:** schema, auth, posts, feed, likes, comments, follows, search,
  profile, uploads, tests, Compose dev environment.
- **M2 — Manual deploy:** Oracle VM, hardened SSH, Docker, Nginx, TLS, first post.
- **M3 — CI:** lint, tests, ARM64 image, GHCR, Trivy.
- **M4 — CD:** SSH deploy, migrations, health check, rollback.
- **M5 — Backups:** timer, off-site copy, restore drill.
- **M6 — Monitoring:** metrics, dashboards, alerts, external uptime.
- **M7 — Hardening + runbook:** limits, scans, documented operations.
- **M8 — Optional:** Ansible/Terraform.
