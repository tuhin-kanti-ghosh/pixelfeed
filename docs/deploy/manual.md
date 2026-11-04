# PixelFeed manual deployment (M2)

This is the human-run path onto a free Oracle Cloud VM. Follow it once by hand;
the automated path in Tasks 3–4 of the deployment plan repeats the same steps.

Placeholders used below:

| Placeholder | Example |
|---|---|
| `<domain>` | `pixelfeed-tuhin.duckdns.org` |
| `<duckdns-token>` | from the DuckDNS account page |
| `<home-ip>` | your current public IP (`curl -s ifconfig.me`) |
| `<tailnet-name>` | the machine name shown in the Tailscale admin console |

## 1. Oracle Cloud account and VM

1. Sign up at Oracle Cloud with **home region `ap-hyderabad-1` (Hyderabad)**.
   The home region cannot be changed later, and Always Free resources exist only
   there.
2. Set a **$1 budget alert** as a tripwire against accidental paid resources.
3. In the VCN security list, temporarily allow ingress:
   - TCP 22 from `<home-ip>/32`
   - TCP 80 from `0.0.0.0/0`
   - TCP 443 from `0.0.0.0/0`
4. Create a `VM.Standard.A1.Flex` instance: 2 OCPU, 12 GB RAM, Ubuntu 24.04,
   ~100 GB boot volume. Reserve the public IPv4 address so DNS does not move.

If A1 capacity is unavailable, retry in another availability domain or wait.
Do not switch to a paid shape.

## 2. First SSH and hardening

```bash
ssh ubuntu@<vm-public-ip>
sudo adduser --disabled-password --gecos "" deploy
sudo mkdir -p /home/deploy/.ssh
sudo cp ~/.ssh/authorized_keys /home/deploy/.ssh/authorized_keys
sudo chown -R deploy:deploy /home/deploy/.ssh
sudo chmod 700 /home/deploy/.ssh
sudo chmod 600 /home/deploy/.ssh/authorized_keys
```

Edit `/etc/ssh/sshd_config` (or a drop-in under `/etc/ssh/sshd_config.d/`):

```
PasswordAuthentication no
PermitRootLogin no
AllowUsers deploy
```

Then:

```bash
sudo systemctl restart ssh
```

Log out and confirm `ssh deploy@<vm-public-ip>` works before closing the root
shell.

Create 2 GB of swap and enable the basics:

```bash
sudo fallocate -l 2G /swapfile
sudo chmod 600 /swapfile
sudo mkswap /swapfile
sudo swapon /swapfile
echo '/swapfile none swap sw 0 0' | sudo tee -a /etc/fstab

sudo apt update
sudo apt install -y ufw fail2ban unattended-upgrades
sudo ufw default deny incoming
sudo ufw default allow outgoing
sudo ufw allow from <home-ip> to any port 22 proto tcp
sudo ufw allow 80/tcp
sudo ufw allow 443/tcp
sudo ufw --force enable
sudo systemctl enable --now fail2ban unattended-upgrades
```

Later, once Tailscale works, remove the public SSH rule:

```bash
sudo ufw delete allow from <home-ip> to any port 22 proto tcp
sudo ufw allow in on tailscale0 to any port 22 proto tcp
```

Also remove the 22/tcp ingress rule from the Oracle security list.

## 3. Docker Engine and Compose

```bash
sudo install -m 0755 -d /etc/apt/keyrings
curl -fsSL https://download.docker.com/linux/ubuntu/gpg | \
  sudo gpg --dearmor -o /etc/apt/keyrings/docker.gpg
sudo chmod a+r /etc/apt/keyrings/docker.gpg
echo "deb [arch=$(dpkg --print-architecture) signed-by=/etc/apt/keyrings/docker.gpg] \
https://download.docker.com/linux/ubuntu $(. /etc/os-release && echo "$VERSION_CODENAME") stable" | \
  sudo tee /etc/apt/sources.list.d/docker.list >/dev/null
sudo apt update
sudo apt install -y docker-ce docker-ce-cli containerd.io docker-buildx-plugin docker-compose-plugin
sudo usermod -aG docker deploy
```

Log out and back in as `deploy`, then confirm `docker run --rm hello-world`.

## 4. Tailscale

```bash
curl -fsSL https://tailscale.com/install.sh | sh
sudo tailscale up
```

Confirm the node appears in the Tailscale admin console and
`tailscale status` shows it. From your laptop, `ssh deploy@<tailnet-name>`
must work. Then close public SSH as shown in section 2.

