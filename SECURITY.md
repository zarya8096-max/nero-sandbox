# Security Policy

## Scope & Explicit Boundary

**Nero Sandbox is a local Telegram Bot API emulator and testing environment — it is NOT a security isolation sandbox for executing untrusted or malicious code.**

If you need to run untrusted bot code, execute that bot separately inside a container, VM, or OS sandbox and connect it to Nero Sandbox over localhost.

## Built-in Security Controls

1. **Localhost-only binding by default**: `nero serve` binds exclusively to `127.0.0.1:8787`. Public exposure requires explicit `--host`. Docker Compose binds `127.0.0.1:8787:8787` and runs as a non-root user (`uid 10001`).
2. **DNS Rebinding & Origin Protection**: Control API (`/api/v1/*`) and WebSocket (`/ws`) enforce strict `Host` and `Origin` header validation.
3. **SSRF Prevention on Webhooks**: `setWebhook` and webhook delivery allow only loopback targets (`127.0.0.1`, `::1`, `localhost`) by default. Redirects are re-validated. Non-loopback hostnames require explicit `--allow-webhook-hosts`.
4. **Zero External API Leakage**: No Telegram Bot API call or virtual payment ever contacts `api.telegram.org`, payment gateways, or third-party cloud services.
5. **Token Redaction**: Bot tokens are automatically redacted in Inspector logs, exported reports, and CLI log output by default.
6. **File Upload Hardening**: Uploads enforce a strict size cap (default 20 MB), filename sanitization, `SafeJoin` path-traversal checks, `X-Content-Type-Options: nosniff`, and are never executed.
7. **SQL Injection Prevention**: Every SQLite query uses parameterized placeholders.
8. **MCP Safety Boundaries**: The MCP server exposes structured sandbox tools only — no arbitrary shell execution, no unrestricted filesystem access, and destructive `sandbox_reset` requires explicit `confirm: true`.

## Reporting a Vulnerability

Please report security issues privately via GitHub Security Advisories on this repository rather than opening a public issue. Include reproduction steps and affected versions.
