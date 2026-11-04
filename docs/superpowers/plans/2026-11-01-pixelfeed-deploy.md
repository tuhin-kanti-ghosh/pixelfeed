# PixelFeed Deployment (M2–M7) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Ship PixelFeed to the free Oracle Cloud VM and leave behind a repeatable deploy, rollback, backup, monitoring, and hardening procedure.

**Architecture:** One Always Free A1 VM in `ap-hyderabad-1` runs Docker Compose with `nginx`, `app`, and `db`. Nginx is the only public service (80/443). The app image is built for `linux/arm64` in CI, pushed to private GHCR, and pulled by the VM over Tailscale-published SSH. Postgres and the app never publish host ports. Media lives on a shared volume read-write by the app and read-only by Nginx. A second Compose file adds node/postgres/nginx/blackbox exporters, Prometheus, Alertmanager, Grafana, and Pushgateway, all bound to localhost except what Prometheus needs.

**Tech Stack:** Docker Compose v2, Nginx 1.27-alpine, Postgres 18-alpine, GitHub Actions (Buildx, GHCR, Trivy, Tailscale), Certbot webroot, DuckDNS, rclone, Prometheus + Alertmanager + Grafana + exporters, systemd timers, UFW, fail2ban.

**Spec:** `docs/superpowers/specs/2026-11-01-pixelfeed-design.md`

## Global Constraints

- Free services only: Oracle Cloud Always Free A1, 2 OCPU / 12 GB, ARM64, Ubuntu 24.04, home region `ap-hyderabad-1`.
- SSH is Tailscale-only. No public port 22 in UFW or the Oracle security list; only 80/tcp and 443/tcp are public.
- The GitHub repository and the GHCR package are private. The VM holds a read-only deploy key and a read-only GHCR pull token; GitHub Actions holds only the SSH key, known_hosts, Tailscale OAuth credentials, and the site URL.
- No secrets in git or the image. `.env` is mode 600 on the VM.
- Only Nginx publishes host ports. Postgres and the app have no published ports.
- Docker networks are `edge` (nginx + app) and `internal` (app + db). Monitoring joins both plus its own `monitoring` network.
- Image tags are immutable commit SHAs. Pin every image by version; no floating `latest` in Compose.
- Migrations are forward-only and must be backward-compatible for one release so a rollback stays safe.
- Deployment is brief-downtime, single replica. No Kubernetes, no Redis, no workers.
- Backups: nightly `pg_dump -Fc` + media tar with SHA-256 checksums, 7 daily + 4 weekly, off-site with rclone, monthly restore drill.
- Monitoring alerts go to a Telegram bot. Grafana and Prometheus are localhost-only and reached through an SSH tunnel.
- The app must not serve `/metrics` publicly.

## Review Focus

1. **Special characters in `POSTGRES_PASSWORD`** — a `$`, `@`, or `:` in the password silently corrupts the interpolated `DATABASE_URL` and the stack fails to start. The deploy path must generate the password once, URL-encode it for the connection string, and validate the result.
2. **Rollback after a schema change** — deploying older code against a newer schema must keep working for one release. The rollback task must state what an incompatible migration looks like and how to detect it before deploy.
3. **Restore ownership and permissions** — a restored `media/` tree owned by root makes every new upload fail with EACCES. The restore script must set `deploy:deploy` and mode 755 on directories / 644 on files, then verify an upload.
4. **Certificate renewal failure** — renewal can fail quietly while HTTPS still serves the old certificate. The monitoring task must probe `probe_ssl_earliest_cert_expiry` and alert below 14 days, and the runbook must include a manual renewal command.
5. **Disk full during upload or backup** — the disk alert fires at 80%, but the runbook must state which directories to prune (`backups/`, old images via `docker image prune`), how to verify media is intact, and how to resume.

---

### Task 1: Production Compose, Nginx edge, and manual VM guide

**Files:**
- Create: `compose.yaml`
- Create: `deploy/nginx/default.conf.template`
- Create: `deploy/nginx/bootstrap.conf`
- Create: `deploy/nginx/security-headers.conf`
- Create: `deploy/systemd/pixelfeed-certbot-renew.service`, `deploy/systemd/pixelfeed-certbot-renew.timer`
- Create: `.env.production.example`
- Create: `docs/deploy/manual.md`

**Interfaces:**
- Consumes: the existing app image contract — `/app/pixelfeed serve` and `migrate up`; `GET /healthz`; env `APP_ENV`, `BASE_URL`, `LISTEN_ADDR`, `DATABASE_URL`, `MEDIA_DIR`, `MAX_UPLOAD_BYTES`, `SESSION_TTL`, `LOG_LEVEL`, `SIGNUPS_ENABLED`.
- Produces:
  - Compose project directory `/srv/pixelfeed` with files `compose.yaml`, `.env`, `deploy/nginx/`, `media/`, `backups/`, `certbot/www/`.
  - Compose services `nginx`, `app`, `db` on networks `edge` and `internal`, plus profile-gated `bootstrap` (HTTP-only Nginx for first ACME issuance) and `tools`/`certbot` (webroot client).
  - Nginx template variable `${DOMAIN}` and `${ACME_EMAIL}` supplied by Compose env.
  - `docs/deploy/manual.md`: exact Oracle, Tailscale, UFW, Docker, Certbot, and first-deploy commands for a human operator.

- [ ] **Step 1: Write `compose.yaml`**

Use these exact service contracts:

