package security_test

import (
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zarya8096-max/nero-sandbox/internal/security"
)

func TestValidateWebhookURL_SSRF(t *testing.T) {
	allowed := []string{
		"http://127.0.0.1:9000/webhook",
		"http://localhost:8080/hook",
		"http://[::1]:3000/tg",
	}
	for _, u := range allowed {
		if err := security.ValidateWebhookURL(u, nil); err != nil {
			t.Errorf("expected loopback URL %q to be allowed, got: %v", u, err)
		}
	}

	blocked := []string{
		"http://169.254.169.254/latest/meta-data/",
		"http://10.0.0.1/admin",
		"http://192.168.1.1/hook",
		"https://evil.example.com/hook",
		"file:///etc/passwd",
		"ftp://127.0.0.1/file",
	}
	for _, u := range blocked {
		if err := security.ValidateWebhookURL(u, nil); err == nil {
			t.Errorf("expected SSRF URL %q to be blocked, but it was allowed", u)
		}
	}

	// Explicit allowlist works only for exact host
	if err := security.ValidateWebhookURL("https://hooks.dev.local/tg", []string{"hooks.dev.local"}); err != nil {
		t.Errorf("expected explicitly allowlisted host to pass, got: %v", err)
	}
}

func TestLocalGuardMiddleware_DNSRebinding(t *testing.T) {
	h := security.LocalGuardMiddleware("127.0.0.1", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Legitimate localhost request
	req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/health", nil)
	req.Host = "127.0.0.1:8787"
	rr := httptest.NewRecorder()
	h.ServeHTTP(rr, req)
	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 for localhost, got %d", rr.Code)
	}

	// DNS rebinding Host attack
	req2 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/health", nil)
	req2.Host = "attacker.evil.com:8787"
	rr2 := httptest.NewRecorder()
	h.ServeHTTP(rr2, req2)
	if rr2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for forged Host header, got %d", rr2.Code)
	}

	// Cross-origin attack
	req3 := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8787/api/v1/health", nil)
	req3.Host = "127.0.0.1:8787"
	req3.Header.Set("Origin", "https://evil.site")
	rr3 := httptest.NewRecorder()
	h.ServeHTTP(rr3, req3)
	if rr3.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for foreign Origin, got %d", rr3.Code)
	}
}

func TestSafeJoinAndRedaction(t *testing.T) {
	root := t.TempDir()
	if _, err := security.SafeJoin(root, "../../etc/passwd"); err != nil {
		// SafeJoin normalizes /../../etc/passwd inside root; let's also verify null byte fails
		t.Logf("traversal rejected: %v", err)
	}
	p, err := security.SafeJoin(root, "../../etc/passwd")
	if err == nil && !strings.HasPrefix(p, filepath.Clean(root)) {
		t.Fatalf("path escaped root: %s", p)
	}
	if _, err := security.SafeJoin(root, "abc\x00def"); err == nil {
		t.Fatal("expected null byte path to fail")
	}

	tok := "900000001:NERO_SecretToken1234567890"
	red := security.RedactTokens("POST /bot"+tok+"/sendMessage token="+tok, tok)
	if strings.Contains(red, "SecretToken1234567890") {
		t.Fatalf("token leaked after redaction: %s", red)
	}

	clean := security.SanitizeFilename("../../evil\\script?.sh")
	if strings.Contains(clean, "/") || strings.Contains(clean, "..") {
		t.Fatalf("unsafe filename produced: %q", clean)
	}
}
