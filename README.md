# PixelFeed

A small Instagram-like photo feed built as a first DevOps project: Go, server-rendered
HTML, HTMX, and Postgres.

## Prerequisites

- Go 1.27+
- Docker with Compose
- `make`, `curl`

## Local setup

```bash
cp .env.example .env
make db          # Postgres 18 in Docker, with a pixelfeed_test database
make migrate     # apply schema
make run         # http://localhost:8080
```

The app embeds its templates and static files, so there is no frontend build step.

## Tests

```bash
make test              # unit tests; Postgres tests skip without TEST_DATABASE_URL
make test-db           # create pixelfeed_test if the Docker volume is older
make test-integration  # unit + Postgres tests, one package at a time
make lint              # gofmt + go vet
```

Integration tests truncate the test database between tests. Never point
`TEST_DATABASE_URL` at a database you care about.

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
scripts/              local smoke test and DB init
```

## What is not here yet

Deployment to Oracle Cloud, CI/CD, backups, monitoring, and hardening are the next
plan (M2–M7). This repository currently runs locally and in a container only.