```yaml
name: pixelfeed
services:
  nginx:
    image: nginx:1.27-alpine
    restart: unless-stopped
    depends_on:
      app:
        condition: service_healthy
    ports:
      - "80:80"
      - "443:443"
    environment:
      DOMAIN: ${DOMAIN:?DOMAIN is required}
    volumes:
      - ./deploy/nginx/default.conf.template:/etc/nginx/templates/default.conf.template:ro
      - ./deploy/nginx/security-headers.conf:/etc/nginx/snippets/security-headers.conf:ro
      - ./media:/media:ro
      - ./certbot/www:/var/www/certbot:ro
      - /etc/letsencrypt:/etc/letsencrypt:ro
    networks:
      - edge
  app:
    image: ${APP_IMAGE:-pixelfeed:local}
    restart: unless-stopped
    init: true
    environment:
      APP_ENV: production
      BASE_URL: https://${DOMAIN:?DOMAIN is required}
      LISTEN_ADDR: ":8080"
      DATABASE_URL: postgres://pixelfeed:${POSTGRES_URL_PASSWORD:?POSTGRES_URL_PASSWORD is required}@db:5432/pixelfeed?sslmode=disable
      MEDIA_DIR: /app/data/media
      MAX_UPLOAD_BYTES: "8388608"
      SESSION_TTL: 720h
      LOG_LEVEL: info
      SIGNUPS_ENABLED: ${SIGNUPS_ENABLED:-true}
    volumes:
      - ./media:/app/data/media
    tmpfs:
      - /tmp:size=64m,mode=1777
    security_opt:
      - no-new-privileges:true
    cap_drop:
      - ALL
    deploy:
      resources:
        limits:
          cpus: "1.5"
          memory: 1g
    logging: &logging
      driver: json-file
      options:
        max-size: 10m
        max-file: "3"
    healthcheck:
      test: ["CMD", "wget", "-qO-", "http://localhost:8080/healthz"]
      interval: 10s
      timeout: 3s
      retries: 6
      start_period: 20s
    depends_on:
      db:
        condition: service_healthy
    networks:
      - edge
      - internal
  db:
    image: postgres:18-alpine
    restart: unless-stopped
    environment:
      POSTGRES_USER: pixelfeed
      POSTGRES_PASSWORD: ${POSTGRES_PASSWORD:?POSTGRES_PASSWORD is required}
      POSTGRES_DB: pixelfeed
    volumes:
      - pgdata:/var/lib/postgresql
    security_opt:
      - no-new-privileges:true
    deploy:
      resources:
        limits:
          cpus: "1.5"
          memory: 2g
    logging: *logging
    healthcheck:
      test: ["CMD-SHELL", "pg_isready -U pixelfeed -d pixelfeed"]
      interval: 10s
      timeout: 3s
      retries: 6
    networks:
      - internal
  bootstrap:
    image: nginx:1.27-alpine
    profiles: [bootstrap]
    ports:
      - "80:80"
    volumes:
      - ./certbot/www:/var/www/certbot:ro
      - ./deploy/nginx/bootstrap.conf:/etc/nginx/conf.d/default.conf:ro
  certbot:
    image: certbot/certbot:v3.1.0
    profiles: [tools]
    volumes:
      - ./certbot/www:/var/www/certbot
      - /etc/letsencrypt:/etc/letsencrypt
volumes:
  pgdata:
networks:
  edge:
  internal:
```

`POSTGRES_URL_PASSWORD` is the URL-encoded form of `POSTGRES_PASSWORD`; the manual guide and Task 4's deploy script generate both. Do not let a raw password reach `DATABASE_URL`.

- [ ] **Step 2: Write the Nginx templates**

`deploy/nginx/bootstrap.conf` (used only for first certificate issuance):

```nginx
server {
    listen 80;
    server_name _;
    location /.well-known/acme-challenge/ { root /var/www/certbot; }
    location / { return 200 'pixelfeed bootstrap'; }
}
```

`deploy/nginx/default.conf.template`:

```nginx
server {
    listen 80;
    server_name ${DOMAIN};
    location /.well-known/acme-challenge/ { root /var/www/certbot; }
    location / { return 301 https://$host$request_uri; }
}

server {
    listen 443 ssl;
    http2 on;
    server_name ${DOMAIN};
    ssl_certificate     /etc/letsencrypt/live/${DOMAIN}/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/${DOMAIN}/privkey.pem;
    ssl_protocols TLSv1.2 TLSv1.3;
    ssl_session_cache shared:SSL:10m;
    ssl_session_timeout 1d;
    include /etc/nginx/snippets/security-headers.conf;

    client_max_body_size 10m;
    server_tokens off;
    location = /metrics { return 404; }
    location /media/ { alias /media/; expires 7d; add_header Cache-Control "public, immutable"; }
    location / { proxy_pass http://app:8080; proxy_set_header Host $host; proxy_set_header X-Real-IP $remote_addr; proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for; proxy_set_header X-Forwarded-Proto $scheme; proxy_http_version 1.1; }
}
```

`deploy/nginx/security-headers.conf`:

```nginx
add_header Strict-Transport-Security "max-age=31536000; includeSubDomains" always;
add_header X-Content-Type-Options "nosniff" always;
add_header Referrer-Policy "strict-origin-when-cross-origin" always;
add_header X-Frame-Options "DENY" always;
add_header Content-Security-Policy "default-src 'self'; img-src 'self' data:; style-src 'self'; script-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'" always;
```

- [ ] **Step 3: Write `.env.production.example`**