## 5. Filesystem, secrets, and access

```bash
sudo mkdir -p /srv/pixelfeed
sudo chown deploy:deploy /srv/pixelfeed
mkdir -p /srv/pixelfeed/{deploy,media,backups,certbot/www}
```

Create `/srv/pixelfeed/.env` (mode 600) from `.env.production.example`:

```bash
cp .env.production.example /srv/pixelfeed/.env
chmod 600 /srv/pixelfeed/.env
$EDITOR /srv/pixelfeed/.env
```

Generate the database password once and write **both** forms. The URL-encoded
form keeps `$`, `@`, `:`, `/` and `?` from breaking `DATABASE_URL`:

```bash
PW="$(openssl rand -base64 24 | tr -d '/+=' | cut -c1-24)"
python3 - "$PW" <<'PY'
import sys, urllib.parse
print("POSTGRES_PASSWORD=" + sys.argv[1])
print("POSTGRES_URL_PASSWORD=" + urllib.parse.quote(sys.argv[1], safe=""))
PY
```

Paste both lines into `.env`. Do not keep the raw value in shell history if you
can avoid it.

If the repository is private, the VM needs a read-only deploy key:

```bash
ssh-keygen -t ed25519 -C "pixelfeed-deploy-key" -f ~/.ssh/pixelfeed_deploy -N ""
cat ~/.ssh/pixelfeed_deploy.pub
```

Add the public key to the GitHub repository as a **read-only deploy key**. Then
configure SSH to use it:

```
# ~/.ssh/config
Host github.com
  IdentityFile ~/.ssh/pixelfeed_deploy
  IdentitiesOnly yes
```

For GHCR, create a fine-grained PAT with only `read:packages`, then:

```bash
echo "<pat>" | docker login ghcr.io -u <github-username> --password-stdin
```

Calendar a rotation reminder before the PAT expires.

## 6. DuckDNS

Point the subdomain at the reserved public IP:

```bash
curl "https://www.duckdns.org/update?domains=<subdomain>&token=<duckdns-token>&ip="
```

Expected response: `OK`. Check with `dig +short <domain>`.

## 7. Clone, build, and migrate

```bash
cd /srv/pixelfeed
GIT_SSH_COMMAND="ssh -i ~/.ssh/pixelfeed_deploy" \
  git clone git@github.com:<owner>/pixelfeed.git .
cp /path/to/your/.env .env   # or create it here as in section 5
docker compose build
docker compose up -d db
docker compose run --rm app migrate up
```

The Compose entrypoint is `/app/pixelfeed`, so the subcommand is `migrate up`.
`docker compose run --rm app /app/pixelfeed migrate up` would pass the binary
path as an argument and print the usage text.

## 8. First certificate and HTTPS

The Nginx container needs a certificate before it can start, so use the
HTTP-only bootstrap profile for the first issuance:

```bash
docker compose --profile bootstrap up -d bootstrap
docker compose run --rm certbot certonly \
  --webroot -w /var/www/certbot \
  -d "$DOMAIN" --agree-tos -m "$ACME_EMAIL" --no-eff-email
docker compose --profile bootstrap down
docker compose up -d
```

Then:

```bash
curl -I "https://$DOMAIN/healthz"
curl -fsS "https://$DOMAIN/healthz"   # {"status":"ok"}
```

If issuance fails, check that DuckDNS resolves to the VM and that port 80 is
reachable from the internet.

Install the renewal timer:

```bash
sudo cp deploy/systemd/pixelfeed-certbot-renew.service \
        deploy/systemd/pixelfeed-certbot-renew.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now pixelfeed-certbot-renew.timer
sudo systemctl list-timers pixelfeed-certbot-renew.timer
```

## 9. Smoke test and timers

From your laptop:

```bash
BASE_URL="https://$DOMAIN" make smoke
```

Expected: `SMOKE PASS`.

Install the backup timer from Task 5 of the deployment plan:

```bash
sudo cp deploy/systemd/pixelfeed-backup.service \
        deploy/systemd/pixelfeed-backup.timer /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now pixelfeed-backup.timer
sudo systemctl start pixelfeed-backup.service
journalctl -u pixelfeed-backup.service --no-pager -n 40
```

Continue with Tasks 3–7 of the deployment plan (CI, CD, backups, monitoring,
hardening) once HTTPS and the smoke test pass.
