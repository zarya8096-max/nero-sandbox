#!/usr/bin/env bash
set -euo pipefail

# Builds Debian/Ubuntu .deb packages for Linux amd64 and arm64 from compiled dist/ binaries.
# Usage: ./scripts/build-deb.sh [version]

ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${1:-0.1.0}"
VERSION="${VERSION#v}"
DIST_DIR="${ROOT}/dist"

if ! command -v dpkg-deb >/dev/null 2>&1; then
  echo "[build-deb] dpkg-deb not installed on this host; skipping .deb generation."
  exit 0
fi

build_arch_deb() {
  local goarch="$1"
  local debarch="$2"
  local bin_path="${DIST_DIR}/nero_${VERSION}_linux_${goarch}"
  if [[ ! -f "$bin_path" ]]; then
    echo "[build-deb] Missing binary ${bin_path}; run ./scripts/build-release.sh first." >&2
    return 1
  fi

  local stage
  stage="$(mktemp -d)"
  trap 'rm -rf "$stage"' RETURN

  install -d "${stage}/DEBIAN"
  install -d "${stage}/usr/local/bin"
  install -d "${stage}/lib/systemd/system"
  install -d "${stage}/etc/nero-sandbox"

  install -m 0755 "$bin_path" "${stage}/usr/local/bin/nero"
  install -m 0644 "${ROOT}/deploy/linux/nero-sandbox.service" "${stage}/lib/systemd/system/nero-sandbox.service"
  install -m 0640 "${ROOT}/deploy/linux/nero-sandbox.env.example" "${stage}/etc/nero-sandbox/nero.env"

  cat > "${stage}/DEBIAN/control" <<EOF
Package: nero-sandbox
Version: ${VERSION}
Section: devel
Priority: optional
Architecture: ${debarch}
Maintainer: Nero Sandbox Contributors <https://github.com/zarya8096-max/nero-sandbox>
Description: Open-source, local-first Telegram Bot API emulator, test runner, and MCP server
 Nero Sandbox emulates 111+ Telegram Bot API methods up through v10.5 locally
 with an embedded React Web UI, SQLite persistence, automated YAML/JSON test
 scenarios, and an official MCP server for AI coding agents.
EOF

  cat > "${stage}/DEBIAN/postinst" <<'EOF'
#!/bin/sh
set -e
if ! id -u nero >/dev/null 2>&1; then
  useradd --system --no-create-home --shell /usr/sbin/nologin nero || true
fi
mkdir -p /var/lib/nero-sandbox
chown nero:nero /var/lib/nero-sandbox
chmod 0750 /var/lib/nero-sandbox
if [ -f /etc/nero-sandbox/nero.env ]; then
  chown root:nero /etc/nero-sandbox/nero.env || true
  chmod 0640 /etc/nero-sandbox/nero.env || true
fi
if command -v systemctl >/dev/null 2>&1 && [ -d /run/systemd/system ]; then
  systemctl daemon-reload || true
fi
EOF
  chmod 0755 "${stage}/DEBIAN/postinst"

  local out_deb="${DIST_DIR}/nero-sandbox_${VERSION}_${debarch}.deb"
  dpkg-deb --build --root-owner-group "$stage" "$out_deb"
  echo "[build-deb] Built ${out_deb}"
}

build_arch_deb amd64 amd64
build_arch_deb arm64 arm64
