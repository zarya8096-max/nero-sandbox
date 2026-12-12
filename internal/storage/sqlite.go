package storage

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	_ "modernc.org/sqlite"
)

// Store provides thread-safe SQLite persistence for Nero Sandbox.
type Store struct {
	db          *sql.DB
	dbPath      string
	maxLogRows  int
	mu          sync.Mutex
	chatSeq     map[int64]int64
	updateSeq   int64
	botMu       sync.RWMutex
	botsByToken map[string]BotRecord
	botsByID    map[int64]BotRecord
}

// Open opens (or creates) a SQLite database at dbPath and runs schema migrations.
func Open(dbPath string) (*Store, error) {
	if dbPath != ":memory:" && !strings.HasPrefix(dbPath, "file:") {
		if err := os.MkdirAll(filepath.Dir(dbPath), 0o750); err != nil {
			return nil, fmt.Errorf("create db directory: %w", err)
		}
	}

	dsn := dbPath
	if dbPath != ":memory:" && !strings.Contains(dbPath, "?") {
		dsn = dbPath + "?_pragma=journal_mode(WAL)&_pragma=foreign_keys(ON)&_pragma=busy_timeout(5000)&_pragma=synchronous(NORMAL)&_pragma=cache_size(-16000)&_pragma=temp_store(MEMORY)&_pragma=mmap_size(67108864)"
	}

	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	// Single writer pool avoids SQLITE_BUSY under high concurrent Go goroutines while WAL allows fast reads.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	db.SetConnMaxLifetime(0)

	if _, err := db.Exec(`PRAGMA foreign_keys = ON;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("enable foreign keys: %w", err)
	}
	if dbPath != ":memory:" {
		_, _ = db.Exec(`PRAGMA journal_mode = WAL;`)
		_, _ = db.Exec(`PRAGMA busy_timeout = 5000;`)
		_, _ = db.Exec(`PRAGMA cache_size = -16000;`)
		_, _ = db.Exec(`PRAGMA temp_store = MEMORY;`)
	}

	s := &Store{
		db:          db,
		dbPath:      dbPath,
		maxLogRows:  20000,
		chatSeq:     make(map[int64]int64),
		botsByToken: make(map[string]BotRecord),
		botsByID:    make(map[int64]BotRecord),
	}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	var maxUpd sql.NullInt64
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(update_id), 0) FROM updates`).Scan(&maxUpd); err == nil && maxUpd.Valid {
		s.updateSeq = maxUpd.Int64
	}
	return s, nil
}

// Close closes the underlying SQLite connection.
func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

// SetMaxLogRows configures retention pruning limit for API request logs.
func (s *Store) SetMaxLogRows(n int) {
	if n > 0 {
		s.maxLogRows = n
	}
}

func (s *Store) migrate() error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin migration tx: %w", err)
	}
	defer func() { _ = tx.Rollback() }()

	if _, err := tx.Exec(schemaV1); err != nil {
		return fmt.Errorf("apply schema v1: %w", err)
	}
	if _, err := tx.Exec(`INSERT OR IGNORE INTO schema_migrations (version) VALUES (1)`); err != nil {
		return fmt.Errorf("record migration v1: %w", err)
	}

	// Migration v2: strict Telegram fidelity columns & tables (idempotent for existing v1 databases)
	var v2Count int
	_ = tx.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 2`).Scan(&v2Count)
	if v2Count == 0 {
		alters := []string{
			`ALTER TABLE bots ADD COLUMN polling_allowed_json TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE users ADD COLUMN is_deactivated INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE chats ADD COLUMN is_forum INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE chats ADD COLUMN migrated_to_chat_id INTEGER NOT NULL DEFAULT 0`,
		}
		for _, stmt := range alters {
			_, _ = tx.Exec(stmt) // ignore duplicate column error if already migrated
		}
		if _, err := tx.Exec(schemaV2Tables); err != nil {
			return fmt.Errorf("apply schema v2 tables: %w", err)
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO schema_migrations (version) VALUES (2)`); err != nil {
			return fmt.Errorf("record migration v2: %w", err)
		}
	}

	// Migration v3: Bot API 8.x–10.5 (Rich Messages, Ephemeral, BotFullInfo/setMySettings, Business, Invites, PaidMedia, Gifts, Communities)
	var v3Count int
	_ = tx.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 3`).Scan(&v3Count)
	if v3Count == 0 {
		altersV3 := []string{
			`ALTER TABLE bots ADD COLUMN settings_json TEXT NOT NULL DEFAULT '{}'`,
			`ALTER TABLE bots ADD COLUMN menu_button_json TEXT NOT NULL DEFAULT '{"type":"default"}'`,
			`ALTER TABLE bots ADD COLUMN default_admin_rights_json TEXT NOT NULL DEFAULT '{}'`,
			`ALTER TABLE bots ADD COLUMN active_usernames_json TEXT NOT NULL DEFAULT '[]'`,
			`ALTER TABLE chats ADD COLUMN community_id TEXT NOT NULL DEFAULT ''`,
			`ALTER TABLE messages ADD COLUMN is_ephemeral INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE messages ADD COLUMN receiver_user_id INTEGER NOT NULL DEFAULT 0`,
			`ALTER TABLE messages ADD COLUMN ephemeral_message_id INTEGER NOT NULL DEFAULT 0`,
		}
		for _, stmt := range altersV3 {
			_, _ = tx.Exec(stmt)
		}
		if _, err := tx.Exec(schemaV3Tables); err != nil {
			return fmt.Errorf("apply schema v3 tables: %w", err)
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO schema_migrations (version) VALUES (3)`); err != nil {
			return fmt.Errorf("record migration v3: %w", err)
		}
	}

	// Migration v4: composite performance indexes for high-throughput chat pagination & polling
	var v4Count int
	_ = tx.QueryRow(`SELECT COUNT(*) FROM schema_migrations WHERE version = 4`).Scan(&v4Count)
	if v4Count == 0 {
		if _, err := tx.Exec(schemaV4Indexes); err != nil {
			return fmt.Errorf("apply schema v4 indexes: %w", err)
		}
		if _, err := tx.Exec(`INSERT OR IGNORE INTO schema_migrations (version) VALUES (4)`); err != nil {
			return fmt.Errorf("record migration v4: %w", err)
		}
	}
	return tx.Commit()
}

func (s *Store) clearCaches() {
	s.mu.Lock()
	s.chatSeq = make(map[int64]int64)
	var maxUpd sql.NullInt64
	if err := s.db.QueryRow(`SELECT COALESCE(MAX(update_id), 0) FROM updates`).Scan(&maxUpd); err == nil && maxUpd.Valid {
		s.updateSeq = maxUpd.Int64
	} else {
		s.updateSeq = 0
	}
	s.mu.Unlock()

	s.botMu.Lock()
	s.botsByToken = make(map[string]BotRecord)
	s.botsByID = make(map[int64]BotRecord)
	s.botMu.Unlock()
}

func (s *Store) cacheBot(b *BotRecord) {
	if b == nil {
		return
	}
	cp := *b
	s.botMu.Lock()
	s.botsByToken[cp.Token] = cp
	s.botsByID[cp.ID] = cp
	s.botMu.Unlock()
}

func (s *Store) evictBot(id int64) {
	s.botMu.Lock()
	if old, ok := s.botsByID[id]; ok {
		delete(s.botsByToken, old.Token)
		delete(s.botsByID, id)
	}
	s.botMu.Unlock()
}

