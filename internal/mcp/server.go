package mcpserver

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/zarya8096-max/nero-sandbox/internal/app"
	"github.com/zarya8096-max/nero-sandbox/internal/assertions"
	"github.com/zarya8096-max/nero-sandbox/internal/scenarios"
	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

// Options configures the Nero Sandbox MCP Server.
type Options struct {
	DataDir           string
	Host              string
	Port              int
	ServerURL         string // Optional explicit Nero Sandbox server URL (e.g. Docker or Linux server via SSH tunnel)
	AuthToken         string // Optional Bearer / X-Nero-Token for protected servers
	AutoStart         bool
	AllowWebhookHosts []string
}

// Server wraps the official MCP Go SDK server and manages shared/embedded Nero Sandbox lifecycle.
type Server struct {
	opts           Options
	mcpServer      *mcp.Server
	mu             sync.Mutex
	runtime        *app.Runtime // non-nil if this MCP process owns the embedded HTTP server
	client         *ControlClient
	activeProject  string
	activeUserID   int64
	activeBotID    int64
	connectedToExt bool
}

// NewServer constructs a Nero Sandbox MCP server with all sandbox tools registered.
func NewServer(opts Options) *Server {
	if opts.DataDir == "" {
		opts.DataDir = app.DefaultDataDir()
	}
	if opts.Host == "" {
		opts.Host = "127.0.0.1"
	}
	if opts.Port == 0 {
		opts.Port = 8787
	}

	s := &Server{
		opts:          opts,
		activeProject: "default",
	}

	impl := &mcp.Implementation{
		Name:    "nero-sandbox",
		Version: app.Version,
	}
	s.mcpServer = mcp.NewServer(impl, &mcp.ServerOptions{
		Instructions: "Nero Sandbox is a local Telegram Bot API emulator (111+ methods up through Bot API 10.5) and automated testing environment for bots in any language (Rust, Python, JS/TS, Go, C#, Java, PHP, Ruby). Start with bot_get_connection_info or bot_get_sdk_snippet, then use bot_conversation_turn for fast send+wait cycles and debug_diagnose_bot to pinpoint API errors, polling/webhook issues, or Telegram fidelity failures.",
	})

	s.registerTools()
	s.registerAdvancedTools()
	s.registerResources()
	s.registerPrompts()
	return s
}

// MCPServer returns the underlying official SDK *mcp.Server (useful for in-memory protocol testing).
func (s *Server) MCPServer() *mcp.Server {
	return s.mcpServer
}

// RunStdio connects to an existing Nero instance (or auto-starts one if configured) and runs MCP over stdio.
// All diagnostic output is strictly written to os.Stderr so os.Stdout remains pure MCP JSON-RPC.
func (s *Server) RunStdio(ctx context.Context) error {
	if s.opts.AutoStart {
		if _, err := s.ensureConnected(ctx); err != nil {
			fmt.Fprintf(os.Stderr, "[nero-mcp] warning: auto-start failed: %v\n", err)
		}
	}
	defer func() {
		s.stopOwnedRuntime(context.Background())
	}()

	return s.mcpServer.Run(ctx, &mcp.StdioTransport{})
}

// ensureConnected connects to an existing shared Nero Sandbox server or starts an embedded one.
func (s *Server) ensureConnected(ctx context.Context) (*ControlClient, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.client != nil && app.ProbeHealth(s.client.BaseURL) {
		return s.client, nil
	}

	// 0. If explicit ServerURL is configured (e.g. Docker or Linux server via SSH tunnel), attach strictly to it.
	if strings.TrimSpace(s.opts.ServerURL) != "" {
		target := strings.TrimRight(strings.TrimSpace(s.opts.ServerURL), "/")
		if !app.ProbeHealth(target) {
			return nil, fmt.Errorf("configured Nero Sandbox server at %s is not healthy/reachable", target)
		}
		s.client = NewControlClientWithToken(target, s.opts.AuthToken)
		s.connectedToExt = true
		fmt.Fprintf(os.Stderr, "[nero-mcp] connected to configured Nero Sandbox at %s\n", target)
		return s.client, nil
	}

	// 1. Try connecting to an already-running shared Nero instance via instance.json
	if info, ok := app.DiscoverRunningInstance(s.opts.DataDir); ok {
		s.client = NewControlClientWithToken(info.URL, s.opts.AuthToken)
		s.connectedToExt = true
		fmt.Fprintf(os.Stderr, "[nero-mcp] attached to existing Nero Sandbox at %s (pid=%d)\n", info.URL, info.PID)
		return s.client, nil
	}

	// 1b. Probe configured local Host:Port directly (detects Docker Compose or systemd instances cleanly)
	probeURL := fmt.Sprintf("http://%s:%d", s.opts.Host, s.opts.Port)
	if app.ProbeHealth(probeURL) {
		s.client = NewControlClientWithToken(probeURL, s.opts.AuthToken)
		s.connectedToExt = true
		fmt.Fprintf(os.Stderr, "[nero-mcp] attached to running Nero Sandbox at %s\n", probeURL)
		return s.client, nil
	}

	// 2. Start an embedded local server (try preferred port, fallback to ephemeral local port if occupied)
	rt, err := app.Start(app.StartOptions{
		DataDir:           s.opts.DataDir,
		Host:              s.opts.Host,
		Port:              s.opts.Port,
		Headless:          false,
		AllowWebhookHosts: s.opts.AllowWebhookHosts,
		SeedDefaults:      true,
	})
	if err != nil {
		// Retry on ephemeral local port so MCP never fails due to port collision
		rt, err = app.Start(app.StartOptions{
			DataDir:           s.opts.DataDir,
			Host:              s.opts.Host,
			Port:              0,
			Headless:          false,
			AllowWebhookHosts: s.opts.AllowWebhookHosts,
			SeedDefaults:      true,
		})
		if err != nil {
			return nil, fmt.Errorf("failed to start local Nero Sandbox: %w", err)
		}
	}

	s.runtime = rt
	s.connectedToExt = false
	s.client = NewControlClient(rt.Info.URL)
	fmt.Fprintf(os.Stderr, "[nero-mcp] started embedded Nero Sandbox at %s\n", rt.Info.URL)
	return s.client, nil
}

func (s *Server) stopOwnedRuntime(ctx context.Context) {
	s.mu.Lock()
	rt := s.runtime
	s.runtime = nil
	if rt != nil {
		s.client = nil
	}
	s.mu.Unlock()
	if rt != nil {
		_ = rt.Stop(ctx)
	}
}

