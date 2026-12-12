package telegram

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"
)

// APIResponse is the standard Telegram Bot API envelope.
type APIResponse struct {
	OK          bool                `json:"ok"`
	Result      any                 `json:"result,omitempty"`
	ErrorCode   int                 `json:"error_code,omitempty"`
	Description string              `json:"description,omitempty"`
	Parameters  *ResponseParameters `json:"parameters,omitempty"`
}

// ResponseParameters contains optional error recovery metadata such as retry_after.
type ResponseParameters struct {
	MigrateToChatID int64 `json:"migrate_to_chat_id,omitempty"`
	RetryAfter      int   `json:"retry_after,omitempty"`
}

// User represents a Telegram user or bot (including BotFullInfo fields for getMe).
type User struct {
	ID                      int64  `json:"id"`
	IsBot                   bool   `json:"is_bot"`
	FirstName               string `json:"first_name"`
	LastName                string `json:"last_name,omitempty"`
	Username                string `json:"username,omitempty"`
	LanguageCode            string `json:"language_code,omitempty"`
	IsPremium               bool   `json:"is_premium,omitempty"`
	CanJoinGroups           *bool  `json:"can_join_groups,omitempty"`
	CanReadAllGroupMessages *bool  `json:"can_read_all_group_messages,omitempty"`
	SupportsInlineQueries   *bool  `json:"supports_inline_queries,omitempty"`
	CanConnectToBusiness    *bool  `json:"can_connect_to_business,omitempty"`
	HasMainWebApp           *bool  `json:"has_main_web_app,omitempty"`
}

// Chat represents a Telegram chat (private, group, supergroup, channel).
type Chat struct {
	ID          int64            `json:"id"`
	Type        string           `json:"type"` // private, group, supergroup, channel
	Title       string           `json:"title,omitempty"`
	Username    string           `json:"username,omitempty"`
	FirstName   string           `json:"first_name,omitempty"`
	LastName    string           `json:"last_name,omitempty"`
	IsForum     bool             `json:"is_forum,omitempty"`
	Description string           `json:"description,omitempty"`
	Permissions *ChatPermissions `json:"permissions,omitempty"`
	PinnedMsg   *Message         `json:"pinned_message,omitempty"`
	Community   *Community       `json:"community,omitempty"`
}

// ChatPermissions describes actions that a non-administrator user is allowed to take in a chat.
type ChatPermissions struct {
	CanSendMessages       bool `json:"can_send_messages"`
	CanSendAudios         bool `json:"can_send_audios"`
	CanSendDocuments      bool `json:"can_send_documents"`
	CanSendPhotos         bool `json:"can_send_photos"`
	CanSendVideos         bool `json:"can_send_videos"`
	CanSendVideoNotes     bool `json:"can_send_video_notes"`
	CanSendVoiceNotes     bool `json:"can_send_voice_notes"`
	CanSendPolls          bool `json:"can_send_polls"`
	CanSendOtherMessages  bool `json:"can_send_other_messages"`
	CanAddWebPagePreviews bool `json:"can_add_web_page_previews"`
	CanChangeInfo         bool `json:"can_change_info"`
	CanInviteUsers        bool `json:"can_invite_users"`
	CanPinMessages        bool `json:"can_pin_messages"`
	CanManageTopics       bool `json:"can_manage_topics"`
}

// DefaultChatPermissions returns permissive defaults for standard group chats.
func DefaultChatPermissions() ChatPermissions {
	return ChatPermissions{
		CanSendMessages:       true,
		CanSendAudios:         true,
		CanSendDocuments:      true,
		CanSendPhotos:         true,
		CanSendVideos:         true,
		CanSendVideoNotes:     true,
		CanSendVoiceNotes:     true,
		CanSendPolls:          true,
		CanSendOtherMessages:  true,
		CanAddWebPagePreviews: true,
		CanInviteUsers:        true,
	}
}