// EnsureDefaultProject ensures a "default" project exists and returns it.
func (s *Store) EnsureDefaultProject(ctx context.Context) (*Project, error) {
	p, err := s.GetProjectByID(ctx, "default")
	if err == nil {
		return p, nil
	}
	now := time.Now().UTC()
	p = &Project{
		ID:          "default",
		Name:        "Default Workspace",
		Description: "Default local Telegram bot sandbox workspace",
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := s.CreateProject(ctx, p); err != nil {
		// Handle race if created concurrently
		if existing, gerr := s.GetProjectByID(ctx, "default"); gerr == nil {
			return existing, nil
		}
		return nil, err
	}
	return p, nil
}

// --- Projects ---

func (s *Store) CreateProject(ctx context.Context, p *Project) error {
	if p.ID == "" {
		p.ID = uuid.NewString()[:8]
	}
	now := time.Now().UTC()
	if p.CreatedAt.IsZero() {
		p.CreatedAt = now
	}
	p.UpdatedAt = now
	_, err := s.db.ExecContext(ctx,
		`INSERT INTO projects (id, name, description, created_at, updated_at) VALUES (?, ?, ?, ?, ?)`,
		p.ID, p.Name, p.Description, p.CreatedAt, p.UpdatedAt,
	)
	return err
}

func (s *Store) GetProjectByID(ctx context.Context, id string) (*Project, error) {
	var p Project
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, description, created_at, updated_at FROM projects WHERE id = ?`, id,
	).Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) GetProjectByName(ctx context.Context, name string) (*Project, error) {
	var p Project
	err := s.db.QueryRowContext(ctx,
		`SELECT id, name, description, created_at, updated_at FROM projects WHERE name = ? OR id = ?`, name, name,
	).Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &p, nil
}

func (s *Store) ListProjects(ctx context.Context) ([]Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, description, created_at, updated_at FROM projects ORDER BY created_at ASC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]Project, 0)
	for rows.Next() {
		var p Project
		if err := rows.Scan(&p.ID, &p.Name, &p.Description, &p.CreatedAt, &p.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) DeleteProject(ctx context.Context, id string) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id)
	s.clearCaches()
	return err
}

// ResetProject clears all simulated state (messages, updates, callbacks, invoices, logs, webhooks, polls)
// for a project while optionally keeping bots/users/chats if keepEntities is true.
func (s *Store) ResetProject(ctx context.Context, projectID string, keepEntities bool) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	tables := []string{
		"messages", "updates", "callback_queries", "polls",
		"invoices", "star_transactions", "webhook_deliveries",
		"api_request_logs", "files", "test_runs",
		"business_connections", "paid_media", "sent_gifts", "communities",
	}
	for _, tbl := range tables {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+tbl+` WHERE project_id = ?`, projectID); err != nil {
			return fmt.Errorf("clear %s: %w", tbl, err)
		}
	}
	_, _ = tx.ExecContext(ctx, `DELETE FROM chat_invite_links WHERE chat_id IN (SELECT id FROM chats WHERE project_id = ?)`, projectID)
	_, _ = tx.ExecContext(ctx, `DELETE FROM chat_join_requests WHERE chat_id IN (SELECT id FROM chats WHERE project_id = ?)`, projectID)
	_, _ = tx.ExecContext(ctx, `DELETE FROM prepared_inline_messages WHERE bot_id IN (SELECT id FROM bots WHERE project_id = ?)`, projectID)
	if !keepEntities {
		for _, tbl := range []string{"chats", "users", "bots", "scenarios"} {
			if _, err := tx.ExecContext(ctx, `DELETE FROM `+tbl+` WHERE project_id = ?`, projectID); err != nil {
				return fmt.Errorf("clear %s: %w", tbl, err)
			}
		}
	} else {
		_, _ = tx.ExecContext(ctx, `UPDATE bots SET star_balance = 0, webhook_last_error_date = 0, webhook_last_error_message = '' WHERE project_id = ?`, projectID)
		_, _ = tx.ExecContext(ctx, `UPDATE users SET star_balance = 1000 WHERE project_id = ?`, projectID)
		_, _ = tx.ExecContext(ctx, `UPDATE chats SET pinned_message_id = 0 WHERE project_id = ?`, projectID)
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	s.clearCaches()
	return nil
}

// --- Bots ---

func (s *Store) NextBotID(ctx context.Context) (int64, error) {
	var maxID sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(id) FROM bots`).Scan(&maxID); err != nil {
		return 0, err
	}
	if !maxID.Valid || maxID.Int64 < 900000000 {
		return 900000001, nil
	}
	return maxID.Int64 + 1, nil
}

func (s *Store) CreateBot(ctx context.Context, b *BotRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if b.ID == 0 {
		id, err := s.NextBotID(ctx)
		if err != nil {
			return err
		}
		b.ID = id
	}
	if b.Token == "" {
		b.Token = fmt.Sprintf("%d:NERO_%s", b.ID, strings.ReplaceAll(uuid.NewString(), "-", "")[:24])
	}
	if b.CommandsJSON == "" {
		b.CommandsJSON = "[]"
	}
	if b.WebhookAllowedJSON == "" {
		b.WebhookAllowedJSON = "[]"
	}
	if b.WebhookMaxConnections == 0 {
		b.WebhookMaxConnections = 40
	}
	if b.SettingsJSON == "" {
		b.SettingsJSON = "{}"
	}
	if b.MenuButtonJSON == "" {
		b.MenuButtonJSON = `{"type":"default"}`
	}
	if b.DefaultAdminRightsJSON == "" {
		b.DefaultAdminRightsJSON = "{}"
	}
	if b.ActiveUsernamesJSON == "" {
		b.ActiveUsernamesJSON = "[]"
	}
	if b.CreatedAt.IsZero() {
		b.CreatedAt = time.Now().UTC()
	}

	_, err := s.db.ExecContext(ctx, `
		INSERT INTO bots (
			id, project_id, token, username, first_name, description, short_description,
			commands_json, privacy_mode, can_join_groups, supports_inline_queries,
			webhook_url, webhook_secret, webhook_allowed_json, polling_allowed_json, webhook_max_connections,
			webhook_last_error_date, webhook_last_error_message, star_balance,
			settings_json, menu_button_json, default_admin_rights_json, active_usernames_json, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		b.ID, b.ProjectID, b.Token, b.Username, b.FirstName, b.Description, b.ShortDescription,
		b.CommandsJSON, boolToInt(b.PrivacyMode), boolToInt(b.CanJoinGroups), boolToInt(b.SupportsInlineQueries),
		b.WebhookURL, b.WebhookSecret, b.WebhookAllowedJSON, b.PollingAllowedJSON, b.WebhookMaxConnections,
		b.WebhookLastErrorDate, b.WebhookLastErrorMessage, b.StarBalance,
		b.SettingsJSON, b.MenuButtonJSON, b.DefaultAdminRightsJSON, b.ActiveUsernamesJSON, b.CreatedAt,
	)
	if err == nil {
		s.cacheBot(b)
	}
	return err
}

func scanBot(scanner interface{ Scan(...any) error }) (*BotRecord, error) {
	var b BotRecord
	var priv, join, inline int
	err := scanner.Scan(
		&b.ID, &b.ProjectID, &b.Token, &b.Username, &b.FirstName, &b.Description, &b.ShortDescription,
		&b.CommandsJSON, &priv, &join, &inline,
		&b.WebhookURL, &b.WebhookSecret, &b.WebhookAllowedJSON, &b.PollingAllowedJSON, &b.WebhookMaxConnections,
		&b.WebhookLastErrorDate, &b.WebhookLastErrorMessage, &b.StarBalance,
		&b.SettingsJSON, &b.MenuButtonJSON, &b.DefaultAdminRightsJSON, &b.ActiveUsernamesJSON, &b.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	b.PrivacyMode = priv != 0
	b.CanJoinGroups = join != 0
	b.SupportsInlineQueries = inline != 0
	return &b, nil
}

const botCols = `id, project_id, token, username, first_name, description, short_description,
	commands_json, privacy_mode, can_join_groups, supports_inline_queries,
	webhook_url, webhook_secret, webhook_allowed_json, polling_allowed_json, webhook_max_connections,
	webhook_last_error_date, webhook_last_error_message, star_balance,
	settings_json, menu_button_json, default_admin_rights_json, active_usernames_json, created_at`

func (s *Store) GetBotByToken(ctx context.Context, token string) (*BotRecord, error) {
	s.botMu.RLock()
	if cached, ok := s.botsByToken[token]; ok {
		s.botMu.RUnlock()
		cp := cached
		return &cp, nil
	}
	s.botMu.RUnlock()

	b, err := scanBot(s.db.QueryRowContext(ctx, `SELECT `+botCols+` FROM bots WHERE token = ?`, token))
	if err != nil {
		return nil, err
	}
	s.cacheBot(b)
	return b, nil
}

func (s *Store) GetBotByID(ctx context.Context, id int64) (*BotRecord, error) {
	s.botMu.RLock()
	if cached, ok := s.botsByID[id]; ok {
		s.botMu.RUnlock()
		cp := cached
		return &cp, nil
	}
	s.botMu.RUnlock()

	b, err := scanBot(s.db.QueryRowContext(ctx, `SELECT `+botCols+` FROM bots WHERE id = ?`, id))
	if err != nil {
		return nil, err
	}
	s.cacheBot(b)
	return b, nil
}

func (s *Store) ListBots(ctx context.Context, projectID string) ([]BotRecord, error) {
	var rows *sql.Rows
	var err error
	if projectID == "" {
		rows, err = s.db.QueryContext(ctx, `SELECT `+botCols+` FROM bots ORDER BY created_at ASC`)
	} else {
		rows, err = s.db.QueryContext(ctx, `SELECT `+botCols+` FROM bots WHERE project_id = ? ORDER BY created_at ASC`, projectID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]BotRecord, 0)
	for rows.Next() {
		b, err := scanBot(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *b)
	}
	return out, rows.Err()
}

func (s *Store) UpdateBot(ctx context.Context, b *BotRecord) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE bots SET
			username = ?, first_name = ?, description = ?, short_description = ?,
			commands_json = ?, privacy_mode = ?, can_join_groups = ?, supports_inline_queries = ?,
			webhook_url = ?, webhook_secret = ?, webhook_allowed_json = ?, polling_allowed_json = ?, webhook_max_connections = ?,
			webhook_last_error_date = ?, webhook_last_error_message = ?, star_balance = ?,
			settings_json = ?, menu_button_json = ?, default_admin_rights_json = ?, active_usernames_json = ?
		WHERE id = ?`,
		b.Username, b.FirstName, b.Description, b.ShortDescription,
		b.CommandsJSON, boolToInt(b.PrivacyMode), boolToInt(b.CanJoinGroups), boolToInt(b.SupportsInlineQueries),
		b.WebhookURL, b.WebhookSecret, b.WebhookAllowedJSON, b.PollingAllowedJSON, b.WebhookMaxConnections,
		b.WebhookLastErrorDate, b.WebhookLastErrorMessage, b.StarBalance,
		b.SettingsJSON, b.MenuButtonJSON, b.DefaultAdminRightsJSON, b.ActiveUsernamesJSON, b.ID,
	)
	if err == nil {
		s.cacheBot(b)
	}
	return err
}

