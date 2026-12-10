package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/app"
	"github.com/zarya8096-max/nero-sandbox/internal/emulator"
	mcpserver "github.com/zarya8096-max/nero-sandbox/internal/mcp"
	"github.com/zarya8096-max/nero-sandbox/internal/scenarios"
	"github.com/zarya8096-max/nero-sandbox/internal/security"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		printRootHelp()
		return 0
	}

	switch args[0] {
	case "-h", "--help", "help":
		printRootHelp()
		return 0
	case "version", "--version", "-v":
		fmt.Printf("nero-sandbox %s (%s/%s, %s)\n", app.Version, runtime.GOOS, runtime.GOARCH, runtime.Version())
		return 0
	case "serve":
		return cmdServe(args[1:])
	case "mcp":
		return cmdMCP(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	case "project":
		return cmdProject(args[1:])
	case "bot":
		return cmdBot(args[1:])
	case "test":
		return cmdTest(args[1:])
	case "snapshot":
		return cmdSnapshot(args[1:])
	case "logs":
		return cmdLogs(args[1:])
	case "reset":
		return cmdReset(args[1:])
	default:
		fmt.Fprintf(os.Stderr, "Unknown command: %s\n\n", args[0])
		printRootHelp()
		return 2
	}
}

func printRootHelp() {
	fmt.Print(`Nero Sandbox — Build. Simulate. Test. Ship.
Local-first Telegram Bot API emulator, automated testing engine, and MCP server.

Usage:
  nero <command> [flags]

Commands:
  serve       Start the local Telegram Bot API emulator and Web UI
  mcp         Start the Model Context Protocol (MCP) server (--stdio)
  doctor      Verify local environment, data directory, and port health
  version     Print Nero Sandbox version and build metadata
  project     Manage isolated sandbox projects (create, list)
  bot         Manage simulated Telegram bots (create, list)
  test        Run automated YAML/JSON test scenarios headlessly (run)
  snapshot    Create, list, or restore point-in-time workspace snapshots
  logs        Inspect recorded Bot API calls (tokens redacted)
  reset       Reset sandbox state for a project

Run 'nero <command> --help' for command-specific options.
`)
}

func envString(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func envInt(key string, fallback int) int {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		if b, err := strconv.ParseBool(v); err == nil {
			return b
		}
	}
	return fallback
}