func (s *Server) projectOrActive(proj string) string {
	if proj != "" {
		return proj
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.activeProject == "" {
		return "default"
	}
	return s.activeProject
}

// Helper for typed MCP tool responses returning arbitrary JSON maps cleanly.
type ToolResult map[string]any

func okRes(m map[string]any) (*mcp.CallToolResult, ToolResult, error) {
	return nil, ToolResult(m), nil
}

func errRes(err error) (*mcp.CallToolResult, ToolResult, error) {
	return nil, nil, err
}

func (s *Server) registerTools() {
	// --- 1. Sandbox Lifecycle ---

	type EmptyIn struct{}

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "sandbox_status",
		Description: "Get current Nero Sandbox status, base URL, active project, and counts of bots, users, chats, messages, and API errors.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ EmptyIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return okRes(map[string]any{"status": "stopped", "error": err.Error()})
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/status"+buildQuery(map[string]string{"project_id": s.projectOrActive("")}), nil)
		if err != nil {
			return errRes(err)
		}
		res["shared_external_instance"] = s.connectedToExt
		return okRes(res)
	})

	type SandboxStartIn struct {
		Port int `json:"port,omitempty" jsonschema:"Preferred local port on 127.0.0.1 (default 8787)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "sandbox_start",
		Description: "Ensure the local Nero Sandbox server is running (attaches to existing instance if healthy or starts one on 127.0.0.1).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SandboxStartIn) (*mcp.CallToolResult, ToolResult, error) {
		if in.Port > 0 {
			s.mu.Lock()
			s.opts.Port = in.Port
			s.mu.Unlock()
		}
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		return okRes(map[string]any{"status": "running", "base_url": c.BaseURL, "shared_external_instance": s.connectedToExt})
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "sandbox_stop",
		Description: "Stop the embedded Nero Sandbox server if it was started by this MCP session (does not kill external user-started servers).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ EmptyIn) (*mcp.CallToolResult, ToolResult, error) {
		s.mu.Lock()
		owned := s.runtime != nil
		s.mu.Unlock()
		if !owned {
			return okRes(map[string]any{"stopped": false, "reason": "connected to external instance or already stopped"})
		}
		s.stopOwnedRuntime(ctx)
		return okRes(map[string]any{"stopped": true})
	})

	type SandboxResetIn struct {
		ProjectID    string `json:"project_id,omitempty" jsonschema:"Project ID to reset (defaults to active project)"`
		KeepEntities bool   `json:"keep_entities,omitempty" jsonschema:"If true, keeps bots, users, and chats while clearing messages, logs, updates, and payments"`
		Confirm      bool   `json:"confirm" jsonschema:"Must be true to confirm destructive reset of sandbox test state"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "sandbox_reset",
		Description: "Reset simulated messages, updates, payments, faults, and logs in a project. Requires confirm=true.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SandboxResetIn) (*mcp.CallToolResult, ToolResult, error) {
		if !in.Confirm {
			return errRes(errors.New("confirmation required: pass confirm=true to reset sandbox state"))
		}
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/reset", map[string]any{
			"project_id":    s.projectOrActive(in.ProjectID),
			"keep_entities": in.KeepEntities,
			"seed_defaults": !in.KeepEntities,
		})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// --- 2. Projects ---

	type ProjectCreateIn struct {
		Name        string `json:"name" jsonschema:"Unique name for the new sandbox project"`
		Description string `json:"description,omitempty" jsonschema:"Optional project description"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "project_create",
		Description: "Create an isolated Nero Sandbox project workspace.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectCreateIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/projects", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "project_list",
		Description: "List all sandbox projects.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ EmptyIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/projects", nil)
		if err != nil {
			return errRes(err)
		}
		res["active_project"] = s.projectOrActive("")
		return okRes(res)
	})

	type ProjectSelectIn struct {
		ProjectID string `json:"project_id" jsonschema:"Project ID to select as active for subsequent MCP calls"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "project_select",
		Description: "Select the active project for subsequent MCP tool calls.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectSelectIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		proj, err := c.DoJSON(ctx, "GET", "/api/v1/projects/"+in.ProjectID, nil)
		if err != nil {
			return errRes(err)
		}
		s.mu.Lock()
		s.activeProject = in.ProjectID
		s.mu.Unlock()
		return okRes(map[string]any{"active_project": in.ProjectID, "project": proj})
	})

	// --- 3. Bots ---

	type BotCreateIn struct {
		ProjectID   string `json:"project_id,omitempty" jsonschema:"Project ID (defaults to active project)"`
		Username    string `json:"username" jsonschema:"Bot username without @ (e.g. my_shop_bot)"`
		FirstName   string `json:"first_name,omitempty" jsonschema:"Display name for the bot"`
		Token       string `json:"token,omitempty" jsonschema:"Optional custom local fake token; auto-generated if omitted"`
		PrivacyMode *bool  `json:"privacy_mode,omitempty" jsonschema:"Enable Telegram group privacy mode (default true)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "bot_create",
		Description: "Create a local simulated Telegram bot and return its fake token and local API Base URL.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in BotCreateIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		in.ProjectID = s.projectOrActive(in.ProjectID)
		res, err := c.DoJSON(ctx, "POST", "/api/v1/bots", in)
		if err != nil {
			return errRes(err)
		}
		if bm, ok := res["bot"].(map[string]any); ok {
			if idf, ok := bm["id"].(float64); ok {
				s.mu.Lock()
				s.activeBotID = int64(idf)
				s.mu.Unlock()
			}
		}
		return okRes(res)
	})

	type ProjectFilterIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"Project ID (defaults to active project)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "bot_list",
		Description: "List all simulated bots in the project.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectFilterIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/bots"+buildQuery(map[string]string{"project_id": s.projectOrActive(in.ProjectID)}), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type BotIDIn struct {
		BotID int64 `json:"bot_id,omitempty" jsonschema:"Bot ID (defaults to first/active bot)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "bot_get_connection_info",
		Description: "Get local Telegram Bot API base_url, api_url, and fake bot token to configure your bot library.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in BotIDIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		botID, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", fmt.Sprintf("/api/v1/bots/%d", botID), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "bot_get_status",
		Description: "Get bot status including pending updates count, webhook info, and virtual Star balance.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in BotIDIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		botID, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", fmt.Sprintf("/api/v1/bots/%d", botID), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// --- 4. Virtual Users ---

	type UserCreateIn struct {
		ProjectID    string `json:"project_id,omitempty" jsonschema:"Project ID"`
		Username     string `json:"username,omitempty" jsonschema:"Username without @"`
		FirstName    string `json:"first_name" jsonschema:"User first name"`
		LastName     string `json:"last_name,omitempty" jsonschema:"User last name"`
		LanguageCode string `json:"language_code,omitempty" jsonschema:"IETF language tag (e.g. en, fa, de)"`
		IsPremium    bool   `json:"is_premium,omitempty" jsonschema:"Whether user has Telegram Premium"`
		StarBalance  int    `json:"star_balance,omitempty" jsonschema:"Virtual Telegram Stars balance (default 1000)"`
		Tags         string `json:"tags,omitempty" jsonschema:"Comma-separated persona tags"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "user_create",
		Description: "Create a virtual test user persona with customizable username, premium flag, language, and virtual Stars balance.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in UserCreateIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		in.ProjectID = s.projectOrActive(in.ProjectID)
		res, err := c.DoJSON(ctx, "POST", "/api/v1/users", in)
		if err != nil {
			return errRes(err)
		}
		if idf, ok := res["id"].(float64); ok {
			s.mu.Lock()
			s.activeUserID = int64(idf)
			s.mu.Unlock()
		}
		return okRes(res)
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "user_list",
		Description: "List all virtual test users in the project.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectFilterIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/users"+buildQuery(map[string]string{"project_id": s.projectOrActive(in.ProjectID)}), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type UserUpdateIn struct {
		UserID       int64   `json:"user_id" jsonschema:"Virtual user ID to update"`
		Username     *string `json:"username,omitempty" jsonschema:"New username"`
		FirstName    *string `json:"first_name,omitempty" jsonschema:"New first name"`
		LanguageCode *string `json:"language_code,omitempty" jsonschema:"New language code"`
		IsPremium    *bool   `json:"is_premium,omitempty" jsonschema:"Toggle premium status"`
		IsBanned     *bool   `json:"is_banned,omitempty" jsonschema:"Toggle banned/blocked status"`
		StarBalance  *int    `json:"star_balance,omitempty" jsonschema:"Set virtual Stars balance"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "user_update",
		Description: "Update attributes of an existing virtual user persona.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in UserUpdateIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "PATCH", fmt.Sprintf("/api/v1/users/%d", in.UserID), in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type UserSwitchIn struct {
		UserID int64 `json:"user_id" jsonschema:"Virtual user ID to set as active sender"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "user_switch",
		Description: "Switch the active virtual user persona without restarting the bot.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in UserSwitchIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		u, err := c.DoJSON(ctx, "GET", fmt.Sprintf("/api/v1/users/%d", in.UserID), nil)
		if err != nil {
			return errRes(err)
		}
		s.mu.Lock()
		s.activeUserID = in.UserID
		s.mu.Unlock()
		return okRes(map[string]any{"active_user_id": in.UserID, "user": u})
	})

	// --- 5. Chats & Permissions ---

	type ChatCreateIn struct {
		ProjectID   string `json:"project_id,omitempty" jsonschema:"Project ID"`
		Type        string `json:"type" jsonschema:"Chat type: group, supergroup, or channel"`
		Title       string `json:"title" jsonschema:"Chat title"`
		Username    string `json:"username,omitempty" jsonschema:"Optional public @username"`
		OwnerUserID int64  `json:"owner_user_id,omitempty" jsonschema:"Virtual user ID who owns the chat"`
		BotID       int64  `json:"bot_id,omitempty" jsonschema:"Bot ID to add to the chat"`
		BotIsAdmin  bool   `json:"bot_is_admin,omitempty" jsonschema:"Whether the bot has administrator rights"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "chat_create",
		Description: "Create a simulated group, supergroup, or channel.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ChatCreateIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		in.ProjectID = s.projectOrActive(in.ProjectID)
		res, err := c.DoJSON(ctx, "POST", "/api/v1/chats", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "chat_list",
		Description: "List all simulated chats (private, group, supergroup, channel) in the project.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectFilterIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/chats"+buildQuery(map[string]string{"project_id": s.projectOrActive(in.ProjectID)}), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type ChatMemberIn struct {
		ChatID             int64  `json:"chat_id" jsonschema:"Target chat ID"`
		UserID             int64  `json:"user_id" jsonschema:"User or Bot ID"`
		Status             string `json:"status,omitempty" jsonschema:"Role: creator, administrator, member, restricted, left, kicked"`
		CanSendMessages    bool   `json:"can_send_messages,omitempty" jsonschema:"Allow sending messages"`
		CanDeleteMessages  bool   `json:"can_delete_messages,omitempty" jsonschema:"Allow deleting messages"`
		CanPinMessages     bool   `json:"can_pin_messages,omitempty" jsonschema:"Allow pinning messages"`
		CanRestrictMembers bool   `json:"can_restrict_members,omitempty" jsonschema:"Allow restricting/banning members"`
		CanPromoteMembers  bool   `json:"can_promote_members,omitempty" jsonschema:"Allow promoting members"`
		CanPostMessages    bool   `json:"can_post_messages,omitempty" jsonschema:"Allow posting in channel"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "chat_add_member",
		Description: "Add a virtual user or bot to a group, supergroup, or channel with specified role and permissions.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ChatMemberIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", fmt.Sprintf("/api/v1/chats/%d/members", in.ChatID), in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type ChatRemoveMemberIn struct {
		ChatID int64 `json:"chat_id" jsonschema:"Target chat ID"`
		UserID int64 `json:"user_id" jsonschema:"User or Bot ID to remove"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "chat_remove_member",
		Description: "Remove a user or bot from a group, supergroup, or channel.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ChatRemoveMemberIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "DELETE", fmt.Sprintf("/api/v1/chats/%d/members?user_id=%d", in.ChatID, in.UserID), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "chat_set_permissions",
		Description: "Update a member's or bot's role and granular permissions inside a simulated chat.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ChatMemberIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "PUT", fmt.Sprintf("/api/v1/chats/%d/members", in.ChatID), in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// --- 6. Messages & Buttons ---

	type MessageSendIn struct {
		ProjectID    string `json:"project_id,omitempty" jsonschema:"Project ID"`
		BotID        int64  `json:"bot_id,omitempty" jsonschema:"Target bot ID (defaults to active/first bot)"`
		UserID       int64  `json:"user_id,omitempty" jsonschema:"Sender virtual user ID (defaults to active/first user)"`
		ChatID       int64  `json:"chat_id,omitempty" jsonschema:"Target chat ID (defaults to private chat with user_id)"`
		Text         string `json:"text" jsonschema:"Message text or bot command (e.g. /start)"`
		ReplyToMsgID int64  `json:"reply_to_message_id,omitempty" jsonschema:"Optional message_id to reply to"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "message_send",
		Description: "Send a message from a virtual user to a bot or chat, queuing a real Telegram Update for the bot.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in MessageSendIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		in.ProjectID = s.projectOrActive(in.ProjectID)
		if in.UserID == 0 {
			if uid, uerr := s.resolveUserID(ctx, c, 0); uerr == nil {
				in.UserID = uid
			}
		}
		if in.BotID == 0 {
			if bid, berr := s.resolveBotID(ctx, c, 0); berr == nil {
				in.BotID = bid
			}
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/messages/send", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type MessageListIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"Project ID"`
		ChatID    int64  `json:"chat_id,omitempty" jsonschema:"Optional chat ID filter"`
		Search    string `json:"search,omitempty" jsonschema:"Optional case-insensitive text search"`
		Limit     int    `json:"limit,omitempty" jsonschema:"Max messages to return (default 50)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "message_list",
		Description: "List messages in a chat or project, including bot replies, inline buttons, edits, and deletions.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in MessageListIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		q := map[string]string{"project_id": s.projectOrActive(in.ProjectID), "search": in.Search}
		if in.ChatID != 0 {
			q["chat_id"] = strconv.FormatInt(in.ChatID, 10)
		}
		if in.Limit > 0 {
			q["limit"] = strconv.Itoa(in.Limit)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/messages"+buildQuery(q), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type MessageGetIn struct {
		ChatID    int64 `json:"chat_id" jsonschema:"Chat ID"`
		MessageID int64 `json:"message_id" jsonschema:"Message ID within the chat"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "message_get",
		Description: "Fetch a specific message by chat_id and message_id.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in MessageGetIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/messages"+buildQuery(map[string]string{
			"project_id": s.projectOrActive(""),
			"chat_id":    strconv.FormatInt(in.ChatID, 10),
			"limit":      "500",
		}), nil)
		if err != nil {
			return errRes(err)
		}
		if msgs, ok := res["messages"].([]any); ok {
			for _, raw := range msgs {
				if m, ok := raw.(map[string]any); ok {
					if mid, ok := m["message_id"].(float64); ok && int64(mid) == in.MessageID {
						return okRes(m)
					}
				}
			}
		}
		return errRes(fmt.Errorf("message %d not found in chat %d", in.MessageID, in.ChatID))
	})

	type MessageEditIn struct {
		ChatID    int64  `json:"chat_id" jsonschema:"Chat ID"`
		MessageID int64  `json:"message_id" jsonschema:"Message ID to edit"`
		BotID     int64  `json:"bot_id,omitempty" jsonschema:"Bot ID to notify with edited_message update"`
		Text      string `json:"text" jsonschema:"Updated message text"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "message_edit",
		Description: "Edit a message as a virtual user and emit an edited_message Update to the bot.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in MessageEditIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/messages/edit", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type MessageDeleteIn struct {
		ChatID    int64 `json:"chat_id" jsonschema:"Chat ID"`
		MessageID int64 `json:"message_id" jsonschema:"Message ID to delete"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "message_delete",
		Description: "Mark a message as deleted in a chat.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in MessageDeleteIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/messages/delete", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type ButtonListIn struct {
		ChatID int64 `json:"chat_id,omitempty" jsonschema:"Chat ID to inspect for inline/reply buttons"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "button_list",
		Description: "List all inline keyboard buttons currently rendered on active messages in a chat.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ButtonListIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		q := map[string]string{"project_id": s.projectOrActive(""), "limit": "200"}
		if in.ChatID != 0 {
			q["chat_id"] = strconv.FormatInt(in.ChatID, 10)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/messages"+buildQuery(q), nil)
		if err != nil {
			return errRes(err)
		}
		buttons := make([]map[string]any, 0)
		if msgs, ok := res["messages"].([]any); ok {
			for _, raw := range msgs {
				m, _ := raw.(map[string]any)
				if del, _ := m["deleted"].(bool); del {
					continue
				}
				rmStr, _ := m["reply_markup_json"].(string)
				if rmStr == "" {
					continue
				}
				var ikm telegram.InlineKeyboardMarkup
				if json.Unmarshal([]byte(rmStr), &ikm) == nil {
					for _, row := range ikm.InlineKeyboard {
						for _, btn := range row {
							buttons = append(buttons, map[string]any{
								"chat_id":       m["chat_id"],
								"message_id":    m["message_id"],
								"text":          btn.Text,
								"callback_data": btn.CallbackData,
								"url":           btn.URL,
							})
						}
					}
				}
			}
		}
		return okRes(map[string]any{"buttons": buttons})
	})

	type ButtonClickIn struct {
		UserID       int64  `json:"user_id,omitempty" jsonschema:"Virtual user ID clicking the button"`
		BotID        int64  `json:"bot_id,omitempty" jsonschema:"Bot ID"`
		ChatID       int64  `json:"chat_id" jsonschema:"Chat ID containing the message"`
		MessageID    int64  `json:"message_id" jsonschema:"Message ID containing the inline keyboard"`
		ButtonText   string `json:"button_text,omitempty" jsonschema:"Button label text to click"`
		CallbackData string `json:"callback_data,omitempty" jsonschema:"Exact callback_data to click"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "button_click",
		Description: "Click an inline keyboard button as a virtual user, queueing a callback_query Update for the bot.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ButtonClickIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		if in.UserID == 0 {
			if uid, uerr := s.resolveUserID(ctx, c, 0); uerr == nil {
				in.UserID = uid
			}
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/buttons/click", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// --- 7. Payments & Virtual Telegram Stars ---

	type PaymentSimIn struct {
		InvoiceID          string `json:"invoice_id,omitempty" jsonschema:"Invoice ID (defaults to latest invoice in project)"`
		UserID             int64  `json:"user_id,omitempty" jsonschema:"Paying virtual user ID"`
		Status             string `json:"status" jsonschema:"Simulation outcome: success, failed, cancelled, delay, or duplicate"`
		DelayMs            int    `json:"delay_ms,omitempty" jsonschema:"Optional payment delay in milliseconds"`
		SkipPreCheckout    bool   `json:"skip_pre_checkout,omitempty" jsonschema:"Skip waiting for bot answerPreCheckoutQuery"`
		PreCheckoutTimeout int    `json:"pre_checkout_timeout_ms,omitempty" jsonschema:"Timeout in ms waiting for answerPreCheckoutQuery (default 3000)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "payment_simulate",
		Description: "Simulate a virtual Telegram Stars or invoice payment (success, failed, cancelled, delay, duplicate).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PaymentSimIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		if in.UserID == 0 {
			if uid, uerr := s.resolveUserID(ctx, c, 0); uerr == nil {
				in.UserID = uid
			}
		}
		if in.InvoiceID == "" {
			invsRes, err := c.DoJSON(ctx, "GET", "/api/v1/invoices"+buildQuery(map[string]string{"project_id": s.projectOrActive("")}), nil)
			if err == nil {
				if list, ok := invsRes["invoices"].([]any); ok && len(list) > 0 {
					if first, ok := list[0].(map[string]any); ok {
						in.InvoiceID, _ = first["id"].(string)
					}
				}
			}
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/payments/simulate", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type PaymentStatusIn struct {
		ProjectID string `json:"project_id,omitempty" jsonschema:"Project ID"`
		BotID     int64  `json:"bot_id,omitempty" jsonschema:"Optional bot ID filter"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "payment_get_status",
		Description: "List virtual invoices, payment statuses, and charge IDs in the project.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PaymentStatusIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		q := map[string]string{"project_id": s.projectOrActive(in.ProjectID)}
		if in.BotID > 0 {
			q["bot_id"] = strconv.FormatInt(in.BotID, 10)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/invoices"+buildQuery(q), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// --- 8. Updates, Inspector & Logs ---

	type UpdateInjectIn struct {
		BotID  int64          `json:"bot_id,omitempty" jsonschema:"Target bot ID"`
		Update map[string]any `json:"update" jsonschema:"Raw Telegram Update JSON object to enqueue"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "update_inject",
		Description: "Inject a custom raw Telegram Update JSON payload into a bot's update queue or webhook.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in UpdateInjectIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		bid, err := s.resolveBotID(ctx, c, in.BotID)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/updates/inject", map[string]any{"bot_id": bid, "update": in.Update})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type UpdateListIn struct {
		BotID int64 `json:"bot_id,omitempty" jsonschema:"Optional bot ID filter"`
		Limit int   `json:"limit,omitempty" jsonschema:"Max updates to return"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "update_list",
		Description: "List recent Telegram Updates queued or delivered for bots in the project.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in UpdateListIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		q := map[string]string{"project_id": s.projectOrActive("")}
		if in.BotID > 0 {
			q["bot_id"] = strconv.FormatInt(in.BotID, 10)
		}
		if in.Limit > 0 {
			q["limit"] = strconv.Itoa(in.Limit)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/updates"+buildQuery(q), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type APIRequestsListIn struct {
		BotID      int64  `json:"bot_id,omitempty" jsonschema:"Optional bot ID filter"`
		Method     string `json:"method,omitempty" jsonschema:"Filter by Telegram API method (e.g. sendMessage)"`
		OnlyErrors bool   `json:"only_errors,omitempty" jsonschema:"Return only failed API calls"`
		Limit      int    `json:"limit,omitempty" jsonschema:"Max results (default 50)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "api_requests_list",
		Description: "Inspect recorded Telegram Bot API requests and responses (with bot tokens automatically redacted).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in APIRequestsListIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		q := map[string]string{"project_id": s.projectOrActive(""), "method": in.Method}
		if in.BotID > 0 {
			q["bot_id"] = strconv.FormatInt(in.BotID, 10)
		}
		if in.OnlyErrors {
			q["errors"] = "true"
		}
		if in.Limit > 0 {
			q["limit"] = strconv.Itoa(in.Limit)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/inspector/requests"+buildQuery(q), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type APIRequestGetIn struct {
		RequestID int64 `json:"request_id" jsonschema:"API request log ID"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "api_request_get",
		Description: "Get full headers, request body, response body, and timing for one API request log entry.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in APIRequestGetIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", fmt.Sprintf("/api/v1/inspector/requests/%d", in.RequestID), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "logs_get",
		Description: "Fetch recent API execution logs and webhook delivery attempts.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in APIRequestsListIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		limit := in.Limit
		if limit <= 0 {
			limit = 50
		}
		reqs, err := c.DoJSON(ctx, "GET", "/api/v1/inspector/requests"+buildQuery(map[string]string{
			"project_id": s.projectOrActive(""),
			"limit":      strconv.Itoa(limit),
		}), nil)
		if err != nil {
			return errRes(err)
		}
		whs, _ := c.DoJSON(ctx, "GET", "/api/v1/webhooks/deliveries"+buildQuery(map[string]string{
			"project_id": s.projectOrActive(""),
			"limit":      strconv.Itoa(limit),
		}), nil)
		return okRes(map[string]any{"api_requests": reqs["requests"], "webhook_deliveries": whs["deliveries"]})
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "errors_get",
		Description: "Return all failed Bot API calls and failed webhook deliveries for quick debugging.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectFilterIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		proj := s.projectOrActive(in.ProjectID)
		reqs, err := c.DoJSON(ctx, "GET", "/api/v1/inspector/requests"+buildQuery(map[string]string{
			"project_id": proj,
			"errors":     "true",
			"limit":      "100",
		}), nil)
		if err != nil {
			return errRes(err)
		}
		whRes, _ := c.DoJSON(ctx, "GET", "/api/v1/webhooks/deliveries"+buildQuery(map[string]string{
			"project_id": proj,
			"limit":      "100",
		}), nil)
		failedWH := make([]any, 0)
		if deliveries, ok := whRes["deliveries"].([]any); ok {
			for _, raw := range deliveries {
				if dm, ok := raw.(map[string]any); ok {
					if succ, _ := dm["success"].(bool); !succ {
						failedWH = append(failedWH, dm)
					}
				}
			}
		}
		reqs["failed_webhook_deliveries"] = failedWH
		reqs["failed_webhook_count"] = len(failedWH)
		return okRes(reqs)
	})

	// --- 9. Fault Injection ---

	type FaultEnableIn struct {
		Type        string  `json:"type" jsonschema:"Fault type: http_400, http_401, http_403, http_429, http_500, http_502, http_503, http_504, rate_limit, timeout, network_delay, connection_reset, duplicate_update, out_of_order_update, dropped_update, webhook_failure, invalid_api_response"`
		BotID       int64   `json:"bot_id,omitempty" jsonschema:"Optional target bot ID (0 = all bots)"`
		Method      string  `json:"method,omitempty" jsonschema:"Optional target Telegram API method (e.g. sendMessage)"`
		Probability float64 `json:"probability,omitempty" jsonschema:"Probability 0.0-1.0 (default 1.0)"`
		DelayMs     int     `json:"delay_ms,omitempty" jsonschema:"Delay in ms for network_delay or timeout"`
		RetryAfter  int     `json:"retry_after,omitempty" jsonschema:"Retry-After seconds for http_429 / rate_limit"`
		MaxCount    int     `json:"max_count,omitempty" jsonschema:"Max times to trigger before auto-disabling (0 = unlimited)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "fault_enable",
		Description: "Enable a fault injection rule on simulated Bot API or update delivery.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in FaultEnableIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/faults", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type FaultDisableIn struct {
		RuleID string `json:"rule_id,omitempty" jsonschema:"Fault rule ID to disable (omit to clear all rules)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "fault_disable",
		Description: "Disable a specific fault injection rule by rule_id, or clear all active faults if rule_id is omitted.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in FaultDisableIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		if in.RuleID == "" {
			res, err := c.DoJSON(ctx, "DELETE", "/api/v1/faults", nil)
			if err != nil {
				return errRes(err)
			}
			return okRes(res)
		}
		res, err := c.DoJSON(ctx, "DELETE", "/api/v1/faults/"+in.RuleID, nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "fault_list",
		Description: "List active fault injection rules and current PRNG seed.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ EmptyIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/faults", nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// --- 10. Scenarios, Assertions, Snapshots & Reports ---

	type ScenarioSaveIn struct {
		Name    string `json:"name" jsonschema:"Scenario name"`
		Format  string `json:"format,omitempty" jsonschema:"yaml or json (default yaml)"`
		Content string `json:"content" jsonschema:"Full YAML or JSON scenario definition"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "scenario_create",
		Description: "Validate and save an automated test scenario (YAML or JSON) in the active project.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ScenarioSaveIn) (*mcp.CallToolResult, ToolResult, error) {
		if _, err := scenarios.Parse(in.Content); err != nil {
			return errRes(err)
		}
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/scenarios", map[string]any{
			"project_id": s.projectOrActive(""),
			"name":       in.Name,
			"format":     in.Format,
			"content":    in.Content,
		})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type ScenarioValidateIn struct {
		Content string `json:"content" jsonschema:"YAML or JSON scenario document to validate"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "scenario_validate",
		Description: "Validate a YAML or JSON scenario against the Nero Sandbox schema without executing it.",
	}, func(_ context.Context, _ *mcp.CallToolRequest, in ScenarioValidateIn) (*mcp.CallToolResult, ToolResult, error) {
		sc, err := scenarios.Parse(in.Content)
		if err != nil {
			return okRes(map[string]any{"valid": false, "error": err.Error()})
		}
		return okRes(map[string]any{"valid": true, "name": sc.Name, "step_count": len(sc.Steps)})
	})

	type ScenarioRunIn struct {
		ScenarioID string `json:"scenario_id,omitempty" jsonschema:"Saved scenario ID or name"`
		Content    string `json:"content,omitempty" jsonschema:"Inline YAML or JSON scenario to execute"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "scenario_run",
		Description: "Execute an automated YAML/JSON test scenario against the live sandbox and return step-by-step pass/fail results.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ScenarioRunIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/scenarios/run", map[string]any{
			"project_id":  s.projectOrActive(""),
			"scenario_id": in.ScenarioID,
			"content":     in.Content,
		})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "scenario_list",
		Description: "List saved automated test scenarios in the project.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectFilterIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/scenarios"+buildQuery(map[string]string{"project_id": s.projectOrActive(in.ProjectID)}), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	// Dedicated assertion tools for AI coding agents
	type AssertMessageIn struct {
		ChatID      int64  `json:"chat_id,omitempty" jsonschema:"Chat ID filter"`
		Text        string `json:"text,omitempty" jsonschema:"Substring expected in a message"`
		Pattern     string `json:"pattern,omitempty" jsonschema:"Regex pattern expected in a message"`
		FromBotOnly bool   `json:"from_bot_only,omitempty" jsonschema:"Only check bot messages"`
		TimeoutMs   int    `json:"timeout_ms,omitempty" jsonschema:"Wait timeout in ms (default 3000)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "assert_message",
		Description: "Wait for and assert that a message matching text or regex exists in the chat.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in AssertMessageIn) (*mcp.CallToolResult, ToolResult, error) {
		spec := assertions.Spec{
			Type:        "message_contains",
			ChatID:      in.ChatID,
			Text:        in.Text,
			Pattern:     in.Pattern,
			FromBotOnly: in.FromBotOnly,
			TimeoutMs:   in.TimeoutMs,
		}
		if in.Pattern != "" {
			spec.Type = "message_regex"
		} else if in.Text == "" {
			spec.Type = "message_exists"
		}
		return s.runDirectAssertion(ctx, spec)
	})

	type AssertButtonIn struct {
		ChatID       int64  `json:"chat_id,omitempty" jsonschema:"Chat ID filter"`
		ButtonText   string `json:"button_text,omitempty" jsonschema:"Expected button text"`
		CallbackData string `json:"callback_data,omitempty" jsonschema:"Expected callback_data"`
		TimeoutMs    int    `json:"timeout_ms,omitempty" jsonschema:"Wait timeout in ms (default 3000)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "assert_button",
		Description: "Wait for and assert that an inline or reply button exists in the chat.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in AssertButtonIn) (*mcp.CallToolResult, ToolResult, error) {
		return s.runDirectAssertion(ctx, assertions.Spec{
			Type:         "button_exists",
			ChatID:       in.ChatID,
			ButtonText:   in.ButtonText,
			CallbackData: in.CallbackData,
			TimeoutMs:    in.TimeoutMs,
		})
	})

	type AssertPaymentIn struct {
		Currency  string `json:"currency,omitempty" jsonschema:"Expected invoice currency (e.g. XTR)"`
		Status    string `json:"status,omitempty" jsonschema:"Expected payment status (pending, paid, failed, cancelled, refunded)"`
		TimeoutMs int    `json:"timeout_ms,omitempty" jsonschema:"Wait timeout in ms (default 3000)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "assert_payment",
		Description: "Assert an invoice exists or has reached an expected virtual payment status.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in AssertPaymentIn) (*mcp.CallToolResult, ToolResult, error) {
		spec := assertions.Spec{
			Type:      "invoice_exists",
			Currency:  in.Currency,
			Status:    in.Status,
			TimeoutMs: in.TimeoutMs,
		}
		if in.Status != "" {
			spec.Type = "payment_status"
		}
		return s.runDirectAssertion(ctx, spec)
	})

	type AssertNoErrorsIn struct {
		BotID int64 `json:"bot_id,omitempty" jsonschema:"Optional bot ID filter"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "assert_no_errors",
		Description: "Assert that zero Bot API errors have been recorded in the active project.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in AssertNoErrorsIn) (*mcp.CallToolResult, ToolResult, error) {
		return s.runDirectAssertion(ctx, assertions.Spec{
			Type:      "no_errors",
			BotID:     in.BotID,
			TimeoutMs: 200,
		})
	})

	// Snapshots & Test Reports
	type SnapshotCreateIn struct {
		Name string `json:"name,omitempty" jsonschema:"Human-readable snapshot name"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "snapshot_create",
		Description: "Create a point-in-time snapshot of the active project's bots, users, chats, messages, and invoices.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SnapshotCreateIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/snapshots", map[string]any{
			"project_id": s.projectOrActive(""),
			"name":       in.Name,
		})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type SnapshotRestoreIn struct {
		SnapshotID string `json:"snapshot_id" jsonschema:"Snapshot ID or name to restore"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "snapshot_restore",
		Description: "Restore a project back to a previously saved snapshot.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in SnapshotRestoreIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/snapshots/restore", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "fidelity_get",
		Description: "Inspect active Strict Telegram Fidelity rules (parse_mode validation, 64B callback_data, rate limits, initiate rule, 48h delete window, etc.).",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, _ EmptyIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/fidelity", nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type FidelityConfigureIn struct {
		Preset                        string `json:"preset,omitempty" jsonschema:"Quick preset: 'strict' (all real Telegram constraints ON) or 'default'"`
		ParseModeStrict               *bool  `json:"parse_mode_strict,omitempty" jsonschema:"Enforce real HTML/MarkdownV2/Markdown entity parsing"`
		EnforceLimits                 *bool  `json:"enforce_limits,omitempty" jsonschema:"Enforce 64-byte callback_data, 1024-char captions, XTR Stars rules"`
		EnforceInitiateRule           *bool  `json:"enforce_initiate_rule,omitempty" jsonschema:"Return 403 if bot messages user who never started the bot"`
		Enforce48hDeleteWindow        *bool  `json:"enforce_48h_delete_window,omitempty" jsonschema:"Reject deleteMessage on messages older than 48 hours"`
		EnforceAllowedUpdatesDefaults *bool  `json:"enforce_allowed_updates_defaults,omitempty" jsonschema:"Exclude chat_member/message_reaction unless explicitly opted-in"`
		EnforceConcurrentPollerLock   *bool  `json:"enforce_concurrent_poller_lock,omitempty" jsonschema:"Return 409 Conflict on simultaneous getUpdates for same bot"`
		EnforceCallbackTTL            *bool  `json:"enforce_callback_ttl,omitempty" jsonschema:"Reject expired (>60s) or duplicate answerCallbackQuery"`
		EnforceRateLimits             *bool  `json:"enforce_rate_limits,omitempty" jsonschema:"Enable realistic Telegram flood control (30/s global, 1/s private, 20/min group)"`
		Realistic64BitIDs             *bool  `json:"realistic_64bit_ids,omitempty" jsonschema:"Generate 64-bit user IDs (> 5,000,000,000) to catch int32 overflow bugs"`
		LocalBotAPIServerMode         *bool  `json:"local_bot_api_server_mode,omitempty" jsonschema:"Switch file limits from Cloud Bot API (10/50/20MB) to Local Bot API (2000MB)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "fidelity_configure",
		Description: "Configure Strict Telegram Fidelity Mode rules to reproduce real-world production Telegram constraints and catch bot bugs.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in FidelityConfigureIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/fidelity", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type ChatMigrateIn struct {
		ChatID int64 `json:"chat_id" jsonschema:"Basic group chat ID to upgrade into a supergroup (-100...)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "chat_migrate_supergroup",
		Description: "Upgrade a basic group to a supergroup, emitting migrate_to_chat_id / migrate_from_chat_id updates and causing calls on old chat_id to return 400 with migrate_to_chat_id.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ChatMigrateIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", fmt.Sprintf("/api/v1/chats/%d/migrate", in.ChatID), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type InlineQuerySendIn struct {
		BotID    int64  `json:"bot_id,omitempty" jsonschema:"Target bot ID"`
		UserID   int64  `json:"user_id,omitempty" jsonschema:"Sender virtual user ID"`
		Query    string `json:"query" jsonschema:"Inline query text"`
		Offset   string `json:"offset,omitempty" jsonschema:"Pagination offset"`
		ChatType string `json:"chat_type,omitempty" jsonschema:"Origin chat type (sender, private, group, supergroup, channel)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "inline_query_send",
		Description: "Simulate a user typing @bot <query> to test answerInlineQuery handlers.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in InlineQuerySendIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		if in.BotID == 0 {
			if bid, berr := s.resolveBotID(ctx, c, 0); berr == nil {
				in.BotID = bid
			}
		}
		if in.UserID == 0 {
			if uid, uerr := s.resolveUserID(ctx, c, 0); uerr == nil {
				in.UserID = uid
			}
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/inline-queries/send", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type MessageAgeIn struct {
		ChatID    int64 `json:"chat_id" jsonschema:"Chat ID"`
		MessageID int64 `json:"message_id" jsonschema:"Message ID to backdate"`
		HoursAgo  int   `json:"hours_ago,omitempty" jsonschema:"Hours in the past to set created_at (default 49 to trigger 48h deleteMessage rule)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "message_age",
		Description: "Backdate a message's timestamp to test Telegram's 48-hour deleteMessage restriction deterministically.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in MessageAgeIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/messages/age", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type WebAppInitDataIn struct {
		BotID      int64  `json:"bot_id,omitempty" jsonschema:"Bot ID whose token signs initData"`
		UserID     int64  `json:"user_id,omitempty" jsonschema:"Virtual user ID embedded in initData"`
		StartParam string `json:"start_param,omitempty" jsonschema:"Optional Mini App start_param"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "webapp_sign_init_data",
		Description: "Generate an authentic HMAC-SHA256 signed Telegram Mini App (WebApp) initData string for backend auth verification testing.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in WebAppInitDataIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		if in.BotID == 0 {
			if bid, berr := s.resolveBotID(ctx, c, 0); berr == nil {
				in.BotID = bid
			}
		}
		if in.UserID == 0 {
			if uid, uerr := s.resolveUserID(ctx, c, 0); uerr == nil {
				in.UserID = uid
			}
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/webapp/init-data", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type PaidMediaPurchaseIn struct {
		ChatID    int64 `json:"chat_id" jsonschema:"Chat ID containing the paid media message"`
		MessageID int64 `json:"message_id" jsonschema:"Paid media message ID"`
		UserID    int64 `json:"user_id,omitempty" jsonschema:"Virtual user ID purchasing with virtual Stars"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "paid_media_purchase",
		Description: "Simulate a virtual user unlocking a sendPaidMedia post with virtual Telegram Stars, emitting purchased_paid_media.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in PaidMediaPurchaseIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		if in.UserID == 0 {
			if uid, uerr := s.resolveUserID(ctx, c, 0); uerr == nil {
				in.UserID = uid
			}
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/paid-media/purchase", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type ChecklistToggleIn struct {
		ChatID    int64 `json:"chat_id" jsonschema:"Chat ID containing the checklist"`
		MessageID int64 `json:"message_id" jsonschema:"Checklist message ID"`
		TaskID    int   `json:"task_id" jsonschema:"Checklist task ID to toggle done/undone"`
		UserID    int64 `json:"user_id,omitempty" jsonschema:"Virtual user toggling the task"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "checklist_toggle_task",
		Description: "Toggle a Bot API checklist task as completed/incomplete for a virtual user.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ChecklistToggleIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		if in.UserID == 0 {
			if uid, uerr := s.resolveUserID(ctx, c, 0); uerr == nil {
				in.UserID = uid
			}
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/checklists/toggle", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type BusinessConnectIn struct {
		BotID       int64 `json:"bot_id,omitempty" jsonschema:"Bot ID connecting to the business account"`
		UserID      int64 `json:"user_id,omitempty" jsonschema:"Virtual business owner user ID"`
		StarBalance int   `json:"star_balance,omitempty" jsonschema:"Virtual business account Star balance"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "business_connection_create",
		Description: "Create a simulated Telegram Business connection and emit a business_connection update to the bot.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in BusinessConnectIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		if in.BotID == 0 {
			if bid, berr := s.resolveBotID(ctx, c, 0); berr == nil {
				in.BotID = bid
			}
		}
		if in.UserID == 0 {
			if uid, uerr := s.resolveUserID(ctx, c, 0); uerr == nil {
				in.UserID = uid
			}
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/business/connect", map[string]any{
			"project_id":   s.projectOrActive(""),
			"bot_id":       in.BotID,
			"user_id":      in.UserID,
			"star_balance": in.StarBalance,
		})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type JoinRequestIn struct {
		ChatID int64  `json:"chat_id" jsonschema:"Target group/channel chat ID"`
		UserID int64  `json:"user_id,omitempty" jsonschema:"User requesting to join"`
		BotID  int64  `json:"bot_id,omitempty" jsonschema:"Optional target bot ID"`
		Bio    string `json:"bio,omitempty" jsonschema:"Optional requester bio"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "chat_join_request_send",
		Description: "Simulate a user sending a chat_join_request so bots can test approveChatJoinRequest / declineChatJoinRequest.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in JoinRequestIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		if in.UserID == 0 {
			if uid, uerr := s.resolveUserID(ctx, c, 0); uerr == nil {
				in.UserID = uid
			}
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/chats/join-request", in)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type CommunityCreateIn struct {
		Title       string `json:"title" jsonschema:"Community title"`
		Description string `json:"description,omitempty" jsonschema:"Community description"`
		ChatID      int64  `json:"chat_id,omitempty" jsonschema:"Optional chat ID to attach to this community"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "community_create_and_link",
		Description: "Create a Bot API 10.5 Community and optionally attach a chat, emitting community_chat_added.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in CommunityCreateIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "POST", "/api/v1/communities", map[string]any{
			"project_id":  s.projectOrActive(""),
			"title":       in.Title,
			"description": in.Description,
			"chat_id":     in.ChatID,
		})
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "test_report_get",
		Description: "List recent automated test run reports for the active project.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in ProjectFilterIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/test-runs"+buildQuery(map[string]string{"project_id": s.projectOrActive(in.ProjectID)}), nil)
		if err != nil {
			return errRes(err)
		}
		return okRes(res)
	})

	type TestReportExportIn struct {
		Format string `json:"format,omitempty" jsonschema:"json or junit (default json)"`
	}
	mcp.AddTool(s.mcpServer, &mcp.Tool{
		Name:        "test_report_export",
		Description: "Export recent automated test runs formatted as JSON or JUnit XML.",
	}, func(ctx context.Context, _ *mcp.CallToolRequest, in TestReportExportIn) (*mcp.CallToolResult, ToolResult, error) {
		c, err := s.ensureConnected(ctx)
		if err != nil {
			return errRes(err)
		}
		res, err := c.DoJSON(ctx, "GET", "/api/v1/test-runs"+buildQuery(map[string]string{"project_id": s.projectOrActive("")}), nil)
		if err != nil {
			return errRes(err)
		}
		suite := &scenarios.SuiteReport{}
		if runs, ok := res["runs"].([]any); ok {
			for _, raw := range runs {
				rm, _ := raw.(map[string]any)
				repStr, _ := rm["report_json"].(string)
				var rr scenarios.RunReport
				if json.Unmarshal([]byte(repStr), &rr) == nil && rr.ScenarioName != "" {
					suite.Scenarios = append(suite.Scenarios, rr)
					suite.Total++
					if rr.Passed {
						suite.Passed++
					} else {
						suite.Failed++
					}
					suite.DurationMs += rr.DurationMs
				}
			}
		}
		if strings.EqualFold(in.Format, "junit") {
			xmlStr, err := scenarios.FormatJUnitXML(suite)
			if err != nil {
				return errRes(err)
			}
			return okRes(map[string]any{"format": "junit", "content": xmlStr})
		}
		jsonStr, err := scenarios.FormatJSON(suite)
		if err != nil {
			return errRes(err)
		}
		return okRes(map[string]any{"format": "json", "content": jsonStr})
	})
}

func (s *Server) runDirectAssertion(ctx context.Context, spec assertions.Spec) (*mcp.CallToolResult, ToolResult, error) {
	c, err := s.ensureConnected(ctx)
	if err != nil {
		return errRes(err)
	}
	// Run single-step scenario through Control API so it works identically for shared and embedded instances!
	sc := scenarios.Scenario{
		Name:  "mcp-assert-" + spec.Type,
		Steps: []scenarios.Step{{Assert: &spec}},
	}
	raw, _ := json.Marshal(sc)
	res, err := c.DoJSON(ctx, "POST", "/api/v1/scenarios/run", map[string]any{
		"project_id": s.projectOrActive(""),
		"content":    string(raw),
	})
	if err != nil {
		return errRes(err)
	}
	return okRes(res)
}

func (s *Server) resolveBotID(ctx context.Context, c *ControlClient, explicit int64) (int64, error) {
	if explicit > 0 {
		return explicit, nil
	}
	s.mu.Lock()
	active := s.activeBotID
	s.mu.Unlock()
	if active > 0 {
		return active, nil
	}
	res, err := c.DoJSON(ctx, "GET", "/api/v1/bots"+buildQuery(map[string]string{"project_id": s.projectOrActive("")}), nil)
	if err != nil {
		return 0, err
	}
	if list, ok := res["bots"].([]any); ok && len(list) > 0 {
		if first, ok := list[0].(map[string]any); ok {
			if idf, ok := first["id"].(float64); ok {
				return int64(idf), nil
			}
		}
	}
	return 0, errors.New("no bot found in active project; call bot_create first")
}

func (s *Server) resolveUserID(ctx context.Context, c *ControlClient, explicit int64) (int64, error) {
	if explicit > 0 {
		return explicit, nil
	}
	s.mu.Lock()
	active := s.activeUserID
	s.mu.Unlock()
	if active > 0 {
		return active, nil
	}
	res, err := c.DoJSON(ctx, "GET", "/api/v1/users"+buildQuery(map[string]string{"project_id": s.projectOrActive("")}), nil)
	if err != nil {
		return 0, err
	}
	if list, ok := res["users"].([]any); ok && len(list) > 0 {
		if first, ok := list[0].(map[string]any); ok {
			if idf, ok := first["id"].(float64); ok {
				return int64(idf), nil
			}
		}
	}
	// Avoid unused import warning for storage if needed
	var _ storage.UserRecord
	return 0, errors.New("no virtual user found in active project; call user_create first")
}
