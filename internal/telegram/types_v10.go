package telegram

// BotFullInfo represents full bot configuration returned by getMe (Bot API 10.5 split from User).
type BotFullInfo struct {
	ID                         int64    `json:"id"`
	IsBot                      bool     `json:"is_bot"`
	FirstName                  string   `json:"first_name"`
	Username                   string   `json:"username,omitempty"`
	ActiveUsernames            []string `json:"active_usernames,omitempty"`
	CanJoinGroups              bool     `json:"can_join_groups"`
	CanReadAllGroupMessages    bool     `json:"can_read_all_group_messages"`
	SupportsInlineQueries      bool     `json:"supports_inline_queries"`
	InlineQueryPlaceholder     string   `json:"inline_query_placeholder,omitempty"`
	NeedsInlineQueryLocation   bool     `json:"needs_inline_query_location,omitempty"`
	CanConnectToBusiness       bool     `json:"can_connect_to_business"`
	HasMainWebApp              bool     `json:"has_main_web_app"`
	HasTopicsEnabled           bool     `json:"has_topics_enabled"`
	AllowsUsersToCreateTopics  bool     `json:"allows_users_to_create_topics"`
	HasTopicSidebar            bool     `json:"has_topic_sidebar"`
	CanManageBots              bool     `json:"can_manage_bots"`
	SupportsJoinRequestQueries bool     `json:"supports_join_request_queries"`
}

// BotName represents the bot's display name (getMyName).
type BotName struct {
	Name string `json:"name"`
}

// BotSettings stores Bot API 10.5 setMySettings configuration.
type BotSettings struct {
	InlineModeEnabled   bool   `json:"inline_mode_enabled"`
	PrivacyModeEnabled  bool   `json:"privacy_mode_enabled"`
	CanJoinGroups       bool   `json:"can_join_groups"`
	HasTopicsEnabled    bool   `json:"has_topics_enabled"`
	HasTopicSidebar     bool   `json:"has_topic_sidebar"`
	CallbackQueryMode   string `json:"callback_query_mode,omitempty"` // default, inline_message_id
	GuestModeEnabled    bool   `json:"guest_mode_enabled,omitempty"`  // Bot API 10.0 Guest Mode
	CanConnectBusiness  bool   `json:"can_connect_to_business,omitempty"`
	InlinePlaceholder   string `json:"inline_query_placeholder,omitempty"`
	NeedsInlineLocation bool   `json:"needs_inline_query_location,omitempty"`
}

// --- Rich Messages (Bot API 10.1–10.4) ---

// InputRichMessageMedia links media referenced via tg://photo?id=... inside rich messages.
type InputRichMessageMedia struct {
	ID    string         `json:"id"`
	Media map[string]any `json:"media"`
}

// InputRichMessage is the payload container for sendRichMessage / editMessageRichMessage.
// Exactly one of Markdown, HTML, or Blocks must be provided.
type InputRichMessage struct {
	Markdown string                  `json:"markdown,omitempty"`
	HTML     string                  `json:"html,omitempty"`
	Blocks   []map[string]any        `json:"blocks,omitempty"`
	Media    []InputRichMessageMedia `json:"media,omitempty"`
}

// RichMessage is the structured rich document returned inside Message.RichMessage.
type RichMessage struct {
	Format  string           `json:"format"` // markdown, html, blocks
	RawText string           `json:"raw_text,omitempty"`
	Blocks  []map[string]any `json:"blocks"`
	Media   []map[string]any `json:"media,omitempty"`
}

// Widget represents an interactive HTML widget sent via sendWidget (Bot API 10.4).
type Widget struct {
	ID     string `json:"id"`
	Title  string `json:"title,omitempty"`
	HTML   string `json:"html"`
	Width  int    `json:"width,omitempty"`
	Height int    `json:"height,omitempty"`
}

// --- Checklists (Bot API 9.x / 10.2) ---

// ChecklistTask represents one item in an interactive checklist.
type ChecklistTask struct {
	ID              int    `json:"id"`
	Text            string `json:"text"`
	CompletedByUser *User  `json:"completed_by_user,omitempty"`
	CompletionDate  int64  `json:"completion_date,omitempty"`
}