func splitCSV(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func cmdServe(args []string) int {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	host := fs.String("host", envString("NERO_HOST", "127.0.0.1"), "Bind host (default 127.0.0.1 for local-only security; env: NERO_HOST)")
	port := fs.Int("port", envInt("NERO_PORT", 8787), "HTTP port to listen on (env: NERO_PORT)")
	headless := fs.Bool("headless", envBool("NERO_HEADLESS", false), "Run without serving the Web UI (env: NERO_HEADLESS)")
	dataDir := fs.String("data-dir", app.DefaultDataDir(), "Persistent data directory (env: NERO_DATA_DIR)")
	allowWH := fs.String("allow-webhook-hosts", envString("NERO_ALLOW_WEBHOOK_HOSTS", ""), "Comma-separated non-loopback hostnames explicitly allowed for webhooks")
	allowedHosts := fs.String("allowed-hosts", envString("NERO_ALLOWED_HOSTS", ""), "Comma-separated extra Host headers allowed (e.g. behind Nginx/Caddy reverse proxy)")
	authToken := fs.String("auth-token", envString("NERO_AUTH_TOKEN", ""), "Optional Bearer / X-Nero-Token protecting /api/v1/* and /ws on server deployments")
	allowRemote := fs.Bool("allow-remote", envBool("NERO_ALLOW_REMOTE", false), "Explicitly allow binding to a non-loopback interface (e.g. 0.0.0.0 on a Linux server)")
	seed := fs.Int64("seed", 0, "Deterministic random seed for fault injection")
	noSeedDefaults := fs.Bool("no-seed-defaults", false, "Do not auto-create a demo bot and test users on empty database")
	strictTG := fs.Bool("strict-telegram", envBool("NERO_STRICT_TELEGRAM", false), "Enable full Strict Telegram Fidelity Mode (env: NERO_STRICT_TELEGRAM)")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	if !security.IsLoopbackHost(*host) && !*allowRemote {
		fmt.Fprintf(os.Stderr, "Refusing to bind to non-loopback host %q without --allow-remote (or NERO_ALLOW_REMOTE=1).\n", *host)
		fmt.Fprintln(os.Stderr, "Tip: On Linux servers, bind to 127.0.0.1 and use SSH port forwarding (ssh -L 8787:127.0.0.1:8787) or a reverse proxy with --allowed-hosts and --auth-token.")
		return 2
	}
	if !security.IsLoopbackHost(*host) && strings.TrimSpace(*authToken) == "" {
		fmt.Fprintln(os.Stderr, "Warning: running on a non-loopback interface without --auth-token. Set --auth-token or NERO_AUTH_TOKEN to protect Control API routes.")
	}

	rt, err := app.Start(app.StartOptions{
		DataDir:           *dataDir,
		Host:              *host,
		Port:              *port,
		Headless:          *headless,
		AllowWebhookHosts: splitCSV(*allowWH),
		AllowedHosts:      splitCSV(*allowedHosts),
		AdminAuthToken:    *authToken,
		FaultSeed:         *seed,
		SeedDefaults:      !*noSeedDefaults,
		StrictTelegram:    *strictTG,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error starting Nero Sandbox: %v\n", err)
		return 1
	}

	fmt.Printf("Nero Sandbox %s listening on %s\n", app.Version, rt.Info.URL)
	if !*headless {
		fmt.Printf("  Web UI:      %s/\n", rt.Info.URL)
	} else {
		fmt.Printf("  Mode:        headless\n")
	}
	fmt.Printf("  Bot API:     %s/bot<TOKEN>/<method>\n", rt.Info.URL)
	fmt.Printf("  Data Dir:    %s\n", rt.Info.DataDir)

	if bots, err := rt.Store.ListBots(context.Background(), "default"); err == nil && len(bots) > 0 {
		fmt.Printf("  Default Bot: @%s  (token: %s)\n", bots[0].Username, bots[0].Token)
	}
	fmt.Println("Press Ctrl+C to stop.")

	sigCh := make(chan os.Signal, 1)
	signal.Notify(sigCh, os.Interrupt, syscall.SIGTERM)
	<-sigCh

	fmt.Println("\nShutting down Nero Sandbox...")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = rt.Stop(ctx)
	return 0
}

func cmdMCP(args []string) int {
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	stdio := fs.Bool("stdio", true, "Run MCP server over stdio transport (default true)")
	dataDir := fs.String("data-dir", app.DefaultDataDir(), "Persistent data directory")
	port := fs.Int("port", envInt("NERO_PORT", 8787), "Preferred local port if auto-starting embedded server")
	serverURL := fs.String("url", envString("NERO_URL", ""), "Optional URL of an already-running Nero Sandbox server (e.g. Docker or Linux server via SSH tunnel)")
	authToken := fs.String("auth-token", envString("NERO_AUTH_TOKEN", ""), "Optional Bearer/X-Nero-Token when connecting to a protected server")
	noAutoStart := fs.Bool("no-autostart", false, "Do not auto-start sandbox on startup; wait for sandbox_start tool")
	allowWH := fs.String("allow-webhook-hosts", envString("NERO_ALLOW_WEBHOOK_HOSTS", ""), "Comma-separated non-loopback hostnames allowed for webhooks")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	if !*stdio {
		fmt.Fprintln(os.Stderr, "Only --stdio transport is currently supported.")
		return 2
	}

	srv := mcpserver.NewServer(mcpserver.Options{
		DataDir:           *dataDir,
		Host:              "127.0.0.1",
		Port:              *port,
		ServerURL:         *serverURL,
		AuthToken:         *authToken,
		AutoStart:         !*noAutoStart,
		AllowWebhookHosts: splitCSV(*allowWH),
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := srv.RunStdio(ctx); err != nil && ctx.Err() == nil {
		fmt.Fprintf(os.Stderr, "[nero-mcp] error: %v\n", err)
		return 1
	}
	return 0
}

func cmdDoctor(args []string) int {
	fs := flag.NewFlagSet("doctor", flag.ContinueOnError)
	dataDir := fs.String("data-dir", app.DefaultDataDir(), "Persistent data directory")
	port := fs.Int("port", 8787, "Port to check")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	fmt.Printf("Nero Sandbox Doctor (%s)\n", app.Version)
	fmt.Printf("  Platform:     %s/%s\n", runtime.GOOS, runtime.GOARCH)
	fmt.Printf("  Data Dir:     %s\n", *dataDir)

	if err := os.MkdirAll(*dataDir, 0o750); err != nil {
		fmt.Printf("  [FAIL] Data directory not writable: %v\n", err)
		return 1
	}
	fmt.Printf("  [OK]   Data directory writable\n")

	dbPath := filepath.Join(*dataDir, "nero.db")
	st, err := storage.Open(dbPath)
	if err != nil {
		fmt.Printf("  [FAIL] SQLite check failed: %v\n", err)
		return 1
	}
	_ = st.Close()
	fmt.Printf("  [OK]   SQLite database healthy (%s)\n", dbPath)

	if info, ok := app.DiscoverRunningInstance(*dataDir); ok {
		fmt.Printf("  [OK]   Running instance detected at %s (pid=%d, version=%s)\n", info.URL, info.PID, info.Version)
	} else {
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", *port))
		if err != nil {
			fmt.Printf("  [WARN] Port 127.0.0.1:%d is in use by another process\n", *port)
		} else {
			_ = ln.Close()
			fmt.Printf("  [OK]   Port 127.0.0.1:%d is available\n", *port)
		}
	}
	return 0
}

func openStoreOrClient(dataDir string) (*storage.Store, *mcpserver.ControlClient, error) {
	if info, ok := app.DiscoverRunningInstance(dataDir); ok {
		return nil, mcpserver.NewControlClient(info.URL), nil
	}
	st, err := storage.Open(filepath.Join(dataDir, "nero.db"))
	if err != nil {
		return nil, nil, err
	}
	_, _ = st.EnsureDefaultProject(context.Background())
	return st, nil, nil
}

func cmdProject(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: nero project <create|list> [flags]")
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("project "+sub, flag.ContinueOnError)
	dataDir := fs.String("data-dir", app.DefaultDataDir(), "Data directory")
	desc := fs.String("description", "", "Project description")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	st, client, err := openStoreOrClient(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if st != nil {
		defer st.Close()
	}

	ctx := context.Background()
	switch sub {
	case "list":
		if client != nil {
			res, err := client.DoJSON(ctx, "GET", "/api/v1/projects", nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			printPrettyJSON(res)
			return 0
		}
		list, err := st.ListProjects(ctx)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		for _, p := range list {
			fmt.Printf("%-12s  %-24s  %s\n", p.ID, p.Name, p.Description)
		}
		return 0
	case "create":
		if fs.NArg() < 1 {
			fmt.Fprintln(os.Stderr, "Usage: nero project create <name> [--description ...]")
			return 2
		}
		name := fs.Arg(0)
		if client != nil {
			res, err := client.DoJSON(ctx, "POST", "/api/v1/projects", map[string]string{"name": name, "description": *desc})
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			printPrettyJSON(res)
			return 0
		}
		p := &storage.Project{Name: name, Description: *desc}
		if err := st.CreateProject(ctx, p); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		fmt.Printf("Created project %s (%s)\n", p.ID, p.Name)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "Unknown project subcommand: %s\n", sub)
		return 2
	}
}

func cmdBot(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: nero bot <create|list|snippet|diagnose> [flags]")
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("bot "+sub, flag.ContinueOnError)
	dataDir := fs.String("data-dir", app.DefaultDataDir(), "Data directory")
	projectID := fs.String("project", "default", "Project ID")
	username := fs.String("username", "", "Bot username")
	firstName := fs.String("first-name", "", "Bot display name")
	token := fs.String("token", "", "Optional custom local token")
	lang := fs.String("lang", "rust-teloxide", "SDK language for snippet (rust-teloxide, rust-frankenstein, python-aiogram, python-ptb, js-grammy, js-telegraf, go-tgbotapi, go-telebot, csharp-telegrambot, java-telegrambots, kotlin-ktgbotapi, ruby-telegram, php, curl)")
	botID := fs.Int64("bot-id", 0, "Target bot ID (defaults to first bot in project)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	st, client, err := openStoreOrClient(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if st != nil {
		defer st.Close()
	}
	ctx := context.Background()

	switch sub {
	case "list":
		if client != nil {
			res, err := client.DoJSON(ctx, "GET", "/api/v1/bots?project_id="+*projectID, nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			printPrettyJSON(res)
			return 0
		}
		bots, err := st.ListBots(ctx, *projectID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		for _, b := range bots {
			fmt.Printf("%-10d  @%-20s  token=%s\n", b.ID, b.Username, b.Token)
		}
		return 0

	case "create":
		uname := *username
		if uname == "" && fs.NArg() > 0 {
			uname = fs.Arg(0)
		}
		if uname == "" {
			uname = "nero_bot"
		}
		fname := *firstName
		if fname == "" {
			fname = uname
		}
		if client != nil {
			res, err := client.DoJSON(ctx, "POST", "/api/v1/bots", map[string]any{
				"project_id": *projectID,
				"username":   uname,
				"first_name": fname,
				"token":      *token,
			})
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			printPrettyJSON(res)
			return 0
		}
		b := &storage.BotRecord{
			ProjectID:     *projectID,
			Username:      strings.TrimPrefix(uname, "@"),
			FirstName:     fname,
			Token:         *token,
			PrivacyMode:   true,
			CanJoinGroups: true,
		}
		if err := st.CreateBot(ctx, b); err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		fmt.Printf("Created bot %d (@%s)\n  Token:   %s\n  API URL: http://127.0.0.1:8787/bot%s\n", b.ID, b.Username, b.Token, b.Token)
		return 0

	case "snippet":
		baseURL := envString("NERO_URL", "http://127.0.0.1:8787")
		var bTok string
		if client != nil {
			baseURL = client.BaseURL
			targetID := *botID
			if targetID == 0 {
				if res, err := client.DoJSON(ctx, "GET", "/api/v1/bots?project_id="+*projectID, nil); err == nil {
					if list, ok := res["bots"].([]any); ok && len(list) > 0 {
						if first, ok := list[0].(map[string]any); ok {
							if idf, ok := first["id"].(float64); ok {
								targetID = int64(idf)
							}
						}
					}
				}
			}
			if targetID > 0 {
				res, err := client.DoJSON(ctx, "GET", fmt.Sprintf("/api/v1/bots/%d/snippet?lang=%s", targetID, *lang), nil)
				if err != nil {
					fmt.Fprintf(os.Stderr, "Error: %v\n", err)
					return 1
				}
				fmt.Printf("// Nero Sandbox SDK snippet (%s)\n%s\n", res["language"], res["snippet"])
				return 0
			}
		}
		if st != nil {
			bots, _ := st.ListBots(ctx, *projectID)
			for _, b := range bots {
				if *botID == 0 || b.ID == *botID {
					bTok = b.Token
					break
				}
			}
		}
		if bTok == "" {
			fmt.Fprintln(os.Stderr, "No bot found in project; run 'nero bot create' or 'nero serve' first.")
			return 1
		}
		snip, canon, _ := emulator.BuildBotSDKSnippet(*lang, baseURL, bTok)
		fmt.Printf("// Nero Sandbox SDK snippet (%s)\n%s\n", canon, snip)
		return 0

	case "diagnose":
		if client == nil {
			fmt.Fprintln(os.Stderr, "Error: 'nero bot diagnose' requires a running Nero Sandbox instance (run 'nero serve' first).")
			return 1
		}
		targetID := *botID
		if targetID == 0 {
			if res, err := client.DoJSON(ctx, "GET", "/api/v1/bots?project_id="+*projectID, nil); err == nil {
				if list, ok := res["bots"].([]any); ok && len(list) > 0 {
					if first, ok := list[0].(map[string]any); ok {
						if idf, ok := first["id"].(float64); ok {
							targetID = int64(idf)
						}
					}
				}
			}
		}
		if targetID == 0 {
			fmt.Fprintln(os.Stderr, "No bot found in active project.")
			return 1
		}
		res, err := client.DoJSON(ctx, "GET", fmt.Sprintf("/api/v1/bots/%d/diagnose", targetID), nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		printPrettyJSON(res)
		return 0

	default:
		fmt.Fprintf(os.Stderr, "Unknown bot subcommand: %s\n", sub)
		return 2
	}
}

func cmdTest(args []string) int {
	if len(args) == 0 || args[0] != "run" {
		fmt.Fprintln(os.Stderr, "Usage: nero test run <path> [--format text|json|junit] [--parallel] [--project default] [--url ...]")
		return 2
	}
	fs := flag.NewFlagSet("test run", flag.ContinueOnError)
	format := fs.String("format", "text", "Output format: text, json, or junit")
	parallel := fs.Bool("parallel", false, "Run scenarios in parallel in isolated projects")
	dataDir := fs.String("data-dir", app.DefaultDataDir(), "Data directory")
	projectID := fs.String("project", "default", "Project ID")
	serverURL := fs.String("url", "", "Optional running Nero Sandbox URL (auto-discovers running instance if omitted)")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}
	if fs.NArg() < 1 {
		fmt.Fprintln(os.Stderr, "Error: path to scenario file or directory is required")
		return 2
	}
	target := fs.Arg(0)
	files, err := scenarios.DiscoverFiles(target)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error discovering scenarios: %v\n", err)
		return 1
	}
	if len(files) == 0 {
		fmt.Fprintf(os.Stderr, "No YAML/JSON scenario files found in %s\n", target)
		return 1
	}

	ctx := context.Background()
	var suite *scenarios.SuiteReport

	// Use running instance if explicitly specified or discovered
	liveURL := *serverURL
	if liveURL == "" {
		if info, ok := app.DiscoverRunningInstance(*dataDir); ok {
			liveURL = info.URL
		}
	}

	if liveURL != "" {
		client := mcpserver.NewControlClient(liveURL)
		start := time.Now()
		suite = &scenarios.SuiteReport{Total: len(files)}
		for _, f := range files {
			raw, err := os.ReadFile(f)
			if err != nil {
				suite.Scenarios = append(suite.Scenarios, scenarios.RunReport{ScenarioName: filepath.Base(f), Passed: false, Error: err.Error()})
				suite.Failed++
				continue
			}
			res, err := client.DoJSON(ctx, "POST", "/api/v1/scenarios/run", map[string]any{
				"project_id": *projectID,
				"content":    string(raw),
			})
			if err != nil {
				suite.Scenarios = append(suite.Scenarios, scenarios.RunReport{ScenarioName: filepath.Base(f), Passed: false, Error: err.Error()})
				suite.Failed++
				continue
			}
			b, _ := json.Marshal(res)
			var rr scenarios.RunReport
			_ = json.Unmarshal(b, &rr)
			suite.Scenarios = append(suite.Scenarios, rr)
			if rr.Passed {
				suite.Passed++
			} else {
				suite.Failed++
			}
		}
		suite.DurationMs = time.Since(start).Milliseconds()
	} else {
		// Standalone headless in-process execution
		st, err := storage.Open(filepath.Join(*dataDir, "nero.db"))
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error opening database: %v\n", err)
			return 1
		}
		defer st.Close()
		svc, err := emulator.NewService(st, emulator.Config{
			DataDir:  *dataDir,
			Security: security.DefaultConfig(),
			Version:  app.Version,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error initializing emulator: %v\n", err)
			return 1
		}
		_ = svc.SeedDefaultWorkspace(ctx, *projectID)
		suite, err = scenarios.RunSuite(ctx, svc, files, *parallel)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error running suite: %v\n", err)
			return 1
		}
	}

	switch strings.ToLower(*format) {
	case "json":
		out, _ := scenarios.FormatJSON(suite)
		fmt.Println(out)
	case "junit":
		out, _ := scenarios.FormatJUnitXML(suite)
		fmt.Print(out)
	default:
		for _, sc := range suite.Scenarios {
			badge := "PASS"
			if !sc.Passed {
				badge = "FAIL"
			}
			fmt.Printf("[%s] %s (%dms)\n", badge, sc.ScenarioName, sc.DurationMs)
			for _, st := range sc.Steps {
				mark := "✓"
				if !st.Passed {
					mark = "✗"
				}
				fmt.Printf("   %s [%s] %s: %s (%dms)\n", mark, st.Kind, st.Name, st.Message, st.DurationMs)
			}
			if sc.Error != "" {
				fmt.Printf("   Error: %s\n", sc.Error)
			}
		}
		fmt.Printf("\nSummary: %d/%d passed, %d failed (%dms)\n", suite.Passed, suite.Total, suite.Failed, suite.DurationMs)
	}

	if suite.Failed > 0 {
		return 1
	}
	return 0
}

func cmdSnapshot(args []string) int {
	if len(args) == 0 {
		fmt.Fprintln(os.Stderr, "Usage: nero snapshot <create|list|restore> [flags]")
		return 2
	}
	sub := args[0]
	fs := flag.NewFlagSet("snapshot "+sub, flag.ContinueOnError)
	dataDir := fs.String("data-dir", app.DefaultDataDir(), "Data directory")
	projectID := fs.String("project", "default", "Project ID")
	name := fs.String("name", "", "Snapshot name")
	if err := fs.Parse(args[1:]); err != nil {
		return 2
	}

	st, client, err := openStoreOrClient(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if st != nil {
		defer st.Close()
	}
	ctx := context.Background()

	switch sub {
	case "create":
		if client != nil {
			res, err := client.DoJSON(ctx, "POST", "/api/v1/snapshots", map[string]string{"project_id": *projectID, "name": *name})
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			printPrettyJSON(res)
			return 0
		}
		snap, err := st.CreateSnapshot(ctx, *projectID, *name)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		fmt.Printf("Created snapshot %s (%s, %d bytes)\n", snap.ID, snap.Name, snap.SizeBytes)
		return 0
	case "list":
		if client != nil {
			res, err := client.DoJSON(ctx, "GET", "/api/v1/snapshots?project_id="+*projectID, nil)
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			printPrettyJSON(res)
			return 0
		}
		list, err := st.ListSnapshots(ctx, *projectID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		for _, sn := range list {
			fmt.Printf("%-16s  %-24s  %d bytes  %s\n", sn.ID, sn.Name, sn.SizeBytes, sn.CreatedAt.Format(time.RFC3339))
		}
		return 0
	case "restore":
		snapID := *name
		if snapID == "" && fs.NArg() > 0 {
			snapID = fs.Arg(0)
		}
		if snapID == "" {
			fmt.Fprintln(os.Stderr, "Usage: nero snapshot restore <snapshot-id-or-name>")
			return 2
		}
		if client != nil {
			res, err := client.DoJSON(ctx, "POST", "/api/v1/snapshots/restore", map[string]string{"snapshot_id": snapID})
			if err != nil {
				fmt.Fprintf(os.Stderr, "Error: %v\n", err)
				return 1
			}
			printPrettyJSON(res)
			return 0
		}
		snap, err := st.RestoreSnapshot(ctx, snapID)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		fmt.Printf("Restored snapshot %s (%s)\n", snap.ID, snap.Name)
		return 0
	default:
		fmt.Fprintf(os.Stderr, "Unknown snapshot subcommand: %s\n", sub)
		return 2
	}
}

func cmdLogs(args []string) int {
	fs := flag.NewFlagSet("logs", flag.ContinueOnError)
	dataDir := fs.String("data-dir", app.DefaultDataDir(), "Data directory")
	projectID := fs.String("project", "default", "Project ID")
	method := fs.String("method", "", "Filter by Telegram Bot API method")
	onlyErrors := fs.Bool("errors", false, "Show only errors")
	limit := fs.Int("limit", 50, "Number of log entries")
	asJSON := fs.Bool("json", false, "Output raw JSON")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, client, err := openStoreOrClient(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if st != nil {
		defer st.Close()
	}
	ctx := context.Background()

	if client != nil {
		q := fmt.Sprintf("/api/v1/inspector/requests?project_id=%s&limit=%s", *projectID, strconv.Itoa(*limit))
		if *method != "" {
			q += "&method=" + *method
		}
		if *onlyErrors {
			q += "&errors=true"
		}
		res, err := client.DoJSON(ctx, "GET", q, nil)
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		printPrettyJSON(res)
		return 0
	}

	logs, _, err := st.ListAPIRequestLogs(ctx, storage.APIRequestFilter{
		ProjectID:  *projectID,
		APIMethod:  *method,
		OnlyErrors: *onlyErrors,
		Limit:      *limit,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if *asJSON {
		printPrettyJSON(logs)
		return 0
	}
	for _, l := range logs {
		status := "OK"
		if !l.OK {
			status = "ERR"
		}
		fmt.Printf("#%-5d %s %-4s %-22s HTTP %d %3dms %s\n",
			l.ID, l.CreatedAt.Format("15:04:05"), status, l.APIMethod, l.StatusCode, l.DurationMs, l.ErrorMessage)
	}
	return 0
}

func cmdReset(args []string) int {
	fs := flag.NewFlagSet("reset", flag.ContinueOnError)
	dataDir := fs.String("data-dir", app.DefaultDataDir(), "Data directory")
	projectID := fs.String("project", "default", "Project ID")
	keepEntities := fs.Bool("keep-entities", false, "Keep bots, users, and chats")
	if err := fs.Parse(args); err != nil {
		return 2
	}

	st, client, err := openStoreOrClient(*dataDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	if st != nil {
		defer st.Close()
	}
	ctx := context.Background()

	if client != nil {
		res, err := client.DoJSON(ctx, "POST", "/api/v1/reset", map[string]any{
			"project_id":    *projectID,
			"keep_entities": *keepEntities,
			"seed_defaults": !*keepEntities,
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "Error: %v\n", err)
			return 1
		}
		printPrettyJSON(res)
		return 0
	}
	if err := st.ResetProject(ctx, *projectID, *keepEntities); err != nil {
		fmt.Fprintf(os.Stderr, "Error: %v\n", err)
		return 1
	}
	fmt.Printf("Reset project %q (keep_entities=%v)\n", *projectID, *keepEntities)
	return 0
}

func printPrettyJSON(v any) {
	b, _ := json.MarshalIndent(v, "", "  ")
	fmt.Println(string(b))
}
