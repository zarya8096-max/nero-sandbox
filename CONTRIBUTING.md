# Contributing to Nero Sandbox

Thank you for your interest in contributing to Nero Sandbox!

## Development Setup

### Prerequisites
- Go 1.25+
- Node.js 22+ (for Vite frontend development & Vitest tests)

### Running Locally
```bash
# Build frontend assets into internal/webui/dist
./scripts/build-frontend.sh

# Run Go tests with race detector
go test -race ./...

# Build and start local server
go build -o bin/nero ./cmd/nero
./bin/nero serve
```

## Contribution Guidelines
- Keep changes focused, modular, and covered by unit/integration tests.
- Never add placeholder endpoints that return fake `{"ok": true}` responses for unimplemented Telegram methods; update `docs/API_COMPATIBILITY.md` whenever method support changes.
- Run `gofmt -w .`, `go vet ./...`, and `go test -race ./...` before submitting a PR.
- Follow the [Code of Conduct](CODE_OF_CONDUCT.md).
