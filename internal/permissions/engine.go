package permissions

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/zarya8096-max/nero-sandbox/internal/storage"
	"github.com/zarya8096-max/nero-sandbox/internal/telegram"
)

// Action represents a privileged or standard chat action checked by the permission engine.
type Action string

const (
	ActionSendMessage    Action = "send_message"
	ActionDeleteMessage  Action = "delete_message"
	ActionPinMessage     Action = "pin_message"
	ActionBanMember      Action = "ban_member"
	ActionRestrictMember Action = "restrict_member"
	ActionPromoteMember  Action = "promote_member"
	ActionPostChannel    Action = "post_channel"
	ActionChangeInfo     Action = "change_info"
	ActionInviteUsers    Action = "invite_users"
	ActionManageTopics   Action = "manage_topics"
)

// Engine enforces real Telegram group, supergroup, channel, and bot privacy mode rules.
type Engine struct {
	store *storage.Store
}

// NewEngine creates a Permission Engine backed by storage.
func NewEngine(store *storage.Store) *Engine {
	return &Engine{store: store}
}

// CheckBotAction validates whether a bot is permitted to perform an action in chat.
func (e *Engine) CheckBotAction(ctx context.Context, bot *storage.BotRecord, chat *storage.ChatRecord, action Action) error {
	if chat.Type == "private" {
		switch action {
		case ActionBanMember, ActionRestrictMember, ActionPromoteMember, ActionChangeInfo, ActionInviteUsers, ActionManageTopics:
			return fmt.Errorf("Bad Request: method is available only for supergroups, groups and channels")
		}
		// In private chats, check if target user is deactivated, blocked the bot, or is another bot
		if u, err := e.store.GetUserByID(ctx, chat.ID); err == nil {
			if u.IsDeactivated {
				return fmt.Errorf("Forbidden: user is deactivated")
			}
			if u.IsBanned {
				return fmt.Errorf("Forbidden: bot was blocked by the user")
			}
			if u.IsBot {
				return fmt.Errorf("Forbidden: bots can't send messages to bots")
			}
		} else if _, berr := e.store.GetBotByID(ctx, chat.ID); berr == nil {
			return fmt.Errorf("Forbidden: bots can't send messages to bots")
		}
		return nil
	}

	member, err := e.store.GetChatMember(ctx, chat.ID, bot.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("Forbidden: bot is not a member of the %s chat", chat.Type)
		}
		return err
	}
	if member.Status == "kicked" || member.Status == "left" {
		return fmt.Errorf("Forbidden: bot was kicked or left the %s chat", chat.Type)
	}

	if chat.Type == "channel" {
		if member.Status != "creator" && member.Status != "administrator" {
			return fmt.Errorf("Forbidden: bot is not an administrator of the channel")
		}
		if action == ActionSendMessage || action == ActionPostChannel {
			if member.Status != "creator" && !member.CanPostMessages {
				return fmt.Errorf("Bad Request: need administrator rights in the channel chat (can_post_messages)")
			}
		}
	}

	switch action {
	case ActionSendMessage:
		if member.Status == "restricted" && !member.CanSendMessages {
			return fmt.Errorf("Bad Request: have no rights to send a message")
		}
	case ActionDeleteMessage:
		if member.Status != "creator" && !(member.Status == "administrator" && member.CanDeleteMessages) {
			return fmt.Errorf("Bad Request: message can't be deleted (missing can_delete_messages)")
		}
	case ActionPinMessage:
		if member.Status != "creator" && !(member.Status == "administrator" && member.CanPinMessages) {
			return fmt.Errorf("Bad Request: not enough rights to manage pinned messages in the chat")
		}
	case ActionBanMember, ActionRestrictMember:
		if member.Status != "creator" && !(member.Status == "administrator" && member.CanRestrictMembers) {
			return fmt.Errorf("Bad Request: not enough rights to restrict/unrestrict chat member")
		}
	case ActionPromoteMember:
		if member.Status != "creator" && !(member.Status == "administrator" && member.CanPromoteMembers) {
			return fmt.Errorf("Bad Request: not enough rights to promote chat member")
		}
	case ActionChangeInfo:
		if member.Status != "creator" && !(member.Status == "administrator" && member.CanChangeInfo) {
			return fmt.Errorf("Bad Request: not enough rights to change chat info")
		}
	case ActionInviteUsers:
		if member.Status != "creator" && !(member.Status == "administrator" && member.CanInviteUsers) {
			return fmt.Errorf("Bad Request: not enough rights to manage invite links")
		}
	case ActionManageTopics:
		if member.Status != "creator" && !(member.Status == "administrator" && member.CanManageChat) {
			return fmt.Errorf("Bad Request: not enough rights to manage forum topics")
		}
	}
	return nil
}

