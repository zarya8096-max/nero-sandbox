package security

import (
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// ErrSSRFBlocked is returned when a webhook URL points to a disallowed network destination.
	ErrSSRFBlocked = errors.New("webhook destination blocked by SSRF policy")
	// ErrInvalidPath is returned on path traversal attempts.
	ErrInvalidPath = errors.New("invalid file path")
	// ErrFileTooLarge is returned when an uploaded file exceeds configured limits.
	ErrFileTooLarge = errors.New("uploaded file exceeds maximum allowed size")

	tokenPathRe   = regexp.MustCompile(`(/bot)([0-9]+:[A-Za-z0-9_-]{8,})(/|$|\s|"|')`)
	rawTokenRe    = regexp.MustCompile(`\b[0-9]{5,15}:[A-Za-z0-9_-]{20,}\b`)
	safeFilenameR = regexp.MustCompile(`[^a-zA-Z0-9._-]+`)
)

// Config holds security configuration for Nero Sandbox.
type Config struct {
	BindHost            string
	AllowWebhookHosts   []string
	AllowedHosts        []string // Extra Host headers allowed (e.g. behind a Linux reverse proxy)
	AdminAuthToken      string   // Optional Bearer / X-Nero-Token protecting Control API & WS on remote Linux servers
	MaxUploadBytes      int64
	RedactTokensDefault bool
}

// IsLoopbackHost reports whether host refers to a local loopback bind target.
func IsLoopbackHost(host string) bool {
	h := strings.Trim(strings.TrimSpace(host), "[]")
	if h == "" || strings.EqualFold(h, "localhost") || h == "127.0.0.1" || h == "::1" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.IsLoopback()
	}
	return false
}

// DefaultConfig returns secure local-first defaults.
func DefaultConfig() Config {
	return Config{
		BindHost:            "127.0.0.1",
		AllowWebhookHosts:   nil,
		MaxUploadBytes:      20 * 1024 * 1024, // 20 MB (Telegram standard upload size)
		RedactTokensDefault: true,
	}
}