func (s *Store) DeleteBot(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM bots WHERE id = ?`, id)
	if err == nil {
		s.evictBot(id)
	}
	return err
}

// --- Users ---

func (s *Store) NextUserID(ctx context.Context) (int64, error) {
	var maxID sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MAX(id) FROM users`).Scan(&maxID); err != nil {
		return 0, err
	}
	if !maxID.Valid || maxID.Int64 < 100000 {
		return 100001, nil
	}
	return maxID.Int64 + 1, nil
}

func (s *Store) CreateUser(ctx context.Context, u *UserRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if u.ID == 0 {
		id, err := s.NextUserID(ctx)
		if err != nil {
			return err
		}
		u.ID = id
	}
	if u.LanguageCode == "" {
		u.LanguageCode = "en"
	}
	if u.StarBalance == 0 {
		u.StarBalance = 1000
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO users (id, project_id, username, first_name, last_name, language_code, is_premium, is_bot, is_banned, is_deactivated, profile_photo, star_balance, tags, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		u.ID, u.ProjectID, u.Username, u.FirstName, u.LastName, u.LanguageCode,
		boolToInt(u.IsPremium), boolToInt(u.IsBot), boolToInt(u.IsBanned), boolToInt(u.IsDeactivated), u.ProfilePhoto, u.StarBalance, u.Tags, u.CreatedAt,
	)
	return err
}

const userCols = `id, project_id, username, first_name, last_name, language_code, is_premium, is_bot, is_banned, is_deactivated, profile_photo, star_balance, tags, created_at`

func scanUser(scanner interface{ Scan(...any) error }) (*UserRecord, error) {
	var u UserRecord
	var prem, isBot, banned, deact int
	err := scanner.Scan(&u.ID, &u.ProjectID, &u.Username, &u.FirstName, &u.LastName, &u.LanguageCode,
		&prem, &isBot, &banned, &deact, &u.ProfilePhoto, &u.StarBalance, &u.Tags, &u.CreatedAt)
	if err != nil {
		return nil, err
	}
	u.IsPremium = prem != 0
	u.IsBot = isBot != 0
	u.IsBanned = banned != 0
	u.IsDeactivated = deact != 0
	return &u, nil
}

func (s *Store) GetUserByID(ctx context.Context, id int64) (*UserRecord, error) {
	return scanUser(s.db.QueryRowContext(ctx, `SELECT `+userCols+` FROM users WHERE id = ?`, id))
}

func (s *Store) ListUsers(ctx context.Context, projectID string) ([]UserRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+userCols+` FROM users WHERE project_id = ? ORDER BY id ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]UserRecord, 0)
	for rows.Next() {
		u, err := scanUser(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *u)
	}
	return out, rows.Err()
}

func (s *Store) UpdateUser(ctx context.Context, u *UserRecord) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE users SET username = ?, first_name = ?, last_name = ?, language_code = ?,
			is_premium = ?, is_banned = ?, is_deactivated = ?, profile_photo = ?, star_balance = ?, tags = ?
		WHERE id = ?`,
		u.Username, u.FirstName, u.LastName, u.LanguageCode,
		boolToInt(u.IsPremium), boolToInt(u.IsBanned), boolToInt(u.IsDeactivated), u.ProfilePhoto, u.StarBalance, u.Tags, u.ID,
	)
	return err
}

func (s *Store) DeleteUser(ctx context.Context, id int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM users WHERE id = ?`, id)
	return err
}

// --- Chats & Members ---

func (s *Store) NextGroupChatID(ctx context.Context, chatType string) (int64, error) {
	var minID sql.NullInt64
	if err := s.db.QueryRowContext(ctx, `SELECT MIN(id) FROM chats WHERE id < 0`).Scan(&minID); err != nil {
		return 0, err
	}
	if chatType == "supergroup" || chatType == "channel" {
		if !minID.Valid || minID.Int64 > -1001000000000 {
			return -1001000000001, nil
		}
		return minID.Int64 - 1, nil
	}
	if !minID.Valid || minID.Int64 > -100000 {
		return -100001, nil
	}
	return minID.Int64 - 1, nil
}

func (s *Store) CreateChat(ctx context.Context, c *ChatRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if c.ID == 0 {
		if c.Type == "private" {
			return errors.New("private chat requires explicit user chat_id")
		}
		id, err := s.NextGroupChatID(ctx, c.Type)
		if err != nil {
			return err
		}
		c.ID = id
	}
	if c.PermissionsJSON == "" {
		c.PermissionsJSON = "{}"
	}
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT OR IGNORE INTO chats (id, project_id, type, title, username, description, permissions_json, pinned_message_id, is_forum, migrated_to_chat_id, community_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.ProjectID, c.Type, c.Title, c.Username, c.Description, c.PermissionsJSON, c.PinnedMessageID, boolToInt(c.IsForum), c.MigratedToChatID, c.CommunityID, c.CreatedAt,
	)
	return err
}

func (s *Store) GetChatByID(ctx context.Context, id int64) (*ChatRecord, error) {
	var c ChatRecord
	var isForum int
	err := s.db.QueryRowContext(ctx,
		`SELECT id, project_id, type, title, username, description, permissions_json, pinned_message_id, is_forum, migrated_to_chat_id, community_id, created_at FROM chats WHERE id = ?`, id,
	).Scan(&c.ID, &c.ProjectID, &c.Type, &c.Title, &c.Username, &c.Description, &c.PermissionsJSON, &c.PinnedMessageID, &isForum, &c.MigratedToChatID, &c.CommunityID, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	c.IsForum = isForum != 0
	return &c, nil
}

func (s *Store) GetChatByUsername(ctx context.Context, projectID, username string) (*ChatRecord, error) {
	username = strings.TrimPrefix(username, "@")
	var c ChatRecord
	var isForum int
	err := s.db.QueryRowContext(ctx,
		`SELECT id, project_id, type, title, username, description, permissions_json, pinned_message_id, is_forum, migrated_to_chat_id, community_id, created_at FROM chats WHERE project_id = ? AND LOWER(username) = LOWER(?)`,
		projectID, username,
	).Scan(&c.ID, &c.ProjectID, &c.Type, &c.Title, &c.Username, &c.Description, &c.PermissionsJSON, &c.PinnedMessageID, &isForum, &c.MigratedToChatID, &c.CommunityID, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	c.IsForum = isForum != 0
	return &c, nil
}

func (s *Store) ListChats(ctx context.Context, projectID string) ([]ChatRecord, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT id, project_id, type, title, username, description, permissions_json, pinned_message_id, is_forum, migrated_to_chat_id, community_id, created_at FROM chats WHERE project_id = ? ORDER BY created_at ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ChatRecord, 0)
	for rows.Next() {
		var c ChatRecord
		var isForum int
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Type, &c.Title, &c.Username, &c.Description, &c.PermissionsJSON, &c.PinnedMessageID, &isForum, &c.MigratedToChatID, &c.CommunityID, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.IsForum = isForum != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) UpdateChat(ctx context.Context, c *ChatRecord) error {
	_, err := s.db.ExecContext(ctx, `
		UPDATE chats SET title = ?, username = ?, description = ?, permissions_json = ?, pinned_message_id = ?, is_forum = ?, migrated_to_chat_id = ?, community_id = ?
		WHERE id = ?`,
		c.Title, c.Username, c.Description, c.PermissionsJSON, c.PinnedMessageID, boolToInt(c.IsForum), c.MigratedToChatID, c.CommunityID, c.ID,
	)
	return err
}

func (s *Store) UpsertChatMember(ctx context.Context, m *ChatMemberRecord) error {
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO chat_members (
			chat_id, user_id, status, custom_title, is_anonymous,
			can_manage_chat, can_delete_messages, can_restrict_members, can_promote_members,
			can_change_info, can_invite_users, can_post_messages, can_edit_messages,
			can_pin_messages, can_send_messages, can_send_polls, can_send_other_messages, until_date
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(chat_id, user_id) DO UPDATE SET
			status = excluded.status,
			custom_title = excluded.custom_title,
			is_anonymous = excluded.is_anonymous,
			can_manage_chat = excluded.can_manage_chat,
			can_delete_messages = excluded.can_delete_messages,
			can_restrict_members = excluded.can_restrict_members,
			can_promote_members = excluded.can_promote_members,
			can_change_info = excluded.can_change_info,
			can_invite_users = excluded.can_invite_users,
			can_post_messages = excluded.can_post_messages,
			can_edit_messages = excluded.can_edit_messages,
			can_pin_messages = excluded.can_pin_messages,
			can_send_messages = excluded.can_send_messages,
			can_send_polls = excluded.can_send_polls,
			can_send_other_messages = excluded.can_send_other_messages,
			until_date = excluded.until_date`,
		m.ChatID, m.UserID, m.Status, m.CustomTitle, boolToInt(m.IsAnonymous),
		boolToInt(m.CanManageChat), boolToInt(m.CanDeleteMessages), boolToInt(m.CanRestrictMembers), boolToInt(m.CanPromoteMembers),
		boolToInt(m.CanChangeInfo), boolToInt(m.CanInviteUsers), boolToInt(m.CanPostMessages), boolToInt(m.CanEditMessages),
		boolToInt(m.CanPinMessages), boolToInt(m.CanSendMessages), boolToInt(m.CanSendPolls), boolToInt(m.CanSendOtherMsgs), m.UntilDate,
	)
	return err
}

