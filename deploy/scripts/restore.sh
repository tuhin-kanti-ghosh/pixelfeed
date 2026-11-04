#!/usr/bin/env bash
set -euo pipefail

# Usage: restore.sh <backup-dir>
# Verifies checksums, restores the database into pixelfeed_restore and media
# into media.restore, and prints the manual cutover step.
ROOT="${PIXELFEED_ROOT:-/srv/pixelfeed}"
COMPOSE_FILE="${COMPOSE_FILE:-$ROOT/compose.yaml}"
BACKUP_DIR="${1:?usage: restore.sh <backup-dir>}"

cd "$ROOT"

if [ ! -d "$BACKUP_DIR" ]; then
  echo "restore: backup directory not found: $BACKUP_DIR" >&2
  exit 1
fi
if [ ! -f "$BACKUP_DIR/db.dump" ] || [ ! -f "$BACKUP_DIR/media.tar.gz" ] || [ ! -f "$BACKUP_DIR/SHA256SUMS" ]; then
  echo "restore: $BACKUP_DIR is missing db.dump, media.tar.gz, or SHA256SUMS" >&2
  exit 1
fi

# Verify checksums.
( cd "$BACKUP_DIR" && sha256sum -c SHA256SUMS )

# Restore the database into a scratch database.
docker compose -f "$COMPOSE_FILE" exec -T db dropdb -U pixelfeed --if-exists pixelfeed_restore
docker compose -f "$COMPOSE_FILE" exec -T db createdb -U pixelfeed pixelfeed_restore
# pg_restore runs inside the db container, so stream the dump through stdin
# instead of mounting a host path.
docker compose -f "$COMPOSE_FILE" exec -T db pg_restore -U pixelfeed -d pixelfeed_restore < "$ROOT/$BACKUP_DIR/db.dump"

# Row-count check against the manifest.
while IFS=: read -r key value; do
  table="${key%_count}"
  [ -n "$table" ] || continue
  case "$table" in users|posts|comments|likes|follows|sessions) ;; *) continue ;; esac
  restored="$(docker compose -f "$COMPOSE_FILE" exec -T db psql -U pixelfeed -d pixelfeed_restore -Atc "select count(*) from $table")"
  printf '%s: expected %s, restored %s\n' "$table" "$(echo "$value" | tr -d ' ')" "$restored"
done < "$BACKUP_DIR/manifest.txt"

# Restore media into a scratch directory and fix ownership.
rm -rf "$ROOT/media.restore"
mkdir -p "$ROOT/media.restore"
tar -C "$ROOT/media.restore" -xzf "$BACKUP_DIR/media.tar.gz"
if [ "$(id -u)" = "0" ]; then
  chown -R deploy:deploy "$ROOT/media.restore"
fi
find "$ROOT/media.restore" -type d -exec chmod 755 {} +
find "$ROOT/media.restore" -type f -exec chmod 644 {} +

echo "Restore verification complete."
echo "Cut over by pointing the app at pixelfeed_restore and the restored media, then run scripts/smoke.sh."