// ChatMember describes a member of a chat and their permissions.
type ChatMember struct {
	Status              string `json:"status"` // creator, administrator, member, restricted, left, kicked
	User                User   `json:"user"`
	CustomTitle         string `json:"custom_title,omitempty"`
	IsAnonymous         bool   `json:"is_anonymous,omitempty"`
	CanBeEdited         bool   `json:"can_be_edited,omitempty"`
	CanManageChat       bool   `json:"can_manage_chat,omitempty"`
	CanDeleteMessages   bool   `json:"can_delete_messages,omitempty"`
	CanManageVideoChats bool   `json:"can_manage_video_chats,omitempty"`
	CanRestrictMembers  bool   `json:"can_restrict_members,omitempty"`
	CanPromoteMembers   bool   `json:"can_promote_members,omitempty"`
	CanChangeInfo       bool   `json:"can_change_info,omitempty"`
	CanInviteUsers      bool   `json:"can_invite_users,omitempty"`
	CanPostMessages     bool   `json:"can_post_messages,omitempty"`
	CanEditMessages     bool   `json:"can_edit_messages,omitempty"`
	CanPinMessages      bool   `json:"can_pin_messages,omitempty"`
	CanSendMessages     bool   `json:"can_send_messages,omitempty"`
	CanSendPolls        bool   `json:"can_send_polls,omitempty"`
	CanSendOtherMsgs    bool   `json:"can_send_other_messages,omitempty"`
	UntilDate           int64  `json:"until_date,omitempty"`
}

// ChatMemberUpdated represents changes in the status of a chat member.
type ChatMemberUpdated struct {
	Chat          Chat       `json:"chat"`
	From          User       `json:"from"`
	Date          int64      `json:"date"`
	OldChatMember ChatMember `json:"old_chat_member"`
	NewChatMember ChatMember `json:"new_chat_member"`
}

// MessageEntity represents one special entity in a text message (bot_command, mention, hashtag, url, pre, custom_emoji, text_mention).
type MessageEntity struct {
	Type          string `json:"type"`
	Offset        int    `json:"offset"`
	Length        int    `json:"length"`
	URL           string `json:"url,omitempty"`
	User          *User  `json:"user,omitempty"`
	Language      string `json:"language,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}

// PhotoSize represents one size of a photo or a file/sticker thumbnail.
type PhotoSize struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Document represents a general file.
type Document struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	FileName     string `json:"file_name,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Audio represents an audio file.
type Audio struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Duration     int    `json:"duration"`
	Performer    string `json:"performer,omitempty"`
	Title        string `json:"title,omitempty"`
	FileName     string `json:"file_name,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Video represents a video file.
type Video struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Duration     int    `json:"duration"`
	FileName     string `json:"file_name,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Voice represents a voice note.
type Voice struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Duration     int    `json:"duration"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Animation represents an animation file (GIF or H.264/MPEG-4 AVC video without sound).
type Animation struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	Duration     int    `json:"duration"`
	FileName     string `json:"file_name,omitempty"`
	MimeType     string `json:"mime_type,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Sticker represents a sticker.
type Sticker struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	Type         string `json:"type"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	IsAnimated   bool   `json:"is_animated"`
	IsVideo      bool   `json:"is_video"`
	Emoji        string `json:"emoji,omitempty"`
	FileSize     int64  `json:"file_size,omitempty"`
}

// Location represents a point on the map.
type Location struct {
	Longitude float64 `json:"longitude"`
	Latitude  float64 `json:"latitude"`
}

// Contact represents a phone contact.
type Contact struct {
	PhoneNumber string `json:"phone_number"`
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name,omitempty"`
	UserID      int64  `json:"user_id,omitempty"`
	VCard       string `json:"vcard,omitempty"`
}

// PollOption contains information about one answer option in a poll.
type PollOption struct {
	Text       string `json:"text"`
	VoterCount int    `json:"voter_count"`
}

// Poll contains information about a poll.
type Poll struct {
	ID                    string       `json:"id"`
	Question              string       `json:"question"`
	Options               []PollOption `json:"options"`
	TotalVoterCount       int          `json:"total_voter_count"`
	IsClosed              bool         `json:"is_closed"`
	IsAnonymous           bool         `json:"is_anonymous"`
	Type                  string       `json:"type"` // regular or quiz
	AllowsMultipleAnswers bool         `json:"allows_multiple_answers"`
	CorrectOptionID       *int         `json:"correct_option_id,omitempty"`
	Explanation           string       `json:"explanation,omitempty"`
}

