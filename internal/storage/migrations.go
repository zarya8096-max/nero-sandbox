package storage

const schemaV1 = `
CREATE TABLE IF NOT EXISTS schema_migrations (
	version INTEGER PRIMARY KEY,
	applied_at DATETIME NOT NULL DEFAULT CURRENT_TIMESTAMP
);

CREATE TABLE IF NOT EXISTS projects (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL UNIQUE,
	description TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS bots (
	id INTEGER PRIMARY KEY,
	project_id TEXT NOT NULL,
	token TEXT NOT NULL UNIQUE,
	username TEXT NOT NULL,
	first_name TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	short_description TEXT NOT NULL DEFAULT '',
	commands_json TEXT NOT NULL DEFAULT '[]',
	privacy_mode INTEGER NOT NULL DEFAULT 1,
	can_join_groups INTEGER NOT NULL DEFAULT 1,
	supports_inline_queries INTEGER NOT NULL DEFAULT 0,
	webhook_url TEXT NOT NULL DEFAULT '',
	webhook_secret TEXT NOT NULL DEFAULT '',
	webhook_allowed_json TEXT NOT NULL DEFAULT '[]',
	webhook_max_connections INTEGER NOT NULL DEFAULT 40,
	webhook_last_error_date INTEGER NOT NULL DEFAULT 0,
	webhook_last_error_message TEXT NOT NULL DEFAULT '',
	star_balance INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_bots_project ON bots(project_id);
CREATE INDEX IF NOT EXISTS idx_bots_token ON bots(token);

CREATE TABLE IF NOT EXISTS users (
	id INTEGER PRIMARY KEY,
	project_id TEXT NOT NULL,
	username TEXT NOT NULL DEFAULT '',
	first_name TEXT NOT NULL,
	last_name TEXT NOT NULL DEFAULT '',
	language_code TEXT NOT NULL DEFAULT 'en',
	is_premium INTEGER NOT NULL DEFAULT 0,
	is_bot INTEGER NOT NULL DEFAULT 0,
	is_banned INTEGER NOT NULL DEFAULT 0,
	profile_photo TEXT NOT NULL DEFAULT '',
	star_balance INTEGER NOT NULL DEFAULT 1000,
	tags TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_users_project ON users(project_id);

CREATE TABLE IF NOT EXISTS chats (
	id INTEGER PRIMARY KEY,
	project_id TEXT NOT NULL,
	type TEXT NOT NULL,
	title TEXT NOT NULL DEFAULT '',
	username TEXT NOT NULL DEFAULT '',
	description TEXT NOT NULL DEFAULT '',
	permissions_json TEXT NOT NULL DEFAULT '{}',
	pinned_message_id INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_chats_project ON chats(project_id);

CREATE TABLE IF NOT EXISTS chat_members (
	chat_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	status TEXT NOT NULL DEFAULT 'member',
	custom_title TEXT NOT NULL DEFAULT '',
	is_anonymous INTEGER NOT NULL DEFAULT 0,
	can_manage_chat INTEGER NOT NULL DEFAULT 0,
	can_delete_messages INTEGER NOT NULL DEFAULT 0,
	can_restrict_members INTEGER NOT NULL DEFAULT 0,
	can_promote_members INTEGER NOT NULL DEFAULT 0,
	can_change_info INTEGER NOT NULL DEFAULT 0,
	can_invite_users INTEGER NOT NULL DEFAULT 1,
	can_post_messages INTEGER NOT NULL DEFAULT 0,
	can_edit_messages INTEGER NOT NULL DEFAULT 0,
	can_pin_messages INTEGER NOT NULL DEFAULT 0,
	can_send_messages INTEGER NOT NULL DEFAULT 1,
	can_send_polls INTEGER NOT NULL DEFAULT 1,
	can_send_other_messages INTEGER NOT NULL DEFAULT 1,
	until_date INTEGER NOT NULL DEFAULT 0,
	PRIMARY KEY(chat_id, user_id),
	FOREIGN KEY(chat_id) REFERENCES chats(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS messages (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL DEFAULT 0,
	chat_id INTEGER NOT NULL,
	message_id INTEGER NOT NULL,
	from_user_id INTEGER NOT NULL DEFAULT 0,
	is_from_bot INTEGER NOT NULL DEFAULT 0,
	text TEXT NOT NULL DEFAULT '',
	caption TEXT NOT NULL DEFAULT '',
	media_type TEXT NOT NULL DEFAULT '',
	file_id TEXT NOT NULL DEFAULT '',
	reply_to_message_id INTEGER NOT NULL DEFAULT 0,
	reply_markup_json TEXT NOT NULL DEFAULT '',
	payload_json TEXT NOT NULL DEFAULT '{}',
	edited INTEGER NOT NULL DEFAULT 0,
	deleted INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	UNIQUE(chat_id, message_id),
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_messages_chat ON messages(chat_id, message_id);
CREATE INDEX IF NOT EXISTS idx_messages_project ON messages(project_id, id DESC);

CREATE TABLE IF NOT EXISTS updates (
	update_id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL,
	update_type TEXT NOT NULL,
	payload_json TEXT NOT NULL,
	acknowledged INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_updates_bot ON updates(bot_id, update_id);

CREATE TABLE IF NOT EXISTS files (
	file_id TEXT PRIMARY KEY,
	file_unique_id TEXT NOT NULL,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL DEFAULT 0,
	file_name TEXT NOT NULL DEFAULT '',
	mime_type TEXT NOT NULL DEFAULT '',
	file_size INTEGER NOT NULL DEFAULT 0,
	local_path TEXT NOT NULL,
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS callback_queries (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL,
	chat_id INTEGER NOT NULL,
	message_id INTEGER NOT NULL,
	from_user_id INTEGER NOT NULL,
	data TEXT NOT NULL DEFAULT '',
	answered INTEGER NOT NULL DEFAULT 0,
	answer_text TEXT NOT NULL DEFAULT '',
	show_alert INTEGER NOT NULL DEFAULT 0,
	answer_url TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_callbacks_bot ON callback_queries(bot_id, created_at DESC);

CREATE TABLE IF NOT EXISTS polls (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL,
	chat_id INTEGER NOT NULL,
	message_id INTEGER NOT NULL,
	payload_json TEXT NOT NULL,
	is_closed INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS invoices (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL,
	chat_id INTEGER NOT NULL DEFAULT 0,
	message_id INTEGER NOT NULL DEFAULT 0,
	user_id INTEGER NOT NULL DEFAULT 0,
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	payload TEXT NOT NULL DEFAULT '',
	currency TEXT NOT NULL DEFAULT 'XTR',
	prices_json TEXT NOT NULL DEFAULT '[]',
	total_amount INTEGER NOT NULL DEFAULT 0,
	invoice_link TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	pre_checkout_query_id TEXT NOT NULL DEFAULT '',
	pre_checkout_ok INTEGER,
	pre_checkout_error TEXT NOT NULL DEFAULT '',
	telegram_payment_charge_id TEXT NOT NULL DEFAULT '',
	provider_payment_charge_id TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_invoices_project ON invoices(project_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_invoices_precheckout ON invoices(pre_checkout_query_id);

CREATE TABLE IF NOT EXISTS star_transactions (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	amount INTEGER NOT NULL,
	direction TEXT NOT NULL,
	invoice_id TEXT NOT NULL DEFAULT '',
	invoice_payload TEXT NOT NULL DEFAULT '',
	charge_id TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_star_tx_bot ON star_transactions(bot_id, created_at DESC);

CREATE TABLE IF NOT EXISTS webhook_deliveries (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL,
	update_id INTEGER NOT NULL,
	url TEXT NOT NULL,
	status_code INTEGER NOT NULL DEFAULT 0,
	attempt INTEGER NOT NULL DEFAULT 1,
	success INTEGER NOT NULL DEFAULT 0,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	request_body TEXT NOT NULL DEFAULT '',
	response_body TEXT NOT NULL DEFAULT '',
	error_message TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_webhook_deliveries_bot ON webhook_deliveries(bot_id, id DESC);

CREATE TABLE IF NOT EXISTS api_request_logs (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL DEFAULT 0,
	chat_id INTEGER NOT NULL DEFAULT 0,
	update_id INTEGER NOT NULL DEFAULT 0,
	http_method TEXT NOT NULL,
	api_method TEXT NOT NULL,
	path TEXT NOT NULL,
	request_headers TEXT NOT NULL DEFAULT '{}',
	request_body TEXT NOT NULL DEFAULT '',
	response_body TEXT NOT NULL DEFAULT '',
	status_code INTEGER NOT NULL,
	ok INTEGER NOT NULL DEFAULT 1,
	error_code INTEGER NOT NULL DEFAULT 0,
	error_message TEXT NOT NULL DEFAULT '',
	duration_ms INTEGER NOT NULL DEFAULT 0,
	fault_injected TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_api_logs_project ON api_request_logs(project_id, id DESC);
CREATE INDEX IF NOT EXISTS idx_api_logs_bot_method ON api_request_logs(bot_id, api_method);

CREATE TABLE IF NOT EXISTS snapshots (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	name TEXT NOT NULL,
	data_json TEXT NOT NULL,
	size_bytes INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS scenarios (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	name TEXT NOT NULL,
	format TEXT NOT NULL DEFAULT 'yaml',
	content TEXT NOT NULL,
	created_at DATETIME NOT NULL,
	updated_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS test_runs (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	scenario_name TEXT NOT NULL,
	status TEXT NOT NULL,
	duration_ms INTEGER NOT NULL DEFAULT 0,
	report_json TEXT NOT NULL DEFAULT '{}',
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
`