// ValidateWebhookURL prevents SSRF by restricting webhook targets to loopback addresses
// unless the target hostname is explicitly listed in allowHosts.
func ValidateWebhookURL(rawURL string, allowHosts []string) error {
	if strings.TrimSpace(rawURL) == "" {
		return errors.New("webhook url must not be empty")
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return fmt.Errorf("invalid webhook url: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return fmt.Errorf("%w: unsupported scheme %q (only http/https allowed)", ErrSSRFBlocked, u.Scheme)
	}
	host := u.Hostname()
	if host == "" {
		return fmt.Errorf("%w: missing hostname", ErrSSRFBlocked)
	}

	// Explicit user allowlist check (exact hostname match, case-insensitive).
	for _, allowed := range allowHosts {
		if strings.EqualFold(strings.TrimSpace(allowed), host) {
			return nil
		}
	}

	// Loopback hostnames are allowed by default.
	if strings.EqualFold(host, "localhost") {
		return nil
	}

	if ip := net.ParseIP(host); ip != nil {
		if ip.IsLoopback() {
			return nil
		}
		return fmt.Errorf("%w: non-loopback IP %q requires explicit --allow-webhook-hosts configuration", ErrSSRFBlocked, host)
	}

	// Reject arbitrary DNS names by default to prevent DNS rebinding and internal network probing.
	return fmt.Errorf("%w: non-loopback host %q is blocked by default; pass --allow-webhook-hosts=%s to allow", ErrSSRFBlocked, host, host)
}

// IsAllowedHostHeader checks Host header against DNS rebinding attacks for local listeners.
func IsAllowedHostHeader(hostHeader string, bindHost string) bool {
	return IsAllowedHostHeaderWithList(hostHeader, bindHost, nil)
}

// IsAllowedHostHeaderWithList validates Host header against loopback, bindHost, and explicit AllowedHosts.
func IsAllowedHostHeaderWithList(hostHeader string, bindHost string, allowedHosts []string) bool {
	if hostHeader == "" {
		return true
	}
	host := hostHeader
	if h, _, err := net.SplitHostPort(hostHeader); err == nil {
		host = h
	}
	host = strings.Trim(host, "[]")
	if strings.EqualFold(host, "localhost") || host == "127.0.0.1" || host == "::1" {
		return true
	}
	for _, ah := range allowedHosts {
		trimmed := strings.TrimSpace(ah)
		if trimmed == "*" || strings.EqualFold(trimmed, host) {
			return true
		}
	}
	if bindHost != "" && bindHost != "127.0.0.1" && bindHost != "localhost" {
		if bindHost == "0.0.0.0" || bindHost == "::" {
			// When bound to all interfaces without an explicit AllowedHosts list,
			// allow direct IP access or configured hosts; if AllowedHosts is specified, enforce it strictly above.
			if len(allowedHosts) == 0 {
				return true
			}
			if ip := net.ParseIP(host); ip != nil {
				return true
			}
		} else if strings.EqualFold(host, bindHost) {
			return true
		}
	}
	return false
}

// IsAllowedOrigin checks Origin header for Control API and WebSocket requests.
func IsAllowedOrigin(origin string, bindHost string) bool {
	return IsAllowedOriginWithList(origin, bindHost, nil)
}

// IsAllowedOriginWithList checks Origin header against loopback, bindHost, and explicit AllowedHosts.
func IsAllowedOriginWithList(origin string, bindHost string, allowedHosts []string) bool {
	if origin == "" {
		return true
	}
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	return IsAllowedHostHeaderWithList(u.Host, bindHost, allowedHosts)
}

// CheckAdminAuth validates an optional AdminAuthToken against Authorization Bearer, X-Nero-Token, or ?token=.
func CheckAdminAuth(r *http.Request, expectedToken string) bool {
	if strings.TrimSpace(expectedToken) == "" {
		return true
	}
	if h := strings.TrimSpace(r.Header.Get("X-Nero-Token")); h == expectedToken {
		return true
	}
	if auth := strings.TrimSpace(r.Header.Get("Authorization")); strings.HasPrefix(strings.ToLower(auth), "bearer ") {
		if strings.TrimSpace(auth[7:]) == expectedToken {
			return true
		}
	}
	if q := strings.TrimSpace(r.URL.Query().Get("token")); q == expectedToken {
		return true
	}
	return false
}

// LocalGuardMiddleware protects Control API routes against DNS rebinding and cross-origin attacks,
// and attaches defensive HTTP security headers.
func LocalGuardMiddleware(bindHost string, next http.Handler) http.Handler {
	cfg := DefaultConfig()
	cfg.BindHost = bindHost
	return LocalGuardMiddlewareWithConfig(cfg, next)
}

// LocalGuardMiddlewareWithConfig enforces Host/Origin DNS rebinding protection, security headers,
// and optional AdminAuthToken for Control API routes (health endpoint stays accessible for probes).
func LocalGuardMiddlewareWithConfig(cfg Config, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !IsAllowedHostHeaderWithList(r.Host, cfg.BindHost, cfg.AllowedHosts) {
			http.Error(w, `{"error":"forbidden host header (DNS rebinding protection)"}`, http.StatusForbidden)
			return
		}
		if origin := r.Header.Get("Origin"); origin != "" && !IsAllowedOriginWithList(origin, cfg.BindHost, cfg.AllowedHosts) {
			http.Error(w, `{"error":"forbidden origin"}`, http.StatusForbidden)
			return
		}
		if cfg.AdminAuthToken != "" && r.URL.Path != "/api/v1/health" && strings.HasPrefix(r.URL.Path, "/api/v1/") {
			if !CheckAdminAuth(r, cfg.AdminAuthToken) {
				http.Error(w, `{"error":"unauthorized: valid Bearer or X-Nero-Token required"}`, http.StatusUnauthorized)
				return
			}
		}
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

// RedactTokens masks Telegram bot tokens in URLs, headers, and serialized payloads.
// Fast-path byte checks avoid regex engine overhead on the vast majority of payloads.
func RedactTokens(input string, knownTokens ...string) string {
	if input == "" {
		return ""
	}
	out := input
	for _, tok := range knownTokens {
		if len(tok) >= 6 && strings.Contains(out, tok) {
			out = strings.ReplaceAll(out, tok, "<REDACTED_TOKEN>")
		}
	}
	if strings.Contains(out, "/bot") {
		out = tokenPathRe.ReplaceAllString(out, "${1}<REDACTED_TOKEN>${3}")
	}
	if hasDigitBeforeColon(out) {
		out = rawTokenRe.ReplaceAllString(out, "<REDACTED_TOKEN>")
	}
	return out
}

func hasDigitBeforeColon(s string) bool {
	for i := 1; i < len(s); i++ {
		if s[i] == ':' && s[i-1] >= '0' && s[i-1] <= '9' {
			return true
		}
	}
	return false
}

// SanitizeFilename produces a safe filename without path traversal components.
func SanitizeFilename(name string) string {
	base := filepath.Base(strings.ReplaceAll(name, "\\", "/"))
	base = strings.TrimSpace(base)
	if base == "" || base == "." || base == ".." {
		return "file.bin"
	}
	clean := safeFilenameR.ReplaceAllString(base, "_")
	if len(clean) > 120 {
		clean = clean[:120]
	}
	return clean
}

// SafeJoin confines a relative path inside rootDir, rejecting traversal outside rootDir.
func SafeJoin(rootDir, relPath string) (string, error) {
	if strings.Contains(relPath, "\x00") {
		return "", ErrInvalidPath
	}
	absRoot, err := filepath.Abs(rootDir)
	if err != nil {
		return "", err
	}
	joined := filepath.Join(absRoot, filepath.Clean("/"+relPath))
	absJoined, err := filepath.Abs(joined)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(absRoot, absJoined)
	if err != nil || strings.HasPrefix(rel, "..") || filepath.IsAbs(rel) {
		return "", ErrInvalidPath
	}
	return absJoined, nil
}