// PollAnswer represents an answer of a user in a non-anonymous poll.
type PollAnswer struct {
	PollID    string `json:"poll_id"`
	User      *User  `json:"user,omitempty"`
	OptionIDs []int  `json:"option_ids"`
}

// LabeledPrice represents a portion of the price for goods or services.
type LabeledPrice struct {
	Label  string `json:"label"`
	Amount int    `json:"amount"`
}

// Invoice contains basic information about an invoice.
type Invoice struct {
	Title          string `json:"title"`
	Description    string `json:"description"`
	StartParameter string `json:"start_parameter"`
	Currency       string `json:"currency"`
	TotalAmount    int    `json:"total_amount"`
}

// PreCheckoutQuery contains information about an incoming pre-checkout query.
type PreCheckoutQuery struct {
	ID             string `json:"id"`
	From           User   `json:"from"`
	Currency       string `json:"currency"`
	TotalAmount    int    `json:"total_amount"`
	InvoicePayload string `json:"invoice_payload"`
}

// SuccessfulPayment contains basic information about a successful payment.
type SuccessfulPayment struct {
	Currency                string `json:"currency"`
	TotalAmount             int    `json:"total_amount"`
	InvoicePayload          string `json:"invoice_payload"`
	TelegramPaymentChargeID string `json:"telegram_payment_charge_id"`
	ProviderPaymentChargeID string `json:"provider_payment_charge_id"`
}

// RefundedPayment contains basic information about a refunded payment.
type RefundedPayment struct {
	Currency                string `json:"currency"`
	TotalAmount             int    `json:"total_amount"`
	InvoicePayload          string `json:"invoice_payload"`
	TelegramPaymentChargeID string `json:"telegram_payment_charge_id"`
	ProviderPaymentChargeID string `json:"provider_payment_charge_id,omitempty"`
}

// TransactionPartner represents the partner in a Telegram Stars transaction.
type TransactionPartner struct {
	Type           string `json:"type"` // user, fragment, telegram_ads, other
	User           *User  `json:"user,omitempty"`
	InvoicePayload string `json:"invoice_payload,omitempty"`
}

// StarTransaction describes a Telegram Star transaction.
type StarTransaction struct {
	ID       string              `json:"id"`
	Amount   int                 `json:"amount"`
	Date     int64               `json:"date"`
	Source   *TransactionPartner `json:"source,omitempty"`
	Receiver *TransactionPartner `json:"receiver,omitempty"`
}

// StarTransactions contains a list of Telegram Star transactions.
type StarTransactions struct {
	Transactions []StarTransaction `json:"transactions"`
}

// StarAmount describes an amount of Telegram Stars.
type StarAmount struct {
	Amount         int `json:"amount"`
	NanostarAmount int `json:"nanostar_amount,omitempty"`
}

// WebAppInfo describes a Web App (Telegram Mini App).
type WebAppInfo struct {
	URL string `json:"url"`
}

// InlineKeyboardButton represents one button of an inline keyboard.
// Exactly one of the optional action fields must be set per Telegram Bot API spec.
type InlineKeyboardButton struct {
	Text                         string         `json:"text"`
	URL                          string         `json:"url,omitempty"`
	CallbackData                 string         `json:"callback_data,omitempty"`
	WebApp                       *WebAppInfo    `json:"web_app,omitempty"`
	LoginURL                     map[string]any `json:"login_url,omitempty"`
	SwitchInlineQuery            *string        `json:"switch_inline_query,omitempty"`
	SwitchInlineQueryCurrentChat *string        `json:"switch_inline_query_current_chat,omitempty"`
	SwitchInlineQueryChosenChat  map[string]any `json:"switch_inline_query_chosen_chat,omitempty"`
	CopyText                     map[string]any `json:"copy_text,omitempty"`
	CallbackGame                 map[string]any `json:"callback_game,omitempty"`
	Pay                          bool           `json:"pay,omitempty"`
}

