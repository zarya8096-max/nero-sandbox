package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/zarya8096-max/nero-sandbox/internal/emulator"
	"github.com/zarya8096-max/nero-sandbox/internal/scenarios"
	"github.com/zarya8096-max/nero-sandbox/internal/security"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/webui"
)

// Version is set at build time via -ldflags.
var Version = "0.1.0"

// InstanceInfo is written to <data-dir>/instance.json so CLI, GUI, and MCP share one live server.
type InstanceInfo struct {
	PID       int       `json:"pid"`
	URL       string    `json:"url"`
	Host      string    `json:"host"`
	Port      int       `json:"port"`
	Version   string    `json:"version"`
	DataDir   string    `json:"data_dir"`
	StartedAt time.Time `json:"started_at"`
}

// DefaultDataDir returns the local persistent data directory for Nero Sandbox.
func DefaultDataDir() string {
	if env := os.Getenv("NERO_DATA_DIR"); env != "" {
		return env
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return ".nero"
	}
	return filepath.Join(home, ".nero-sandbox")
}

// Runtime owns a running embedded Nero Sandbox HTTP server + SQLite store.
type Runtime struct {
	Store     *storage.Store
	Service   *emulator.Service
	Server    *http.Server
	Listener  net.Listener
	Info      InstanceInfo
	ownsState bool
	mu        sync.Mutex
	stopped   bool
}

// StartOptions configures starting a local Nero Sandbox server.
type StartOptions struct {
	DataDir           string
	Host              string
	Port              int
	Headless          bool
	AllowWebhookHosts []string
	AllowedHosts      []string
	AdminAuthToken    string
	FaultSeed         int64
	SeedDefaults      bool
	StrictTelegram    bool
}

// Start launches the Nero Sandbox HTTP server, registers instance.json, and wires the scenario runner & web UI.
func Start(opts StartOptions) (*Runtime, error) {
	if opts.DataDir == "" {
		opts.DataDir = DefaultDataDir()
	}
	if opts.Host == "" {
		opts.Host = "127.0.0.1"
	}
	if opts.Port < 0 {
		opts.Port = 8787
	}
	if err := os.MkdirAll(opts.DataDir, 0o750); err != nil {
		return nil, fmt.Errorf("create data dir: %w", err)
	}

	dbPath := filepath.Join(opts.DataDir, "nero.db")
	store, err := storage.Open(dbPath)
	if err != nil {
		return nil, err
	}

	// Listen on requested port (or fallback to an ephemeral port if port == 0)
	addr := fmt.Sprintf("%s:%d", opts.Host, opts.Port)
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		_ = store.Close()
		return nil, fmt.Errorf("listen %s: %w", addr, err)
	}
	actualPort := ln.Addr().(*net.TCPAddr).Port
	displayHost := opts.Host
	if displayHost == "0.0.0.0" || displayHost == "::" {
		displayHost = "127.0.0.1"
	}
	baseURL := fmt.Sprintf("http://%s:%d", displayHost, actualPort)

	secCfg := security.DefaultConfig()
	secCfg.BindHost = opts.Host
	secCfg.AllowWebhookHosts = opts.AllowWebhookHosts
	secCfg.AllowedHosts = opts.AllowedHosts
	secCfg.AdminAuthToken = opts.AdminAuthToken

	var fidCfg *emulator.FidelityConfig
	if opts.StrictTelegram {
		sc := emulator.StrictTelegramFidelityConfig()
		fidCfg = &sc
	}

	svc, err := emulator.NewService(store, emulator.Config{
		DataDir:   opts.DataDir,
		BaseURL:   baseURL,
		Security:  secCfg,
		Version:   Version,
		FaultSeed: opts.FaultSeed,
		Fidelity:  fidCfg,
	})
	if err != nil {
		_ = ln.Close()
		_ = store.Close()
		return nil, err
	}

	if !opts.Headless {
		svc.SetUIHandler(webui.Handler())
	}

	emulator.RegisterScenarioRunner(scenarios.NewRunner(svc))

	if opts.SeedDefaults {
		_ = svc.SeedDefaultWorkspace(context.Background(), "default")
	}

	httpSrv := &http.Server{
		Handler:           svc.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	info := InstanceInfo{
		PID:       os.Getpid(),
		URL:       baseURL,
		Host:      opts.Host,
		Port:      actualPort,
		Version:   Version,
		DataDir:   opts.DataDir,
		StartedAt: time.Now().UTC(),
	}

	rt := &Runtime{
		Store:     store,
		Service:   svc,
		Server:    httpSrv,
		Listener:  ln,
		Info:      info,
		ownsState: true,
	}
	_ = writeInstanceInfo(opts.DataDir, info)

	go func() {
		_ = httpSrv.Serve(ln)
	}()
	return rt, nil
}

// Stop gracefully shuts down the HTTP server, cleans up instance.json, and closes SQLite.
func (r *Runtime) Stop(ctx context.Context) error {
	r.mu.Lock()
	if r.stopped {
		r.mu.Unlock()
		return nil
	}
	r.stopped = true
	r.mu.Unlock()

	if r.ownsState {
		removeInstanceInfoIfOwner(r.Info.DataDir, os.Getpid())
	}
	var err error
	if r.Server != nil {
		err = r.Server.Shutdown(ctx)
	}
	if r.Store != nil {
		_ = r.Store.Close()
	}
	return err
}

// DiscoverRunningInstance probes <data-dir>/instance.json and checks /api/v1/health.
func DiscoverRunningInstance(dataDir string) (*InstanceInfo, bool) {
	if dataDir == "" {
		dataDir = DefaultDataDir()
	}
	p := filepath.Join(dataDir, "instance.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	var info InstanceInfo
	if err := json.Unmarshal(b, &info); err != nil || info.URL == "" {
		return nil, false
	}
	if !ProbeHealth(info.URL) {
		return nil, false
	}
	return &info, true
}

// ProbeHealth returns true if a Nero Sandbox server is responding at baseURL.
func ProbeHealth(baseURL string) bool {
	client := &http.Client{Timeout: 800 * time.Millisecond}
	resp, err := client.Get(baseURL + "/api/v1/health")
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	return resp.StatusCode == http.StatusOK
}

func writeInstanceInfo(dataDir string, info InstanceInfo) error {
	b, err := json.MarshalIndent(info, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dataDir, "instance.json"), b, 0o600)
}

func removeInstanceInfoIfOwner(dataDir string, pid int) {
	p := filepath.Join(dataDir, "instance.json")
	b, err := os.ReadFile(p)
	if err != nil {
		return
	}
	var info InstanceInfo
	if json.Unmarshal(b, &info) == nil && info.PID == pid {
		_ = os.Remove(p)
	}
}