const memberCols = `chat_id, user_id, status, custom_title, is_anonymous,
	can_manage_chat, can_delete_messages, can_restrict_members, can_promote_members,
	can_change_info, can_invite_users, can_post_messages, can_edit_messages,
	can_pin_messages, can_send_messages, can_send_polls, can_send_other_messages, until_date`

func scanMember(scanner interface{ Scan(...any) error }) (*ChatMemberRecord, error) {
	var m ChatMemberRecord
	var anon, manage, del, rest, prom, chg, inv, post, edit, pin, send, polls, other int
	err := scanner.Scan(&m.ChatID, &m.UserID, &m.Status, &m.CustomTitle, &anon,
		&manage, &del, &rest, &prom, &chg, &inv, &post, &edit, &pin, &send, &polls, &other, &m.UntilDate)
	if err != nil {
		return nil, err
	}
	m.IsAnonymous = anon != 0
	m.CanManageChat = manage != 0
	m.CanDeleteMessages = del != 0
	m.CanRestrictMembers = rest != 0
	m.CanPromoteMembers = prom != 0
	m.CanChangeInfo = chg != 0
	m.CanInviteUsers = inv != 0
	m.CanPostMessages = post != 0
	m.CanEditMessages = edit != 0
	m.CanPinMessages = pin != 0
	m.CanSendMessages = send != 0
	m.CanSendPolls = polls != 0
	m.CanSendOtherMsgs = other != 0
	return &m, nil
}

func (s *Store) GetChatMember(ctx context.Context, chatID, userID int64) (*ChatMemberRecord, error) {
	return scanMember(s.db.QueryRowContext(ctx, `SELECT `+memberCols+` FROM chat_members WHERE chat_id = ? AND user_id = ?`, chatID, userID))
}

func (s *Store) ListChatMembers(ctx context.Context, chatID int64) ([]ChatMemberRecord, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+memberCols+` FROM chat_members WHERE chat_id = ? ORDER BY user_id ASC`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ChatMemberRecord, 0)
	for rows.Next() {
		m, err := scanMember(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *m)
	}
	return out, rows.Err()
}

func (s *Store) DeleteChatMember(ctx context.Context, chatID, userID int64) error {
	_, err := s.db.ExecContext(ctx, `DELETE FROM chat_members WHERE chat_id = ? AND user_id = ?`, chatID, userID)
	return err
}

// --- Messages ---

func (s *Store) CreateMessage(ctx context.Context, m *MessageRecord) error {
	return s.CreateMessageWithPayload(ctx, m, nil)
}