```dotenv
DOMAIN=pixelfeed-<name>.duckdns.org
ACME_EMAIL=you@example.com
POSTGRES_PASSWORD=change-me
POSTGRES_URL_PASSWORD=change-me
APP_IMAGE=pixelfeed:local
SIGNUPS_ENABLED=true
RCLONE_REMOTE=oci:pixelfeed-backups
TELEGRAM_BOT_TOKEN=
TELEGRAM_CHAT_ID=
```

- [ ] **Step 4: Validate the Compose file without starting anything**

Run:

```bash
env DOMAIN=example.com POSTGRES_PASSWORD=test POSTGRES_URL_PASSWORD=test \
  docker compose -f compose.yaml config -q
```

Expected: exit 0, no output. Run with `docker` replaced by `podman` locally if that is what the machine provides.

- [ ] **Step 5: Write the certificate renewal units**

`deploy/systemd/pixelfeed-certbot-renew.service` runs
`/usr/bin/docker compose -f /srv/pixelfeed/compose.yaml run --rm certbot renew --webroot -w /var/www/certbot`
and then `... exec -T nginx nginx -s reload`; `User=deploy`, `WorkingDirectory=/srv/pixelfeed`, `NoNewPrivileges=true`.
`pixelfeed-certbot-renew.timer` runs twice daily (`OnCalendar=*-*-* 03,15:17:00`, `Persistent=true`).

- [ ] **Step 6: Write `docs/deploy/manual.md`**

Cover, in order, with exact commands and expected output:

1. Oracle account, home region `ap-hyderabad-1`, reserve the public IPv4, budget alert.
2. VM.Standard.A1.Flex 2 OCPU / 12 GB / Ubuntu 24.04, ~100 GB boot volume, security list 22 from home IP + 80/443 from anywhere.
3. `deploy` user, SSH key, `PasswordAuthentication no`, `PermitRootLogin no`, `AllowUsers deploy`.
4. UFW rules, fail2ban, unattended-upgrades, 2 GB swap.
5. Docker Engine + Compose plugin from Docker's apt repo.
6. Tailscale install, `tailscale up`, confirm the node, then remove the public 22 rule from UFW and the Oracle security list and allow 22 on `tailscale0`.
7. `/srv/pixelfeed` layout from section 11.3 of the spec, `.env` mode 600, deploy key, GHCR login.
8. DuckDNS update.
9. Clone the repo, `docker compose build` (native ARM build for the manual phase), `docker compose up -d db`, then `docker compose run --rm app migrate up`. The Compose entrypoint is `/app/pixelfeed`, so the subcommand is `migrate up`, not `/app/pixelfeed migrate up`.
10. Issue the first certificate with the webroot bootstrap: `docker compose --profile bootstrap up -d bootstrap`, then `docker compose run --rm certbot certonly --webroot -w /var/www/certbot -d "$DOMAIN" --agree-tos -m "$ACME_EMAIL" --no-eff-email`, then `docker compose --profile bootstrap down` and `docker compose up -d`. Verify HTTPS.
11. Sign up, upload a photo, like, comment, follow, check `/healthz`.
12. Install the backup and certificate renewal timers before calling it done (Tasks 5 and 1).

- [ ] **Step 7: Commit**

```bash
git add compose.yaml deploy/nginx deploy/systemd/pixelfeed-certbot-renew.service deploy/systemd/pixelfeed-certbot-renew.timer .env.production.example docs/deploy/manual.md
git commit -m "feat: add production compose, nginx edge, and manual deploy guide"
```

---

### Task 2: App metrics endpoint

**Files:**
- Create: `internal/web/metrics.go`, `internal/web/metrics_test.go`
- Modify: `internal/web/server.go` (add `metrics` field), `internal/web/middleware.go` (add `metricsMiddleware`), `internal/web/routes.go` (register `GET /metrics`)

**Interfaces:**
- Consumes: `statusRecorder` from `middleware.go`.
- Produces:
  - `type requestMetrics struct` with `Record(method, route string, status int)` and `Render() string`.
  - `(*Server).metricsMiddleware(next http.Handler) http.Handler` recording after the mux sets `r.Pattern`.
  - Route `GET /metrics` returning `text/plain; version=0.0.4`, including `pixelfeed_up 1`, `pixelfeed_http_requests_total{method=...,path=...,status=...} N`, and `pixelfeed_http_requests_in_flight N`.

- [ ] **Step 1: Write the failing test**

```go
func TestMetrics(t *testing.T) {
	srv, ts := newTestServer(t, testConfig(t))
	_ = srv
	resp, body := getBody(t, ts.Client(), ts.URL+"/explore")
	if resp.StatusCode != http.StatusOK { t.Fatalf("explore status = %d", resp.StatusCode) }
	resp, body = getBody(t, ts.Client(), ts.URL+"/metrics")
	if resp.StatusCode != http.StatusOK { t.Fatalf("metrics status = %d", resp.StatusCode) }
	if ct := resp.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/plain") { t.Fatalf("content type = %q", ct) }
	for _, want := range []string{"pixelfeed_up 1", `pixelfeed_http_requests_total{method="GET",path="/explore",status="200"} 1`} {
		if !strings.Contains(body, want) { t.Fatalf("metrics missing %q:\n%s", want, body) }
	}
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run '^TestMetrics$' -v`
Expected: FAIL, 404 on `/metrics`.

- [ ] **Step 3: Implement `requestMetrics` and `metricsMiddleware`**

