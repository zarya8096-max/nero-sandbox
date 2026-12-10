#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
VERSION="${VERSION:-0.1.0}"
OUT_DIR="${OUT_DIR:-$ROOT_DIR/dist}"

cd "$ROOT_DIR"
./scripts/build-frontend.sh

rm -rf "$OUT_DIR"
mkdir -p "$OUT_DIR"

TARGETS=(
  "linux/amd64"
  "linux/arm64"
  "darwin/amd64"
  "darwin/arm64"
  "windows/amd64"
)

LDFLAGS="-s -w -X github.com/zarya8096-max/nero-sandbox/internal/app.Version=${VERSION}"

for target in "${TARGETS[@]}"; do
  GOOS="${target%/*}"
  GOARCH="${target#*/}"
  EXT=""
  if [ "$GOOS" = "windows" ]; then
    EXT=".exe"
  fi
  BIN_NAME="nero_${VERSION}_${GOOS}_${GOARCH}${EXT}"
  echo "[release] Building ${BIN_NAME}..."
  CGO_ENABLED=0 GOOS="$GOOS" GOARCH="$GOARCH" go build -trimpath -ldflags="$LDFLAGS" -o "$OUT_DIR/$BIN_NAME" ./cmd/nero
done

if command -v dpkg-deb >/dev/null 2>&1; then
  "$ROOT_DIR/scripts/build-deb.sh" "$VERSION"
fi

cd "$OUT_DIR"
if command -v sha256sum >/dev/null 2>&1; then
  sha256sum nero_* nero-sandbox_*.deb 2>/dev/null > SHA256SUMS.txt || sha256sum nero_* > SHA256SUMS.txt
else
  shasum -a 256 nero_* nero-sandbox_*.deb 2>/dev/null > SHA256SUMS.txt || shasum -a 256 nero_* > SHA256SUMS.txt
fi

echo "[release] Artifacts ready in $OUT_DIR:"
ls -lh "$OUT_DIR"
cat "$OUT_DIR/SHA256SUMS.txt"
