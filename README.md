# PixelFeed

A small Instagram-like photo feed built as a first DevOps project: Go, server-rendered
HTML, HTMX, and Postgres.

## Architecture

- One Go binary serves HTML, handles sessions, uploads images, and talks to Postgres
  over `pgx`. Templates and static assets are embedded with `go:embed`; there is no
  frontend build step.
- HTMX swaps small partials for likes, comments, and follows. The same forms work
  without JavaScript as normal POST-and-redirect forms.
- Postgres stores users, sessions, posts, likes, comments, and follows. Schema changes
  live in `migrations/` and run through goose.
- Uploaded photos are resized on the way in (1440 px display, 400×400 thumbnail,
  JPEG, EXIF stripped) and stored on disk under `MEDIA_DIR`.
- Read-only pages (explore, profiles, post detail, search) are public. The feed,
  settings, uploads, likes, comments, and follows require a session.
- The production shape is Docker Compose (Nginx + app + Postgres) on an Oracle Cloud
  Always Free VM. That is the M2–M7 deployment plan.

## Prerequisites

- Go 1.27+
- Docker with Compose (or Podman with the Docker socket exposed)
- `make`, `curl`

## Local setup

```bash
cp .env.example .env
make db          # Postgres 18 in a container, with a pixelfeed_test database
make migrate     # apply schema
make run         # http://localhost:8080
```

`make db` starts only the database. The app runs on the host during development.

## Environment

| Variable | Default | Purpose |
|---|---|---|
| `APP_ENV` | `development` | `development` or `production`; production uses `__Host-` cookie names and Secure cookies |
| `BASE_URL` | `http://localhost:8080` | Public base URL |
| `LISTEN_ADDR` | `:8080` | HTTP listen address |
| `DATABASE_URL` | required | Postgres connection string |
| `TEST_DATABASE_URL` | from `.env.example` | Test database; integration tests truncate it |
| `MEDIA_DIR` | `./data/media` | Uploaded image directory |
| `MAX_UPLOAD_BYTES` | `8388608` | Upload size limit in bytes |
| `SESSION_TTL` | `720h` | Session lifetime |
| `LOG_LEVEL` | `info` | `debug`, `info`, `warn`, or `error` |
| `SIGNUPS_ENABLED` | `true` | Set `false` to close signups |

## Tests

```bash
make test              # unit tests; Postgres tests skip without TEST_DATABASE_URL
make test-db           # create pixelfeed_test if the Docker volume predates it
make test-integration  # unit + Postgres tests, one package at a time
make lint              # gofmt + go vet
```

`make test` runs fast tests and skips packages that need Postgres. Integration tests
run with `-p 1` because they share and truncate one test database. Never point
`TEST_DATABASE_URL` at a database you care about.

To create the test database manually:

```bash
docker compose -f compose.dev.yaml exec -T db createdb -U pixelfeed pixelfeed_test
```

## Container and smoke test

```bash
make docker                              # build pixelfeed:local
make smoke                               # against http://localhost:8080
make smoke BASE_URL=https://example.com  # against any running instance
```

`scripts/smoke.sh <base-url>` checks `/healthz`, signs up a unique user, uploads a
1×1 PNG through the real multipart flow, and reads the new post back. It exits
non-zero on the first failed step.

Run the image by hand:

```bash
docker build -t pixelfeed:test .
docker run --rm --network host \
  -e DATABASE_URL='postgres://pixelfeed:pixelfeed@localhost:5432/pixelfeed?sslmode=disable' \
  pixelfeed:test migrate status
```

The image runs as UID/GID 1000 and expects `DATABASE_URL` (and usually a mounted
`MEDIA_DIR`) at runtime.

## Layout

```
cmd/pixelfeed/        serve and migrate entry point
internal/config/      environment parsing
internal/auth/        passwords, tokens, CSRF, rate limiting
internal/media/       decode, orient, resize, store images
internal/store/       pgx queries and models
internal/web/         handlers, middleware, renderer
migrations/           goose SQL
templates/            layouts, pages, partials
static/               CSS, HTMX, avatar
scripts/              smoke test and DB init
```

## What is not here yet

Deployment to Oracle Cloud, CI/CD, backups, monitoring, and hardening are the next
plan (M2–M7). This repository currently runs locally and in a container only.

Deliberately out of scope for v1: email verification, password reset, direct
messages, stories, notifications, a SPA, an ORM, Redis, background workers,
Kubernetes, comment deletion, post editing, private profiles, and feed pagination
past the first 20 posts plus "older photos".
