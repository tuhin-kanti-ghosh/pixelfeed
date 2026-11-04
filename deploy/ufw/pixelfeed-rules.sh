#!/usr/bin/env bash
set -euo pipefail

# Idempotent firewall rules for the PixelFeed VM.
# Public: 80/tcp and 443/tcp. SSH: tailscale0 only.
sudo ufw default deny incoming
sudo ufw default allow outgoing
sudo ufw allow 80/tcp comment 'pixel feed http'
sudo ufw allow 443/tcp comment 'pixel feed https'
sudo ufw allow in on tailscale0 to any port 22 proto tcp comment 'ssh over tailscale'
# Remove any stale public SSH rule if it exists.
sudo ufw delete allow 22/tcp 2>/dev/null || true
sudo ufw --force enable
sudo ufw status verbose