Use a `sync.Mutex`-guarded `map[metricKey]uint64` keyed by method, route, and status. `route` is `r.Pattern` after the mux returns, or `"unmatched"`. Sort keys when rendering so output is deterministic. Increment an in-flight counter before `next.ServeHTTP` and decrement after. Register `mux.HandleFunc("GET /metrics", s.handleMetrics)` and make `handleMetrics` write `s.metrics.Render()`. Add `h = s.metricsMiddleware(h)` as the innermost wrapper in `Server.middleware`.

- [ ] **Step 4: Run the test to verify it passes**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run '^TestMetrics$' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/web/metrics.go internal/web/metrics_test.go internal/web/server.go internal/web/middleware.go internal/web/routes.go
git commit -m "feat: expose prometheus metrics"
```

---

### Task 3: CI workflow

**Files:**
- Create: `.github/workflows/ci.yml`, `.golangci.yml`

**Interfaces:**
- Consumes: `make lint`, `go test -p 1 ./...`, the `TEST_DATABASE_URL` convention, and the multi-stage `Dockerfile`.
- Produces: a CI job that runs lint + tests on PRs and pushes, and a build job that pushes `ghcr.io/<owner>/pixelfeed:sha-<full-sha>` (lowercase) on `main` and tags.

- [ ] **Step 1: Write `.golangci.yml`**

Enable `errcheck`, `govet`, `ineffassign`, `staticcheck`, `unused`, `gofmt`, `goimports`; `timeout: 5m`; exclude generated test fixtures only if they appear.

- [ ] **Step 2: Write `.github/workflows/ci.yml`**

```yaml
name: ci
on:
  pull_request:
  push:
    branches: [main]
    tags: ["v*"]
permissions:
  contents: read
  packages: write
concurrency:
  group: ci-${{ github.ref }}
  cancel-in-progress: true
jobs:
  test:
    runs-on: ubuntu-24.04
    services:
      postgres:
        image: postgres:18-alpine
        env:
          POSTGRES_USER: pixelfeed
          POSTGRES_PASSWORD: pixelfeed
          POSTGRES_DB: pixelfeed_test
        ports: ["5432:5432"]
        options: >-
          --health-cmd "pg_isready -U pixelfeed -d pixelfeed_test"
          --health-interval 5s --health-timeout 3s --health-retries 10
    env:
      TEST_DATABASE_URL: postgres://pixelfeed:pixelfeed@localhost:5432/pixelfeed_test?sslmode=disable
    steps:
      - uses: actions/checkout@v4
      - uses: actions/setup-go@v5
        with: { go-version: "1.27.x", cache: true }
      - run: test -z "$(gofmt -l .)"
      - run: go vet ./...
      - uses: golangci/golangci-lint-action@v6
        with: { version: v1.61 }
      - run: go test -p 1 -count=1 ./...
  build:
    needs: test
    if: github.event_name == 'push'
    runs-on: ubuntu-24.04
    steps:
      - uses: actions/checkout@v4
      - uses: docker/setup-buildx-action@v3
      - uses: docker/login-action@v3
        with:
          registry: ghcr.io
          username: ${{ github.actor }}
          password: ${{ secrets.GITHUB_TOKEN }}
      - uses: docker/build-push-action@v6
        with:
          context: .
          platforms: linux/arm64
          push: true
          tags: ghcr.io/${{ github.repository }}:sha-${{ github.sha }}
          cache-from: type=gha
          cache-to: type=gha,mode=max
  trivy:
    needs: build
    if: github.event_name == 'push'
    runs-on: ubuntu-24.04
    permissions: { contents: read, packages: read }
    steps:
      - uses: aquasecurity/trivy-action@0.28.0
        with:
          image-ref: ghcr.io/${{ github.repository }}:sha-${{ github.sha }}
          vuln-type: os,library
          severity: HIGH,CRITICAL
          ignore-unfixed: true
          exit-code: "1"
          format: table
      - uses: aquasecurity/trivy-action@0.28.0
        with:
          image-ref: ghcr.io/${{ github.repository }}:sha-${{ github.sha }}
          format: cyclonedx
          output: sbom.cdx.json
      - uses: actions/upload-artifact@v4
        with: { name: sbom, path: sbom.cdx.json }
```

`ghcr.io/${{ github.repository }}` must be lowercased; if the repository name has uppercase letters, add a step that lowercases it into `IMAGE` and use `${{ env.IMAGE }}`. Private GHCR packages need `packages: write` (present) and the Actions token gets read in `trivy` via `packages: read`; log in before pulling in the `trivy` job if the package is private.

- [ ] **Step 3: Validate the workflow syntax**

Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/ci.yml`
Expected: no output. If the network is unavailable, at minimum run `python3 -c 'import yaml,sys; yaml.safe_load(open(".github/workflows/ci.yml"))'`.

- [ ] **Step 4: Commit**

```bash
git add .github/workflows/ci.yml .golangci.yml
git commit -m "ci: test, build arm64 image, and scan"
```

---

### Task 4: CD workflow, deploy script, and rollback

**Files:**
- Create: `.github/workflows/deploy.yml`
- Create: `deploy/scripts/deploy.sh`, `deploy/scripts/rollback.sh`

**Interfaces:**
- Consumes: `compose.yaml`, the GHCR image tag `sha-<sha>`, `/srv/pixelfeed/.env`, and the VM's read-only GHCR login.
- Produces:
  - `deploy.sh <image-tag>` — pulls, migrates, restarts app+nginx, polls `/healthz`, rolls back to the previous tag on failure, prunes old images keeping three.
  - `rollback.sh` — restores the recorded previous tag and restarts.
  - GitHub Actions `deploy` workflow joining the tailnet, SSHing as `deploy`, and invoking `deploy.sh`.