// InlineKeyboardMarkup represents an inline keyboard attached to a message.
type InlineKeyboardMarkup struct {
	InlineKeyboard [][]InlineKeyboardButton `json:"inline_keyboard"`
}

// KeyboardButton represents one button of a reply keyboard.
type KeyboardButton struct {
	Text            string `json:"text"`
	RequestContact  bool   `json:"request_contact,omitempty"`
	RequestLocation bool   `json:"request_location,omitempty"`
}

// ReplyKeyboardMarkup represents a custom keyboard with reply options.
type ReplyKeyboardMarkup struct {
	Keyboard              [][]KeyboardButton `json:"keyboard"`
	IsPersistent          bool               `json:"is_persistent,omitempty"`
	ResizeKeyboard        bool               `json:"resize_keyboard,omitempty"`
	OneTimeKeyboard       bool               `json:"one_time_keyboard,omitempty"`
	InputFieldPlaceholder string             `json:"input_field_placeholder,omitempty"`
}

// ReplyKeyboardRemove requests clients to remove the custom keyboard.
type ReplyKeyboardRemove struct {
	RemoveKeyboard bool `json:"remove_keyboard"`
	Selective      bool `json:"selective,omitempty"`
}

// ForceReply displays a reply interface to the user.
type ForceReply struct {
	ForceReply            bool   `json:"force_reply"`
	InputFieldPlaceholder string `json:"input_field_placeholder,omitempty"`
	Selective             bool   `json:"selective,omitempty"`
}

// MessageID represents a unique message identifier.
type MessageID struct {
	MessageID int64 `json:"message_id"`
}

// MessageOrigin describes the origin of a forwarded message (user, hidden_user, chat, channel).
type MessageOrigin struct {
	Type            string `json:"type"` // user, hidden_user, chat, channel
	Date            int64  `json:"date"`
	SenderUser      *User  `json:"sender_user,omitempty"`
	SenderUserName  string `json:"sender_user_name,omitempty"`
	SenderChat      *Chat  `json:"sender_chat,omitempty"`
	Chat            *Chat  `json:"chat,omitempty"`
	MessageID       int64  `json:"message_id,omitempty"`
	AuthorSignature string `json:"author_signature,omitempty"`
}

