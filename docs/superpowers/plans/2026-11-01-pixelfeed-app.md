# PixelFeed App (M1) Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** Build the local, fully tested PixelFeed web app — accounts, photo posts, feed, likes, comments, follows, profiles and search — running on Go + Postgres with Docker for the database.

**Architecture:** One Go binary serves server-rendered HTML via `html/template`, with HTMX for small partial updates. Postgres stores all state; uploaded images are validated, re-encoded and written to a local media directory. The app is stateless apart from the database and media volume, so the same container later runs behind Nginx on the Oracle VM.

**Tech Stack:** Go 1.27, stdlib `net/http`, `html/template`, `embed`, Postgres 18, `pgx/v5`, `goose/v3`, `golang.org/x/crypto/bcrypt`, `disintegration/imaging`, `google/uuid`, HTMX 2.x, Docker Compose for the dev database.

**Spec:** `docs/superpowers/specs/2026-11-01-pixelfeed-design.md`

## Global Constraints

- Module path is `pixelfeed`; Go version `1.27`.
- Use stdlib `net/http` routing (Go 1.22+ patterns). No router library, no ORM, no SPA, no Redis, no background worker.
- Postgres is the only datastore. Uploaded media lives under `MEDIA_DIR` (`./data/media` in dev, `/data/media` in the container).
- Public read routes: `/`, landing when logged out, `/explore`, `/search`, `/users/{username}`, `/posts/{id}`, `/media/*`, `/static/*`. Writes, feed, settings and logout require a session.
- CSRF is a double-submit cookie on every non-GET request, including signup and login. Tokens compare with `subtle.ConstantTimeCompare`.
- Passwords: bcrypt cost 12, 8–72 bytes. Sessions: 32 random bytes, only SHA-256 stored, 30-day TTL, HttpOnly, SameSite=Lax, Secure in production.
- Uploads: JPEG/PNG only, max 8 MiB, max 40 megapixels or 8000 px per side. Display max 1440 px long edge, thumbnail 400×400 centre crop, JPEG quality 85. Re-encode to strip EXIF; auto-orient from EXIF.
- Rune-count limits: username 3–30 `[a-z0-9_.]`, display name 1–50, bio ≤160, caption ≤2200, comment 1–1000, alt text ≤500.
- All tests that need Postgres read `TEST_DATABASE_URL`; skip with `t.Skip` when it is unset. Integration tests run with `-p 1` and truncate tables between tests; do not use `t.Parallel` in DB tests because truncation is global.
- Never commit `.env`, `data/`, or secrets. `.env.example` has placeholder values only.
- Every task ends with a commit. Run `gofmt -w` before committing.

## Review Focus

These are the failure modes most likely to bite a real user. Each has a test in the owning task:

1. **Phone photo orientation** — uploading a JPEG with an EXIF orientation tag must produce an upright display image and thumbnail, with metadata stripped.
2. **CSRF before login** — signup and login POSTs without a matching CSRF cookie must be rejected, and must work with it.
3. **Delete authorization** — user B must not be able to delete user A's post, and A's media must remain on disk after B's attempt.
4. **Feed visibility** — the feed must show the viewer's own posts plus followed users' posts, never a stranger's; following must change it on the next request.
5. **Hostile uploads** — text, GIF, SVG, oversized and decompression-bomb inputs must be rejected without leaving files behind.

---

## File Structure

```
pixelfeed/
├── cmd/pixelfeed/main.go              serve/migrate entry point, signal handling
├── internal/config/config.go          env parsing and validation
├── internal/auth/password.go          bcrypt hash/check
├── internal/auth/token.go             session token + SHA-256
├── internal/auth/csrf.go              CSRF token + constant-time compare
├── internal/auth/ratelimit.go         fixed-window limiter with injectable clock
├── internal/media/media.go            decode, orient, resize, store, delete
├── internal/store/store.go            pool, errors, ping
├── internal/store/migrate.go          goose runner + schema version
├── internal/store/models.go           User, Post, Comment, Session
├── internal/store/cursor.go           opaque keyset cursor
├── internal/store/users.go            user + profile queries
├── internal/store/sessions.go         session queries
├── internal/store/posts.go            post + feed + explore queries
├── internal/store/social.go           likes, comments, follows, search
├── internal/testutil/db.go            test database helper (migrate + truncate)
├── internal/web/server.go             Server struct, render helpers, health
├── internal/web/routes.go             route table + middleware chain
├── internal/web/middleware.go         request id, log, recover, CSRF, session, auth
├── internal/web/cookies.go            cookie names/flags per environment
├── internal/web/render.go             embedded template renderer
├── internal/web/view.go               BaseView and page view models
├── internal/web/validate.go           form validation
├── internal/web/handlers_auth.go      signup/login/logout
├── internal/web/handlers_feed.go      home/feed/explore/search
├── internal/web/handlers_posts.go     create/detail/delete
├── internal/web/handlers_profile.go   profile + follow counts
├── internal/web/handlers_social.go    like/comment/follow
├── internal/web/handlers_settings.go  profile edit + avatar
├── migrations/00001_init.sql          schema
├── migrations/embed.go                embedded SQL + LatestVersion
├── templates/*.html                   pages
├── templates/partials/*.html          post card, buttons, comments
├── static/app.css                     hand-written UI
├── static/htmx.min.js                 vendored HTMX
├── static/avatar.svg                  default avatar
├── compose.dev.yaml                   Postgres for local development
├── scripts/init-test-db.sql           create pixelfeed_test on first boot
├── scripts/smoke.sh                   curl smoke test
├── Dockerfile                         multi-stage ARM-ready image
├── .dockerignore
├── .env.example
├── .gitignore
├── Makefile
└── README.md
```

---

### Task 1: Scaffold, config, and dev database

**Files:**
- Create: `go.mod`, `.gitignore`, `.env.example`, `Makefile`, `compose.dev.yaml`, `scripts/init-test-db.sql`, `internal/config/config.go`, `internal/config/config_test.go`, `cmd/pixelfeed/main.go`, `README.md`

**Interfaces:**
- Consumes: nothing.
- Produces:
  - `config.Config{AppEnv, BaseURL, ListenAddr, DatabaseURL, MediaDir string; MaxUploadBytes int64; SessionTTL time.Duration; LogLevel slog.Level; SignupsEnabled bool}`
  - `config.Load() (config.Config, error)`
  - Env names: `APP_ENV`, `BASE_URL`, `LISTEN_ADDR`, `DATABASE_URL`, `MEDIA_DIR`, `MAX_UPLOAD_BYTES`, `SESSION_TTL`, `LOG_LEVEL`, `SIGNUPS_ENABLED`.

- [ ] **Step 1: Initialize the repository and module, then write the failing config tests**