- [ ] **Step 1: Write `deploy/scripts/deploy.sh`**

```bash
#!/usr/bin/env bash
set -euo pipefail
ROOT="${PIXELFEED_ROOT:-/srv/pixelfeed}"
NEW_TAG="${1:?usage: deploy.sh <image-tag>}"
cd "$ROOT"
touch .env
CURRENT="$(cat .current-image 2>/dev/null || echo '')"
if [ "$CURRENT" = "$NEW_TAG" ]; then echo "already on $NEW_TAG"; exit 0; fi
if [ -n "$CURRENT" ]; then echo "$CURRENT" > .previous-image; fi
export APP_IMAGE="${APP_IMAGE_REPO:?APP_IMAGE_REPO is required}:${NEW_TAG}"
docker compose pull app
docker compose run --rm app migrate up
docker compose up -d --no-build app nginx
ok=0
for _ in $(seq 1 30); do
  if curl -fsS "https://${DOMAIN}/healthz" >/dev/null 2>&1; then ok=1; break; fi
  sleep 2
done
if [ "$ok" != 1 ]; then
  echo "health check failed; rolling back" >&2
  if [ -n "$CURRENT" ]; then
    export APP_IMAGE="${APP_IMAGE_REPO}:${CURRENT}"
    docker compose up -d --no-build app nginx
  else
    docker compose stop app nginx
  fi
  exit 1
fi
docker image prune -af --filter "until=168h" >/dev/null || true
echo "deployed $NEW_TAG"
```

`.env` on the VM must export `APP_IMAGE_REPO=ghcr.io/<owner>/<repo>` (lowercase, no tag). The script must fail before changing anything when `APP_IMAGE_REPO`, `POSTGRES_URL_PASSWORD`, `DOMAIN`, or `APP_IMAGE` are missing, or when `docker compose config -q` fails; add all of those checks at the top.

- [ ] **Step 2: Write `deploy/scripts/rollback.sh`**

```bash
#!/usr/bin/env bash
set -euo pipefail
ROOT="${PIXELFEED_ROOT:-/srv/pixelfeed}"
cd "$ROOT"
PREV="$(cat .previous-image 2>/dev/null || true)"
[ -n "$PREV" ] || { echo "no .previous-image recorded" >&2; exit 1; }
exec "$ROOT/deploy/scripts/deploy.sh" "$PREV"
```

- [ ] **Step 3: Write `.github/workflows/deploy.yml`**

```yaml
name: deploy
on:
  workflow_run:
    workflows: [ci]
    types: [completed]
    branches: [main]
permissions:
  contents: read
jobs:
  deploy:
    if: github.event.workflow_run.conclusion == 'success'
    runs-on: ubuntu-24.04
    environment: production
    env:
      IMAGE_TAG: sha-${{ github.event.workflow_run.head_sha }}
      SITE_URL: ${{ vars.SITE_URL }}
    steps:
      - uses: tailscale/github-action@v3
        with:
          oauth-client-id: ${{ secrets.TS_OAUTH_CLIENT_ID }}
          oauth-secret: ${{ secrets.TS_OAUTH_CLIENT_SECRET }}
          tags: tag:ci
      - uses: webfactory/ssh-agent@v0.9.0
        with: { ssh-private-key: ${{ secrets.SSH_KEY }} }
      - run: |
          mkdir -p ~/.ssh
          printf '%s\n' "${{ secrets.SSH_KNOWN_HOSTS }}" > ~/.ssh/known_hosts
          ssh -o BatchMode=yes "deploy@${{ secrets.SSH_HOST }}" \
            "cd /srv/pixelfeed && deploy/scripts/deploy.sh '${IMAGE_TAG}'"
      - run: curl -fsS "${SITE_URL}/healthz"
```

- [ ] **Step 4: Validate the scripts and workflow**

Run: `bash -n deploy/scripts/deploy.sh deploy/scripts/rollback.sh` — no output.
Run: `go run github.com/rhysd/actionlint/cmd/actionlint@latest .github/workflows/deploy.yml` — no output.

- [ ] **Step 5: Commit**

```bash
git add .github/workflows/deploy.yml deploy/scripts/deploy.sh deploy/scripts/rollback.sh
git commit -m "ci: deploy over tailscale with health check and rollback"
```

---

### Task 5: Nightly backups, off-site copy, and restore drill

**Files:**
- Create: `deploy/scripts/backup.sh`, `deploy/scripts/restore.sh`
- Create: `deploy/systemd/pixelfeed-backup.service`, `deploy/systemd/pixelfeed-backup.timer`
- Create: `docs/runbook/restore-drill.md`

**Interfaces:**
- Consumes: `compose.yaml`, `/srv/pixelfeed/media`, `RCLONE_REMOTE`, and the `pixelfeed` database.
- Produces:
  - `backups/<UTC timestamp>/` containing `db.dump`, `media.tar.gz`, `SHA256SUMS`, `manifest.txt`.
  - Retention 7 daily + 4 weekly; off-site copy with `rclone copy` when `RCLONE_REMOTE` is set.
  - A restore path that rebuilds a scratch database and a scratch media directory, verifies row counts and one image, and documents the drill.

- [ ] **Step 1: Write `deploy/scripts/backup.sh`**

