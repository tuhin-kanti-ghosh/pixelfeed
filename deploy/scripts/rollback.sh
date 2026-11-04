#!/usr/bin/env bash
set -euo pipefail

# Usage: rollback.sh
ROOT="${PIXELFEED_ROOT:-/srv/pixelfeed}"
cd "$ROOT"

PREV=""
if [ -f .previous-image ]; then
  PREV="$(cat .previous-image)"
fi
if [ -z "$PREV" ]; then
  echo "no .previous-image recorded; nothing to roll back to" >&2
  exit 1
fi

# deploy.sh records the *current* (broken) tag as .previous-image, so a
# manual rollback must go through deploy.sh's own path rather than re-running
# it blindly. Point APP_IMAGE at the previous tag and restart.
echo "rolling back to ${PREV} (schema compatibility: see docs/runbook/operations.md)"
exec "$ROOT/deploy/scripts/deploy.sh" "$PREV"
