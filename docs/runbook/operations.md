# PixelFeed operations runbook

This is the page to open when something happens. Every section names the
first command to run and what "fixed" looks like.

## Deploy

Push to `main`. The CI workflow tests the code and builds a `linux/arm64`
image tagged `sha <commit>`. The deploy workflow then:

1. joins the tailnet as a `tag:ci` node,
2. SSHes to `deploy@<vm>` over Tailscale,
3. runs `deploy/scripts/deploy.sh sha-<commit>`,
4. polls `https://<domain>/healthz` for 60 s.

Verify afterwards:

```bash
curl -fsS https://<domain>/healthz          # {"status":"ok"}
curl -fsS http://127.0.0.1:9090/metrics      # from the VM, via SSH tunnel
```

## Manual deploy (fallback)

Use this when the pipeline or Tailscale is down and the site needs a fix
without waiting.

```bash
ssh deploy@<vm>
cd /srv/pixelfeed
git pull --ff-only
docker login ghcr.io
docker compose pull app
docker compose run --rm app migrate up
docker compose up -d --no-build app nginx
curl -fsS https://<domain>/healthz
```

## Rollback

```bash
ssh deploy@<vm>
cd /srv/pixelfeed
deploy/scripts/rollback.sh
```

`deploy.sh` records `.current-image` and `.previous-image` on every deploy.
Rollback redeploys `.previous-image`.

### Schema compatibility rule

Migrations must work with both the old binary and the new binary for one
release (expand, then deploy, then contract in a later release). If a
release is rolled back, the database can be a superset of what the old code
expects. A rollback is unsafe only when the migration dropped or renamed a
column the old code still reads; in that case, deploy a forward fix instead
of the old tag.

## Restore

See `docs/runbook/restore-drill.md`. The short version:

```bash
cd /srv/pixelfeed
deploy/scripts/restore.sh backups/<timestamp>
```

Ownership matters. `restore.sh` sets `deploy:deploy` and 755/644 on the
restored media. If media were restored as root, every upload fails with
permission denied even though the data is intact. Verify an upload after
cutover.

## Certificate

Check renewal before it becomes urgent:

```bash
systemctl status certbot.timer
sudo certbot renew --dry-run
```

Prometheus probes certificate expiry and alerts below 14 days. Renewal runs
twice daily through `pixelfeed-certbot-renew.timer`.

## Secrets and rotation

Everything lives in `/srv/pixelfeed/.env` (mode 600). Nothing except
`POSTGRES_PASSWORD`, `POSTGRES_URL_PASSWORD`, `APP_IMAGE_REPO`, and the
monitoring tokens should change there often.

- **Postgres password:** generate a new one, write both `POSTGRES_PASSWORD`
  and the URL-encoded `POSTGRES_URL_PASSWORD`, then
  `docker compose up -d db app`. Existing sessions stay valid.
- **GHCR read token:** fine-grained PAT with `read:packages` only. Rotate
  before expiry, then `docker login ghcr.io`. Put a calendar reminder on the
  box for it.
- **Deploy key:** regenerate, add the new public key to the repository, remove
  the old key.
- **Tailscale OAuth client:** regenerate in the Tailscale admin console and
  update the GitHub `TS_OAUTH_CLIENT_SECRET` secret.
- **Telegram bot token:** revoke in BotFather, create a new bot, update
  `TELEGRAM_BOT_TOKEN` in `.env`.

Never rotate by editing git history. Secrets do not belong in git.

## Common failures

| Symptom | First command | Likely cause |
|---|---|---|
| `502` from Nginx | `docker compose logs app` | app not running or unhealthy; check `/healthz` |
| app unhealthy | `docker compose ps` | database not reachable; check `pg_isready` |
| Postgres down | `docker compose exec db pg_isready` | data volume or memory; check logs |
| disk full | `df -h / && du -sh backups media` | prune `backups/`, then `docker image prune -af --filter "until=168h"` |
| certificate alert | `systemctl status certbot.timer` | renewal failed; check DNS and port 80 |
| backup older than 36 h | `journalctl -u pixelfeed-backup.service` | timer not enabled or rclone failing |
| deploys fail | `journalctl -u tailscaled` | tailnet or OAuth client broken |
| uploads fail with 500 | `docker compose logs app` | media directory permissions; check ownership of `media/` |

For disk space, prune in this order: old backups, then old images, then
anything under `media/` only after confirming it is not referenced by a post.

## Break-glass

If Tailscale or SSH is broken and the site needs attention:

1. In the Oracle security list, temporarily allow TCP 22 from your current
   home IP.
2. In UFW, allow `22/tcp`.
3. Fix the problem.
4. Remove both rules and confirm `sudo ufw status` shows public SSH closed.

The Oracle console is another break-glass path if the VM is unreachable.

## Acceptance checklist

After every deploy or hardening change, confirm:

- [ ] `GET /healthz` returns `{"status":"ok"}`.
- [ ] `SMOKE PASS` from `scripts/smoke.sh https://<domain>`.
- [ ] Signup, upload, like, comment, and follow work in a browser.
- [ ] Public ports are only 80 and 443 (`sudo ufw status`; `nmap` from outside).
- [ ] `docker compose ps` shows `app`, `db`, and `nginx` healthy.
- [ ] The latest backup timestamp is less than 36 hours old.
- [ ] Prometheus shows the app, Postgres, and Nginx targets `up`.

```bash
git tag m7-deployed   # on the commit the VM is running
```