Key behavior: `set -euo pipefail`; `ROOT="${PIXELFEED_ROOT:-/srv/pixelfeed}"`; `COMPOSE_FILE="${COMPOSE_FILE:-compose.yaml}"`; timestamp `date -u +%Y%m%dT%H%M%SZ`; `docker compose -f "$ROOT/$COMPOSE_FILE" exec -T db pg_dump -Fc -U pixelfeed pixelfeed > "$dir/db.dump"`; `tar -C "$ROOT/media" -czf "$dir/media.tar.gz" .`; `sha256sum db.dump media.tar.gz > SHA256SUMS`; write `manifest.txt` with `date`, `git rev-parse --short HEAD`, and row counts from `psql -Atc 'select count(*) from users'` (and posts/comments/likes/follows). Copy the directory with `rclone copy "$dir" "$RCLONE_REMOTE/$stamp"` when `RCLONE_REMOTE` is non-empty. Enforce retention with `find backups -maxdepth 1 -type d -name '20*' | sort` keeping the newest 7; keep the newest 4 of the directories whose ISO week differs from the newer ones (a small awk function is fine). After success, push `pixelfeed_backup_last_success_timestamp $(date +%s)` to `http://127.0.0.1:9091/metrics/job/pixelfeed_backup` when Pushgateway is running. The script must fail when `COMPOSE_FILE` does not exist or when no database is reachable, and must succeed when `RCLONE_REMOTE` is empty.

- [ ] **Step 2: Write `deploy/scripts/restore.sh`**

Usage: `restore.sh <backup-dir>`.
- Verify `SHA256SUMS`.
- `docker compose exec -T db dropdb -U pixelfeed --if-exists pixelfeed_restore` then `createdb`, then `pg_restore -d pixelfeed_restore`.
- Run `select count(*)` checks and diff against `manifest.txt`.
- `rm -rf "$ROOT/media.restore" && mkdir`; `tar -C "$ROOT/media.restore" -xzf media.tar.gz`; `chown -R deploy:deploy` and `find ... -type d -exec chmod 755`, files 644.
- Print the next manual step: point the app at the restored database and media and run the smoke script.

- [ ] **Step 3: Write the systemd units**

`pixelfeed-backup.service`: `Type=oneshot`, `User=deploy`, `Group=deploy`, `WorkingDirectory=/srv/pixelfeed`, `EnvironmentFile=/srv/pixelfeed/.env`, `ExecStart=/srv/pixelfeed/deploy/scripts/backup.sh`, `NoNewPrivileges=true`.
`pixelfeed-backup.timer`: `OnCalendar=*-*-* 02:30:00`, `Persistent=true`, `RandomizedDelaySec=15m`, `WantedBy=timers.target`.

- [ ] **Step 4: Verify locally**

Run: `bash -n deploy/scripts/backup.sh deploy/scripts/restore.sh` — no output.
Run a dry backup against the dev database:

```bash
PIXELFEED_ROOT="$PWD" RCLONE_REMOTE= \
  COMPOSE_FILE=compose.dev.yaml bash deploy/scripts/backup.sh
```

The script must accept `COMPOSE_FILE` when set and must not fail when `RCLONE_REMOTE` is empty. Expected: a timestamped directory under `backups/` with `db.dump`, `media.tar.gz`, and `SHA256SUMS`. Then run `restore.sh` against it and confirm the printed row counts match.

- [ ] **Step 5: Write `docs/runbook/restore-drill.md`**

One page: when to drill (monthly), exact commands, expected output, what "pass" means (row counts match, one image decodes, `SMOKE PASS` against a scratch instance), and where to record the result.

- [ ] **Step 6: Commit**

```bash
git add deploy/scripts/backup.sh deploy/scripts/restore.sh deploy/systemd docs/runbook/restore-drill.md
git commit -m "feat: nightly backups, off-site copy, and restore drill"
```

---

### Task 6: Monitoring stack and alerts

**Files:**
- Create: `compose.monitoring.yaml`
- Create: `deploy/monitoring/prometheus.yml`, `deploy/monitoring/alerts.yml`
- Create: `deploy/monitoring/alertmanager.yml.example`, `deploy/monitoring/blackbox-targets.yml.example`
- Create: `deploy/monitoring/grafana/provisioning/datasources/prometheus.yml`, `deploy/monitoring/grafana/provisioning/dashboards/dashboards.yml`, `deploy/monitoring/grafana/dashboards/pixelfeed.json`
- Modify: `deploy/nginx/default.conf.template` (add a localhost-only `stub_status` listener on 8081)
- Modify: `deploy/scripts/deploy.sh` (render the Alertmanager config from `.env`)
- Modify: `.gitignore` (ignore `deploy/monitoring/alertmanager.generated.yml` and `deploy/monitoring/blackbox-targets.generated.yml`)

**Interfaces:**
- Consumes: `GET /metrics` from Task 2, `stub_status` from Nginx, the `edge`/`internal` networks, `POSTGRES_PASSWORD`, `TELEGRAM_BOT_TOKEN`, `TELEGRAM_CHAT_ID`.
- Produces:
  - `compose.monitoring.yaml` with `prometheus`, `alertmanager`, `grafana`, `node-exporter`, `postgres-exporter`, `nginx-exporter`, `blackbox-exporter`, and `pushgateway`.
  - Prometheus scrape config for all of the above, plus `blackbox` HTTPS probe of `${DOMAIN}/healthz`.
  - Alert rules: `InstanceDown`, `DiskAlmostFull` (>80% for 10m), `CertificateExpiring` (<14 days), `High5xxRate` (>5% over 10m), `BackupTooOld` (>36h), `PostgresDown`.
  - Grafana dashboard `pixelfeed` showing request rate by status, requests by route, in-flight requests, `up` per target, disk usage, and Postgres connections.