// Checklist represents an interactive checklist message.
type Checklist struct {
	Title                    string          `json:"title"`
	Tasks                    []ChecklistTask `json:"tasks"`
	OthersCanAddTasks        bool            `json:"others_can_add_tasks,omitempty"`
	OthersCanMarkTasksAsDone bool            `json:"others_can_mark_tasks_as_done,omitempty"`
}

// --- Paid Media (Bot API 7.6+) ---

// PaidMedia represents a single item inside PaidMediaInfo.
type PaidMedia struct {
	Type     string      `json:"type"` // preview, photo, video
	Width    int         `json:"width,omitempty"`
	Height   int         `json:"height,omitempty"`
	Duration int         `json:"duration,omitempty"`
	Photo    []PhotoSize `json:"photo,omitempty"`
	Video    *Video      `json:"video,omitempty"`
}

// PaidMediaInfo describes paid media sent to a chat.
type PaidMediaInfo struct {
	StarCount int         `json:"star_count"`
	PaidMedia []PaidMedia `json:"paid_media"`
}

// PaidMediaPurchased contains information about a paid media purchase update.
type PaidMediaPurchased struct {
	From             User   `json:"from"`
	PaidMediaPayload string `json:"paid_media_payload"`
}

// --- Gifts (Bot API 8.x–10.x) ---

// Gift represents a Telegram Star gift.
type Gift struct {
	ID               string  `json:"id"`
	Sticker          Sticker `json:"sticker"`
	StarCount        int     `json:"star_count"`
	UpgradeStarCount int     `json:"upgrade_star_count,omitempty"`
	TotalCount       int     `json:"total_count,omitempty"`
	RemainingCount   int     `json:"remaining_count,omitempty"`
}

// Gifts wraps a catalog of available Gift items.
type Gifts struct {
	Gifts []Gift `json:"gifts"`
}

// --- Business Connections (Bot API 7.2–10.x) ---

// BusinessBotRights represents rights granted to a business bot.
type BusinessBotRights struct {
	CanReply                  bool `json:"can_reply,omitempty"`
	CanReadMessages           bool `json:"can_read_messages,omitempty"`
	CanDeleteOutgoingMessages bool `json:"can_delete_outgoing_messages,omitempty"`
	CanDeleteAllMessages      bool `json:"can_delete_all_messages,omitempty"`
	CanEditName               bool `json:"can_edit_name,omitempty"`
	CanEditBio                bool `json:"can_edit_bio,omitempty"`
	CanEditProfilePhoto       bool `json:"can_edit_profile_photo,omitempty"`
	CanEditUsername           bool `json:"can_edit_username,omitempty"`
	CanViewGiftsAndStars      bool `json:"can_view_gifts_and_stars,omitempty"`
	CanManageStories          bool `json:"can_manage_stories,omitempty"`
}

// BusinessConnection describes the connection of a bot with a Telegram Business account.
type BusinessConnection struct {
	ID         string             `json:"id"`
	User       User               `json:"user"`
	UserChatID int64              `json:"user_chat_id"`
	Date       int64              `json:"date"`
	Rights     *BusinessBotRights `json:"rights,omitempty"`
	CanReply   bool               `json:"can_reply"`
	IsEnabled  bool               `json:"is_enabled"`
}

// BusinessMessagesDeleted is received when messages are deleted from a connected business account.
type BusinessMessagesDeleted struct {
	BusinessConnectionID string  `json:"business_connection_id"`
	Chat                 Chat    `json:"chat"`
	MessageIDs           []int64 `json:"message_ids"`
}

// --- Communities (Bot API 10.5) ---

// Community represents a Telegram Community linking supergroups, channels, and bots.
type Community struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description,omitempty"`
}

// CommunityChatAdded represents a service message when a chat joins a community.
type CommunityChatAdded struct {
	Community Community `json:"community"`
	Chat      Chat      `json:"chat"`
}