// CreateMessageWithPayload assigns the monotonic per-chat message_id, builds payload_json via
// callback when provided, and executes a single atomic SQLite INSERT without a second round-trip UPDATE.
func (s *Store) CreateMessageWithPayload(ctx context.Context, m *MessageRecord, buildPayload func(msgID int64) string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if m.MessageID == 0 {
		cur, ok := s.chatSeq[m.ChatID]
		if !ok {
			var maxMsgID sql.NullInt64
			if err := s.db.QueryRowContext(ctx, `SELECT COALESCE(MAX(message_id), 0) FROM messages WHERE chat_id = ?`, m.ChatID).Scan(&maxMsgID); err != nil {
				return err
			}
			if maxMsgID.Valid {
				cur = maxMsgID.Int64
			}
		}
		cur++
		s.chatSeq[m.ChatID] = cur
		m.MessageID = cur
	} else if m.MessageID > s.chatSeq[m.ChatID] {
		s.chatSeq[m.ChatID] = m.MessageID
	}

	if buildPayload != nil {
		m.PayloadJSON = buildPayload(m.MessageID)
	}
	now := time.Now().UTC()
	if m.CreatedAt.IsZero() {
		m.CreatedAt = now
	}
	m.UpdatedAt = now

	res, err := s.db.ExecContext(ctx, `
		INSERT INTO messages (
			project_id, bot_id, chat_id, message_id, from_user_id, is_from_bot,
			text, caption, media_type, file_id, reply_to_message_id, reply_markup_json,
			payload_json, edited, deleted, is_ephemeral, receiver_user_id, ephemeral_message_id, created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		m.ProjectID, m.BotID, m.ChatID, m.MessageID, m.FromUserID, boolToInt(m.IsFromBot),
		m.Text, m.Caption, m.MediaType, m.FileID, m.ReplyToMsgID, m.ReplyMarkupJSON,
		m.PayloadJSON, boolToInt(m.Edited), boolToInt(m.Deleted), boolToInt(m.IsEphemeral), m.ReceiverUserID, m.EphemeralMessageID, m.CreatedAt, m.UpdatedAt,
	)
	if err != nil {
		return err
	}
	if id, err := res.LastInsertId(); err == nil {
		m.ID = id
	}
	return nil
}

const msgCols = `id, project_id, bot_id, chat_id, message_id, from_user_id, is_from_bot,
	text, caption, media_type, file_id, reply_to_message_id, reply_markup_json,
	payload_json, edited, deleted, is_ephemeral, receiver_user_id, ephemeral_message_id, created_at, updated_at`

func scanMessage(scanner interface{ Scan(...any) error }) (*MessageRecord, error) {
	var m MessageRecord
	var fromBot, edited, deleted, ephem int
	err := scanner.Scan(&m.ID, &m.ProjectID, &m.BotID, &m.ChatID, &m.MessageID, &m.FromUserID, &fromBot,
		&m.Text, &m.Caption, &m.MediaType, &m.FileID, &m.ReplyToMsgID, &m.ReplyMarkupJSON,
		&m.PayloadJSON, &edited, &deleted, &ephem, &m.ReceiverUserID, &m.EphemeralMessageID, &m.CreatedAt, &m.UpdatedAt)
	if err != nil {
		return nil, err
	}
	m.IsFromBot = fromBot != 0
	m.Edited = edited != 0
	m.Deleted = deleted != 0
	m.IsEphemeral = ephem != 0
	return &m, nil
}

func (s *Store) GetMessage(ctx context.Context, chatID, messageID int64) (*MessageRecord, error) {
	return scanMessage(s.db.QueryRowContext(ctx, `SELECT `+msgCols+` FROM messages WHERE chat_id = ? AND message_id = ?`, chatID, messageID))
}

// ListMessages returns paginated messages for a chat (or all project messages if chatID == 0).
func (s *Store) ListMessages(ctx context.Context, projectID string, chatID int64, search string, limit, offset int) ([]MessageRecord, int, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}

	where := []string{"project_id = ?"}
	args := []any{projectID}
	if chatID != 0 {
		where = append(where, "chat_id = ?")
		args = append(args, chatID)
	}
	if strings.TrimSpace(search) != "" {
		where = append(where, "(LOWER(text) LIKE ? OR LOWER(caption) LIKE ?)")
		pat := "%" + strings.ToLower(strings.TrimSpace(search)) + "%"
		args = append(args, pat, pat)
	}
	clause := "WHERE " + strings.Join(where, " AND ")

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM messages `+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	qArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.QueryContext(ctx,
		`SELECT `+msgCols+` FROM messages `+clause+` ORDER BY id ASC LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]MessageRecord, 0)
	for rows.Next() {
		m, err := scanMessage(rows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, *m)
	}
	return out, total, rows.Err()
}

func (s *Store) UpdateMessage(ctx context.Context, m *MessageRecord) error {
	m.UpdatedAt = time.Now().UTC()
	_, err := s.db.ExecContext(ctx, `
		UPDATE messages SET text = ?, caption = ?, reply_markup_json = ?, payload_json = ?,
			edited = ?, deleted = ?, updated_at = ?
		WHERE chat_id = ? AND message_id = ?`,
		m.Text, m.Caption, m.ReplyMarkupJSON, m.PayloadJSON,
		boolToInt(m.Edited), boolToInt(m.Deleted), m.UpdatedAt, m.ChatID, m.MessageID,
	)
	return err
}

// --- Updates ---

func (s *Store) CreateUpdate(ctx context.Context, u *UpdateRecord) error {
	return s.CreateUpdateWithPayload(ctx, u, nil)
}

// CreateUpdateWithPayload assigns the monotonic update_id, constructs the final serialized payload,
// and performs a single INSERT into SQLite (eliminating the second UPDATE round-trip).
func (s *Store) CreateUpdateWithPayload(ctx context.Context, u *UpdateRecord, buildPayload func(updateID int64) string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	if u.UpdateID == 0 {
		s.updateSeq++
		u.UpdateID = s.updateSeq
	} else if u.UpdateID > s.updateSeq {
		s.updateSeq = u.UpdateID
	}
	if buildPayload != nil {
		u.PayloadJSON = buildPayload(u.UpdateID)
	}
	if u.CreatedAt.IsZero() {
		u.CreatedAt = time.Now().UTC()
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO updates (update_id, project_id, bot_id, update_type, payload_json, acknowledged, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		u.UpdateID, u.ProjectID, u.BotID, u.UpdateType, u.PayloadJSON, boolToInt(u.Acknowledged), u.CreatedAt,
	)
	if err != nil {
		return err
	}
	if u.UpdateID == 0 {
		if id, err := res.LastInsertId(); err == nil {
			u.UpdateID = id
		}
	}
	return nil
}

func (s *Store) UpdateUpdatePayload(ctx context.Context, updateID int64, payloadJSON string) error {
	_, err := s.db.ExecContext(ctx, `UPDATE updates SET payload_json = ? WHERE update_id = ?`, payloadJSON, updateID)
	return err
}

func (s *Store) AcknowledgeUpdatesBefore(ctx context.Context, botID, offset int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE updates SET acknowledged = 1 WHERE bot_id = ? AND update_id < ?`, botID, offset)
	return err
}

func (s *Store) AcknowledgeUpdate(ctx context.Context, botID, updateID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE updates SET acknowledged = 1 WHERE bot_id = ? AND update_id = ?`, botID, updateID)
	return err
}

func (s *Store) AcknowledgeAllUpdates(ctx context.Context, botID int64) error {
	_, err := s.db.ExecContext(ctx, `UPDATE updates SET acknowledged = 1 WHERE bot_id = ?`, botID)
	return err
}

func (s *Store) ListPendingUpdates(ctx context.Context, botID, offset int64, limit int, allowed []string, excludeIfEmpty ...string) ([]UpdateRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	query := `SELECT update_id, project_id, bot_id, update_type, payload_json, acknowledged, created_at
		FROM updates WHERE bot_id = ? AND acknowledged = 0 AND update_id >= ?`
	args := []any{botID, offset}
	if len(allowed) > 0 {
		placeholders := make([]string, len(allowed))
		for i, a := range allowed {
			placeholders[i] = "?"
			args = append(args, a)
		}
		query += ` AND update_type IN (` + strings.Join(placeholders, ",") + `)`
	} else if len(excludeIfEmpty) > 0 {
		placeholders := make([]string, len(excludeIfEmpty))
		for i, ex := range excludeIfEmpty {
			placeholders[i] = "?"
			args = append(args, ex)
		}
		query += ` AND update_type NOT IN (` + strings.Join(placeholders, ",") + `)`
	}
	query += ` ORDER BY update_id ASC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]UpdateRecord, 0)
	for rows.Next() {
		var u UpdateRecord
		var ack int
		if err := rows.Scan(&u.UpdateID, &u.ProjectID, &u.BotID, &u.UpdateType, &u.PayloadJSON, &ack, &u.CreatedAt); err != nil {
			return nil, err
		}
		u.Acknowledged = ack != 0
		out = append(out, u)
	}
	return out, rows.Err()
}

func (s *Store) CountPendingUpdates(ctx context.Context, botID int64) (int, error) {
	var c int
	err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM updates WHERE bot_id = ? AND acknowledged = 0`, botID).Scan(&c)
	return c, err
}

func (s *Store) ListUpdates(ctx context.Context, projectID string, botID int64, limit int) ([]UpdateRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if botID > 0 {
		rows, err = s.db.QueryContext(ctx, `SELECT update_id, project_id, bot_id, update_type, payload_json, acknowledged, created_at FROM updates WHERE bot_id = ? ORDER BY update_id DESC LIMIT ?`, botID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `SELECT update_id, project_id, bot_id, update_type, payload_json, acknowledged, created_at FROM updates WHERE project_id = ? ORDER BY update_id DESC LIMIT ?`, projectID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]UpdateRecord, 0)
	for rows.Next() {
		var u UpdateRecord
		var ack int
		if err := rows.Scan(&u.UpdateID, &u.ProjectID, &u.BotID, &u.UpdateType, &u.PayloadJSON, &ack, &u.CreatedAt); err != nil {
			return nil, err
		}
		u.Acknowledged = ack != 0
		out = append(out, u)
	}
	return out, rows.Err()
}

// --- Files ---

func (s *Store) CreateFile(ctx context.Context, f *FileRecord) error {
	if f.CreatedAt.IsZero() {
		f.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO files (file_id, file_unique_id, project_id, bot_id, file_name, mime_type, file_size, local_path, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		f.FileID, f.FileUniqueID, f.ProjectID, f.BotID, f.FileName, f.MimeType, f.FileSize, f.LocalPath, f.CreatedAt,
	)
	return err
}

func (s *Store) GetFile(ctx context.Context, fileID string) (*FileRecord, error) {
	var f FileRecord
	err := s.db.QueryRowContext(ctx,
		`SELECT file_id, file_unique_id, project_id, bot_id, file_name, mime_type, file_size, local_path, created_at FROM files WHERE file_id = ?`, fileID,
	).Scan(&f.FileID, &f.FileUniqueID, &f.ProjectID, &f.BotID, &f.FileName, &f.MimeType, &f.FileSize, &f.LocalPath, &f.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

func (s *Store) GetFileByPath(ctx context.Context, localPath string) (*FileRecord, error) {
	var f FileRecord
	err := s.db.QueryRowContext(ctx,
		`SELECT file_id, file_unique_id, project_id, bot_id, file_name, mime_type, file_size, local_path, created_at FROM files WHERE local_path = ?`, localPath,
	).Scan(&f.FileID, &f.FileUniqueID, &f.ProjectID, &f.BotID, &f.FileName, &f.MimeType, &f.FileSize, &f.LocalPath, &f.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &f, nil
}

// --- Callback Queries ---

func (s *Store) CreateCallbackQuery(ctx context.Context, c *CallbackQueryRecord) error {
	if c.CreatedAt.IsZero() {
		c.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO callback_queries (id, project_id, bot_id, chat_id, message_id, from_user_id, data, answered, answer_text, show_alert, answer_url, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		c.ID, c.ProjectID, c.BotID, c.ChatID, c.MessageID, c.FromUserID, c.Data,
		boolToInt(c.Answered), c.AnswerText, boolToInt(c.ShowAlert), c.AnswerURL, c.CreatedAt,
	)
	return err
}

func (s *Store) GetCallbackQuery(ctx context.Context, id string) (*CallbackQueryRecord, error) {
	var c CallbackQueryRecord
	var ans, alert int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, bot_id, chat_id, message_id, from_user_id, data, answered, answer_text, show_alert, answer_url, created_at
		FROM callback_queries WHERE id = ?`, id,
	).Scan(&c.ID, &c.ProjectID, &c.BotID, &c.ChatID, &c.MessageID, &c.FromUserID, &c.Data, &ans, &c.AnswerText, &alert, &c.AnswerURL, &c.CreatedAt)
	if err != nil {
		return nil, err
	}
	c.Answered = ans != 0
	c.ShowAlert = alert != 0
	return &c, nil
}