// Message represents a Telegram message (supporting up to Bot API 10.5).
type Message struct {
	MessageID            int64                 `json:"message_id"`
	MessageThreadID      int64                 `json:"message_thread_id,omitempty"`
	BusinessConnectionID string                `json:"business_connection_id,omitempty"`
	From                 *User                 `json:"from,omitempty"`
	SenderChat           *Chat                 `json:"sender_chat,omitempty"`
	AuthorSignature      string                `json:"author_signature,omitempty"`
	HasProtectedContent  bool                  `json:"has_protected_content,omitempty"`
	Date                 int64                 `json:"date"`
	Chat                 Chat                  `json:"chat"`
	IsTopicMessage       bool                  `json:"is_topic_message,omitempty"`
	IsEphemeral          bool                  `json:"is_ephemeral,omitempty"`
	EphemeralMessageID   int64                 `json:"ephemeral_message_id,omitempty"`
	ReceiverUser         *User                 `json:"receiver_user,omitempty"`
	EditDate             int64                 `json:"edit_date,omitempty"`
	ForwardOrigin        *MessageOrigin        `json:"forward_origin,omitempty"`
	ReplyToMessage       *Message              `json:"reply_to_message,omitempty"`
	Text                 string                `json:"text,omitempty"`
	Entities             []MessageEntity       `json:"entities,omitempty"`
	RichMessage          *RichMessage          `json:"rich_message,omitempty"`
	Widget               *Widget               `json:"widget,omitempty"`
	Checklist            *Checklist            `json:"checklist,omitempty"`
	PaidMedia            *PaidMediaInfo        `json:"paid_media,omitempty"`
	Caption              string                `json:"caption,omitempty"`
	CaptionEntities      []MessageEntity       `json:"caption_entities,omitempty"`
	Photo                []PhotoSize           `json:"photo,omitempty"`
	Document             *Document             `json:"document,omitempty"`
	Audio                *Audio                `json:"audio,omitempty"`
	Video                *Video                `json:"video,omitempty"`
	VideoNote            *VideoNote            `json:"video_note,omitempty"`
	Voice                *Voice                `json:"voice,omitempty"`
	Animation            *Animation            `json:"animation,omitempty"`
	Sticker              *Sticker              `json:"sticker,omitempty"`
	Dice                 *Dice                 `json:"dice,omitempty"`
	Location             *Location             `json:"location,omitempty"`
	Venue                *Venue                `json:"venue,omitempty"`
	Contact              *Contact              `json:"contact,omitempty"`
	Poll                 *Poll                 `json:"poll,omitempty"`
	Invoice              *Invoice              `json:"invoice,omitempty"`
	SuccessfulPayment    *SuccessfulPayment    `json:"successful_payment,omitempty"`
	RefundedPayment      *RefundedPayment      `json:"refunded_payment,omitempty"`
	PinnedMessage        *Message              `json:"pinned_message,omitempty"`
	NewChatMembers       []User                `json:"new_chat_members,omitempty"`
	LeftChatMember       *User                 `json:"left_chat_member,omitempty"`
	MigrateToChatID      int64                 `json:"migrate_to_chat_id,omitempty"`
	MigrateFromChatID    int64                 `json:"migrate_from_chat_id,omitempty"`
	CommunityChatAdded   *CommunityChatAdded   `json:"community_chat_added,omitempty"`
	CommunityChatRemoved *CommunityChatRemoved `json:"community_chat_removed,omitempty"`
	MediaGroupID         string                `json:"media_group_id,omitempty"`
	ReplyMarkup          *InlineKeyboardMarkup `json:"reply_markup,omitempty"`
}

// InlineQuery represents an incoming inline query.
type InlineQuery struct {
	ID       string `json:"id"`
	From     User   `json:"from"`
	Query    string `json:"query"`
	Offset   string `json:"offset"`
	ChatType string `json:"chat_type,omitempty"`
}

// ReactionType describes the type of a reaction.
type ReactionType struct {
	Type          string `json:"type"` // emoji or custom_emoji
	Emoji         string `json:"emoji,omitempty"`
	CustomEmojiID string `json:"custom_emoji_id,omitempty"`
}

// MessageReactionUpdated represents a change of a reaction on a message performed by a user.
type MessageReactionUpdated struct {
	Chat        Chat           `json:"chat"`
	MessageID   int64          `json:"message_id"`
	User        *User          `json:"user,omitempty"`
	ActorChat   *Chat          `json:"actor_chat,omitempty"`
	Date        int64          `json:"date"`
	OldReaction []ReactionType `json:"old_reaction"`
	NewReaction []ReactionType `json:"new_reaction"`
}

// ForumTopic represents a forum topic in a supergroup.
type ForumTopic struct {
	MessageThreadID   int64  `json:"message_thread_id"`
	Name              string `json:"name"`
	IconColor         int    `json:"icon_color"`
	IconCustomEmojiID string `json:"icon_custom_emoji_id,omitempty"`
}

// CallbackQuery represents an incoming callback query from an inline keyboard button.
type CallbackQuery struct {
	ID              string   `json:"id"`
	From            User     `json:"from"`
	Message         *Message `json:"message,omitempty"`
	InlineMessageID string   `json:"inline_message_id,omitempty"`
	ChatInstance    string   `json:"chat_instance"`
	Data            string   `json:"data,omitempty"`
}