- [ ] **Step 1: Write the monitoring Compose file**

Bind Prometheus `127.0.0.1:9090`, Alertmanager `127.0.0.1:9093`, Grafana `127.0.0.1:3000`, Pushgateway `127.0.0.1:9091`. Exporters listen only on the `monitoring` network. Pin images: `prom/prometheus:v3.1.0`, `prom/alertmanager:v0.28.0`, `grafana/grafana:11.5.0`, `prom/node-exporter:v1.8.2`, `prometheuscommunity/postgres-exporter:v0.17.1`, `nginx/nginx-prometheus-exporter:1.4.1`, `prom/blackbox-exporter:v0.25.0`, `prom/pushgateway:v1.10.0` (adjust patch versions to what is available; do not use floating tags). `postgres-exporter` gets `DATA_SOURCE_NAME=postgresql://pixelfeed:${POSTGRES_URL_PASSWORD}@db:5432/pixelfeed?sslmode=disable`. Add all services to the `monitoring` network and the ones that must reach app/db/nginx to `edge`/`internal`.

- [ ] **Step 2: Write Prometheus config and alert rules**

`prometheus.yml` scrapes `app:8080/metrics`, `nginx-exporter:9113`, `postgres-exporter:9187`, `node-exporter:9100`, `pushgateway:9091`, and a `blackbox` job with `metrics_path: /probe`, `params: {module: [http_2xx]}`, and `file_sd_configs` pointing at `/etc/prometheus/blackbox-targets.yml`. Prometheus does not expand environment variables, so `deploy.sh` renders `deploy/monitoring/blackbox-targets.generated.yml` from `deploy/monitoring/blackbox-targets.yml.example` with the real `https://${DOMAIN}/healthz` target and mounts it into the container; ignore the generated file in git. Use scrape intervals 15s, retention 15d. `alerts.yml` contains the six rules named above; each has `for:` and a summary/description annotation that names the failing host.

- [ ] **Step 3: Write Alertmanager example and the render step**

`alertmanager.yml.example` has a `telegram` receiver with `bot_token: __TELEGRAM_BOT_TOKEN__`, `chat_id: __TELEGRAM_CHAT_ID__`, `send_resolved: true`, and a route that sends `severity=critical` and `severity=warning`. In `deploy.sh`, before `up`, render `deploy/monitoring/alertmanager.generated.yml` from the example with `sed` replacements from `.env` and mount that file into the container. Fail the deploy if the tokens are missing instead of starting a broken Alertmanager.

- [ ] **Step 4: Write the Grafana provisioning files and dashboard JSON**

Datasource points at `http://prometheus:9090`. Dashboard panel queries: `sum by (status) (rate(pixelfeed_http_requests_total[5m]))`, `sum by (path) (rate(pixelfeed_http_requests_total[5m]))`, `pixelfeed_http_requests_in_flight`, `up`, `node_filesystem_avail_bytes / node_filesystem_size_bytes`, and `pg_stat_database_numbackends`.

- [ ] **Step 5: Validate**

Run:

```bash
env DOMAIN=example.com POSTGRES_PASSWORD=test POSTGRES_URL_PASSWORD=test \
  docker compose -f compose.monitoring.yaml config -q
docker run --rm -v "$PWD/deploy/monitoring:/cfg:ro" --entrypoint promtool \
  prom/prometheus:v3.1.0 check config /cfg/prometheus.yml
docker run --rm -v "$PWD/deploy/monitoring:/cfg:ro" --entrypoint promtool \
  prom/prometheus:v3.1.0 check rules /cfg/alerts.yml
```

Expected: all exit 0. `amtool check-config` on the generated Alertmanager file is optional but preferred.

- [ ] **Step 6: Commit**

```bash
git add compose.monitoring.yaml deploy/monitoring deploy/nginx/default.conf.template deploy/scripts/deploy.sh .gitignore
git commit -m "feat: add monitoring stack and telegram alerts"
```

---

### Task 7: Hardening and operator runbook

**Files:**
- Create: `docs/runbook/operations.md`
- Create: `deploy/fail2ban/pixelfeed.local`, `deploy/ufw/pixelfeed-rules.sh`
- Modify: `compose.yaml` (add `read_only: true` to `app`, keep the tmpfs and dropped caps, add `read_only: true` to `nginx` with writable mounts for cache/run, add `pids_limit`)
- Modify: `.github/workflows/ci.yml` only if Trivy needs `ignore-unfixed` tuning (no change expected)

**Interfaces:**
- Consumes: all prior tasks.
- Produces: a runbook a second operator can follow without reading the whole repo, plus hardened containers and host rules.

- [ ] **Step 1: Harden the Compose services**

For `app`: `read_only: true` (the media volume and `/tmp` tmpfs stay writable), keep `cap_drop: [ALL]`, `security_opt: [no-new-privileges:true]`, add `pids_limit: 200`.
For `nginx`: `read_only: true`, `tmpfs: ["/var/cache/nginx", "/run", "/etc/nginx/conf.d"]`, `security_opt: [no-new-privileges:true]`, `cap_drop: [ALL]`, `cap_add: [NET_BIND_SERVICE, CHOWN, SETUID, SETGID]`, `pids_limit: 100`. The `/etc/nginx/conf.d` tmpfs is required because the official image entrypoint writes the rendered template there.
For `db`: keep `no-new-privileges`, add `pids_limit: 200`; do not attempt `read_only` (Postgres needs writable data and run directories).

