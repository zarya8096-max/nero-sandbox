package tests

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/app"
	"github.com/zarya8096-max/nero-sandbox/internal/scenarios"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
)

func TestEndToEndPythonShopBotWithYAMLScenario(t *testing.T) {
	pythonBin, err := exec.LookPath("python3")
	if err != nil {
		t.Skip("python3 not installed")
	}

	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()

	rt, err := app.Start(app.StartOptions{
		DataDir:      t.TempDir(),
		Host:         "127.0.0.1",
		Port:         0,
		Headless:     false,
		SeedDefaults: false,
	})
	if err != nil {
		t.Fatalf("start runtime: %v", err)
	}
	defer rt.Stop(context.Background())

	bot := &storage.BotRecord{ProjectID: "default", Username: "shop_e2e_bot", FirstName: "Shop E2E Bot"}
	if err := rt.Store.CreateBot(ctx, bot); err != nil {
		t.Fatalf("create bot: %v", err)
	}

	// Launch real Python Shop Bot process against local Nero Sandbox
	botScript := filepath.Join("..", "examples", "bots", "python-shop-bot", "bot.py")
	cmd := exec.CommandContext(ctx, pythonBin, botScript)
	cmd.Env = append(os.Environ(),
		"NERO_BASE_URL="+rt.Info.URL,
		"NERO_BOT_TOKEN="+bot.Token,
	)
	if err := cmd.Start(); err != nil {
		t.Fatalf("start python shop bot: %v", err)
	}
	defer func() {
		if cmd.Process != nil {
			_ = cmd.Process.Kill()
			_ = cmd.Wait()
		}
	}()

	// Wait briefly for bot getMe + setMyCommands startup
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		_, total, _ := rt.Store.ListAPIRequestLogs(ctx, storage.APIRequestFilter{ProjectID: "default", APIMethod: "getMe", Limit: 1})
		if total > 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}

	// Execute real YAML scenario (shop-onboarding.yaml)
	scenarioPath := filepath.Join("..", "examples", "scenarios", "shop-onboarding.yaml")
	suite, err := scenarios.RunSuite(ctx, rt.Service, []string{scenarioPath}, false)
	if err != nil {
		t.Fatalf("RunSuite error: %v", err)
	}
	if suite.Failed > 0 || suite.Passed != 1 {
		jsonOut, _ := scenarios.FormatJSON(suite)
		t.Fatalf("E2E shop scenario failed:\n%s", jsonOut)
	}

	// Verify JUnit XML output formatting
	junitXML, err := scenarios.FormatJUnitXML(suite)
	if err != nil || !strings.Contains(junitXML, `tests="1" failures="0"`) {
		t.Fatalf("unexpected JUnit XML: err=%v xml=%s", err, junitXML)
	}
}