func (s *Store) AnswerCallbackQuery(ctx context.Context, id, text string, showAlert bool, url string) error {
	res, err := s.db.ExecContext(ctx, `
		UPDATE callback_queries SET answered = 1, answer_text = ?, show_alert = ?, answer_url = ? WHERE id = ?`,
		text, boolToInt(showAlert), url, id,
	)
	if err != nil {
		return err
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) ListCallbackQueries(ctx context.Context, projectID string, limit int) ([]CallbackQueryRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, project_id, bot_id, chat_id, message_id, from_user_id, data, answered, answer_text, show_alert, answer_url, created_at
		FROM callback_queries WHERE project_id = ? ORDER BY created_at DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]CallbackQueryRecord, 0)
	for rows.Next() {
		var c CallbackQueryRecord
		var ans, alert int
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.BotID, &c.ChatID, &c.MessageID, &c.FromUserID, &c.Data, &ans, &c.AnswerText, &alert, &c.AnswerURL, &c.CreatedAt); err != nil {
			return nil, err
		}
		c.Answered = ans != 0
		c.ShowAlert = alert != 0
		out = append(out, c)
	}
	return out, rows.Err()
}

// --- Polls ---

func (s *Store) CreatePoll(ctx context.Context, p *PollRecord) error {
	if p.CreatedAt.IsZero() {
		p.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO polls (id, project_id, bot_id, chat_id, message_id, payload_json, is_closed, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		p.ID, p.ProjectID, p.BotID, p.ChatID, p.MessageID, p.PayloadJSON, boolToInt(p.IsClosed), p.CreatedAt,
	)
	return err
}

func (s *Store) GetPollByMessage(ctx context.Context, chatID, messageID int64) (*PollRecord, error) {
	var p PollRecord
	var closed int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, bot_id, chat_id, message_id, payload_json, is_closed, created_at
		FROM polls WHERE chat_id = ? AND message_id = ?`, chatID, messageID,
	).Scan(&p.ID, &p.ProjectID, &p.BotID, &p.ChatID, &p.MessageID, &p.PayloadJSON, &closed, &p.CreatedAt)
	if err != nil {
		return nil, err
	}
	p.IsClosed = closed != 0
	return &p, nil
}

func (s *Store) GetPollByID(ctx context.Context, pollID string) (*PollRecord, error) {
	var p PollRecord
	var closed int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, bot_id, chat_id, message_id, payload_json, is_closed, created_at
		FROM polls WHERE id = ?`, pollID,
	).Scan(&p.ID, &p.ProjectID, &p.BotID, &p.ChatID, &p.MessageID, &p.PayloadJSON, &closed, &p.CreatedAt)
	if err != nil {
		return nil, err
	}
	p.IsClosed = closed != 0
	return &p, nil
}

func (s *Store) UpdatePoll(ctx context.Context, p *PollRecord) error {
	_, err := s.db.ExecContext(ctx, `UPDATE polls SET payload_json = ?, is_closed = ? WHERE id = ?`, p.PayloadJSON, boolToInt(p.IsClosed), p.ID)
	return err
}

// --- Invoices & Stars Transactions ---

func (s *Store) CreateInvoice(ctx context.Context, inv *InvoiceRecord) error {
	now := time.Now().UTC()
	if inv.ID == "" {
		inv.ID = "inv_" + uuid.NewString()[:12]
	}
	if inv.Status == "" {
		inv.Status = "pending"
	}
	if inv.CreatedAt.IsZero() {
		inv.CreatedAt = now
	}
	inv.UpdatedAt = now
	var pcOK sql.NullInt64
	if inv.PreCheckoutOK != nil {
		pcOK = sql.NullInt64{Int64: int64(boolToInt(*inv.PreCheckoutOK)), Valid: true}
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO invoices (
			id, project_id, bot_id, chat_id, message_id, user_id, title, description, payload,
			currency, prices_json, total_amount, invoice_link, status, pre_checkout_query_id,
			pre_checkout_ok, pre_checkout_error, telegram_payment_charge_id, provider_payment_charge_id,
			created_at, updated_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		inv.ID, inv.ProjectID, inv.BotID, inv.ChatID, inv.MessageID, inv.UserID, inv.Title, inv.Description, inv.Payload,
		inv.Currency, inv.PricesJSON, inv.TotalAmount, inv.InvoiceLink, inv.Status, inv.PreCheckoutQueryID,
		pcOK, inv.PreCheckoutError, inv.TelegramPaymentChargeID, inv.ProviderPaymentChargeID,
		inv.CreatedAt, inv.UpdatedAt,
	)
	return err
}

const invoiceCols = `id, project_id, bot_id, chat_id, message_id, user_id, title, description, payload,
	currency, prices_json, total_amount, invoice_link, status, pre_checkout_query_id,
	pre_checkout_ok, pre_checkout_error, telegram_payment_charge_id, provider_payment_charge_id,
	created_at, updated_at`

func scanInvoice(scanner interface{ Scan(...any) error }) (*InvoiceRecord, error) {
	var inv InvoiceRecord
	var pcOK sql.NullInt64
	err := scanner.Scan(&inv.ID, &inv.ProjectID, &inv.BotID, &inv.ChatID, &inv.MessageID, &inv.UserID,
		&inv.Title, &inv.Description, &inv.Payload, &inv.Currency, &inv.PricesJSON, &inv.TotalAmount,
		&inv.InvoiceLink, &inv.Status, &inv.PreCheckoutQueryID, &pcOK, &inv.PreCheckoutError,
		&inv.TelegramPaymentChargeID, &inv.ProviderPaymentChargeID, &inv.CreatedAt, &inv.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if pcOK.Valid {
		b := pcOK.Int64 != 0
		inv.PreCheckoutOK = &b
	}
	return &inv, nil
}

func (s *Store) GetInvoice(ctx context.Context, id string) (*InvoiceRecord, error) {
	return scanInvoice(s.db.QueryRowContext(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE id = ?`, id))
}

func (s *Store) GetInvoiceByPreCheckoutID(ctx context.Context, pcqID string) (*InvoiceRecord, error) {
	return scanInvoice(s.db.QueryRowContext(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE pre_checkout_query_id = ?`, pcqID))
}

func (s *Store) GetInvoiceByChargeID(ctx context.Context, chargeID string) (*InvoiceRecord, error) {
	return scanInvoice(s.db.QueryRowContext(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE telegram_payment_charge_id = ?`, chargeID))
}

func (s *Store) ListInvoices(ctx context.Context, projectID string, botID int64) ([]InvoiceRecord, error) {
	var rows *sql.Rows
	var err error
	if botID > 0 {
		rows, err = s.db.QueryContext(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE project_id = ? AND bot_id = ? ORDER BY created_at DESC`, projectID, botID)
	} else {
		rows, err = s.db.QueryContext(ctx, `SELECT `+invoiceCols+` FROM invoices WHERE project_id = ? ORDER BY created_at DESC`, projectID)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]InvoiceRecord, 0)
	for rows.Next() {
		inv, err := scanInvoice(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *inv)
	}
	return out, rows.Err()
}

func (s *Store) UpdateInvoice(ctx context.Context, inv *InvoiceRecord) error {
	inv.UpdatedAt = time.Now().UTC()
	var pcOK sql.NullInt64
	if inv.PreCheckoutOK != nil {
		pcOK = sql.NullInt64{Int64: int64(boolToInt(*inv.PreCheckoutOK)), Valid: true}
	}
	_, err := s.db.ExecContext(ctx, `
		UPDATE invoices SET user_id = ?, status = ?, pre_checkout_query_id = ?, pre_checkout_ok = ?,
			pre_checkout_error = ?, telegram_payment_charge_id = ?, provider_payment_charge_id = ?, updated_at = ?
		WHERE id = ?`,
		inv.UserID, inv.Status, inv.PreCheckoutQueryID, pcOK, inv.PreCheckoutError,
		inv.TelegramPaymentChargeID, inv.ProviderPaymentChargeID, inv.UpdatedAt, inv.ID,
	)
	return err
}

func (s *Store) CreateStarTransaction(ctx context.Context, txRec *StarTransactionRecord) error {
	if txRec.ID == "" {
		txRec.ID = "stx_" + uuid.NewString()[:12]
	}
	if txRec.CreatedAt.IsZero() {
		txRec.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO star_transactions (id, project_id, bot_id, user_id, amount, direction, invoice_id, invoice_payload, charge_id, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		txRec.ID, txRec.ProjectID, txRec.BotID, txRec.UserID, txRec.Amount, txRec.Direction,
		txRec.InvoiceID, txRec.InvoicePayload, txRec.ChargeID, txRec.CreatedAt,
	)
	return err
}

func (s *Store) ListStarTransactions(ctx context.Context, botID int64, offset, limit int) ([]StarTransactionRecord, error) {
	if limit <= 0 || limit > 100 {
		limit = 100
	}
	if offset < 0 {
		offset = 0
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, project_id, bot_id, user_id, amount, direction, invoice_id, invoice_payload, charge_id, created_at
		FROM star_transactions WHERE bot_id = ? ORDER BY created_at DESC LIMIT ? OFFSET ?`, botID, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]StarTransactionRecord, 0)
	for rows.Next() {
		var r StarTransactionRecord
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.BotID, &r.UserID, &r.Amount, &r.Direction, &r.InvoiceID, &r.InvoicePayload, &r.ChargeID, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Webhook Deliveries ---

func (s *Store) CreateWebhookDelivery(ctx context.Context, d *WebhookDeliveryRecord) error {
	if d.CreatedAt.IsZero() {
		d.CreatedAt = time.Now().UTC()
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO webhook_deliveries (project_id, bot_id, update_id, url, status_code, attempt, success, duration_ms, request_body, response_body, error_message, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		d.ProjectID, d.BotID, d.UpdateID, d.URL, d.StatusCode, d.Attempt, boolToInt(d.Success),
		d.DurationMs, d.RequestBody, d.ResponseBody, d.ErrorMessage, d.CreatedAt,
	)
	if err != nil {
		return err
	}
	if id, err := res.LastInsertId(); err == nil {
		d.ID = id
	}
	return nil
}

func (s *Store) ListWebhookDeliveries(ctx context.Context, projectID string, botID int64, limit int) ([]WebhookDeliveryRecord, error) {
	if limit <= 0 || limit > 500 {
		limit = 100
	}
	var rows *sql.Rows
	var err error
	if botID > 0 {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, project_id, bot_id, update_id, url, status_code, attempt, success, duration_ms, request_body, response_body, error_message, created_at
			FROM webhook_deliveries WHERE bot_id = ? ORDER BY id DESC LIMIT ?`, botID, limit)
	} else {
		rows, err = s.db.QueryContext(ctx, `
			SELECT id, project_id, bot_id, update_id, url, status_code, attempt, success, duration_ms, request_body, response_body, error_message, created_at
			FROM webhook_deliveries WHERE project_id = ? ORDER BY id DESC LIMIT ?`, projectID, limit)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]WebhookDeliveryRecord, 0)
	for rows.Next() {
		var d WebhookDeliveryRecord
		var succ int
		if err := rows.Scan(&d.ID, &d.ProjectID, &d.BotID, &d.UpdateID, &d.URL, &d.StatusCode, &d.Attempt,
			&succ, &d.DurationMs, &d.RequestBody, &d.ResponseBody, &d.ErrorMessage, &d.CreatedAt); err != nil {
			return nil, err
		}
		d.Success = succ != 0
		out = append(out, d)
	}
	return out, rows.Err()
}