const schemaV2Tables = `
CREATE TABLE IF NOT EXISTS bot_user_sessions (
	bot_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	started_at DATETIME NOT NULL,
	PRIMARY KEY(bot_id, user_id)
);

CREATE TABLE IF NOT EXISTS forum_topics (
	chat_id INTEGER NOT NULL,
	thread_id INTEGER NOT NULL,
	name TEXT NOT NULL,
	icon_color INTEGER NOT NULL DEFAULT 7322096,
	is_closed INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	PRIMARY KEY(chat_id, thread_id),
	FOREIGN KEY(chat_id) REFERENCES chats(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS inline_queries (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL,
	from_user_id INTEGER NOT NULL,
	query TEXT NOT NULL DEFAULT '',
	offset TEXT NOT NULL DEFAULT '',
	answered INTEGER NOT NULL DEFAULT 0,
	results_json TEXT NOT NULL DEFAULT '[]',
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
`

const schemaV3Tables = `
CREATE TABLE IF NOT EXISTS business_connections (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	user_chat_id INTEGER NOT NULL,
	can_reply INTEGER NOT NULL DEFAULT 1,
	is_enabled INTEGER NOT NULL DEFAULT 1,
	rights_json TEXT NOT NULL DEFAULT '{}',
	bio TEXT NOT NULL DEFAULT '',
	star_balance INTEGER NOT NULL DEFAULT 500,
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS chat_invite_links (
	invite_link TEXT PRIMARY KEY,
	chat_id INTEGER NOT NULL,
	creator_id INTEGER NOT NULL,
	name TEXT NOT NULL DEFAULT '',
	expire_date INTEGER NOT NULL DEFAULT 0,
	member_limit INTEGER NOT NULL DEFAULT 0,
	creates_join_request INTEGER NOT NULL DEFAULT 0,
	is_primary INTEGER NOT NULL DEFAULT 0,
	is_revoked INTEGER NOT NULL DEFAULT 0,
	created_at DATETIME NOT NULL,
	FOREIGN KEY(chat_id) REFERENCES chats(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS chat_join_requests (
	chat_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	user_chat_id INTEGER NOT NULL,
	bio TEXT NOT NULL DEFAULT '',
	invite_link TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL DEFAULT 'pending',
	created_at DATETIME NOT NULL,
	PRIMARY KEY(chat_id, user_id),
	FOREIGN KEY(chat_id) REFERENCES chats(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS paid_media (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL,
	chat_id INTEGER NOT NULL,
	message_id INTEGER NOT NULL,
	star_count INTEGER NOT NULL,
	payload TEXT NOT NULL DEFAULT '',
	media_json TEXT NOT NULL DEFAULT '[]',
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS sent_gifts (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	bot_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL DEFAULT 0,
	chat_id INTEGER NOT NULL DEFAULT 0,
	gift_id TEXT NOT NULL,
	star_count INTEGER NOT NULL DEFAULT 0,
	text TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);

CREATE TABLE IF NOT EXISTS prepared_inline_messages (
	id TEXT PRIMARY KEY,
	bot_id INTEGER NOT NULL,
	user_id INTEGER NOT NULL,
	result_json TEXT NOT NULL,
	expiration_date INTEGER NOT NULL,
	created_at DATETIME NOT NULL
);

CREATE TABLE IF NOT EXISTS communities (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	title TEXT NOT NULL,
	description TEXT NOT NULL DEFAULT '',
	created_at DATETIME NOT NULL,
	FOREIGN KEY(project_id) REFERENCES projects(id) ON DELETE CASCADE
);
`

const schemaV4Indexes = `
CREATE INDEX IF NOT EXISTS idx_messages_proj_chat_id ON messages(project_id, chat_id, id ASC);
CREATE INDEX IF NOT EXISTS idx_updates_pending ON updates(bot_id, acknowledged, update_id ASC);
`