// CommunityChatRemoved represents a service message when a chat leaves a community.
type CommunityChatRemoved struct {
	Community Community `json:"community"`
	Chat      Chat      `json:"chat"`
}

// --- Standard Extended Bot API Types ---

// Dice represents an animated emoji displaying a random value.
type Dice struct {
	Emoji string `json:"emoji"`
	Value int    `json:"value"`
}

// Venue represents a venue.
type Venue struct {
	Location        Location `json:"location"`
	Title           string   `json:"title"`
	Address         string   `json:"address"`
	FoursquareID    string   `json:"foursquare_id,omitempty"`
	FoursquareType  string   `json:"foursquare_type,omitempty"`
	GooglePlaceID   string   `json:"google_place_id,omitempty"`
	GooglePlaceType string   `json:"google_place_type,omitempty"`
}

// VideoNote represents a circular video message.
type VideoNote struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Length       int    `json:"length"`
	Duration     int    `json:"duration"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// ChatInviteLink represents an invite link for a chat.
type ChatInviteLink struct {
	InviteLink              string `json:"invite_link"`
	Creator                 User   `json:"creator"`
	CreatesJoinRequest      bool   `json:"creates_join_request"`
	IsPrimary               bool   `json:"is_primary"`
	IsRevoked               bool   `json:"is_revoked"`
	Name                    string `json:"name,omitempty"`
	ExpireDate              int64  `json:"expire_date,omitempty"`
	MemberLimit             int    `json:"member_limit,omitempty"`
	PendingJoinRequestCount int    `json:"pending_join_request_count,omitempty"`
}

// ChatJoinRequest represents a join request sent to a chat.
type ChatJoinRequest struct {
	Chat       Chat            `json:"chat"`
	From       User            `json:"from"`
	UserChatID int64           `json:"user_chat_id"`
	Date       int64           `json:"date"`
	Bio        string          `json:"bio,omitempty"`
	InviteLink *ChatInviteLink `json:"invite_link,omitempty"`
}

// MenuButton describes the bot's menu button in a private chat.
type MenuButton struct {
	Type   string      `json:"type"` // commands, web_app, default
	Text   string      `json:"text,omitempty"`
	WebApp *WebAppInfo `json:"web_app,omitempty"`
}

// ChatAdministratorRights represents the rights of an administrator in a chat.
type ChatAdministratorRights struct {
	IsAnonymous         bool `json:"is_anonymous"`
	CanManageChat       bool `json:"can_manage_chat"`
	CanDeleteMessages   bool `json:"can_delete_messages"`
	CanManageVideoChats bool `json:"can_manage_video_chats"`
	CanRestrictMembers  bool `json:"can_restrict_members"`
	CanPromoteMembers   bool `json:"can_promote_members"`
	CanChangeInfo       bool `json:"can_change_info"`
	CanInviteUsers      bool `json:"can_invite_users"`
	CanPostStories      bool `json:"can_post_stories,omitempty"`
	CanEditStories      bool `json:"can_edit_stories,omitempty"`
	CanDeleteStories    bool `json:"can_delete_stories,omitempty"`
	CanPostMessages     bool `json:"can_post_messages,omitempty"`
	CanEditMessages     bool `json:"can_edit_messages,omitempty"`
	CanPinMessages      bool `json:"can_pin_messages,omitempty"`
	CanManageTopics     bool `json:"can_manage_topics,omitempty"`
}

// UserProfilePhotos represents a user's profile pictures.
type UserProfilePhotos struct {
	TotalCount int           `json:"total_count"`
	Photos     [][]PhotoSize `json:"photos"`
}

// PreparedInlineMessage describes an inline message to be sent by a user of a Mini App.
type PreparedInlineMessage struct {
	ID             string `json:"id"`
	ExpirationDate int64  `json:"expiration_date"`
}

// SentWebAppMessage describes an inline message sent by a Web App on behalf of a user.
type SentWebAppMessage struct {
	InlineMessageID string `json:"inline_message_id,omitempty"`
}

// UserChatBoosts represents a list of boosts added to a chat by a user.
type UserChatBoosts struct {
	Boosts []map[string]any `json:"boosts"`
}
