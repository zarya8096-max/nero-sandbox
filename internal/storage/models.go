package storage

import "time"

// Project isolates bots, users, chats, messages, scenarios, and logs.
type Project struct {
	ID          string    `json:"id"`
	Name        string    `json:"name"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
	UpdatedAt   time.Time `json:"updated_at"`
}

// BotRecord stores a simulated Telegram bot configuration and state.
type BotRecord struct {
	ID                      int64     `json:"id"`
	ProjectID               string    `json:"project_id"`
	Token                   string    `json:"token"`
	Username                string    `json:"username"`
	FirstName               string    `json:"first_name"`
	Description             string    `json:"description"`
	ShortDescription        string    `json:"short_description"`
	CommandsJSON            string    `json:"commands_json"`
	PrivacyMode             bool      `json:"privacy_mode"` // true = only sees commands/mentions/replies in groups
	CanJoinGroups           bool      `json:"can_join_groups"`
	SupportsInlineQueries   bool      `json:"supports_inline_queries"`
	WebhookURL              string    `json:"webhook_url"`
	WebhookSecret           string    `json:"webhook_secret"`
	WebhookAllowedJSON      string    `json:"webhook_allowed_json"`
	PollingAllowedJSON      string    `json:"polling_allowed_json"`
	WebhookMaxConnections   int       `json:"webhook_max_connections"`
	WebhookLastErrorDate    int64     `json:"webhook_last_error_date"`
	WebhookLastErrorMessage string    `json:"webhook_last_error_message"`
	StarBalance             int       `json:"star_balance"`
	SettingsJSON            string    `json:"settings_json"`
	MenuButtonJSON          string    `json:"menu_button_json"`
	DefaultAdminRightsJSON  string    `json:"default_admin_rights_json"`
	ActiveUsernamesJSON     string    `json:"active_usernames_json"`
	CreatedAt               time.Time `json:"created_at"`
}

// UserRecord stores a virtual test user persona.
type UserRecord struct {
	ID            int64     `json:"id"`
	ProjectID     string    `json:"project_id"`
	Username      string    `json:"username"`
	FirstName     string    `json:"first_name"`
	LastName      string    `json:"last_name"`
	LanguageCode  string    `json:"language_code"`
	IsPremium     bool      `json:"is_premium"`
	IsBot         bool      `json:"is_bot"`
	IsBanned      bool      `json:"is_banned"`
	IsDeactivated bool      `json:"is_deactivated"`
	ProfilePhoto  string    `json:"profile_photo"`
	StarBalance   int       `json:"star_balance"`
	Tags          string    `json:"tags"` // e.g., "customer,vip"
	CreatedAt     time.Time `json:"created_at"`
}

// ChatRecord stores a simulated Telegram chat (private, group, supergroup, channel).
type ChatRecord struct {
	ID               int64     `json:"id"`
	ProjectID        string    `json:"project_id"`
	Type             string    `json:"type"` // private, group, supergroup, channel
	Title            string    `json:"title"`
	Username         string    `json:"username"`
	Description      string    `json:"description"`
	PermissionsJSON  string    `json:"permissions_json"`
	PinnedMessageID  int64     `json:"pinned_message_id"`
	IsForum          bool      `json:"is_forum"`
	MigratedToChatID int64     `json:"migrated_to_chat_id"`
	CommunityID      string    `json:"community_id"`
	CreatedAt        time.Time `json:"created_at"`
}

// ForumTopicRecord stores a simulated supergroup forum topic.
type ForumTopicRecord struct {
	ChatID    int64     `json:"chat_id"`
	ThreadID  int64     `json:"message_thread_id"`
	Name      string    `json:"name"`
	IconColor int       `json:"icon_color"`
	IsClosed  bool      `json:"is_closed"`
	CreatedAt time.Time `json:"created_at"`
}

// InlineQueryRecord stores simulated inline queries and bot answers.
type InlineQueryRecord struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	BotID       int64     `json:"bot_id"`
	FromUserID  int64     `json:"from_user_id"`
	Query       string    `json:"query"`
	Offset      string    `json:"offset"`
	Answered    bool      `json:"answered"`
	ResultsJSON string    `json:"results_json"`
	CreatedAt   time.Time `json:"created_at"`
}

// ChatMemberRecord tracks membership, roles, and granular permissions inside a chat.
type ChatMemberRecord struct {
	ChatID             int64  `json:"chat_id"`
	UserID             int64  `json:"user_id"`
	Status             string `json:"status"` // creator, administrator, member, restricted, left, kicked
	CustomTitle        string `json:"custom_title"`
	IsAnonymous        bool   `json:"is_anonymous"`
	CanManageChat      bool   `json:"can_manage_chat"`
	CanDeleteMessages  bool   `json:"can_delete_messages"`
	CanRestrictMembers bool   `json:"can_restrict_members"`
	CanPromoteMembers  bool   `json:"can_promote_members"`
	CanChangeInfo      bool   `json:"can_change_info"`
	CanInviteUsers     bool   `json:"can_invite_users"`
	CanPostMessages    bool   `json:"can_post_messages"`
	CanEditMessages    bool   `json:"can_edit_messages"`
	CanPinMessages     bool   `json:"can_pin_messages"`
	CanSendMessages    bool   `json:"can_send_messages"`
	CanSendPolls       bool   `json:"can_send_polls"`
	CanSendOtherMsgs   bool   `json:"can_send_other_messages"`
	UntilDate          int64  `json:"until_date"`
}

// MessageRecord stores a persisted message with full Telegram JSON representation.
type MessageRecord struct {
	ID                 int64     `json:"id"` // global row id
	ProjectID          string    `json:"project_id"`
	BotID              int64     `json:"bot_id"`
	ChatID             int64     `json:"chat_id"`
	MessageID          int64     `json:"message_id"` // per-chat sequential id
	FromUserID         int64     `json:"from_user_id"`
	IsFromBot          bool      `json:"is_from_bot"`
	Text               string    `json:"text"`
	Caption            string    `json:"caption"`
	MediaType          string    `json:"media_type"` // "", photo, video, audio, voice, document, animation, sticker, location, contact, poll, invoice
	FileID             string    `json:"file_id"`
	ReplyToMsgID       int64     `json:"reply_to_message_id"`
	ReplyMarkupJSON    string    `json:"reply_markup_json"`
	PayloadJSON        string    `json:"payload_json"` // full telegram.Message JSON
	Edited             bool      `json:"edited"`
	Deleted            bool      `json:"deleted"`
	IsEphemeral        bool      `json:"is_ephemeral"`
	ReceiverUserID     int64     `json:"receiver_user_id"`
	EphemeralMessageID int64     `json:"ephemeral_message_id"`
	CreatedAt          time.Time `json:"created_at"`
	UpdatedAt          time.Time `json:"updated_at"`
}

// BusinessConnectionRecord stores simulated Telegram Business connections.
type BusinessConnectionRecord struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	BotID       int64     `json:"bot_id"`
	UserID      int64     `json:"user_id"`
	UserChatID  int64     `json:"user_chat_id"`
	CanReply    bool      `json:"can_reply"`
	IsEnabled   bool      `json:"is_enabled"`
	RightsJSON  string    `json:"rights_json"`
	Bio         string    `json:"bio"`
	StarBalance int       `json:"star_balance"`
	CreatedAt   time.Time `json:"created_at"`
}

// ChatInviteLinkRecord stores invite links for chats.
type ChatInviteLinkRecord struct {
	InviteLink         string    `json:"invite_link"`
	ChatID             int64     `json:"chat_id"`
	CreatorID          int64     `json:"creator_id"`
	Name               string    `json:"name"`
	ExpireDate         int64     `json:"expire_date"`
	MemberLimit        int       `json:"member_limit"`
	CreatesJoinRequest bool      `json:"creates_join_request"`
	IsPrimary          bool      `json:"is_primary"`
	IsRevoked          bool      `json:"is_revoked"`
	CreatedAt          time.Time `json:"created_at"`
}

// ChatJoinRequestRecord stores pending join requests.
type ChatJoinRequestRecord struct {
	ChatID     int64     `json:"chat_id"`
	UserID     int64     `json:"user_id"`
	UserChatID int64     `json:"user_chat_id"`
	Bio        string    `json:"bio"`
	InviteLink string    `json:"invite_link"`
	Status     string    `json:"status"` // pending, approved, declined
	CreatedAt  time.Time `json:"created_at"`
}

// PaidMediaRecord stores simulated paid media posts purchasable with virtual Stars.
type PaidMediaRecord struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	BotID     int64     `json:"bot_id"`
	ChatID    int64     `json:"chat_id"`
	MessageID int64     `json:"message_id"`
	StarCount int       `json:"star_count"`
	Payload   string    `json:"payload"`
	MediaJSON string    `json:"media_json"`
	CreatedAt time.Time `json:"created_at"`
}

// SentGiftRecord stores virtual Telegram Star gifts sent by bots.
type SentGiftRecord struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	BotID     int64     `json:"bot_id"`
	UserID    int64     `json:"user_id"`
	ChatID    int64     `json:"chat_id"`
	GiftID    string    `json:"gift_id"`
	StarCount int       `json:"star_count"`
	Text      string    `json:"text"`
	CreatedAt time.Time `json:"created_at"`
}

// CommunityRecord stores Bot API 10.5 Communities.
type CommunityRecord struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	Title       string    `json:"title"`
	Description string    `json:"description"`
	CreatedAt   time.Time `json:"created_at"`
}

// UpdateRecord stores queued and delivered Telegram Updates per bot.
type UpdateRecord struct {
	UpdateID     int64     `json:"update_id"`
	ProjectID    string    `json:"project_id"`
	BotID        int64     `json:"bot_id"`
	UpdateType   string    `json:"update_type"`
	PayloadJSON  string    `json:"payload_json"`
	Acknowledged bool      `json:"acknowledged"`
	CreatedAt    time.Time `json:"created_at"`
}

// FileRecord tracks locally stored simulated Telegram media files.
type FileRecord struct {
	FileID       string    `json:"file_id"`
	FileUniqueID string    `json:"file_unique_id"`
	ProjectID    string    `json:"project_id"`
	BotID        int64     `json:"bot_id"`
	FileName     string    `json:"file_name"`
	MimeType     string    `json:"mime_type"`
	FileSize     int64     `json:"file_size"`
	LocalPath    string    `json:"local_path"` // relative path inside blob dir
	CreatedAt    time.Time `json:"created_at"`
}

// CallbackQueryRecord tracks inline button clicks and bot answers.
type CallbackQueryRecord struct {
	ID         string    `json:"id"`
	ProjectID  string    `json:"project_id"`
	BotID      int64     `json:"bot_id"`
	ChatID     int64     `json:"chat_id"`
	MessageID  int64     `json:"message_id"`
	FromUserID int64     `json:"from_user_id"`
	Data       string    `json:"data"`
	Answered   bool      `json:"answered"`
	AnswerText string    `json:"answer_text"`
	ShowAlert  bool      `json:"show_alert"`
	AnswerURL  string    `json:"answer_url"`
	CreatedAt  time.Time `json:"created_at"`
}

// PollRecord tracks simulated Telegram polls.
type PollRecord struct {
	ID          string    `json:"id"`
	ProjectID   string    `json:"project_id"`
	BotID       int64     `json:"bot_id"`
	ChatID      int64     `json:"chat_id"`
	MessageID   int64     `json:"message_id"`
	PayloadJSON string    `json:"payload_json"`
	IsClosed    bool      `json:"is_closed"`
	CreatedAt   time.Time `json:"created_at"`
}

// InvoiceRecord tracks simulated payment invoices and Stars purchases.
type InvoiceRecord struct {
	ID                      string    `json:"id"`
	ProjectID               string    `json:"project_id"`
	BotID                   int64     `json:"bot_id"`
	ChatID                  int64     `json:"chat_id"`
	MessageID               int64     `json:"message_id"`
	UserID                  int64     `json:"user_id"`
	Title                   string    `json:"title"`
	Description             string    `json:"description"`
	Payload                 string    `json:"payload"`
	Currency                string    `json:"currency"` // XTR, USD, EUR, etc.
	PricesJSON              string    `json:"prices_json"`
	TotalAmount             int       `json:"total_amount"`
	InvoiceLink             string    `json:"invoice_link"`
	Status                  string    `json:"status"` // pending, pre_checkout, paid, failed, cancelled, refunded
	PreCheckoutQueryID      string    `json:"pre_checkout_query_id"`
	PreCheckoutOK           *bool     `json:"pre_checkout_ok,omitempty"`
	PreCheckoutError        string    `json:"pre_checkout_error"`
	TelegramPaymentChargeID string    `json:"telegram_payment_charge_id"`
	ProviderPaymentChargeID string    `json:"provider_payment_charge_id"`
	CreatedAt               time.Time `json:"created_at"`
	UpdatedAt               time.Time `json:"updated_at"`
}

// StarTransactionRecord stores virtual Telegram Stars ledger entries.
type StarTransactionRecord struct {
	ID             string    `json:"id"`
	ProjectID      string    `json:"project_id"`
	BotID          int64     `json:"bot_id"`
	UserID         int64     `json:"user_id"`
	Amount         int       `json:"amount"`
	Direction      string    `json:"direction"` // incoming, refund
	InvoiceID      string    `json:"invoice_id"`
	InvoicePayload string    `json:"invoice_payload"`
	ChargeID       string    `json:"charge_id"`
	CreatedAt      time.Time `json:"created_at"`
}

// WebhookDeliveryRecord stores webhook delivery attempts and responses.
type WebhookDeliveryRecord struct {
	ID           int64     `json:"id"`
	ProjectID    string    `json:"project_id"`
	BotID        int64     `json:"bot_id"`
	UpdateID     int64     `json:"update_id"`
	URL          string    `json:"url"`
	StatusCode   int       `json:"status_code"`
	Attempt      int       `json:"attempt"`
	Success      bool      `json:"success"`
	DurationMs   int64     `json:"duration_ms"`
	RequestBody  string    `json:"request_body"`
	ResponseBody string    `json:"response_body"`
	ErrorMessage string    `json:"error_message"`
	CreatedAt    time.Time `json:"created_at"`
}

// APIRequestLog stores every Bot API call for the API Inspector.
type APIRequestLog struct {
	ID             int64     `json:"id"`
	ProjectID      string    `json:"project_id"`
	BotID          int64     `json:"bot_id"`
	ChatID         int64     `json:"chat_id"`
	UpdateID       int64     `json:"update_id"`
	HTTPMethod     string    `json:"http_method"`
	APIMethod      string    `json:"api_method"`
	Path           string    `json:"path"`
	RequestHeaders string    `json:"request_headers"`
	RequestBody    string    `json:"request_body"`
	ResponseBody   string    `json:"response_body"`
	StatusCode     int       `json:"status_code"`
	OK             bool      `json:"ok"`
	ErrorCode      int       `json:"error_code"`
	ErrorMessage   string    `json:"error_message"`
	DurationMs     int64     `json:"duration_ms"`
	FaultInjected  string    `json:"fault_injected"`
	CreatedAt      time.Time `json:"created_at"`
}

// SnapshotRecord stores serialized point-in-time project snapshots.
type SnapshotRecord struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Name      string    `json:"name"`
	DataJSON  string    `json:"data_json,omitempty"`
	SizeBytes int64     `json:"size_bytes"`
	CreatedAt time.Time `json:"created_at"`
}

// ScenarioRecord stores saved automated test scenarios.
type ScenarioRecord struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"project_id"`
	Name      string    `json:"name"`
	Format    string    `json:"format"` // yaml or json
	Content   string    `json:"content"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

// TestRunRecord stores results of scenario executions.
type TestRunRecord struct {
	ID           string    `json:"id"`
	ProjectID    string    `json:"project_id"`
	ScenarioName string    `json:"scenario_name"`
	Status       string    `json:"status"` // passed, failed, error
	DurationMs   int64     `json:"duration_ms"`
	ReportJSON   string    `json:"report_json"`
	CreatedAt    time.Time `json:"created_at"`
}
