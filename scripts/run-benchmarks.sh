#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

echo "=== Environment ==="
echo "Date: $(date -u +%Y-%m-%dT%H:%M:%SZ)"
echo "OS/Kernel: $(uname -srm)"
echo "CPUs: $(nproc 2>/dev/null || echo unknown)"
echo "Go: $(go version)"
echo ""

echo "=== Building Release Binary ==="
CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o bin/nero ./cmd/nero
ls -lh bin/nero
echo ""

echo "=== Startup Latency & Idle RSS ==="
TMP_DATA="$(mktemp -d)"
trap 'rm -rf "$TMP_DATA"' EXIT

START_MS=$(python3 -c 'import time; print(int(time.time()*1000))')
./bin/nero serve --port 18787 --data-dir "$TMP_DATA" >/dev/null 2>&1 &
PID=$!

for _ in $(seq 1 200); do
  if curl -sf http://127.0.0.1:18787/api/v1/health >/dev/null 2>&1; then
    break
  fi
  sleep 0.01
done
READY_MS=$(python3 -c 'import time; print(int(time.time()*1000))')
echo "Cold startup time to /api/v1/health 200 OK: $((READY_MS - START_MS)) ms"

sleep 0.5
if [ -r "/proc/$PID/status" ]; then
  grep -E '^(VmRSS|VmSize|Threads):' "/proc/$PID/status" || true
else
  ps -o pid,rss,vsz,comm -p "$PID" || true
fi

kill "$PID" 2>/dev/null || true
wait "$PID" 2>/dev/null || true
echo ""

echo "=== Go Benchmarks ==="
go test -bench=. -benchmem -benchtime=2s ./benchmarks