// --- API Request Logs ---

func (s *Store) CreateAPIRequestLog(ctx context.Context, l *APIRequestLog) error {
	if l.CreatedAt.IsZero() {
		l.CreatedAt = time.Now().UTC()
	}
	res, err := s.db.ExecContext(ctx, `
		INSERT INTO api_request_logs (
			project_id, bot_id, chat_id, update_id, http_method, api_method, path,
			request_headers, request_body, response_body, status_code, ok,
			error_code, error_message, duration_ms, fault_injected, created_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		l.ProjectID, l.BotID, l.ChatID, l.UpdateID, l.HTTPMethod, l.APIMethod, l.Path,
		l.RequestHeaders, l.RequestBody, l.ResponseBody, l.StatusCode, boolToInt(l.OK),
		l.ErrorCode, l.ErrorMessage, l.DurationMs, l.FaultInjected, l.CreatedAt,
	)
	if err != nil {
		return err
	}
	if id, err := res.LastInsertId(); err == nil {
		l.ID = id
		// Periodic retention pruning every 250 logs
		if s.maxLogRows > 0 && id%250 == 0 {
			_, _ = s.db.ExecContext(ctx, `DELETE FROM api_request_logs WHERE id <= ?`, id-int64(s.maxLogRows))
		}
	}
	return nil
}

// APIRequestFilter filters Inspector request logs.
type APIRequestFilter struct {
	ProjectID  string
	BotID      int64
	APIMethod  string
	OnlyErrors bool
	Limit      int
	Offset     int
}

func (s *Store) ListAPIRequestLogs(ctx context.Context, f APIRequestFilter) ([]APIRequestLog, int, error) {
	if f.Limit <= 0 || f.Limit > 500 {
		f.Limit = 100
	}
	if f.Offset < 0 {
		f.Offset = 0
	}
	where := []string{"1=1"}
	args := []any{}
	if f.ProjectID != "" {
		where = append(where, "project_id = ?")
		args = append(args, f.ProjectID)
	}
	if f.BotID > 0 {
		where = append(where, "bot_id = ?")
		args = append(args, f.BotID)
	}
	if f.APIMethod != "" {
		where = append(where, "LOWER(api_method) = LOWER(?)")
		args = append(args, f.APIMethod)
	}
	if f.OnlyErrors {
		where = append(where, "ok = 0")
	}
	clause := "WHERE " + strings.Join(where, " AND ")

	var total int
	if err := s.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM api_request_logs `+clause, args...).Scan(&total); err != nil {
		return nil, 0, err
	}

	qArgs := append(append([]any{}, args...), f.Limit, f.Offset)
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, project_id, bot_id, chat_id, update_id, http_method, api_method, path,
			request_headers, request_body, response_body, status_code, ok,
			error_code, error_message, duration_ms, fault_injected, created_at
		FROM api_request_logs `+clause+` ORDER BY id DESC LIMIT ? OFFSET ?`, qArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	out := make([]APIRequestLog, 0)
	for rows.Next() {
		var l APIRequestLog
		var okInt int
		if err := rows.Scan(&l.ID, &l.ProjectID, &l.BotID, &l.ChatID, &l.UpdateID, &l.HTTPMethod, &l.APIMethod, &l.Path,
			&l.RequestHeaders, &l.RequestBody, &l.ResponseBody, &l.StatusCode, &okInt,
			&l.ErrorCode, &l.ErrorMessage, &l.DurationMs, &l.FaultInjected, &l.CreatedAt); err != nil {
			return nil, 0, err
		}
		l.OK = okInt != 0
		out = append(out, l)
	}
	return out, total, rows.Err()
}

func (s *Store) GetAPIRequestLog(ctx context.Context, id int64) (*APIRequestLog, error) {
	var l APIRequestLog
	var okInt int
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, bot_id, chat_id, update_id, http_method, api_method, path,
			request_headers, request_body, response_body, status_code, ok,
			error_code, error_message, duration_ms, fault_injected, created_at
		FROM api_request_logs WHERE id = ?`, id,
	).Scan(&l.ID, &l.ProjectID, &l.BotID, &l.ChatID, &l.UpdateID, &l.HTTPMethod, &l.APIMethod, &l.Path,
		&l.RequestHeaders, &l.RequestBody, &l.ResponseBody, &l.StatusCode, &okInt,
		&l.ErrorCode, &l.ErrorMessage, &l.DurationMs, &l.FaultInjected, &l.CreatedAt)
	if err != nil {
		return nil, err
	}
	l.OK = okInt != 0
	return &l, nil
}

// --- Snapshots ---

type projectSnapshotBundle struct {
	Project     Project                 `json:"project"`
	Bots        []BotRecord             `json:"bots"`
	Users       []UserRecord            `json:"users"`
	Chats       []ChatRecord            `json:"chats"`
	ChatMembers []ChatMemberRecord      `json:"chat_members"`
	Messages    []MessageRecord         `json:"messages"`
	Invoices    []InvoiceRecord         `json:"invoices"`
	StarTx      []StarTransactionRecord `json:"star_transactions"`
	Scenarios   []ScenarioRecord        `json:"scenarios"`
}