Run: `git init` if this directory is not already a repository. Commit the existing design and plan docs first so code history starts clean:
`git add docs && git commit -m "docs: add PixelFeed design and plan"`.
Run: `go mod init pixelfeed`, then confirm `go.mod` contains `go 1.27`.

`internal/config/config_test.go` (clear every env var the loader reads before each case so the developer's shell cannot leak in):

```go
func TestLoadDefaults(t *testing.T) {
    t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db")
    cfg, err := Load()
    if err != nil { t.Fatal(err) }
    if cfg.ListenAddr != ":8080" { t.Fatalf("listen = %q", cfg.ListenAddr) }
    if cfg.MaxUploadBytes != 8<<20 { t.Fatalf("max upload = %d", cfg.MaxUploadBytes) }
    if cfg.SessionTTL != 720*time.Hour { t.Fatalf("ttl = %v", cfg.SessionTTL) }
    if !cfg.SignupsEnabled { t.Fatal("signups should default on") }
}

func TestLoadRequiresDatabaseURL(t *testing.T) {
    t.Setenv("DATABASE_URL", "")
    if _, err := Load(); err == nil { t.Fatal("want error") }
}

func TestLoadRejectsBadValues(t *testing.T) {
    t.Setenv("DATABASE_URL", "postgres://u:p@localhost:5432/db")
    t.Setenv("APP_ENV", "staging")
    if _, err := Load(); err == nil { t.Fatal("want error for APP_ENV") }
}
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/config -v`
Expected: FAIL because the package does not exist.

- [ ] **Step 3: Implement config**

Create `internal/config/config.go`. Defaults: development, `http://localhost:8080`, `:8080`, `./data/media`, `8388608`, `720h`, `info`, signups true. `DATABASE_URL` required. Validate `APP_ENV` is `development` or `production`, `BASE_URL` parses with scheme http/https, `MAX_UPLOAD_BYTES > 0`, `SESSION_TTL > 0`, log level is one of debug/info/warn/error. Use `slog.Level` for `LogLevel`.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/config -v`
Expected: PASS.

- [ ] **Step 5: Create the scaffold**

Confirm `go.mod` says `go 1.27`.
`.gitignore`: `/bin/`, `/data/`, `.env`, `*.test`, `.DS_Store`.
`.env.example`:

```dotenv
APP_ENV=development
BASE_URL=http://localhost:8080
LISTEN_ADDR=:8080
DATABASE_URL=postgres://pixelfeed:pixelfeed@localhost:5432/pixelfeed?sslmode=disable
TEST_DATABASE_URL=postgres://pixelfeed:pixelfeed@localhost:5432/pixelfeed_test?sslmode=disable
MEDIA_DIR=./data/media
MAX_UPLOAD_BYTES=8388608
SESSION_TTL=720h
LOG_LEVEL=info
SIGNUPS_ENABLED=true
```

`compose.dev.yaml`: Postgres `postgres:18-alpine`, user/password/db `pixelfeed`, port `5432`, named volume `pgdata`, mount `./scripts/init-test-db.sql:/docker-entrypoint-initdb.d/init-test-db.sql:ro`, healthcheck `pg_isready -U pixelfeed -d pixelfeed` every 5 s.

`scripts/init-test-db.sql`: `CREATE DATABASE pixelfeed_test;`

`Makefile` targets: `db` (compose up -d db), `test-db` (`createdb -U pixelfeed pixelfeed_test` inside the container, ignore "already exists"), `migrate`, `run`, `test`, `test-integration` (TEST_DATABASE_URL from `.env`, `go test -p 1 ./...`), `lint` (gofmt check + go vet), `build`, `docker`, `smoke`. `migrate`/`run` load `.env` with `set -a; . ./.env; set +a`.

`cmd/pixelfeed/main.go`: for now, print usage and exit 2. The real wiring lands in Task 7.

`README.md`: prerequisites, `cp .env.example .env`, `make db`, `make migrate`, `make run`, `make test-integration`, project layout. No deploy section yet.

- [ ] **Step 6: Verify the scaffold**

Run: `docker compose -f compose.dev.yaml up -d db`
Expected: container starts; `docker compose -f compose.dev.yaml ps` shows healthy.
Run: `go build ./...`
Expected: success.

- [ ] **Step 7: Commit**

```bash
git add go.mod .gitignore .env.example Makefile compose.dev.yaml scripts/init-test-db.sql internal/config cmd/pixelfeed README.md
git commit -m "chore: scaffold PixelFeed and config"
```

---

### Task 2: Schema, migrations, and store connection

**Files:**
- Create: `migrations/00001_init.sql`, `migrations/embed.go`, `internal/store/store.go`, `internal/store/migrate.go`, `internal/store/schema_test.go`, `internal/testutil/db.go`

**Interfaces:**
- Consumes: `config.DatabaseURL`.
- Produces:
  - `migrations.FS embed.FS`, `migrations.LatestVersion int64 = 1`
  - `store.Open(ctx context.Context, dsn string) (*store.Store, error)`
  - `(*store.Store).Close()`
  - `(*store.Store).Ping(ctx context.Context) error`
  - `store.Migrate(dsn, command string) error` where command is `up`, `down`, or `status`
  - `(*store.Store).SchemaVersion(ctx context.Context) (int64, error)`
  - `store.ErrNotFound`, `store.ErrConflict`, `store.ErrInvalid`
  - `testutil.DB(t *testing.T) *store.Store`

All integration tests under `internal/store` use `package store_test` and import
`pixelfeed/internal/store`; a test in `package store` importing `testutil` would create
an import cycle.

- [ ] **Step 1: Write the failing migration test**

`internal/store/schema_test.go`:

```go
package store_test

func TestMigrateAndSchemaVersion(t *testing.T) {
    dsn := os.Getenv("TEST_DATABASE_URL")
    if dsn == "" { t.Skip("TEST_DATABASE_URL not set") }
    if err := store.Migrate(dsn, "up"); err != nil { t.Fatal(err) }
    s := testutil.DB(t)
    v, err := s.SchemaVersion(context.Background())
    if err != nil { t.Fatal(err) }
    if v != migrations.LatestVersion { t.Fatalf("version = %d", v) }
}
```

- [ ] **Step 2: Run it to verify it fails**

Run: `TEST_DATABASE_URL=... go test ./internal/store -run TestMigrateAndSchemaVersion -v`
Expected: FAIL, undefined symbols.

- [ ] **Step 3: Write the schema**

`migrations/00001_init.sql` with goose markers. Create `citext`, then `users`, `posts`, `likes`, `comments`, `follows`, `sessions` exactly as in the design (section 9). Add indexes `posts(user_id, created_at desc, id desc)`, `posts(created_at desc, id desc)`, `likes(post_id)`, `comments(post_id, created_at)`, `follows(followee_id)`, `sessions(expires_at)`. Down drops in reverse order.

`migrations/embed.go`:

```go
package migrations

import "embed"

//go:embed *.sql
var FS embed.FS

const LatestVersion int64 = 1
```

- [ ] **Step 4: Implement the store skeleton and migration runner**

Run: `go get github.com/jackc/pgx/v5 github.com/pressly/goose/v3`.

`store.go`: `pgxpool` with max 10, min 2, max lifetime 1 h; `Ping`; errors. `migrate.go`: `database/sql` with `pgx/v5/stdlib`, `goose.SetDialect("postgres")`, `goose.SetBaseFS(migrations.FS)`, switch command. `SchemaVersion` reads `max(version_id)` from `goose_db_version` and treats undefined table (`42P01`) as 0.

`testutil/db.go`: skip without `TEST_DATABASE_URL`; run `store.Migrate(dsn, "up")`; open store; `t.Cleanup` close; truncate `sessions, follows, comments, likes, posts, users RESTART IDENTITY CASCADE`; return store.

- [ ] **Step 5: Run the test to verify it passes**

Run: `TEST_DATABASE_URL=postgres://pixelfeed:pixelfeed@localhost:5432/pixelfeed_test?sslmode=disable go test ./internal/store -run TestMigrateAndSchemaVersion -v`
Expected: PASS.

- [ ] **Step 6: Commit**

```bash
git add migrations internal/store internal/testutil
git commit -m "feat: add Postgres schema and migrations"
```

---

### Task 3: Auth primitives, cursor, and validation

**Files:**
- Create: `internal/auth/password.go`, `internal/auth/token.go`, `internal/auth/csrf.go`, `internal/auth/ratelimit.go`, `internal/auth/auth_test.go`, `internal/store/cursor.go`, `internal/store/cursor_test.go`, `internal/web/validate.go`, `internal/web/validate_test.go`

**Interfaces:**
- Consumes: nothing.
- Produces:
  - `auth.HashPassword(password string) (string, error)`
  - `auth.CheckPassword(hash, password string) bool`
  - `auth.NewSessionToken() (token string, hash []byte, err error)`
  - `auth.HashToken(token string) []byte`
  - `auth.NewCSRFToken() (string, error)`
  - `auth.ConstantTimeEqual(a, b string) bool`
  - `auth.NewLimiter(limit int, window time.Duration, now func() time.Time) *auth.Limiter`
  - `(*auth.Limiter).Allow(key string) bool`
  - `store.Cursor{CreatedAt time.Time; ID int64}`
  - `store.EncodeCursor(c store.Cursor) string`
  - `store.DecodeCursor(s string) (store.Cursor, error)`
  - `web.ValidateSignup(username, email, password, displayName string) map[string]string`
  - `web.ValidateProfile(displayName, bio string) map[string]string`
  - `web.ValidatePost(caption, altText string) map[string]string`
  - `web.ValidateComment(body string) map[string]string`
  - `web.ValidUsername`, `web.ValidEmail`

- [ ] **Step 1: Write the failing unit tests**

Cover exactly:

```go
func TestPasswordRoundTrip(t *testing.T) { /* hash != password; Check true; wrong false */ }
func TestPasswordRejectsLongInput(t *testing.T) { /* 73 bytes -> error */ }
func TestSessionTokenHash(t *testing.T) { /* token non-empty; HashToken matches returned hash */ }
func TestCSRFCompare(t *testing.T) { /* equal true; different/near-miss false */ }
func TestLimiterWindow(t *testing.T) { /* fake clock: 2 allowed, third denied, advance window, allowed */ }
func TestCursorRoundTrip(t *testing.T) { /* fixed time + id -> encode -> decode equal */ }
func TestCursorRejectsGarbage(t *testing.T) { /* "nope" -> error */ }
func TestValidateSignup(t *testing.T) { /* valid; bad username; bad email; 7-char password; 73-byte password; empty display */ }
func TestValidateCommentRunes(t *testing.T) { /* 1000 emoji pass; 1001 fail */ }
```

- [ ] **Step 2: Run the tests to verify they fail**

Run: `go test ./internal/auth ./internal/store ./internal/web -run 'Test(Password|Session|CSRF|Limiter|Cursor|Validate)' -v`
Expected: FAIL, undefined symbols.

- [ ] **Step 3: Implement the primitives**

Run: `go get golang.org/x/crypto`.

- bcrypt cost 12; `CheckPassword` returns false on error.
- Token: 32 random bytes, `base64.RawURLEncoding`; hash is SHA-256 of the token string.
- CSRF: 32 random bytes base64url; compare with `subtle.ConstantTimeCompare`.
- Limiter: mutex-protected fixed window keyed by string, injectable clock; delete expired entries when the map grows past 10,000.
- Cursor: `base64.RawURLEncoding` of `RFC3339Nano|id`; empty string returns zero cursor and nil error; invalid returns error.
- Validation: lowercase/normalize before checking; username regex `^[a-z0-9_.]{3,30}$`; email via `net/mail.ParseAddress` and must contain `@`; password 8–72 bytes; display 1–50 runes; bio ≤160; caption ≤2200; alt ≤500; comment 1–1000. Error map keys are `username`, `email`, `password`, `display_name`, `bio`, `caption`, `alt_text`, `body`.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/auth ./internal/store ./internal/web -run 'Test(Password|Session|CSRF|Limiter|Cursor|Validate)' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/auth internal/store/cursor.go internal/store/cursor_test.go internal/web/validate.go internal/web/validate_test.go
git commit -m "feat: add auth primitives, cursor, and validation"
```

---

### Task 4: Users and sessions store

**Files:**
- Create: `internal/store/models.go`, `internal/store/users.go`, `internal/store/sessions.go`, `internal/store/users_test.go`, `internal/store/sessions_test.go`

**Interfaces:**
- Consumes: `store.Open`, `testutil.DB`, errors.
- Produces:
  - `store.User{ID int64; Username, Email, PasswordHash, DisplayName, Bio, AvatarPath string; CreatedAt time.Time}`
  - `store.Session{ID, UserID int64; TokenHash []byte; ExpiresAt time.Time}`
  - `(*store.Store).CreateUser(ctx, username, email, passwordHash, displayName string) (User, error)`
  - `(*store.Store).UserByID(ctx, id int64) (User, error)`
  - `(*store.Store).UserByUsername(ctx, username string) (User, error)`
  - `(*store.Store).UserByEmail(ctx, email string) (User, error)`
  - `(*store.Store).UpdateProfile(ctx, userID int64, displayName, bio string) error`
  - `(*store.Store).SetAvatar(ctx, userID int64, avatarPath string) (oldPath string, err error)`
  - `(*store.Store).CreateSession(ctx, userID int64, tokenHash []byte, expiresAt time.Time, userAgent, ip string) (Session, error)`
  - `(*store.Store).SessionByTokenHash(ctx, tokenHash []byte) (Session, User, error)`
  - `(*store.Store).DeleteSession(ctx, sessionID int64) error`
  - `(*store.Store).DeleteExpiredSessions(ctx) (int64, error)`

- [ ] **Step 1: Write the failing tests**

`users_test.go`: create returns non-zero ID and stored fields; duplicate username and duplicate email return `ErrConflict`; lookups are case-insensitive; unknown returns `ErrNotFound`; profile update persists; `SetAvatar` returns the previous path.

`sessions_test.go`: create then lookup returns session + user; unknown hash returns `ErrNotFound`; delete removes it; expired sessions are returned by delete count and no longer found.

- [ ] **Step 2: Run them to verify they fail**

Run: `TEST_DATABASE_URL=... go test ./internal/store -run 'TestUser|TestSession' -v`
Expected: FAIL, undefined symbols.

- [ ] **Step 3: Implement the queries**

Use parameterized SQL. Map SQLSTATE `23505` to `ErrConflict`; `pgx.ErrNoRows` to `ErrNotFound`. Cast the IP string with `NULLIF($6,'')::inet`. Insert users with `RETURNING` the full row. `SetAvatar` uses a transaction: select old path, update, return. Session lookup joins `users` and returns both.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `TEST_DATABASE_URL=... go test ./internal/store -run 'TestUser|TestSession' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/store/models.go internal/store/users.go internal/store/sessions.go internal/store/users_test.go internal/store/sessions_test.go
git commit -m "feat: add user and session store"
```

---

### Task 5: Media pipeline

**Files:**
- Create: `internal/media/media.go`, `internal/media/media_test.go`

**Interfaces:**
- Consumes: `config.MediaDir`, `config.MaxUploadBytes`.
- Produces:
  - `media.New(dir string, maxBytes int64) *media.Processor`
  - `media.Images{DisplayPath, ThumbPath string}`
  - `(*media.Processor).ProcessPost(src io.ReadSeeker) (media.Images, error)`
  - `(*media.Processor).ProcessAvatar(src io.ReadSeeker) (string, error)`
  - `(*media.Processor).Delete(paths ...string) error`
  - Relative paths are `posts/<uuid>_display.jpg`, `posts/<uuid>_thumb.jpg`, `avatars/<uuid>.jpg`.

- [ ] **Step 1: Write the failing tests**

Create helper functions that produce in-memory JPEG/PNG images. Cover:

```go
func TestProcessPostJPEG(t *testing.T) {
    // 2000x1000 source -> display 1440x720, thumb 400x400, both exist and decode.
    // Assert paths are under posts/ and end in _display.jpg / _thumb.jpg.
}
func TestProcessPostPNG(t *testing.T) { /* PNG accepted and stored as JPEG */ }
func TestProcessPostOrientation(t *testing.T) {
    // Build a 2x1 JPEG, prepend an EXIF APP1 segment whose IFD0 orientation tag
    // (0x0112) is 6, process it, then assert the display is 1x2 and the output
    // bytes do not contain "Exif". This pins the Review Focus phone-photo case.
}
func TestProcessPostRejectsText(t *testing.T) { /* "not an image" -> error; no files */ }
func TestProcessPostRejectsGIF(t *testing.T) { /* GIF header -> error */ }
func TestProcessPostRejectsOversizeDimensions(t *testing.T) {
    // 9000x1 PNG -> error before full decode; no files left.
}
func TestProcessAvatarSquare(t *testing.T) { /* 800x400 -> 400x400 */ }
func TestDeleteRejectsTraversal(t *testing.T) { /* "../etc/passwd" must not delete outside dir */ }
```

The orientation fixture is constructed in the test: insert an APP1 segment (`FF E1`, 2-byte big-endian length, `Exif\0\0`, TIFF header `II` + 42 + offset 8, one IFD0 entry for tag `0x0112`, type 3, count 1, value 6, then a zero next-IFD offset) immediately after the JPEG SOI. This is the only fixture that needs hand-built bytes; keep the helper in the test file.

- [ ] **Step 2: Run them to verify they fail**

Run: `go test ./internal/media -v`
Expected: FAIL, undefined symbols.

- [ ] **Step 3: Implement the processor**

Run: `go get github.com/disintegration/imaging github.com/google/uuid`.

Use `image.DecodeConfig` first (JPEG/PNG registered; reject other formats), check `w*h <= 40_000_000` and `w,h <= 8000`, and reject sources larger than `maxBytes` by seeking to the end and back; then `imaging.Decode(src, imaging.AutoOrientation(true))`. Display: `imaging.Fit(img, 1440, 1440, imaging.Lanczos)`. Thumb: `imaging.Fill(img, 400, 400, imaging.Center, imaging.Lanczos)`. Avatar: `imaging.Fill(img, 400, 400, ...)`. Encode with `imaging.Save(..., imaging.JPEGQuality(85))` to `os.CreateTemp(dir, "upload-*.jpg")` (the `.jpg` suffix matters because `imaging.Save` picks the format from the extension), chmod 0644, fsync, rename. Create dirs 0755. On any failure, remove partial files. `Delete` cleans and joins each path, rejects paths that escape `dir`, ignores `os.IsNotExist`.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `go test ./internal/media -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/media
git commit -m "feat: add image upload processing"
```

---

### Task 6: Posts and social store

**Files:**
- Create: `internal/store/posts.go`, `internal/store/social.go`, `internal/store/posts_test.go`, `internal/store/social_test.go`

**Interfaces:**
- Consumes: users/sessions store, `store.Cursor`, errors.
- Produces:
  - `store.Post{ID, UserID int64; Caption, AltText, ImagePath, ThumbPath string; CreatedAt time.Time; Author User; LikeCount, CommentCount int; LikedByMe bool}`
  - `store.Comment{ID, PostID, UserID int64; Body string; CreatedAt time.Time; Author User}`
  - `(*Store).CreatePost(ctx, userID int64, caption, altText, imagePath, thumbPath string) (int64, error)`
  - `(*Store).PostByID(ctx, postID, viewerID int64) (Post, error)`
  - `(*Store).DeletePost(ctx, postID, userID int64) (imagePath, thumbPath string, err error)`
  - `(*Store).Feed(ctx, viewerID int64, cursor Cursor, limit int) ([]Post, error)`
  - `(*Store).Explore(ctx, viewerID int64, cursor Cursor, limit int) ([]Post, error)`
  - `(*Store).UserPosts(ctx, username string, viewerID int64, cursor Cursor, limit int) ([]Post, error)`
  - `(*Store).ToggleLike(ctx, userID, postID int64) (liked bool, count int, err error)`
  - `(*Store).AddComment(ctx, postID, userID int64, body string) (Comment, error)`
  - `(*Store).Comments(ctx, postID int64, limit int) ([]Comment, error)`
  - `(*Store).ToggleFollow(ctx, followerID, followeeID int64) (following bool, err error)`
  - `(*Store).FollowCounts(ctx, userID int64) (followers, following int, err error)`
  - `(*Store).IsFollowing(ctx, followerID, followeeID int64) (bool, error)`
  - `(*Store).SearchUsers(ctx, q string, limit int) ([]User, error)`

- [ ] **Step 1: Write the failing tests**

Use `testutil.DB`. Create users via `CreateUser` with dummy hashes. Cover:

- `TestCreateAndGetPost`: create, `PostByID` with viewer 0 and viewer A; liked flag.
- `TestFeedVisibility`: A follows B, C posts; A's feed contains A and B posts but not C; newest first; cursor returns the next page.
- `TestExplore`: public viewer sees all posts, newest first.
- `TestUserPosts`: profile grid only that user's posts.
- `TestToggleLike`: first true/count 1, second false/count 0; viewer flag reflects it.
- `TestAddAndListComments`: author joined, oldest first, limit respected.
- `TestToggleFollow`: true then false; counts; self-follow returns `ErrInvalid`.
- `TestDeletePostAuthorization`: owner deletes and gets paths; other user gets `ErrNotFound`.
- `TestSearchUsersEscapesWildcards`: searching `%` does not match everyone; username/display match works.

- [ ] **Step 2: Run them to verify they fail**

Run: `TEST_DATABASE_URL=... go test ./internal/store -run 'Test(CreateAndGetPost|Feed|Explore|UserPosts|ToggleLike|AddAndListComments|ToggleFollow|DeletePost|SearchUsers)' -v`
Expected: FAIL, undefined symbols.

- [ ] **Step 3: Implement the queries**

Shared post select joins `users`, computes like/comment counts with subqueries, and `EXISTS` for `LikedByMe`. Feed filters own posts or followed users. Cursor clause: `(p.created_at, p.id) < ($time, $id)`, ordering `created_at DESC, id DESC`. UserPosts joins on `users.username = $1` (citext). Toggle like/follow in a transaction: delete first; if zero rows, insert; return final state and count. Delete post uses `RETURNING image_path, thumb_path` scoped to `user_id`; no row means `ErrNotFound`. Search escapes `\`, `%`, `_` and uses `ILIKE ... ESCAPE '\'`, limit 20.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `TEST_DATABASE_URL=... go test ./internal/store -run 'Test(CreateAndGetPost|Feed|Explore|UserPosts|ToggleLike|AddAndListComments|ToggleFollow|DeletePost|SearchUsers)' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/store/posts.go internal/store/social.go internal/store/posts_test.go internal/store/social_test.go
git commit -m "feat: add posts, feed, and social store"
```

---

### Task 7: Web server skeleton, middleware, templates, health

**Files:**
- Create: `internal/web/server.go`, `internal/web/routes.go`, `internal/web/middleware.go`, `internal/web/cookies.go`, `internal/web/render.go`, `internal/web/view.go`, `internal/web/server_test.go`, `templates/embed.go`, `templates/layout.html`, `templates/landing.html`, `templates/404.html`, `templates/500.html`, `static/embed.go`, `static/app.css`, `static/htmx.min.js`, `static/avatar.svg`
- Modify: `cmd/pixelfeed/main.go`

**Interfaces:**
- Consumes: config, store, media.
- Produces:
  - `web.New(cfg config.Config, st *store.Store, mp *media.Processor, logger *slog.Logger) (*web.Server, error)`
  - `(*web.Server).Handler() http.Handler`
  - `web.BaseView{Title string; User *store.User; CSRF string; CurrentPath string}`
  - Context helpers `currentUser(r)`, `csrfToken(r)`, `requestID(r)`, `isHTMX(r)`, `clientIP(r)`.
  - `(*Server).render(w, name, data)`, `renderPartial(w, name, data)`, `renderError(w, r, status, title)`, `redirect(w, r, path)`.

- [ ] **Step 1: Write the failing server tests**

`internal/web/server_test.go` with a helper that opens a test store, temp media dir, `config.Config{AppEnv:"development", ...}`, and `httptest.NewServer(s.Handler())`. Cover:

```go
func TestLanding(t *testing.T) { /* GET / -> 200, contains "PixelFeed", has CSRF cookie */ }
func TestHealthz(t *testing.T) { /* GET /healthz -> 200, JSON status ok */ }
func TestSecurityHeaders(t *testing.T) { /* X-Content-Type-Options, Referrer-Policy, X-Frame-Options, CSP */ }
func TestNotFound(t *testing.T) { /* GET /nope -> 404 */ }
func TestStaticAsset(t *testing.T) { /* GET /static/app.css -> 200 text/css */ }
func TestStaticDirectoryListingDisabled(t *testing.T) { /* GET /static/ -> 404 */ }
func TestProdCookieNames(t *testing.T) { /* production -> "__Host-csrf" / "__Host-pixelfeed", Secure true */ }
func TestCSRFRejectsPost(t *testing.T) { /* POST /logout without token -> 403 before auth redirect */ }
```

- [ ] **Step 2: Run them to verify they fail**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'Test(Landing|Healthz|Security|NotFound|Static|ProdCookie|CSRF)' -v`
Expected: FAIL, undefined symbols.

- [ ] **Step 3: Implement the skeleton**

- Templates/static embedded via `//go:embed`; vendored `htmx.min.js` (download 2.x with `curl -fsSL https://unpkg.com/htmx.org@2.0.4/dist/htmx.min.js`).
- Renderer caches one `*template.Template` per page, parsing `layout.html` + page + partials. Template funcs: `mediaURL`, `avatarURL`, `timeAgo`.
- Layout: responsive shell, PixelFeed wordmark, top nav with Explore/Search, avatar/settings/logout when logged in, login/signup when logged out, bottom nav on mobile. Original branding; no Instagram assets.
- Landing: short pitch, example grid placeholders (CSS only), signup/login CTAs.
- CSS: mobile-first, system font stack, max-width feed, card borders, responsive grid, focus-visible states. No external fonts or CDNs.
- Middleware chain (outer to inner): recover → request ID → access log → security headers → CSRF → session → routes. Limit request bodies with `http.MaxBytesReader` to `MaxUploadBytes + 1 MiB`.
- CSRF: set `csrf` cookie (dev) / `__Host-csrf` (prod), HttpOnly, SameSite=Lax, Secure in prod, 30-day max age. On non-GET, accept `X-CSRF-Token` or form `csrf_token`; parse multipart first when needed; reject mismatch with 403.
- Session: `pixelfeed_session` / `__Host-pixelfeed`; hash lookup; expired/unknown clears cookie and continues logged out; DB errors render 500.
- `requireUser` middleware redirects to `/login?next=` with a validated local path.
- Health: ping DB with 2 s timeout; 200 `{"status":"ok"}` or 503.
- Static/media file servers with directory listings disabled.
- `cmd/pixelfeed/main.go`: `serve` builds config/logger/store/media/server and runs `http.Server` with timeouts and graceful shutdown; `migrate up|down|status` calls `store.Migrate`; startup refuses to serve if `SchemaVersion < migrations.LatestVersion`.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'Test(Landing|Healthz|Security|NotFound|Static|ProdCookie|CSRF)' -v`
Expected: PASS.

- [ ] **Step 5: Run the binary once**

Run: `cp .env.example .env`, `make db`, `make migrate`, `make run`, then `curl -i http://localhost:8080/healthz`.
Expected: HTTP 200 with `{"status":"ok"}`.

- [ ] **Step 6: Commit**

```bash
git add internal/web cmd/pixelfeed templates static
git commit -m "feat: add web server, middleware, and base templates"
```

---

### Task 8: Signup, login, and logout

**Files:**
- Create: `internal/web/handlers_auth.go`, `templates/login.html`, `templates/signup.html`, `internal/web/handlers_auth_test.go`
- Modify: `internal/web/routes.go`, `internal/web/view.go`

**Interfaces:**
- Consumes: config, store users/sessions, auth, validation, cookies, render.
- Produces:
  - Routes: `GET/POST /signup`, `GET/POST /login`, `POST /logout`.
  - `(*Server).startSession(w, r, userID) error`, `(*Server).clearSession(w, r)`.
  - View models `loginView`, `signupView` with `BaseView`, `Errors map[string]string`, `Values map[string]string`.
  - Server fields `loginLimiter` and `signupLimiter` (10/min per IP) and `actionLimiter` (30/min per user, used from Task 10 onward).

- [ ] **Step 1: Write the failing auth handler tests**

Use a client with a cookie jar. Helper `getCSRF(t, client, baseURL)` reads the CSRF cookie after `GET /signup` or `/login`. Cover:

```go
func TestSignupCreatesSession(t *testing.T) {
    // GET /signup -> 200; POST form with matching csrf -> 303 to /; session cookie set; user in DB.
}
func TestSignupRejectsMissingCSRF(t *testing.T) { /* POST without token -> 403; no user */ }
func TestSignupValidation(t *testing.T) { /* short password, bad username, duplicate username -> 200 with error; no session */ }
func TestSignupDisabled(t *testing.T) { /* cfg.SignupsEnabled=false -> 403 */ }
func TestSignupRateLimit(t *testing.T) { /* 11th signup attempt -> 429 */ }
func TestLoginWrongPasswordIsGeneric(t *testing.T) { /* 200, "Invalid username or password", no session */ }
func TestLoginRateLimit(t *testing.T) { /* 11th attempt -> 429 */ }
func TestLogoutClearsSession(t *testing.T) { /* POST with csrf -> 303; old cookie no longer authenticates */ }
func TestLoginNextIsLocalOnly(t *testing.T) { /* next=https://evil.example -> redirect / */ }
```

- [ ] **Step 2: Run them to verify they fail**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'TestSignup|TestLogin|TestLogout' -v`
Expected: FAIL.

- [ ] **Step 3: Implement auth handlers and templates**

- Signup: check the signup limiter per `clientIP` (10/min, 429 when exceeded); normalize username/email to lowercase, trim display name; check `SignupsEnabled`; validate; hash password; create user; map `ErrConflict` to the correct field error; start session; redirect `/`.
- Login: rate limit per `clientIP` (10/min); find by username; always run bcrypt against a dummy hash when not found; generic error; start session; delete expired sessions opportunistically; redirect to validated `next` or `/`.
- Start session: `auth.NewSessionToken`, `store.CreateSession` with user agent and IP, set cookie with TTL.
- Logout: delete session, clear cookie, redirect `/`.
- Templates: accessible labels, autocomplete attributes (`username`, `current-password`, `new-password`), inline errors, CSRF hidden field, link between login/signup.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'TestSignup|TestLogin|TestLogout' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/web/handlers_auth.go internal/web/handlers_auth_test.go internal/web/routes.go internal/web/view.go templates/login.html templates/signup.html
git commit -m "feat: add signup, login, and logout"
```

---

### Task 9: Feed, explore, search, and profile reads

**Files:**
- Create: `internal/web/handlers_feed.go`, `internal/web/handlers_profile.go`, `templates/feed.html`, `templates/explore.html`, `templates/search.html`, `templates/profile.html`, `templates/partials/post_card.html`, `internal/web/handlers_feed_test.go`
- Modify: `internal/web/routes.go`, `internal/web/view.go`

**Interfaces:**
- Consumes: posts/social store, media URLs, render.
- Produces:
  - Routes: `GET /` (landing or feed), `GET /explore`, `GET /search?q=`, `GET /users/{username}`.
  - View models `feedView{BaseView; Posts []store.Post; NextCursor string}`, `profileView{BaseView; Profile store.User; Posts []store.Post; Followers, Following int; IsFollowing bool; NextCursor string}`, `searchView{BaseView; Query string; Users []store.User}`.

- [ ] **Step 1: Write the failing page tests**

Cover:

```go
func TestHomeLoggedOutShowsLanding(t *testing.T) { /* GET / -> 200, "Sign up", no feed */ }
func TestHomeLoggedInShowsFollowingFeed(t *testing.T) {
    // A follows B; B and C post. GET / as A -> 200 contains B's caption, not C's.
}
func TestExploreIsPublic(t *testing.T) { /* logged out GET /explore -> 200 contains posts */ }
func TestSearchUsers(t *testing.T) { /* q=ali finds alice; q=% finds nobody special */ }
func TestProfile(t *testing.T) { /* GET /users/alice -> 200, display name, post count, follower count */ }
func TestProfileNotFound(t *testing.T) { /* 404 */ }
func TestFeedPagination(t *testing.T) { /* 21 posts -> 20 cards + next cursor; second page has 1 */ }
```

- [ ] **Step 2: Run them to verify they fail**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'Test(Home|Explore|Search|Profile|FeedPagination)' -v`
Expected: FAIL.

- [ ] **Step 3: Implement the pages**

- Fetch `limit+1` (21), trim to 20, set `NextCursor` from the last visible post when 21 were returned.
- Decode cursor from `?cursor=`; invalid cursor renders 400 (or ignores and starts from the top — choose 400 with a friendly page).
- Post card partial: author avatar/username, image `loading="lazy"`, alt text, caption, like button placeholder (Task 11), comment count, timestamp.
- Profile: avatar, display name, @username, bio, follower/following counts, follow button placeholder, 3-column post grid (thumbnails), empty state.
- Search: form + result list with avatars and display names.
- Feed/explore: responsive single column, empty state with "Find people" link.
- All user content escaped by `html/template`; never `template.HTML` for user data.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'Test(Home|Explore|Search|Profile|FeedPagination)' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/web/handlers_feed.go internal/web/handlers_profile.go internal/web/handlers_feed_test.go internal/web/routes.go internal/web/view.go templates/feed.html templates/explore.html templates/search.html templates/profile.html templates/partials/post_card.html
git commit -m "feat: add feed, explore, search, and profiles"
```

---

### Task 10: Create, view, and delete posts

**Files:**
- Create: `internal/web/handlers_posts.go`, `templates/new_post.html`, `templates/post.html`, `templates/partials/comment.html`, `internal/web/handlers_posts_test.go`
- Modify: `internal/web/routes.go`, `internal/web/view.go`, `templates/partials/post_card.html`

**Interfaces:**
- Consumes: media processor, posts store, auth.
- Produces:
  - Routes: `GET/POST /posts/new`, `GET /posts/{id}`, `POST /posts/{id}/delete`.
  - View models `newPostView{BaseView; Errors map[string]string; Values map[string]string}`, `postView{BaseView; Post store.Post; Comments []store.Comment}`.

- [ ] **Step 1: Write the failing post tests**

Cover:

```go
func TestNewPostRequiresLogin(t *testing.T) { /* GET /posts/new -> 303 /login */ }
func TestCreatePost(t *testing.T) {
    // multipart: valid 200x200 JPEG, caption, alt, csrf -> 303 /posts/{id};
    // DB row exists; display and thumb files exist.
}
func TestCreatePostRejectsText(t *testing.T) { /* file "not an image" -> 200 error; no row; no files */ }
func TestCreatePostRejectsLargeFile(t *testing.T) { /* > 8 MiB -> error */ }
func TestCreatePostRateLimit(t *testing.T) { /* 31st post in a minute -> 429, no row */ }
func TestPostDetailIsPublic(t *testing.T) { /* GET /posts/{id} -> 200 contains caption and author */ }
func TestDeletePostOwner(t *testing.T) { /* owner POST -> 303; row and files gone */ }
func TestDeletePostOtherUserForbidden(t *testing.T) {
    // B POSTs A's post delete -> 404; row and files remain.
}
```

- [ ] **Step 2: Run them to verify they fail**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'Test(NewPost|CreatePost|PostDetail|DeletePost)' -v`
Expected: FAIL.

- [ ] **Step 3: Implement post handlers and templates**

- POST: check `actionLimiter.Allow("post:"+user.Username)` (30/min; 429 when exceeded), then `ParseMultipartForm`, read `image`, `caption`, `alt_text`; validate; `media.ProcessPost`; `store.CreatePost`; on DB error delete the new files; redirect `/posts/{id}`.
- GET new: file input `accept="image/jpeg,image/png"`, caption textarea with counter, alt text field, error messages.
- Detail: large image, author, caption, alt text, like button placeholder, comments section placeholder (Task 11), delete button for the owner.
- Delete: auth, `store.DeletePost`; on success `media.Delete` both paths (best effort) and redirect to the owner's profile; `ErrNotFound` renders 404, so another user cannot tell whether it exists.
- Post card: link image and caption to detail.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'Test(NewPost|CreatePost|PostDetail|DeletePost)' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/web/handlers_posts.go internal/web/handlers_posts_test.go internal/web/routes.go internal/web/view.go templates/new_post.html templates/post.html templates/partials/comment.html templates/partials/post_card.html
git commit -m "feat: add photo post create, detail, and delete"
```

---

### Task 11: Likes, comments, and follows with HTMX

**Files:**
- Create: `internal/web/handlers_social.go`, `templates/partials/like_button.html`, `templates/partials/follow_button.html`, `templates/partials/comments.html`, `internal/web/handlers_social_test.go`
- Modify: `internal/web/routes.go`, `internal/web/view.go`, `templates/partials/post_card.html`, `templates/post.html`, `templates/profile.html`

**Interfaces:**
- Consumes: social store, auth, render partials.
- Produces:
  - Routes: `POST /posts/{id}/like`, `POST /posts/{id}/comments`, `POST /users/{username}/follow`.
  - Partial view models `likeButton{PostID int64; Liked bool; Count int; CSRF string}`, `followButton{Username string; Following bool; CSRF string}`, `commentsView{BaseView; PostID int64; Comments []store.Comment}`.

- [ ] **Step 1: Write the failing social tests**

Cover:

```go
func TestLikeToggleHTMX(t *testing.T) {
    // POST with HX-Request: true -> 200 partial, count 1, "Liked" state;
    // second POST -> count 0.
}
func TestLikeRequiresLogin(t *testing.T) { /* POST logged out -> 303 login; no like row */ }
func TestCommentHTMX(t *testing.T) { /* valid body -> 200 comments partial containing body + empty form */ }
func TestCommentValidation(t *testing.T) { /* empty and 1001 chars -> 200 error, no row */ }
func TestCommentRateLimit(t *testing.T) { /* 31st comment in a minute -> 429, no row */ }
func TestFollowToggleHTMX(t *testing.T) { /* A follows B -> button "Following"; counts update; second -> "Follow" */ }
func TestFollowSelfRejected(t *testing.T) { /* 400 */ }
func TestSocialCSRF(t *testing.T) { /* missing token -> 403, no state change */ }
```

- [ ] **Step 2: Run them to verify they fail**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'Test(Like|Comment|Follow|Social)' -v`
Expected: FAIL.

- [ ] **Step 3: Implement the HTMX endpoints**

- Like: toggle; if `HX-Request: true`, render `like_button` with the new state; else redirect back to a safe local `Referer` or `/`.
- Comment: check `actionLimiter.Allow("comment:"+user.Username)` (30/min; 429 when exceeded); validate; add; if HTMX, reload the latest 100 comments and render `comments` (includes the form with an empty textarea, so it resets); else redirect `/posts/{id}#comments`. Comment pagination is deferred; the page shows the latest 100 oldest-first.
- Follow: resolve target user by username; reject self with 400; toggle; if HTMX render `follow_button`; else redirect profile.
- Partials use `hx-post`, `hx-target="this"`, `hx-swap="outerHTML"` for buttons; comments use `hx-target="#comments"`. Forms include CSRF hidden fields; the layout body sets `hx-headers='{"X-CSRF-Token":"..."}'`.
- Buttons have accessible labels and work without JS as normal form POSTs.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'Test(Like|Comment|Follow|Social)' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/web/handlers_social.go internal/web/handlers_social_test.go internal/web/routes.go internal/web/view.go templates/partials/like_button.html templates/partials/follow_button.html templates/partials/comments.html templates/partials/post_card.html templates/post.html templates/profile.html
git commit -m "feat: add likes, comments, and follows with HTMX"
```

---

### Task 12: Settings, profile edit, and avatar

**Files:**
- Create: `internal/web/handlers_settings.go`, `templates/settings.html`, `internal/web/handlers_settings_test.go`
- Modify: `internal/web/routes.go`, `internal/web/view.go`

**Interfaces:**
- Consumes: users store, media processor, auth.
- Produces:
  - Routes: `GET/POST /settings/profile`, `POST /settings/avatar`.
  - View model `settingsView{BaseView; Errors map[string]string; Values map[string]string}`.

- [ ] **Step 1: Write the failing settings tests**

Cover:

```go
func TestSettingsRequiresLogin(t *testing.T) { /* GET -> 303 login */ }
func TestUpdateProfile(t *testing.T) { /* display name + bio persist; 303 settings */ }
func TestUpdateProfileValidation(t *testing.T) { /* empty display name / 161-rune bio -> 200 error */ }
func TestAvatarUpload(t *testing.T) { /* valid JPEG -> 303; user avatar_path set; file exists */ }
func TestAvatarReplacesOldFile(t *testing.T) { /* second upload deletes the first file */ }
func TestAvatarRejectsText(t *testing.T) { /* 200 error; old avatar remains */ }
```

- [ ] **Step 2: Run them to verify they fail**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'TestSettings|TestUpdateProfile|TestAvatar' -v`
Expected: FAIL.

- [ ] **Step 3: Implement settings**

- GET: current values, avatar preview, file input, bio counter.
- POST profile: validate; update; redirect `/settings/profile`.
- POST avatar: process; `SetAvatar` returns old path; delete old (best effort); redirect. On error render the form with a message and keep the old avatar.
- Avatar URL helper returns `/static/avatar.svg` when empty.

- [ ] **Step 4: Run the tests to verify they pass**

Run: `TEST_DATABASE_URL=... go test ./internal/web -run 'TestSettings|TestUpdateProfile|TestAvatar' -v`
Expected: PASS.

- [ ] **Step 5: Commit**

```bash
git add internal/web/handlers_settings.go internal/web/handlers_settings_test.go internal/web/routes.go internal/web/view.go templates/settings.html
git commit -m "feat: add profile settings and avatar upload"
```

---

### Task 13: Dockerfile, smoke script, and README

**Files:**
- Create: `Dockerfile`, `.dockerignore`, `scripts/smoke.sh`
- Modify: `Makefile`, `README.md`

**Interfaces:**
- Consumes: all prior tasks.
- Produces:
  - A container image running `/app/pixelfeed serve` as UID 1000.
  - `scripts/smoke.sh <base-url>` exits non-zero on failure.
  - `make docker`, `make smoke`.

- [ ] **Step 1: Add the Dockerfile**

Multi-stage: `golang:1.27-alpine` build with `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/pixelfeed ./cmd/pixelfeed`; runtime `alpine:3.22` with `ca-certificates`, `tzdata`, a non-root user UID/GID 1000, `WORKDIR /app`, copy binary, `EXPOSE 8080`, `USER 1000:1000`, entrypoint `["/app/pixelfeed"]`, default command `["serve"]`.

`.dockerignore`: `.git`, `bin`, `data`, `.env`, `docs`, `README.md`, `*.test`.

- [ ] **Step 2: Build and verify the image**

Run: `docker build -t pixelfeed:test .`
Expected: success.
Run: `docker run --rm --network host -e DATABASE_URL=postgres://pixelfeed:pixelfeed@localhost:5432/pixelfeed?sslmode=disable pixelfeed:test migrate status`.
Expected: prints goose status, exits 0.

- [ ] **Step 3: Write the smoke script**

`scripts/smoke.sh`:
- Requires `base-url` argument and `curl`.
- `GET /healthz` must return 200.
- Use a temp cookie jar; GET `/signup`; extract the `csrf` cookie value; generate a 1×1 PNG with `base64 -d`.
- POST `/signup` (unique username based on `date +%s`), expect 303.
- POST `/posts/new` multipart with the PNG, caption, alt text, CSRF, expect 303.
- GET `/explore` and the new post URL, expect 200.
- Print PASS/FAIL and clean up the temp dir.

- [ ] **Step 4: Run the smoke test against a local server**

Run: `cp .env.example .env`, `make db`, `make migrate`, then in another shell `make run`, then `scripts/smoke.sh http://localhost:8080`.
Expected: `SMOKE PASS`.

- [ ] **Step 5: Update README**

Add: architecture summary, local setup, env table, make targets, how to run tests (unit vs integration), test database creation, smoke script, and a "what is not here yet" note pointing to the deployment plan (M2–M7).

- [ ] **Step 6: Commit**

```bash
git add Dockerfile .dockerignore scripts/smoke.sh Makefile README.md
git commit -m "chore: add container image, smoke test, and docs"
```

---

### Task 14: Full verification

**Files:** none (verification only).

- [ ] **Step 1: Run formatting and vet**

Run: `gofmt -l .`
Expected: no output.
Run: `go vet ./...`
Expected: no output.

- [ ] **Step 2: Run the full test suite against Postgres**

Run: `docker compose -f compose.dev.yaml up -d db`, `make test-db` (creates `pixelfeed_test` if missing), then:
`TEST_DATABASE_URL=postgres://pixelfeed:pixelfeed@localhost:5432/pixelfeed_test?sslmode=disable go test -p 1 ./...`
Expected: all packages PASS, integration tests not skipped.

- [ ] **Step 3: Run the unit-only suite**

Run: `go test ./...`
Expected: PASS (integration tests skip without `TEST_DATABASE_URL`).

- [ ] **Step 4: Build and smoke**

Run: `go build -o bin/pixelfeed ./cmd/pixelfeed`, `docker build -t pixelfeed:test .`, start the app, `scripts/smoke.sh http://localhost:8080`.
Expected: build success, `SMOKE PASS`.

- [ ] **Step 5: Manual browser checklist**

At 375 px and 1280 px: landing, signup, login, feed, explore, search, profile, post detail, new post, like, comment, follow, settings, avatar, delete post, 404. Check keyboard focus, image alt text, and that forms still work with JavaScript disabled (buttons POST and redirect).

- [ ] **Step 6: Commit any fixes and tag**

```bash
git add -A
git commit -m "test: complete M1 verification"
git tag m1-local-app
```

---

## M2–M7 (deployment) plan is separate

This plan stops at a working local app and container. The Oracle VM, Tailscale, Nginx, Certbot, CI/CD, backups and monitoring are a second plan (`docs/superpowers/plans/2026-11-01-pixelfeed-deploy.md`) written after M1 is verified, because they depend on the app's final image and compose file.