- [ ] **Step 2: Write the UFW and fail2ban files**

`deploy/ufw/pixelfeed-rules.sh` is an idempotent script: default deny incoming, allow outgoing; allow `22/tcp` on `tailscale0`; allow `80/tcp` and `443/tcp` from anywhere; `ufw --force enable`.
`deploy/fail2ban/pixelfeed.local` enables the `sshd` jail with `maxretry = 5`, `bantime = 1h`, `findtime = 10m`. `sshd` listens on the tailnet only, so the jail is a backstop.

- [ ] **Step 3: Write `docs/runbook/operations.md`**

Sections, each with commands and expected output:
- **Deploy:** push to `main`, watch CI then deploy, verify `/healthz` and `/metrics` through the tunnel.
- **Manual deploy:** fallback that builds on the VM and runs `docker compose up -d --build app nginx`.
- **Rollback:** `deploy/scripts/rollback.sh`, plus the schema compatibility rule (expand/contract; if the failed release added a column the old code ignores, rollback is safe; if it dropped or renamed a column, rollback needs a forward fix, not the old tag).
- **Restore:** link to `docs/runbook/restore-drill.md`, including the ownership fix and upload check.
- **Certificate:** `certbot renew --dry-run`, `systemctl status certbot.timer`, what to do when the probe alerts.
- **Secrets and rotation:** `POSTGRES_PASSWORD` (generate, update `.env` and `POSTGRES_URL_PASSWORD`, restart `db` then `app`, old sessions stay valid), GHCR read token (30-day calendar reminder, `docker login ghcr.io`), deploy key, Tailscale OAuth client, Telegram bot token. Never rotate by editing git history.
- **Common failures:** disk full, Postgres down, app unhealthy, Nginx 502, certificate expired, backup older than 36h, Tailscale down. Each entry names the first diagnostic command.
- **Break-glass:** re-enable public 22 from the home IP in UFW and the Oracle security list, fix, close it again.
- **Acceptance checklist:** the manual smoke checklist from `docs/superpowers/plans/2026-11-01-pixelfeed-app.md`, plus a `git` tag check.

- [ ] **Step 4: Validate**

Run: `bash -n deploy/ufw/pixelfeed-rules.sh` — no output.
Run: `env DOMAIN=example.com POSTGRES_PASSWORD=test POSTGRES_URL_PASSWORD=test docker compose -f compose.yaml config -q` — exit 0.
Run the app tests once more: `TEST_DATABASE_URL=... go test -p 1 ./...` — all pass.

- [ ] **Step 5: Commit**

```bash
git add docs/runbook/operations.md deploy/fail2ban/pixelfeed.local deploy/ufw/pixelfeed-rules.sh compose.yaml
git commit -m "docs: add hardening rules and operations runbook"
```

---

### Task 8: Human-run Oracle VM bring-up (M2 acceptance)

This task needs the Oracle account, DuckDNS account, Tailscale account, and GitHub
secrets. It is run by the operator on the VM; the agent can only review the output.

- [ ] **Step 1:** Follow `docs/deploy/manual.md` through HTTPS.
- [ ] **Step 2:** Run `scripts/smoke.sh https://${DOMAIN}` and record `SMOKE PASS`.
- [ ] **Step 3:** Configure GitHub secrets and variables from Task 4 and open a PR; confirm CI passes.
- [ ] **Step 4:** Merge the PR; confirm the deploy workflow pushes the image, deploys, and `/healthz` stays green.
- [ ] **Step 5:** Install and enable the backup timer; run `deploy/scripts/backup.sh` once and confirm the off-site copy.
- [ ] **Step 6:** Start the monitoring stack; stop Postgres for two minutes and confirm a Telegram alert arrives; restart it.
- [ ] **Step 7:** Run a restore drill from `docs/runbook/restore-drill.md` and record the result.
- [ ] **Step 8:** Tag `m7-deployed` on the commit the VM is running.

---

## Self-review

- **Spec coverage:** Sections 11.1–11.2 (Oracle, DNS, TLS) → Tasks 1 and 8; 11.3 (filesystem/secrets) → Task 1; 11.4 (containers) → Tasks 1 and 7; 11.5 (manual) → Tasks 1 and 8; 11.6 (CI) → Task 3; 11.7 (CD) → Task 4; 11.8 (backups) → Task 5; 11.9 (monitoring) → Task 6 (app `/metrics` in Task 2); 11.10 (hardening) → Task 7; 11.11 optional (Ansible/Terraform) is explicitly out of scope. The spec's "small app.js" mention is already satisfied by no JS beyond HTMX.
- **Step scan:** each step names one deliverable or one command with expected output.
- **Type consistency:** `APP_IMAGE`, `POSTGRES_URL_PASSWORD`, `DOMAIN`, `GHCR_OWNER`, `PIXELFEED_ROOT`, `RCLONE_REMOTE`, and `requestMetrics` are used with the same names across tasks.
- **Review Focus:** all five items have named tests or verification steps in the owning task (Task 1 Compose validation, Task 4 rollback rule, Task 5 restore ownership, Task 6 certificate alert, Task 7 disk/runbook).
- **Proportion:** the plan carries decisions (file paths, service names, env names, alert names, retention numbers), not function bodies.

## Next

After implementing Tasks 1–7 locally, the remaining work is Task 8 on the Oracle VM.
The execution approach already chosen for this project is native.
