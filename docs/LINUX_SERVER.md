# Linux & Linux Server Installation Guide

Nero Sandbox compiles to a **single static binary (`CGO_ENABLED=0`)** with zero runtime dependencies (no Node.js, no Python, no external SQLite libraries) and low memory footprint, making it ideal for both Linux workstations and headless Linux servers / CI runners.

---

## 1. Quick Install on Linux (amd64 & arm64)

```bash
curl -fsSL https://raw.githubusercontent.com/zarya8096-max/nero-sandbox/main/scripts/install.sh | bash
```

Or build from source directly (requires Go 1.26+):
```bash
curl -fsSL https://raw.githubusercontent.com/zarya8096-max/nero-sandbox/main/scripts/install.sh | bash -s -- --from-source
```

Verify installation:
```bash
nero version
nero doctor
```

---

## 2. Ubuntu / Debian `.deb` Package

Download the `.deb` package matching your architecture (`amd64` or `arm64`) from GitHub Releases (or build locally with `./scripts/build-all.sh && ./scripts/build-deb.sh`):

```bash
sudo dpkg -i nero-sandbox_0.1.0_amd64.deb
sudo systemctl enable --now nero-sandbox
```

---

## 3. Headless Linux Server Setup (`systemd`)

Use the included hardened server installer (creates a dedicated non-root `nero` system user, `/var/lib/nero-sandbox`, `/etc/nero-sandbox/nero.env`, and enables `nero-sandbox.service`):

```bash
git clone https://github.com/zarya8096-max/nero-sandbox.git
cd nero-sandbox
sudo ./deploy/linux/install-server.sh --headless
```

Manage the service:
```bash
sudo systemctl status nero-sandbox
sudo journalctl -u nero-sandbox -f
sudo nano /etc/nero-sandbox/nero.env
sudo systemctl restart nero-sandbox
```

### Safe Remote Access via SSH Tunnel (Recommended)
Keep `NERO_HOST=127.0.0.1` on the server so port `8787` is never exposed to the public internet. Forward it securely from your laptop:

```bash
ssh -N -L 8787:127.0.0.1:8787 user@your-linux-server
```

Then open **http://127.0.0.1:8787** locally — or connect your local AI coding agent's MCP server straight through the tunnel:
```bash
nero mcp --stdio --url http://127.0.0.1:8787
```

---

## 4. Reverse Proxy Deployment (Nginx / Caddy) with Auth Protection

If your team shares a private internal Linux test server behind HTTPS, configure `/etc/nero-sandbox/nero.env`:

```env
NERO_HOST=127.0.0.1
NERO_PORT=8787
NERO_ALLOWED_HOSTS=sandbox.internal.example.com
NERO_AUTH_TOKEN=replace-with-32-byte-random-secret
```

Example **Caddyfile**:
```caddyfile
sandbox.internal.example.com {
    reverse_proxy 127.0.0.1:8787
}
```

Example **Nginx** snippet (with WebSocket support for live UI):
```nginx
location / {
    proxy_pass http://127.0.0.1:8787;
    proxy_http_version 1.1;
    proxy_set_header Host $host;
    proxy_set_header Upgrade $http_upgrade;
    proxy_set_header Connection "upgrade";
}
```

> **Security Guard:** Nero Sandbox refuses to bind to non-loopback interfaces (such as `0.0.0.0`) unless `--allow-remote` (or `NERO_ALLOW_REMOTE=1`) is explicitly enabled. Always combine remote access with `--auth-token` (`NERO_AUTH_TOKEN`) and TLS or a VPN/private network.

---

## 5. Docker Compose on Linux Servers

```bash
docker compose up -d
```

- Runs as non-root user (`uid 10001`)
- Publishes `127.0.0.1:8787:8787` (loopback-only by default)
- Persists SQLite data in named Docker volume `nero_data`

---

## 6. Headless CI Runner Usage (GitHub Actions / GitLab CI)

Run automated YAML/JSON bot test suites without any browser or display server:

```bash
nero test run ./examples/scenarios --format junit --parallel > junit-report.xml
```
