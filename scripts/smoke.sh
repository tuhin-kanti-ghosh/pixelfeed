#!/usr/bin/env bash
set -euo pipefail

base="${1:-}"
if [ -z "$base" ]; then
  echo "usage: scripts/smoke.sh <base-url>" >&2
  exit 2
fi
base="${base%/}"

command -v curl >/dev/null 2>&1 || { echo "SMOKE FAIL: curl is required" >&2; exit 1; }

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

fail() {
  echo "SMOKE FAIL: $*" >&2
  exit 1
}

request() {
  # request <expected-status> <curl args...>
  local expected="$1"
  shift
  local status
  status="$(curl -sS -o /dev/null -w '%{http_code}' "$@")" || fail "request failed: $*"
  [ "$status" = "$expected" ] || fail "expected $expected, got $status for $*"
}

request 200 "$base/healthz"

request 200 -c "$tmp/cookies" "$base/signup"
csrf="$(awk '$6 == "csrf" || $6 == "__Host-csrf" { print $7 }' "$tmp/cookies" | head -n 1)"
[ -n "$csrf" ] || fail "csrf cookie missing"

base64 -d > "$tmp/pixel.png" <<'PNG'
iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==
PNG

username="smoke$(date +%s)"
email="$username@example.com"

request 303 -b "$tmp/cookies" -c "$tmp/cookies" \
  -d "csrf_token=$csrf" \
  -d "username=$username" \
  -d "email=$email" \
  -d "display_name=Smoke Test" \
  -d "password=correct horse battery staple" \
  "$base/signup"

request 303 -b "$tmp/cookies" -c "$tmp/cookies" \
  -D "$tmp/post-headers" \
  -F "csrf_token=$csrf" \
  -F "caption=Smoke test photo" \
  -F "alt_text=A tiny smoke test pixel" \
  -F "image=@$tmp/pixel.png;type=image/png" \
  "$base/posts/new"

location="$(awk 'BEGIN { IGNORECASE=1 } /^location:/ { print $2 }' "$tmp/post-headers" | tr -d '\r' | head -n 1)"
[ -n "$location" ] || fail "post redirect location missing"
case "$location" in
  /*) post_url="$base$location" ;;
  *)  post_url="$location" ;;
esac

request 200 -b "$tmp/cookies" "$base/explore"
request 200 -b "$tmp/cookies" "$post_url"

echo "SMOKE PASS"
