#!/usr/bin/env bash
set -euo pipefail

# Usage: backup.sh
# Creates backups/<UTC timestamp>/{db.dump,media.tar.gz,SHA256SUMS,manifest.txt},
# copies it off-site with rclone when RCLONE_REMOTE is set, and keeps 7 daily +
# 4 weekly copies.
ROOT="${PIXELFEED_ROOT:-/srv/pixelfeed}"
COMPOSE_FILE="${COMPOSE_FILE:-$ROOT/compose.yaml}"
cd "$ROOT"

if [ ! -f "$COMPOSE_FILE" ]; then
  echo "backup: compose file not found: $COMPOSE_FILE" >&2
  exit 1
fi

# Load .env values (RCLONE_REMOTE) when present.
if [ -f "$ROOT/.env" ]; then
  set -a
  # shellcheck disable=SC1091
  . "$ROOT/.env"
  set +a
fi

# A name-only COMPOSE_FILE is resolved against the repo root we are in.
REQUIRED=()
if [ -f "$COMPOSE_FILE" ]; then
  REQUIRED+=("$COMPOSE_FILE")
else
  echo "backup: compose file not found: $COMPOSE_FILE" >&2
  exit 1
fi

stamp="$(date -u +%Y%m%dT%H%M%SZ)"
dir="backups/$stamp"
mkdir -p "$dir"

# Dump the database.
docker compose -f "$COMPOSE_FILE" exec -T db pg_dump -Fc -U pixelfeed pixelfeed > "$dir/db.dump"

# Archive uploaded media.
if [ ! -d "$ROOT/media" ]; then
  mkdir -p "$ROOT/media"
fi
tar -C "$ROOT/media" -czf "$dir/media.tar.gz" .

# Manifest with the run context and row counts.
{
  echo "created_at: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
  echo "git_head: $(git rev-parse --short HEAD 2>/dev/null || echo unknown)"
  for table in users posts comments likes follows sessions; do
    count="$(docker compose -f "$COMPOSE_FILE" exec -T db psql -U pixelfeed -d pixelfeed -Atc "select count(*) from $table" 2>/dev/null || echo unknown)"
    echo "${table}_count: ${count}"
  done
} > "$dir/manifest.txt"

( cd "$dir" && sha256sum db.dump media.tar.gz > SHA256SUMS )

# Off-site copy.
if [ -n "${RCLONE_REMOTE:-}" ]; then
  rclone copy "$dir" "${RCLONE_REMOTE%/}/$stamp"
fi

# Retention: keep the newest 7 daily, plus the newest 4 whose ISO week is distinct.
newest7="$(find "$ROOT/backups" -mindepth 1 -maxdepth 1 -type d -name '20*' | sort -r | head -n 7)"
weekly=""
week_seen=""
for d in $(find "$ROOT/backups" -mindepth 1 -maxdepth 1 -type d -name '20*' | sort -r); do
  stamp_iso="$(basename "$d")"
  year="${stamp_iso:0:4}"
  month="${stamp_iso:5:2}"
  day="${stamp_iso:7:2}"
  week="$(date -u -d "$year-$month-$day" +%V 2>/dev/null || echo "$month-$day")"
  case " $week_seen " in
    *" $week "*) ;;
    *)
      week_seen="$week_seen $week"
      weekly="$weekly $d"
      ;;
  esac
done
weekly_best="$(printf '%s' "$weekly" | tr ' ' '\n' | grep . | head -n 4 || true)"
keep_list="$(printf '%s\n%s\n' "$newest7" "$weekly_best" | grep . | sort -u)"
while IFS= read -r d; do
  if ! printf '%s\n' "$keep_list" | grep -qx "$d"; then
    rm -rf "$d"
  fi
done < <(find "$ROOT/backups" -mindepth 1 -maxdepth 1 -type d -name '20*' | sort)

# Signal Pushgateway if it is reachable.
if curl -fsS -o /dev/null "http://127.0.0.1:9091/metrics/job/pixelfeed_backup" 2>/dev/null; then
  printf 'pixelfeed_backup_last_success_timestamp %s\n' "$(date +%s)" | \
    curl -fsS -o /dev/null --data-binary @- \
      "http://127.0.0.1:9091/metrics/job/pixelfeed_backup" || true
fi

echo "backup complete: $dir"
