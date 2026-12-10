#!/usr/bin/env bash
set -euo pipefail

# Hardened Linux Server Setup for Nero Sandbox (systemd + dedicated non-root user)
# Run as root on Ubuntu/Debian/RHEL/Fedora/Arch Linux servers:
#   sudo ./deploy/linux/install-server.sh [--headless] [--binary /path/to/nero]

if [[ "$(id -u)" -ne 0 ]]; then
  echo "Please run as root (e.g. sudo $0)" >&2
  exit 1
fi

HEADLESS="false"
BINARY_PATH=""
SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "${SCRIPT_DIR}/../.." && pwd)"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --headless) HEADLESS="true"; shift ;;
    --binary) BINARY_PATH="${2:-}"; shift 2 ;;
    -h|--help)
      echo "Usage: sudo $0 [--headless] [--binary /path/to/nero]"
      exit 0
      ;;
    *) echo "Unknown flag: $1" >&2; exit 2 ;;
  esac
done

echo "[1/5] Installing nero binary to /usr/local/bin/nero..."
if [[ -n "$BINARY_PATH" ]]; then
  install -m 0755 "$BINARY_PATH" /usr/local/bin/nero
elif [[ -x "${REPO_ROOT}/bin/nero" ]]; then
  install -m 0755 "${REPO_ROOT}/bin/nero" /usr/local/bin/nero
else
  bash "${REPO_ROOT}/scripts/install.sh" --install-dir /usr/local/bin
fi

echo "[2/5] Creating dedicated system user 'nero'..."
if ! id -u nero >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin nero
fi

echo "[3/5] Preparing /var/lib/nero-sandbox and /etc/nero-sandbox..."
install -d -m 0750 -o nero -g nero /var/lib/nero-sandbox
install -d -m 0750 -o root -g nero /etc/nero-sandbox

if [[ ! -f /etc/nero-sandbox/nero.env ]]; then
  cp "${SCRIPT_DIR}/nero-sandbox.env.example" /etc/nero-sandbox/nero.env
  sed -i "s/^NERO_HEADLESS=.*/NERO_HEADLESS=${HEADLESS}/" /etc/nero-sandbox/nero.env
  chown root:nero /etc/nero-sandbox/nero.env
  chmod 0640 /etc/nero-sandbox/nero.env
fi

echo "[4/5] Installing systemd unit nero-sandbox.service..."
install -m 0644 "${SCRIPT_DIR}/nero-sandbox.service" /etc/systemd/system/nero-sandbox.service
systemctl daemon-reload
systemctl enable --now nero-sandbox.service

echo "[5/5] Verifying health endpoint..."
for _ in 1 2 3 4 5; do
  if curl -fsS http://127.0.0.1:8787/api/v1/health >/dev/null 2>&1; then
    echo "Nero Sandbox systemd service is UP and healthy!"
    break
  fi
  sleep 1
done

cat <<'EOF'

Next steps on your Linux server:
  - Service status:   sudo systemctl status nero-sandbox
  - Service logs:     sudo journalctl -u nero-sandbox -f
  - Config file:      /etc/nero-sandbox/nero.env
  - Safe remote UI:   ssh -L 8787:127.0.0.1:8787 user@<server-ip>
  - Remote MCP link:  nero mcp --stdio --url http://127.0.0.1:8787
EOF