func (s *Store) CreateSnapshot(ctx context.Context, projectID, name string) (*SnapshotRecord, error) {
	proj, err := s.GetProjectByID(ctx, projectID)
	if err != nil {
		return nil, err
	}
	bots, err := s.ListBots(ctx, projectID)
	if err != nil {
		return nil, err
	}
	users, err := s.ListUsers(ctx, projectID)
	if err != nil {
		return nil, err
	}
	chats, err := s.ListChats(ctx, projectID)
	if err != nil {
		return nil, err
	}
	var allMembers []ChatMemberRecord
	for _, c := range chats {
		ms, err := s.ListChatMembers(ctx, c.ID)
		if err != nil {
			return nil, err
		}
		allMembers = append(allMembers, ms...)
	}
	msgs, _, err := s.ListMessages(ctx, projectID, 0, "", 500, 0)
	if err != nil {
		return nil, err
	}
	invs, err := s.ListInvoices(ctx, projectID, 0)
	if err != nil {
		return nil, err
	}
	var allStars []StarTransactionRecord
	for _, b := range bots {
		st, err := s.ListStarTransactions(ctx, b.ID, 0, 100)
		if err != nil {
			return nil, err
		}
		allStars = append(allStars, st...)
	}
	scens, err := s.ListScenarios(ctx, projectID)
	if err != nil {
		return nil, err
	}

	bundle := projectSnapshotBundle{
		Project:     *proj,
		Bots:        bots,
		Users:       users,
		Chats:       chats,
		ChatMembers: allMembers,
		Messages:    msgs,
		Invoices:    invs,
		StarTx:      allStars,
		Scenarios:   scens,
	}
	data, err := json.Marshal(bundle)
	if err != nil {
		return nil, err
	}
	if name == "" {
		name = "snapshot-" + time.Now().UTC().Format("20060102-150405")
	}
	snap := &SnapshotRecord{
		ID:        "snap_" + uuid.NewString()[:10],
		ProjectID: projectID,
		Name:      name,
		DataJSON:  string(data),
		SizeBytes: int64(len(data)),
		CreatedAt: time.Now().UTC(),
	}
	_, err = s.db.ExecContext(ctx, `
		INSERT INTO snapshots (id, project_id, name, data_json, size_bytes, created_at)
		VALUES (?, ?, ?, ?, ?, ?)`,
		snap.ID, snap.ProjectID, snap.Name, snap.DataJSON, snap.SizeBytes, snap.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	return snap, nil
}

func (s *Store) ListSnapshots(ctx context.Context, projectID string) ([]SnapshotRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, project_id, name, size_bytes, created_at FROM snapshots WHERE project_id = ? ORDER BY created_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]SnapshotRecord, 0)
	for rows.Next() {
		var r SnapshotRecord
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.Name, &r.SizeBytes, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) RestoreSnapshot(ctx context.Context, snapshotID string) (*SnapshotRecord, error) {
	var snap SnapshotRecord
	err := s.db.QueryRowContext(ctx, `SELECT id, project_id, name, data_json, size_bytes, created_at FROM snapshots WHERE id = ? OR name = ?`,
		snapshotID, snapshotID,
	).Scan(&snap.ID, &snap.ProjectID, &snap.Name, &snap.DataJSON, &snap.SizeBytes, &snap.CreatedAt)
	if err != nil {
		return nil, err
	}
	var bundle projectSnapshotBundle
	if err := json.Unmarshal([]byte(snap.DataJSON), &bundle); err != nil {
		return nil, fmt.Errorf("decode snapshot: %w", err)
	}

	if err := s.ResetProject(ctx, snap.ProjectID, false); err != nil {
		return nil, err
	}
	for i := range bundle.Bots {
		if err := s.CreateBot(ctx, &bundle.Bots[i]); err != nil {
			return nil, err
		}
	}
	for i := range bundle.Users {
		if err := s.CreateUser(ctx, &bundle.Users[i]); err != nil {
			return nil, err
		}
	}
	for i := range bundle.Chats {
		if err := s.CreateChat(ctx, &bundle.Chats[i]); err != nil {
			return nil, err
		}
	}
	for i := range bundle.ChatMembers {
		if err := s.UpsertChatMember(ctx, &bundle.ChatMembers[i]); err != nil {
			return nil, err
		}
	}
	for i := range bundle.Messages {
		if err := s.CreateMessage(ctx, &bundle.Messages[i]); err != nil {
			return nil, err
		}
	}
	for i := range bundle.Invoices {
		if err := s.CreateInvoice(ctx, &bundle.Invoices[i]); err != nil {
			return nil, err
		}
	}
	for i := range bundle.StarTx {
		if err := s.CreateStarTransaction(ctx, &bundle.StarTx[i]); err != nil {
			return nil, err
		}
	}
	for i := range bundle.Scenarios {
		if err := s.SaveScenario(ctx, &bundle.Scenarios[i]); err != nil {
			return nil, err
		}
	}
	s.clearCaches()
	return &snap, nil
}

// --- Scenarios & Test Runs ---

func (s *Store) SaveScenario(ctx context.Context, sc *ScenarioRecord) error {
	now := time.Now().UTC()
	if sc.ID == "" {
		sc.ID = "scn_" + uuid.NewString()[:10]
	}
	if sc.Format == "" {
		sc.Format = "yaml"
	}
	if sc.CreatedAt.IsZero() {
		sc.CreatedAt = now
	}
	sc.UpdatedAt = now
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO scenarios (id, project_id, name, format, content, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET name = excluded.name, format = excluded.format, content = excluded.content, updated_at = excluded.updated_at`,
		sc.ID, sc.ProjectID, sc.Name, sc.Format, sc.Content, sc.CreatedAt, sc.UpdatedAt,
	)
	return err
}

func (s *Store) GetScenario(ctx context.Context, idOrName string) (*ScenarioRecord, error) {
	var sc ScenarioRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, name, format, content, created_at, updated_at FROM scenarios WHERE id = ? OR name = ?`,
		idOrName, idOrName,
	).Scan(&sc.ID, &sc.ProjectID, &sc.Name, &sc.Format, &sc.Content, &sc.CreatedAt, &sc.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &sc, nil
}

func (s *Store) ListScenarios(ctx context.Context, projectID string) ([]ScenarioRecord, error) {
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, project_id, name, format, content, created_at, updated_at FROM scenarios WHERE project_id = ? ORDER BY updated_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]ScenarioRecord, 0)
	for rows.Next() {
		var sc ScenarioRecord
		if err := rows.Scan(&sc.ID, &sc.ProjectID, &sc.Name, &sc.Format, &sc.Content, &sc.CreatedAt, &sc.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, sc)
	}
	return out, rows.Err()
}

func (s *Store) CreateTestRun(ctx context.Context, r *TestRunRecord) error {
	if r.ID == "" {
		r.ID = "run_" + uuid.NewString()[:10]
	}
	if r.CreatedAt.IsZero() {
		r.CreatedAt = time.Now().UTC()
	}
	_, err := s.db.ExecContext(ctx, `
		INSERT INTO test_runs (id, project_id, scenario_name, status, duration_ms, report_json, created_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.ProjectID, r.ScenarioName, r.Status, r.DurationMs, r.ReportJSON, r.CreatedAt,
	)
	return err
}

func (s *Store) GetTestRun(ctx context.Context, id string) (*TestRunRecord, error) {
	var r TestRunRecord
	err := s.db.QueryRowContext(ctx, `
		SELECT id, project_id, scenario_name, status, duration_ms, report_json, created_at FROM test_runs WHERE id = ?`, id,
	).Scan(&r.ID, &r.ProjectID, &r.ScenarioName, &r.Status, &r.DurationMs, &r.ReportJSON, &r.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *Store) ListTestRuns(ctx context.Context, projectID string, limit int) ([]TestRunRecord, error) {
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	rows, err := s.db.QueryContext(ctx, `
		SELECT id, project_id, scenario_name, status, duration_ms, report_json, created_at FROM test_runs WHERE project_id = ? ORDER BY created_at DESC LIMIT ?`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]TestRunRecord, 0)
	for rows.Next() {
		var r TestRunRecord
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.ScenarioName, &r.Status, &r.DurationMs, &r.ReportJSON, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// --- Settings ---

func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.db.ExecContext(ctx, `INSERT INTO settings (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value`, key, value)
	return err
}

func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.db.QueryRowContext(ctx, `SELECT value FROM settings WHERE key = ?`, key).Scan(&v)
	return v, err
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