// Update represents an incoming update from Telegram (Bot API 10.5).
type Update struct {
	UpdateID                int64                    `json:"update_id"`
	Message                 *Message                 `json:"message,omitempty"`
	EditedMessage           *Message                 `json:"edited_message,omitempty"`
	ChannelPost             *Message                 `json:"channel_post,omitempty"`
	EditedChannel           *Message                 `json:"edited_channel_post,omitempty"`
	BusinessConnection      *BusinessConnection      `json:"business_connection,omitempty"`
	BusinessMessage         *Message                 `json:"business_message,omitempty"`
	EditedBusinessMessage   *Message                 `json:"edited_business_message,omitempty"`
	DeletedBusinessMessages *BusinessMessagesDeleted `json:"deleted_business_messages,omitempty"`
	MessageReaction         *MessageReactionUpdated  `json:"message_reaction,omitempty"`
	InlineQuery             *InlineQuery             `json:"inline_query,omitempty"`
	CallbackQuery           *CallbackQuery           `json:"callback_query,omitempty"`
	PreCheckoutQuery        *PreCheckoutQuery        `json:"pre_checkout_query,omitempty"`
	PurchasedPaidMedia      *PaidMediaPurchased      `json:"purchased_paid_media,omitempty"`
	Poll                    *Poll                    `json:"poll,omitempty"`
	PollAnswer              *PollAnswer              `json:"poll_answer,omitempty"`
	MyChatMember            *ChatMemberUpdated       `json:"my_chat_member,omitempty"`
	ChatMember              *ChatMemberUpdated       `json:"chat_member,omitempty"`
	ChatJoinRequest         *ChatJoinRequest         `json:"chat_join_request,omitempty"`
}

// UpdateType returns the Telegram update type name matching allowed_updates filters.
func (u *Update) UpdateType() string {
	switch {
	case u.Message != nil:
		return "message"
	case u.EditedMessage != nil:
		return "edited_message"
	case u.ChannelPost != nil:
		return "channel_post"
	case u.EditedChannel != nil:
		return "edited_channel_post"
	case u.BusinessConnection != nil:
		return "business_connection"
	case u.BusinessMessage != nil:
		return "business_message"
	case u.EditedBusinessMessage != nil:
		return "edited_business_message"
	case u.DeletedBusinessMessages != nil:
		return "deleted_business_messages"
	case u.MessageReaction != nil:
		return "message_reaction"
	case u.InlineQuery != nil:
		return "inline_query"
	case u.CallbackQuery != nil:
		return "callback_query"
	case u.PreCheckoutQuery != nil:
		return "pre_checkout_query"
	case u.PurchasedPaidMedia != nil:
		return "purchased_paid_media"
	case u.Poll != nil:
		return "poll"
	case u.PollAnswer != nil:
		return "poll_answer"
	case u.MyChatMember != nil:
		return "my_chat_member"
	case u.ChatMember != nil:
		return "chat_member"
	case u.ChatJoinRequest != nil:
		return "chat_join_request"
	default:
		return "unknown"
	}
}

// File represents a file ready to be downloaded via /file/bot<TOKEN>/<file_path>.
type File struct {
	FileID       string `json:"file_id"`
	FileUniqueID string `json:"file_unique_id"`
	FileSize     int64  `json:"file_size,omitempty"`
	FilePath     string `json:"file_path,omitempty"`
}

// WebhookInfo describes the current status of a webhook.
type WebhookInfo struct {
	URL                  string   `json:"url"`
	HasCustomCertificate bool     `json:"has_custom_certificate"`
	PendingUpdateCount   int      `json:"pending_update_count"`
	LastErrorDate        int64    `json:"last_error_date,omitempty"`
	LastErrorMessage     string   `json:"last_error_message,omitempty"`
	MaxConnections       int      `json:"max_connections,omitempty"`
	AllowedUpdates       []string `json:"allowed_updates,omitempty"`
}

// BotCommand represents a bot command.
type BotCommand struct {
	Command     string `json:"command"`
	Description string `json:"description"`
}

// BotDescription represents the bot's description.
type BotDescription struct {
	Description string `json:"description"`
}

// BotShortDescription represents the bot's short description.
type BotShortDescription struct {
	ShortDescription string `json:"short_description"`
}

