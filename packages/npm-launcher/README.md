# nero-sandbox (npm launcher)

Lightweight cross-platform npm launcher for [Nero Sandbox](https://github.com/zarya8096-max/nero-sandbox).

## Usage

```bash
# Start local Telegram Bot API emulator + Web UI
npx -y nero-sandbox serve

# Start MCP stdio server for AI coding agents
npx -y nero-sandbox mcp --stdio

# Run automated bot tests headlessly
npx -y nero-sandbox test run ./tests --format junit
```

## Security & Offline Guarantees

- Downloads binaries exclusively over HTTPS from official GitHub Releases.
- Verifies `SHA256SUMS.txt` before saving or executing any binary.
- Caches verified binaries locally so subsequent executions work 100% offline.
- Supports `NERO_BINARY_PATH=/path/to/nero` for locally built or air-gapped environments.
