#!/usr/bin/env bash
set -euo pipefail

# Usage: deploy.sh <image-tag>
ROOT="${PIXELFEED_ROOT:-/srv/pixelfeed}"
COMPOSE_FILE="${COMPOSE_FILE:-compose.yaml}"
NEW_TAG="${1:?usage: deploy.sh <image-tag>}"

cd "$ROOT"

# Fail before changing anything when required config is missing.
if [ -f .env ]; then
  set -a
  # shellcheck disable=SC1091
  . ./.env
  set +a
fi
for var in APP_IMAGE_REPO POSTGRES_PASSWORD POSTGRES_URL_PASSWORD DOMAIN; do
  if [ -z "${!var:-}" ]; then
    echo "deploy: $var is required in $ROOT/.env" >&2
    exit 1
  fi
done
if ! docker compose -f "$COMPOSE_FILE" config -q; then
  echo "deploy: compose config is invalid; refusing to proceed" >&2
  exit 1
fi

# The deploy script must ship with the code it deploys.
export APP_IMAGE="${APP_IMAGE_REPO}:${NEW_TAG}"

CURRENT=""
if [ -f .current-image ]; then
  CURRENT="$(cat .current-image)"
fi
if [ "$CURRENT" = "$NEW_TAG" ]; then
  echo "already on $NEW_TAG"
  exit 0
fi
if [ -n "$CURRENT" ]; then
  printf '%s\n' "$CURRENT" > .previous-image
fi

docker compose -f "$COMPOSE_FILE" pull app

# Record the new tag only after the image is pulled, so a failed pull
# leaves the previous tag in place.
printf '%s\n' "$NEW_TAG" > .current-image

docker compose -f "$COMPOSE_FILE" run --rm app migrate up
docker compose -f "$COMPOSE_FILE" up -d --no-build app nginx

# Render monitoring configs that need values from .env before starting
# the monitoring stack, so Alertmanager never starts with placeholders.
if [ -f compose.monitoring.yaml ]; then
  if [ -f deploy/monitoring/alertmanager.yml.example ]; then
    sed "s/__TELEGRAM_BOT_TOKEN__/${TELEGRAM_BOT_TOKEN:-}/g; s/__TELEGRAM_CHAT_ID__/${TELEGRAM_CHAT_ID:-}/g" \
      deploy/monitoring/alertmanager.yml.example > deploy/monitoring/alertmanager.generated.yml
  fi
  if [ -f deploy/monitoring/blackbox-targets.yml.example ]; then
    sed "s|__HEALTH_URL__|https://${DOMAIN}/healthz|g" \
      deploy/monitoring/blackbox-targets.yml.example > deploy/monitoring/blackbox-targets.generated.yml
  fi
  docker compose -f "$COMPOSE_FILE" -f compose.monitoring.yaml up -d --no-build
fi

ok=0
for _ in $(seq 1 30); do
  if curl -fsS "https://${DOMAIN}/healthz" >/dev/null 2>&1; then
    ok=1
    break
  fi
  sleep 2
done

if [ "$ok" != 1 ]; then
  echo "health check failed; rolling back" >&2
  if [ -n "$CURRENT" ]; then
    export APP_IMAGE="${APP_IMAGE_REPO}:${CURRENT}"
    docker compose -f "$COMPOSE_FILE" up -d --no-build app nginx
    printf '%s\n' "$CURRENT" > .current-image
  else
    docker compose -f "$COMPOSE_FILE" stop app nginx
    rm -f .current-image
  fi
  exit 1
fi

# Keep the last three images.
docker image ls --format '{{.Repository}}:{{.Tag}}' \
  | awk -F: -v repo="$APP_IMAGE_REPO" '$1 == repo && $2 != "<none>" {print}' \
  | tail -n +4 | while IFS= read -r image; do
    docker image rm "$image" >/dev/null 2>&1 || true
  done

echo "deployed ${APP_IMAGE}"
