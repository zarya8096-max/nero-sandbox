package telegram

import (
	"fmt"
	"html"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// ParseFormattedText parses text using Telegram's HTML, MarkdownV2, or legacy Markdown rules.
// It returns the stripped plain text and UTF-16-offset MessageEntity slice, or an authentic
// Telegram-style "can't parse entities" error if syntax is invalid.
func ParseFormattedText(raw, parseMode string) (string, []MessageEntity, error) {
	mode := strings.ToLower(strings.TrimSpace(parseMode))
	if mode == "" {
		return raw, ExtractEntities(raw), nil
	}
	switch mode {
	case "html":
		return parseHTML(raw)
	case "markdownv2":
		return parseMarkdownV2(raw)
	case "markdown":
		return parseLegacyMarkdown(raw)
	default:
		return "", nil, fmt.Errorf("Bad Request: unsupported parse_mode %q", parseMode)
	}
}

var allowedHTMLTags = map[string]string{
	"b":          "bold",
	"strong":     "bold",
	"i":          "italic",
	"em":         "italic",
	"u":          "underline",
	"ins":        "underline",
	"s":          "strikethrough",
	"strike":     "strikethrough",
	"del":        "strikethrough",
	"tg-spoiler": "spoiler",
	"code":       "code",
	"pre":        "pre",
	"blockquote": "blockquote",
	"a":          "text_link",
	"tg-emoji":   "custom_emoji",
	"span":       "spoiler", // only valid with class="tg-spoiler"
}

type openHTMLTag struct {
	name          string
	entityType    string
	url           string
	language      string
	customEmojiID string
	startUTF16    int
}

func parseHTML(raw string) (string, []MessageEntity, error) {
	var out strings.Builder
	var entities []MessageEntity
	var stack []openHTMLTag
	utf16Pos := 0

	appendPlain := func(s string) {
		out.WriteString(s)
		utf16Pos += len(utf16.Encode([]rune(s)))
	}

	i := 0
	for i < len(raw) {
		switch raw[i] {
		case '<':
			closeIdx := strings.IndexByte(raw[i+1:], '>')
			if closeIdx < 0 {
				return "", nil, fmt.Errorf("Bad Request: can't parse entities: Unclosed start tag at byte offset %d", i)
			}
			tagBody := raw[i+1 : i+1+closeIdx]
			if tagBody == "" {
				return "", nil, fmt.Errorf("Bad Request: can't parse entities: Unsupported start tag \"\" at byte offset %d", i)
			}

			if strings.HasPrefix(tagBody, "/") {
				closeName := strings.ToLower(strings.TrimSpace(tagBody[1:]))
				if len(stack) == 0 {
					return "", nil, fmt.Errorf("Bad Request: can't parse entities: Unexpected end tag %q at byte offset %d", closeName, i)
				}
				top := stack[len(stack)-1]
				if top.name != closeName {
					return "", nil, fmt.Errorf("Bad Request: can't parse entities: Unmatched end tag %q (expected </%s>) at byte offset %d", closeName, top.name, i)
				}
				stack = stack[:len(stack)-1]
				length := utf16Pos - top.startUTF16
				if length > 0 {
					// Real Telegram behavior: <pre><code class="language-go">...</code></pre> collapses
					// into a single "pre" entity with language="go" rather than duplicate pre + code entities.
					if top.entityType == "pre" && len(entities) > 0 {
						last := entities[len(entities)-1]
						if last.Type == "code" && last.Offset == top.startUTF16 && last.Length == length {
							if top.language == "" && last.Language != "" {
								top.language = last.Language
							}
							entities = entities[:len(entities)-1]
						}
					}
					entities = append(entities, MessageEntity{
						Type:          top.entityType,
						Offset:        top.startUTF16,
						Length:        length,
						URL:           top.url,
						Language:      top.language,
						CustomEmojiID: top.customEmojiID,
					})
				}
			} else {
				// Reject self-closing tags like <br/>
				if strings.HasSuffix(strings.TrimSpace(tagBody), "/") {
					return "", nil, fmt.Errorf("Bad Request: can't parse entities: Unsupported start tag %q at byte offset %d", tagBody, i)
				}
				fields := strings.Fields(tagBody)
				tagName := strings.ToLower(fields[0])
				entType, ok := allowedHTMLTags[tagName]
				if !ok {
					return "", nil, fmt.Errorf("Bad Request: can't parse entities: Unsupported start tag %q at byte offset %d", tagName, i)
				}
				var linkURL, codeLang, emojiID string
				if tagName == "span" {
					if !strings.Contains(tagBody, `class="tg-spoiler"`) && !strings.Contains(tagBody, `class='tg-spoiler'`) {
						return "", nil, fmt.Errorf("Bad Request: can't parse entities: Tag \"span\" must have class=\"tg-spoiler\" at byte offset %d", i)
					}
				}
				if tagName == "a" {
					href, ok := extractAttr(tagBody, "href")
					if !ok || strings.TrimSpace(href) == "" {
						return "", nil, fmt.Errorf("Bad Request: can't parse entities: Tag \"a\" requires non-empty href attribute at byte offset %d", i)
					}
					linkURL = html.UnescapeString(href)
				}
				if tagName == "pre" {
					if lang, ok := extractAttr(tagBody, "language"); ok {
						codeLang = strings.TrimSpace(lang)
					}
				}
				if tagName == "code" {
					if cls, ok := extractAttr(tagBody, "class"); ok {
						if strings.HasPrefix(cls, "language-") {
							codeLang = strings.TrimSpace(strings.TrimPrefix(cls, "language-"))
						}
					}
				}
				if tagName == "tg-emoji" {
					eid, ok := extractAttr(tagBody, "emoji-id")
					if !ok || strings.TrimSpace(eid) == "" {
						return "", nil, fmt.Errorf("Bad Request: can't parse entities: Tag \"tg-emoji\" must have non-empty attribute \"emoji-id\" at byte offset %d", i)
					}
					emojiID = strings.TrimSpace(eid)
				}
				if tagName == "blockquote" && strings.Contains(strings.ToLower(tagBody), "expandable") {
					entType = "expandable_blockquote"
				}
				stack = append(stack, openHTMLTag{
					name:          tagName,
					entityType:    entType,
					url:           linkURL,
					language:      codeLang,
					customEmojiID: emojiID,
					startUTF16:    utf16Pos,
				})
			}
			i += closeIdx + 2

		case '&':
			semi := strings.IndexByte(raw[i+1:], ';')
			if semi > 0 && semi <= 10 {
				ent := raw[i : i+1+semi+1]
				unescaped := html.UnescapeString(ent)
				if unescaped != ent {
					appendPlain(unescaped)
					i += semi + 2
					continue
				}
			}
			// Real Telegram tolerates bare & in some cases unless malformed entity; keep strict check only on invalid < / tags
			appendPlain("&")
			i++

		default:
			next := strings.IndexAny(raw[i:], "<&")
			if next < 0 {
				appendPlain(raw[i:])
				i = len(raw)
			} else {
				appendPlain(raw[i : i+next])
				i += next
			}
		}
	}

	if len(stack) > 0 {
		top := stack[len(stack)-1]
		return "", nil, fmt.Errorf("Bad Request: can't parse entities: Can't find end tag corresponding to start tag %q", top.name)
	}
	return out.String(), entities, nil
}

func extractAttr(tagBody, attr string) (string, bool) {
	lower := strings.ToLower(tagBody)
	idx := strings.Index(lower, attr+"=")
	if idx < 0 {
		return "", false
	}
	rest := tagBody[idx+len(attr)+1:]
	if len(rest) == 0 {
		return "", false
	}
	quote := rest[0]
	if quote == '"' || quote == '\'' {
		end := strings.IndexByte(rest[1:], quote)
		if end < 0 {
			return "", false
		}
		return rest[1 : 1+end], true
	}
	end := strings.IndexAny(rest, " \t\n>")
	if end < 0 {
		return rest, true
	}
	return rest[:end], true
}

const mdV2Reserved = `_*[]()~` + "`" + `>#+-=|{}.!`

func isMDV2Reserved(ch byte) bool {
	return strings.IndexByte(mdV2Reserved, ch) >= 0
}

type mdDelim struct {
	token      string
	entityType string
	startUTF16 int
}

func parseMarkdownV2(raw string) (string, []MessageEntity, error) {
	var out strings.Builder
	var entities []MessageEntity
	var stack []mdDelim
	utf16Pos := 0

	appendStr := func(s string) {
		out.WriteString(s)
		utf16Pos += len(utf16.Encode([]rune(s)))
	}

	i := 0
	for i < len(raw) {
		ch := raw[i]

		// Backslash escape
		if ch == '\\' {
			if i+1 >= len(raw) {
				return "", nil, fmt.Errorf("Bad Request: can't parse entities: Trailing backslash at byte offset %d", i)
			}
			appendStr(string(raw[i+1]))
			i += 2
			continue
		}

		// Pre block ```...```
		if strings.HasPrefix(raw[i:], "```") {
			startByte := i
			i += 3
			// Optional language line
			var codeLang string
			if nl := strings.IndexByte(raw[i:], '\n'); nl >= 0 {
				langLine := raw[i : i+nl]
				if !strings.Contains(langLine, "```") {
					codeLang = strings.TrimSpace(langLine)
					i += nl + 1
				}
			}
			startU16 := utf16Pos
			closed := false
			for i < len(raw) {
				if raw[i] == '\\' && i+1 < len(raw) && (raw[i+1] == '`' || raw[i+1] == '\\') {
					appendStr(string(raw[i+1]))
					i += 2
					continue
				}
				if strings.HasPrefix(raw[i:], "```") {
					i += 3
					closed = true
					break
				}
				r, size := decodeRuneAt(raw, i)
				appendStr(string(r))
				i += size
			}
			if !closed {
				return "", nil, fmt.Errorf("Bad Request: can't parse entities: Can't find end of Pre entity at byte offset %d", startByte)
			}
			entities = append(entities, MessageEntity{Type: "pre", Offset: startU16, Length: utf16Pos - startU16, Language: codeLang})
			continue
		}

		// Inline code `...`
		if ch == '`' {
			startByte := i
			i++
			startU16 := utf16Pos
			closed := false
			for i < len(raw) {
				if raw[i] == '\\' && i+1 < len(raw) && (raw[i+1] == '`' || raw[i+1] == '\\') {
					appendStr(string(raw[i+1]))
					i += 2
					continue
				}
				if raw[i] == '`' {
					i++
					closed = true
					break
				}
				r, size := decodeRuneAt(raw, i)
				appendStr(string(r))
				i += size
			}
			if !closed {
				return "", nil, fmt.Errorf("Bad Request: can't parse entities: Can't find end of Code entity at byte offset %d", startByte)
			}
			entities = append(entities, MessageEntity{Type: "code", Offset: startU16, Length: utf16Pos - startU16})
			continue
		}

		// Inline custom emoji ![alt](tg://emoji?id=<id>)
		if ch == '!' && i+1 < len(raw) && raw[i+1] == '[' {
			j := i + 2
			for j < len(raw) {
				if raw[j] == '\\' {
					j += 2
					continue
				}
				if raw[j] == ']' {
					break
				}
				j++
			}
			if j < len(raw) && j+1 < len(raw) && raw[j+1] == '(' {
				k := j + 2
				var urlBuf strings.Builder
				for k < len(raw) {
					if raw[k] == '\\' && k+1 < len(raw) {
						urlBuf.WriteByte(raw[k+1])
						k += 2
						continue
					}
					if raw[k] == ')' {
						break
					}
					urlBuf.WriteByte(raw[k])
					k++
				}
				if k < len(raw) {
					rawURL := urlBuf.String()
					if !strings.HasPrefix(rawURL, "tg://emoji?id=") {
						return "", nil, fmt.Errorf("Bad Request: can't parse entities: Custom emoji URL must start with tg://emoji?id= at byte offset %d", i)
					}
					emojiID := strings.TrimSpace(strings.TrimPrefix(rawURL, "tg://emoji?id="))
					if emojiID == "" {
						return "", nil, fmt.Errorf("Bad Request: can't parse entities: Custom emoji id must not be empty at byte offset %d", i)
					}
					innerPlain, innerEnts, err := parseMarkdownV2(raw[i+2 : j])
					if err != nil {
						return "", nil, err
					}
					startU16 := utf16Pos
					appendStr(innerPlain)
					for _, ie := range innerEnts {
						ie.Offset += startU16
						entities = append(entities, ie)
					}
					entities = append(entities, MessageEntity{
						Type:          "custom_emoji",
						Offset:        startU16,
						Length:        utf16Pos - startU16,
						CustomEmojiID: emojiID,
					})
					i = k + 1
					continue
				}
			}
		}

		// Inline link [text](url)
		if ch == '[' {
			// Find matching unescaped ]
			j := i + 1
			for j < len(raw) {
				if raw[j] == '\\' {
					j += 2
					continue
				}
				if raw[j] == ']' {
					break
				}
				j++
			}
			if j >= len(raw) || j+1 >= len(raw) || raw[j+1] != '(' {
				return "", nil, fmt.Errorf("Bad Request: can't parse entities: Character '[' is reserved and must be escaped with the preceding '\\' at byte offset %d", i)
			}
			k := j + 2
			var urlBuf strings.Builder
			for k < len(raw) {
				if raw[k] == '\\' && k+1 < len(raw) {
					urlBuf.WriteByte(raw[k+1])
					k += 2
					continue
				}
				if raw[k] == ')' {
					break
				}
				urlBuf.WriteByte(raw[k])
				k++
			}
			if k >= len(raw) {
				return "", nil, fmt.Errorf("Bad Request: can't parse entities: Can't find end of URL in inline link at byte offset %d", i)
			}
			innerPlain, innerEnts, err := parseMarkdownV2(raw[i+1 : j])
			if err != nil {
				return "", nil, err
			}
			startU16 := utf16Pos
			appendStr(innerPlain)
			for _, ie := range innerEnts {
				ie.Offset += startU16
				entities = append(entities, ie)
			}
			entities = append(entities, MessageEntity{
				Type:   "text_link",
				Offset: startU16,
				Length: utf16Pos - startU16,
				URL:    urlBuf.String(),
			})
			i = k + 1
			continue
		}

		// Two-char delimiters: __ (underline), || (spoiler)
		if strings.HasPrefix(raw[i:], "__") || strings.HasPrefix(raw[i:], "||") {
			tok := raw[i : i+2]
			entType := "underline"
			if tok == "||" {
				entType = "spoiler"
			}
			if len(stack) > 0 && stack[len(stack)-1].token == tok {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				entities = append(entities, MessageEntity{Type: top.entityType, Offset: top.startUTF16, Length: utf16Pos - top.startUTF16})
			} else {
				stack = append(stack, mdDelim{token: tok, entityType: entType, startUTF16: utf16Pos})
			}
			i += 2
			continue
		}

		// Single-char style delimiters: * (bold), _ (italic), ~ (strikethrough)
		if ch == '*' || ch == '_' || ch == '~' {
			tok := string(ch)
			entType := "bold"
			if ch == '_' {
				entType = "italic"
			} else if ch == '~' {
				entType = "strikethrough"
			}
			if len(stack) > 0 && stack[len(stack)-1].token == tok {
				top := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				entities = append(entities, MessageEntity{Type: top.entityType, Offset: top.startUTF16, Length: utf16Pos - top.startUTF16})
			} else {
				stack = append(stack, mdDelim{token: tok, entityType: entType, startUTF16: utf16Pos})
			}
			i++
			continue
		}

		// Multi-line Blockquote ('>...') or Expandable Blockquote ('**>...||') at start of line
		if (i == 0 || raw[i-1] == '\n') && (ch == '>' || strings.HasPrefix(raw[i:], "**>")) {
			expandable := false
			qPos := i
			if strings.HasPrefix(raw[i:], "**>") {
				expandable = true
				qPos = i + 3
			} else {
				qPos = i + 1
			}
			var qLines []string
			for {
				nl := strings.IndexByte(raw[qPos:], '\n')
				var line string
				if nl < 0 {
					line = raw[qPos:]
					qPos = len(raw)
				} else {
					line = raw[qPos : qPos+nl]
					qPos += nl + 1
				}
				qLines = append(qLines, line)
				if qPos >= len(raw) || raw[qPos] != '>' {
					break
				}
				qPos++ // consume '>' of next line
			}
			joined := strings.Join(qLines, "\n")
			if expandable {
				if !strings.HasSuffix(joined, "||") {
					return "", nil, fmt.Errorf("Bad Request: can't parse entities: Can't find end of ExpandableBlockquote entity at byte offset %d", i)
				}
				joined = strings.TrimSuffix(joined, "||")
			}
			innerPlain, innerEnts, err := parseMarkdownV2(joined)
			if err != nil {
				return "", nil, err
			}
			startU16 := utf16Pos
			appendStr(innerPlain)
			for _, ie := range innerEnts {
				ie.Offset += startU16
				entities = append(entities, ie)
			}
			entType := "blockquote"
			if expandable {
				entType = "expandable_blockquote"
			}
			if utf16Pos > startU16 {
				entities = append(entities, MessageEntity{
					Type:   entType,
					Offset: startU16,
					Length: utf16Pos - startU16,
				})
			}
			if qPos < len(raw) && raw[qPos-1] == '\n' {
				appendStr("\n")
			}
			i = qPos
			continue
		}

		// Any other unescaped MarkdownV2 reserved character MUST fail!
		if isMDV2Reserved(ch) {
			return "", nil, fmt.Errorf("Bad Request: can't parse entities: Character '%c' is reserved and must be escaped with the preceding '\\' at byte offset %d", ch, i)
		}

		r, size := decodeRuneAt(raw, i)
		appendStr(string(r))
		i += size
	}

	if len(stack) > 0 {
		top := stack[len(stack)-1]
		return "", nil, fmt.Errorf("Bad Request: can't parse entities: Can't find end of %s entity (%s)", top.entityType, top.token)
	}
	return out.String(), entities, nil
}

func parseLegacyMarkdown(raw string) (string, []MessageEntity, error) {
	var out strings.Builder
	var entities []MessageEntity
	utf16Pos := 0

	appendStr := func(s string) {
		out.WriteString(s)
		utf16Pos += len(utf16.Encode([]rune(s)))
	}

	i := 0
	for i < len(raw) {
		ch := raw[i]
		if ch == '*' || ch == '_' || ch == '`' {
			entType := "bold"
			if ch == '_' {
				entType = "italic"
			} else if ch == '`' {
				entType = "code"
			}
			end := strings.IndexByte(raw[i+1:], ch)
			if end < 0 {
				return "", nil, fmt.Errorf("Bad Request: can't parse entities: Can't find end of the entity starting at byte offset %d", i)
			}
			inner := raw[i+1 : i+1+end]
			startU16 := utf16Pos
			appendStr(inner)
			entities = append(entities, MessageEntity{Type: entType, Offset: startU16, Length: utf16Pos - startU16})
			i += end + 2
			continue
		}
		if ch == '[' {
			closeB := strings.IndexByte(raw[i+1:], ']')
			if closeB >= 0 && i+1+closeB+1 < len(raw) && raw[i+1+closeB+1] == '(' {
				closeP := strings.IndexByte(raw[i+1+closeB+2:], ')')
				if closeP >= 0 {
					label := raw[i+1 : i+1+closeB]
					link := raw[i+1+closeB+2 : i+1+closeB+2+closeP]
					startU16 := utf16Pos
					appendStr(label)
					entities = append(entities, MessageEntity{Type: "text_link", Offset: startU16, Length: utf16Pos - startU16, URL: link})
					i = i + 1 + closeB + 2 + closeP + 1
					continue
				}
			}
		}
		r, size := decodeRuneAt(raw, i)
		appendStr(string(r))
		i += size
	}
	return out.String(), entities, nil
}

func decodeRuneAt(s string, idx int) (rune, int) {
	r, w := utf8.DecodeRuneInString(s[idx:])
	if w <= 0 {
		return 0, 1
	}
	return r, w
}