// CheckUserCanSend validates whether a virtual user can send a message to a chat.
func (e *Engine) CheckUserCanSend(ctx context.Context, user *storage.UserRecord, chat *storage.ChatRecord) error {
	if user.IsDeactivated {
		return fmt.Errorf("user %d is deactivated", user.ID)
	}
	if chat.Type == "private" {
		return nil
	}
	member, err := e.store.GetChatMember(ctx, chat.ID, user.ID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("user %d is not a member of chat %d", user.ID, chat.ID)
		}
		return err
	}
	if member.Status == "kicked" || member.Status == "left" {
		return fmt.Errorf("user %d cannot send messages (status: %s)", user.ID, member.Status)
	}
	if chat.Type == "channel" && member.Status != "creator" && !(member.Status == "administrator" && member.CanPostMessages) {
		return fmt.Errorf("user %d lacks channel posting permission", user.ID)
	}
	if member.Status == "restricted" && !member.CanSendMessages {
		return fmt.Errorf("user %d is restricted from sending messages in chat %d", user.ID, chat.ID)
	}
	if (chat.Type == "group" || chat.Type == "supergroup") && member.Status == "member" && chat.PermissionsJSON != "" && chat.PermissionsJSON != "{}" {
		var perms telegram.ChatPermissions
		if json.Unmarshal([]byte(chat.PermissionsJSON), &perms) == nil && !perms.CanSendMessages {
			return fmt.Errorf("chat permissions forbid regular members from sending messages in chat %d", chat.ID)
		}
	}
	return nil
}

// ShouldBotReceiveGroupMessage enforces Telegram Bot Privacy Mode in groups/supergroups.
// When privacy_mode is enabled (default), non-admin bots only see:
// - slash commands (/cmd or /cmd@botusername)
// - replies to the bot's own messages
// - @botusername mentions
// - service messages
// When privacy_mode is disabled OR the bot is an administrator/creator, it receives all messages.
func (e *Engine) ShouldBotReceiveGroupMessage(ctx context.Context, bot *storage.BotRecord, chat *storage.ChatRecord, text string, isReplyToBot bool) bool {
	if chat.Type == "private" || chat.Type == "channel" {
		return true
	}
	member, err := e.store.GetChatMember(ctx, chat.ID, bot.ID)
	if err != nil || member.Status == "kicked" || member.Status == "left" {
		return false
	}
	if !bot.PrivacyMode || member.Status == "administrator" || member.Status == "creator" {
		return true
	}
	trimmed := strings.TrimSpace(text)
	if strings.HasPrefix(trimmed, "/") {
		// Real Telegram Privacy Mode nuance: /cmd@other_bot is NOT delivered to this bot!
		cmdToken := strings.Fields(trimmed)[0]
		if atIdx := strings.IndexByte(cmdToken, '@'); atIdx > 0 {
			targetBot := cmdToken[atIdx+1:]
			if bot.Username != "" && !strings.EqualFold(targetBot, bot.Username) {
				return false
			}
		}
		return true
	}
	if isReplyToBot {
		return true
	}
	if bot.Username != "" && containsBotMention(text, bot.Username) {
		return true
	}
	return false
}

func containsBotMention(text, username string) bool {
	target := "@" + strings.ToLower(strings.TrimPrefix(username, "@"))
	lower := strings.ToLower(text)
	for i := 0; i < len(lower); {
		idx := strings.Index(lower[i:], target)
		if idx < 0 {
			return false
		}
		start := i + idx
		end := start + len(target)
		leftOK := start == 0 || !isUsernameChar(lower[start-1])
		rightOK := end == len(lower) || !isUsernameChar(lower[end])
		if leftOK && rightOK {
			return true
		}
		i = end
	}
	return false
}

func isUsernameChar(b byte) bool {
	return (b >= 'a' && b <= 'z') || (b >= '0' && b <= '9') || b == '_'
}
