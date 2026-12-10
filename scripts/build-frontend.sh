#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
FRONTEND_DIR="$ROOT_DIR/frontend"
DIST_DIR="$ROOT_DIR/internal/webui/dist"

mkdir -p "$DIST_DIR/assets"

if command -v node >/dev/null 2>&1 && node -v >/dev/null 2>&1 && command -v npm >/dev/null 2>&1; then
  echo "[build-frontend] Using Node.js + Vite..."
  cd "$FRONTEND_DIR"
  if [ -f package-lock.json ]; then
    npm ci
  else
    npm install
  fi
  npm run typecheck
  npm run build
  exit 0
fi

echo "[build-frontend] Node.js runtime unavailable; using Go-native esbuild + official React npm tarballs..."

ESBUILD_BIN="${ESBUILD_BIN:-$(go env GOPATH)/bin/esbuild}"
if [ ! -x "$ESBUILD_BIN" ]; then
  echo "[build-frontend] Installing esbuild via Go..."
  go install github.com/evanw/esbuild/cmd/esbuild@v0.25.0
fi

mkdir -p "$FRONTEND_DIR/node_modules"
fetch_pkg() {
  local pkg="$1"
  local ver="$2"
  local target="$FRONTEND_DIR/node_modules/$pkg"
  if [ -f "$target/package.json" ]; then
    return 0
  fi
  echo "[build-frontend] Fetching $pkg@$ver from registry.npmjs.org..."
  mkdir -p "$target"
  curl -fsSL --retry 5 --retry-delay 2 --retry-all-errors "https://registry.npmjs.org/$pkg/-/$pkg-$ver.tgz" | tar -xz --strip-components=1 -C "$target"
}

fetch_pkg react 19.0.0
fetch_pkg react-dom 19.0.0
fetch_pkg scheduler 0.25.0

"$ESBUILD_BIN" "$FRONTEND_DIR/src/main.tsx" \
  --bundle \
  --minify \
  --format=esm \
  --target=es2022 \
  --jsx=automatic \
  --define:process.env.NODE_ENV=\"production\" \
  --outfile="$DIST_DIR/assets/app.js"

cat > "$DIST_DIR/index.html" <<'EOF'
<!doctype html>
<html lang="en">
  <head>
    <meta charset="UTF-8" />
    <meta name="viewport" content="width=device-width, initial-scale=1.0" />
    <title>Nero Sandbox — Telegram Bot Studio</title>
    <link rel="stylesheet" href="/assets/app.css" />
  </head>
  <body>
    <div id="root"></div>
    <script type="module" src="/assets/app.js"></script>
  </body>
</html>
EOF

echo "[build-frontend] Built React + TypeScript bundle:"
ls -lh "$DIST_DIR" "$DIST_DIR/assets"