// ExtractEntities parses Telegram automatic entities (bot_command, mention, hashtag, cashtag, url, email)
// anywhere in text using exact UTF-16 code unit offsets and zero per-rune slice allocations.
func ExtractEntities(text string) []MessageEntity {
	if text == "" {
		return nil
	}
	var entities []MessageEntity
	utf16Offset := 0
	prevIsBoundary := true

	i := 0
	for i < len(text) {
		r, width := utf8.DecodeRuneInString(text[i:])
		if prevIsBoundary {
			switch r {
			case '/':
				if endByte, endU16, ok := matchBotCommand(text[i:]); ok {
					entities = append(entities, MessageEntity{
						Type:   "bot_command",
						Offset: utf16Offset,
						Length: endU16,
					})
					i += endByte
					utf16Offset += endU16
					prevIsBoundary = false
					continue
				}
			case '@':
				if endByte, endU16, ok := matchMention(text[i:]); ok {
					entities = append(entities, MessageEntity{
						Type:   "mention",
						Offset: utf16Offset,
						Length: endU16,
					})
					i += endByte
					utf16Offset += endU16
					prevIsBoundary = false
					continue
				}
			case '#':
				if endByte, endU16, ok := matchHashtag(text[i:]); ok {
					entities = append(entities, MessageEntity{
						Type:   "hashtag",
						Offset: utf16Offset,
						Length: endU16,
					})
					i += endByte
					utf16Offset += endU16
					prevIsBoundary = false
					continue
				}
			case '$':
				if endByte, endU16, ok := matchCashtag(text[i:]); ok {
					entities = append(entities, MessageEntity{
						Type:   "cashtag",
						Offset: utf16Offset,
						Length: endU16,
					})
					i += endByte
					utf16Offset += endU16
					prevIsBoundary = false
					continue
				}
			default:
				if strings.HasPrefix(text[i:], "http://") || strings.HasPrefix(text[i:], "https://") {
					if endByte, endU16, ok := matchURL(text[i:]); ok {
						entities = append(entities, MessageEntity{
							Type:   "url",
							Offset: utf16Offset,
							Length: endU16,
						})
						i += endByte
						utf16Offset += endU16
						prevIsBoundary = false
						continue
					}
				} else if isEmailStartChar(r) {
					if endByte, endU16, ok := matchEmail(text[i:]); ok {
						entities = append(entities, MessageEntity{
							Type:   "email",
							Offset: utf16Offset,
							Length: endU16,
						})
						i += endByte
						utf16Offset += endU16
						prevIsBoundary = false
						continue
					}
				}
			}
		}

		prevIsBoundary = isEntityBoundaryRune(r)
		if r > 0xFFFF {
			utf16Offset += 2
		} else {
			utf16Offset++
		}
		i += width
	}
	return entities
}

func isEntityBoundaryRune(r rune) bool {
	return unicode.IsSpace(r) || r == '(' || r == '[' || r == '{' || r == '<' || r == '"' || r == '\'' || r == ',' || r == ';' || r == ':'
}

func isASCIIWordByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '_'
}

func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		if r > 0xFFFF {
			n += 2
		} else {
			n++
		}
	}
	return n
}

func matchBotCommand(s string) (int, int, bool) {
	// s[0] == '/'
	j := 1
	for j < len(s) && isASCIIWordByte(s[j]) && j <= 64 {
		j++
	}
	if j == 1 {
		return 0, 0, false
	}
	if j < len(s) && s[j] == '@' {
		atPos := j
		j++
		for j < len(s) && isASCIIWordByte(s[j]) && (j-atPos-1) < 32 {
			j++
		}
		if j-atPos-1 < 3 {
			return 0, 0, false
		}
	}
	// Do not match paths like /foo/bar as bot_command
	if j < len(s) && s[j] == '/' {
		return 0, 0, false
	}
	return j, j, true
}

func matchMention(s string) (int, int, bool) {
	// s[0] == '@'
	j := 1
	for j < len(s) && isASCIIWordByte(s[j]) && (j-1) < 32 {
		j++
	}
	if j <= 1 {
		return 0, 0, false
	}
	// Reject email-like @domain.com mentions
	if j < len(s) && s[j] == '.' && j+1 < len(s) && isASCIIWordByte(s[j+1]) {
		return 0, 0, false
	}
	return j, j, true
}

