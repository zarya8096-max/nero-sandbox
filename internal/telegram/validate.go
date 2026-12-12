package telegram

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"
)

var (
	commandNameRe = regexp.MustCompile(`^[a-z0-9_]{1,32}$`)
	deepLinkRe    = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

// Telegram Cloud Bot API standard size limits.
const (
	MaxMessageChars       = 4096
	MaxCaptionChars       = 1024
	MaxCallbackDataBytes  = 64
	MaxCallbackAnswerChar = 200
	MaxInlineButtonsTotal = 100
	MaxInlineButtonsRow   = 8
	MaxPollQuestionChars  = 300
	MaxPollOptionChars    = 100
	MaxPollExplainChars   = 200
	MaxInvoicePayloadByte = 128
	MaxPhotoUploadBytes   = 10 * 1024 * 1024
	MaxFileUploadBytes    = 50 * 1024 * 1024
	MaxFileDownloadBytes  = 20 * 1024 * 1024
)

// ValidateInlineKeyboard checks Telegram's strict inline keyboard button rules.
func ValidateInlineKeyboard(ikm *InlineKeyboardMarkup) error {
	if ikm == nil {
		return nil
	}
	total := 0
	for rIdx, row := range ikm.InlineKeyboard {
		if len(row) > MaxInlineButtonsRow {
			return fmt.Errorf("Bad Request: can't parse inline keyboard: row %d has %d buttons (max %d)", rIdx, len(row), MaxInlineButtonsRow)
		}
		for cIdx, btn := range row {
			total++
			if total > MaxInlineButtonsTotal {
				return fmt.Errorf("Bad Request: can't parse inline keyboard: too many buttons (max %d)", MaxInlineButtonsTotal)
			}
			if strings.TrimSpace(btn.Text) == "" {
				return fmt.Errorf("Bad Request: can't parse inline keyboard button: text must not be empty")
			}
			actionCount := 0
			if btn.URL != "" {
				actionCount++
			}
			if btn.CallbackData != "" {
				actionCount++
			}
			if btn.WebApp != nil {
				actionCount++
			}
			if len(btn.LoginURL) > 0 {
				actionCount++
			}
			if btn.SwitchInlineQuery != nil {
				actionCount++
			}
			if btn.SwitchInlineQueryCurrentChat != nil {
				actionCount++
			}
			if len(btn.SwitchInlineQueryChosenChat) > 0 {
				actionCount++
			}
			if len(btn.CopyText) > 0 {
				actionCount++
			}
			if len(btn.CallbackGame) > 0 {
				actionCount++
			}
			if btn.Pay {
				actionCount++
			}
			if actionCount == 0 {
				return fmt.Errorf("Bad Request: can't parse inline keyboard button: Text buttons are unallowed in the inline keyboard")
			}
			if actionCount > 1 {
				return fmt.Errorf("Bad Request: can't parse inline keyboard button: must specify exactly one optional action field")
			}
			if btn.CallbackData != "" && len([]byte(btn.CallbackData)) > MaxCallbackDataBytes {
				return fmt.Errorf("Bad Request: BUTTON_DATA_INVALID (callback_data is %d UTF-8 bytes; max %d bytes)", len([]byte(btn.CallbackData)), MaxCallbackDataBytes)
			}
			if btn.Pay && (rIdx != 0 || cIdx != 0) {
				return fmt.Errorf("Bad Request: can't parse inline keyboard button: pay button must be the first button in the first row")
			}
			if btn.URL != "" {
				u, err := url.Parse(btn.URL)
				if err != nil || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "tg") {
					return fmt.Errorf("Bad Request: BUTTON_URL_INVALID (%q)", btn.URL)
				}
			}
		}
	}
	return nil
}

// ValidateCommands validates Telegram setMyCommands constraints.
func ValidateCommands(cmds []BotCommand) error {
	if len(cmds) > 100 {
		return fmt.Errorf("Bad Request: BOT_COMMANDS_TOO_MUCH (max 100)")
	}
	for _, c := range cmds {
		if !commandNameRe.MatchString(c.Command) {
			return fmt.Errorf("Bad Request: BOT_COMMAND_INVALID (%q must be 1-32 lowercase [a-z0-9_])", c.Command)
		}
		dLen := utf8.RuneCountInString(c.Description)
		if dLen < 1 || dLen > 256 {
			return fmt.Errorf("Bad Request: BOT_COMMAND_DESCRIPTION_INVALID (description for /%s must be 1-256 chars)", c.Command)
		}
	}
	return nil
}

// ValidateDeepLinkPayload validates /start <payload> parameters (1-64 chars [A-Za-z0-9_-]).
func ValidateDeepLinkPayload(payload string) bool {
	return deepLinkRe.MatchString(payload)
}

// ValidateCaption validates media caption length (max 1024 UTF-8 runes).
func ValidateCaption(caption string) error {
	if utf8.RuneCountInString(caption) > MaxCaptionChars {
		return fmt.Errorf("Bad Request: message caption is too long (%d > %d)", utf8.RuneCountInString(caption), MaxCaptionChars)
	}
	return nil
}

// SignWebAppInitData creates an authentic Telegram Mini App initData query string
// signed with HMAC-SHA256(HMAC-SHA256("WebAppData", botToken), data_check_string).
func SignWebAppInitData(botToken string, params map[string]string) string {
	keys := make([]string, 0, len(params))
	for k := range params {
		if k != "hash" {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)

	lines := make([]string, 0, len(keys))
	q := url.Values{}
	for _, k := range keys {
		lines = append(lines, k+"="+params[k])
		q.Set(k, params[k])
	}
	dataCheckString := strings.Join(lines, "\n")

	secretMac := hmac.New(sha256.New, []byte("WebAppData"))
	secretMac.Write([]byte(botToken))
	secretKey := secretMac.Sum(nil)

	hashMac := hmac.New(sha256.New, secretKey)
	hashMac.Write([]byte(dataCheckString))
	q.Set("hash", hex.EncodeToString(hashMac.Sum(nil)))
	return q.Encode()
}
