#!/usr/bin/env bash
set -euo pipefail

# Nero Sandbox Universal Installer for Linux (amd64/arm64) & macOS (amd64/arm64)
# Usage:
#   curl -fsSL https://raw.githubusercontent.com/zarya8096-max/nero-sandbox/main/scripts/install.sh | bash
#   ./scripts/install.sh --from-source --install-dir /usr/local/bin
#   ./scripts/install.sh --version v0.1.0
#   ./scripts/install.sh --uninstall

REPO="zarya8096-max/nero-sandbox"
VERSION=""
INSTALL_DIR=""
FROM_SOURCE=0
UNINSTALL=0

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version)
      VERSION="${2:-}"
      shift 2
      ;;
    --install-dir)
      INSTALL_DIR="${2:-}"
      shift 2
      ;;
    --from-source)
      FROM_SOURCE=1
      shift
      ;;
    --uninstall)
      UNINSTALL=1
      shift
      ;;
    -h|--help)
      cat <<'EOF'
Nero Sandbox Installer (Linux & macOS)

Options:
  --version <tag>       Install a specific GitHub Release tag (default: latest)
  --install-dir <dir>   Target bin directory (default: /usr/local/bin if root, else ~/.local/bin)
  --from-source         Build from source with Go (CGO_ENABLED=0) instead of downloading a release binary
  --uninstall           Remove installed nero binary
  -h, --help            Show this help message
EOF
      exit 0
      ;;
    *)
      echo "Unknown option: $1" >&2
      exit 2
      ;;
  esac
done

if [[ -z "$INSTALL_DIR" ]]; then
  if [[ "$(id -u)" -eq 0 ]]; then
    INSTALL_DIR="/usr/local/bin"
  else
    INSTALL_DIR="${HOME}/.local/bin"
  fi
fi

if [[ "$UNINSTALL" -eq 1 ]]; then
  rm -f "${INSTALL_DIR}/nero"
  echo "[nero-install] Removed ${INSTALL_DIR}/nero"
  exit 0
fi

OS="$(uname -s | tr '[:upper:]' '[:lower:]')"
ARCH_RAW="$(uname -m)"
case "$OS" in
  linux|darwin) ;;
  *)
    echo "[nero-install] Unsupported OS: $OS (Linux and macOS supported by this script)" >&2
    exit 1
    ;;
esac

case "$ARCH_RAW" in
  x86_64|amd64) ARCH="amd64" ;;
  aarch64|arm64) ARCH="arm64" ;;
  *)
    echo "[nero-install] Unsupported architecture: $ARCH_RAW" >&2
    exit 1
    ;;
esac

mkdir -p "$INSTALL_DIR"
TMP_DIR="$(mktemp -d)"
trap 'rm -rf "$TMP_DIR"' EXIT

sha256_file() {
  if command -v sha256sum >/dev/null 2>&1; then
    sha256sum "$1" | awk '{print $1}'
  elif command -v shasum >/dev/null 2>&1; then
    shasum -a 256 "$1" | awk '{print $1}'
  else
    echo "[nero-install] Neither sha256sum nor shasum found; cannot verify binary checksum." >&2
    exit 1
  fi
}

install_from_source() {
  if ! command -v go >/dev/null 2>&1; then
    echo "[nero-install] Go 1.26+ is required for --from-source installation." >&2
    exit 1
  fi
  if ! command -v git >/dev/null 2>&1; then
    echo "[nero-install] git is required for --from-source installation." >&2
    exit 1
  fi
  echo "[nero-install] Cloning https://github.com/${REPO}.git and building static binary..."
  git clone --depth 1 "https://github.com/${REPO}.git" "${TMP_DIR}/src"
  (
    cd "${TMP_DIR}/src"
    CGO_ENABLED=0 GOOS="$OS" GOARCH="$ARCH" go build -trimpath -ldflags="-s -w" -o "${TMP_DIR}/nero" ./cmd/nero
  )
  install -m 0755 "${TMP_DIR}/nero" "${INSTALL_DIR}/nero"
}

install_from_release() {
  if [[ -z "$VERSION" ]]; then
    VERSION="$(curl -fsSL "https://api.github.com/repos/${REPO}/releases/latest" 2>/dev/null \
      | sed -n 's/.*"tag_name": *"\([^"]*\)".*/\1/p' | head -n1 || true)"
  fi

  if [[ -z "$VERSION" ]]; then
    echo "[nero-install] No published GitHub Release found yet; falling back to building from source..."
    install_from_source
    return
  fi

  CLEAN_VER="${VERSION#v}"
  ASSET="nero_${CLEAN_VER}_${OS}_${ARCH}"
  BASE_URL="https://github.com/${REPO}/releases/download/${VERSION}"
  echo "[nero-install] Downloading ${ASSET} (${VERSION})..."
  if ! curl -fsSL "${BASE_URL}/${ASSET}" -o "${TMP_DIR}/${ASSET}"; then
    echo "[nero-install] Release binary ${ASSET} unavailable; falling back to building from source..."
    install_from_source
    return
  fi

  echo "[nero-install] Verifying SHA-256 checksum from SHA256SUMS.txt..."
  curl -fsSL "${BASE_URL}/SHA256SUMS.txt" -o "${TMP_DIR}/SHA256SUMS.txt"
  EXPECTED="$(grep " ${ASSET}\$" "${TMP_DIR}/SHA256SUMS.txt" | awk '{print $1}' | head -n1 || true)"
  if [[ -z "$EXPECTED" ]]; then
    echo "[nero-install] Checksum entry for ${ASSET} missing in SHA256SUMS.txt — aborting." >&2
    exit 1
  fi
  ACTUAL="$(sha256_file "${TMP_DIR}/${ASSET}")"
  if [[ "$EXPECTED" != "$ACTUAL" ]]; then
    echo "[nero-install] Checksum mismatch! expected=${EXPECTED} actual=${ACTUAL}" >&2
    exit 1
  fi

  install -m 0755 "${TMP_DIR}/${ASSET}" "${INSTALL_DIR}/nero"
}

if [[ "$FROM_SOURCE" -eq 1 ]]; then
  install_from_source
else
  install_from_release
fi

echo "[nero-install] Installed successfully: ${INSTALL_DIR}/nero"
"${INSTALL_DIR}/nero" version
if [[ ":$PATH:" != *":${INSTALL_DIR}:"* ]]; then
  echo "[nero-install] Add ${INSTALL_DIR} to your PATH:"
  echo "  export PATH=\"${INSTALL_DIR}:\$PATH\""
fi
echo "[nero-install] Run 'nero doctor' or 'nero serve' to get started."