func matchHashtag(s string) (int, int, bool) {
	// s[0] == '#'
	j := 1
	u16 := 1
	count := 0
	for j < len(s) && count < 64 {
		r, w := utf8.DecodeRuneInString(s[j:])
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' {
			break
		}
		j += w
		count++
		if r > 0xFFFF {
			u16 += 2
		} else {
			u16++
		}
	}
	if count == 0 {
		return 0, 0, false
	}
	return j, u16, true
}

func matchCashtag(s string) (int, int, bool) {
	// s[0] == '$'
	j := 1
	for j < len(s) && s[j] >= 'A' && s[j] <= 'Z' && (j-1) < 8 {
		j++
	}
	if j <= 1 {
		return 0, 0, false
	}
	if j < len(s) {
		r, _ := utf8.DecodeRuneInString(s[j:])
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return 0, 0, false
		}
	}
	return j, j, true
}

func matchURL(s string) (int, int, bool) {
	j := 0
	for j < len(s) {
		r, w := utf8.DecodeRuneInString(s[j:])
		if unicode.IsSpace(r) || r == '<' || r == '>' || r == '"' {
			break
		}
		j += w
	}
	if j <= len("http://") {
		return 0, 0, false
	}
	// Trim trailing sentence punctuation and unmatched closing brackets
	for j > 0 {
		last := s[j-1]
		if last == '.' || last == ',' || last == '!' || last == '?' || last == ';' || last == ':' || last == '\'' {
			j--
			continue
		}
		if last == ')' || last == ']' {
			openCh := byte('(')
			if last == ']' {
				openCh = '['
			}
			opens := strings.Count(s[:j], string(openCh))
			closes := strings.Count(s[:j], string(last))
			if closes > opens {
				j--
				continue
			}
		}
		break
	}
	if j <= len("http://") || !strings.Contains(s[len("http://"):j], ".") {
		return 0, 0, false
	}
	return j, utf16Len(s[:j]), true
}

func isEmailStartChar(r rune) bool {
	return (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9')
}

func isEmailLocalByte(b byte) bool {
	return isASCIIWordByte(b) || b == '.' || b == '%' || b == '+' || b == '-'
}

func isEmailDomainByte(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= 'A' && b <= 'Z') || (b >= '0' && b <= '9') || b == '-' || b == '.'
}

func matchEmail(s string) (int, int, bool) {
	j := 0
	for j < len(s) && isEmailLocalByte(s[j]) {
		j++
	}
	if j == 0 || j >= len(s) || s[j] != '@' {
		return 0, 0, false
	}
	at := j
	j++
	domStart := j
	for j < len(s) && isEmailDomainByte(s[j]) {
		j++
	}
	for j > domStart && s[j-1] == '.' {
		j--
	}
	domain := s[domStart:j]
	dot := strings.LastIndexByte(domain, '.')
	if dot <= 0 || len(domain)-dot-1 < 2 {
		return 0, 0, false
	}
	if at == 0 || j <= domStart {
		return 0, 0, false
	}
	return j, j, true
}

// OK creates a successful Telegram APIResponse.
func OK(result any) APIResponse {
	return APIResponse{OK: true, Result: result}
}

// Err creates an error Telegram APIResponse.
func Err(code int, description string) APIResponse {
	return APIResponse{OK: false, ErrorCode: code, Description: description}
}

// ErrWithMigrate creates a 400 error with migrate_to_chat_id when a group upgrades to a supergroup.
func ErrWithMigrate(description string, newChatID int64) APIResponse {
	return APIResponse{
		OK:          false,
		ErrorCode:   400,
		Description: description,
		Parameters:  &ResponseParameters{MigrateToChatID: newChatID},
	}
}

// ErrWithRetry creates an error Telegram APIResponse with retry_after.
func ErrWithRetry(code int, description string, retryAfter int) APIResponse {
	return APIResponse{
		OK:          false,
		ErrorCode:   code,
		Description: description,
		Parameters:  &ResponseParameters{RetryAfter: retryAfter},
	}
}

// MustMarshalJSON serializes v to compact JSON string, returning "{}" on error.
func MustMarshalJSON(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return "{}"
	}
	return string(b)
}
