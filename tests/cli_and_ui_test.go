package tests

import (
	"context"
	"io"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/zarya8096-max/nero-sandbox/internal/app"
)

func TestEmbeddedWebUIAndCLICommands(t *testing.T) {
	// 1. Verify embedded React + TS SPA serves cleanly
	rt, err := app.Start(app.StartOptions{
		DataDir:      t.TempDir(),
		Host:         "127.0.0.1",
		Port:         0,
		Headless:     false,
		SeedDefaults: true,
	})
	if err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer rt.Stop(context.Background())

	for _, tc := range []struct {
		path   string
		substr string
	}{
		{"/", "Nero Sandbox"},
		{"/assets/app.js", "Nero Sandbox"},
		{"/assets/app.css", "--bg-app"},
	} {
		resp, err := http.Get(rt.Info.URL + tc.path)
		if err != nil {
			t.Fatalf("GET %s: %v", tc.path, err)
		}
		body, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if resp.StatusCode != 200 || !strings.Contains(string(body), tc.substr) {
			t.Fatalf("GET %s expected 200 containing %q, got %d (%d bytes)", tc.path, tc.substr, resp.StatusCode, len(body))
		}
	}

	// 2. Build and test CLI subcommands against an isolated data dir
	binPath := filepath.Join(t.TempDir(), "nero")
	buildCmd := exec.Command("go", "build", "-o", binPath, "../cmd/nero")
	if out, err := buildCmd.CombinedOutput(); err != nil {
		t.Fatalf("go build cli failed: %v\n%s", err, string(out))
	}

	cliData := t.TempDir()
	runCLI := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(binPath, args...)
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("cli %v failed: %v\n%s", args, err, string(out))
		}
		return string(out)
	}

	if out := runCLI("version"); !strings.Contains(out, "nero-sandbox") {
		t.Fatalf("unexpected version output: %s", out)
	}
	if out := runCLI("doctor", "--data-dir", cliData); !strings.Contains(out, "[OK]") {
		t.Fatalf("unexpected doctor output: %s", out)
	}
	runCLI("project", "create", "--data-dir", cliData, "cli-proj")
	if out := runCLI("project", "list", "--data-dir", cliData); !strings.Contains(out, "cli-proj") {
		t.Fatalf("project list missing cli-proj: %s", out)
	}
	if out := runCLI("bot", "create", "--data-dir", cliData, "--username", "cli_test_bot"); !strings.Contains(out, "cli_test_bot") {
		t.Fatalf("bot create failed: %s", out)
	}

	// Headless CLI test run on standalone scenario with JUnit XML output
	scenarioFile := filepath.Join("..", "examples", "scenarios", "group-permissions.yaml")
	junitOut := runCLI("test", "run", "--data-dir", cliData, "--format", "junit", scenarioFile)
	if !strings.Contains(junitOut, "<testsuite") || !strings.Contains(junitOut, `failures="0"`) {
		t.Fatalf("unexpected CLI junit output:\n%s", junitOut)
	}

	runCLI("snapshot", "create", "--data-dir", cliData, "--name", "cli-snap")
	if out := runCLI("snapshot", "list", "--data-dir", cliData); !strings.Contains(out, "cli-snap") {
		t.Fatalf("snapshot list missing cli-snap: %s", out)
	}
	runCLI("snapshot", "restore", "--data-dir", cliData, "cli-snap")
	runCLI("reset", "--data-dir", cliData, "--keep-entities")
}
