package telegram

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

const MaxRichMessageChars = 32768

var richMediaIDRe = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)

// ParseAndValidateRichMessage validates Bot API 10.1–10.4 InputRichMessage rules:
// - Exactly ONE of markdown, html, or blocks must be supplied.
// - Total character count <= 32,768.
// - InputRichMessageMedia IDs must match ^[A-Za-z0-9_-]{1,64}$.
// - Converts markdown/html into structured RichMessage blocks (headings, tables, lists, code, math, details, paragraphs).
func ParseAndValidateRichMessage(in InputRichMessage) (*RichMessage, error) {
	modes := 0
	if strings.TrimSpace(in.Markdown) != "" {
		modes++
	}
	if strings.TrimSpace(in.HTML) != "" {
		modes++
	}
	if len(in.Blocks) > 0 {
		modes++
	}
	if modes != 1 {
		return nil, fmt.Errorf("Bad Request: InputRichMessage must specify exactly one of 'markdown', 'html', or 'blocks' (got %d)", modes)
	}

	mediaOut := make([]map[string]any, 0, len(in.Media))
	for _, m := range in.Media {
		if !richMediaIDRe.MatchString(m.ID) {
			return nil, fmt.Errorf("Bad Request: InputRichMessageMedia id %q must be 1-64 chars [A-Za-z0-9_-]", m.ID)
		}
		if len(m.Media) == 0 {
			return nil, fmt.Errorf("Bad Request: InputRichMessageMedia %q missing media object", m.ID)
		}
		mediaOut = append(mediaOut, map[string]any{"id": m.ID, "media": m.Media})
	}

	switch {
	case strings.TrimSpace(in.Markdown) != "":
		if utf8.RuneCountInString(in.Markdown) > MaxRichMessageChars {
			return nil, fmt.Errorf("Bad Request: rich message exceeds maximum length of %d characters", MaxRichMessageChars)
		}
		blocks := parseRichMarkdownToBlocks(in.Markdown)
		return &RichMessage{
			Format:  "markdown",
			RawText: in.Markdown,
			Blocks:  blocks,
			Media:   mediaOut,
		}, nil

	case strings.TrimSpace(in.HTML) != "":
		if utf8.RuneCountInString(in.HTML) > MaxRichMessageChars {
			return nil, fmt.Errorf("Bad Request: rich message exceeds maximum length of %d characters", MaxRichMessageChars)
		}
		blocks := parseRichHTMLToBlocks(in.HTML)
		return &RichMessage{
			Format:  "html",
			RawText: in.HTML,
			Blocks:  blocks,
			Media:   mediaOut,
		}, nil

	default:
		// Validate typed blocks array
		totalChars := 0
		for idx, b := range in.Blocks {
			bType, _ := b["@type"].(string)
			if bType == "" {
				bType, _ = b["type"].(string)
			}
			if strings.TrimSpace(bType) == "" {
				return nil, fmt.Errorf("Bad Request: rich block at index %d missing '@type' or 'type'", idx)
			}
			if txt, ok := b["text"].(string); ok {
				totalChars += utf8.RuneCountInString(txt)
			}
		}
		if totalChars > MaxRichMessageChars {
			return nil, fmt.Errorf("Bad Request: rich message blocks exceed maximum length of %d characters", MaxRichMessageChars)
		}
		return &RichMessage{
			Format: "blocks",
			Blocks: in.Blocks,
			Media:  mediaOut,
		}, nil
	}
}

func parseRichMarkdownToBlocks(md string) []map[string]any {
	lines := strings.Split(strings.ReplaceAll(md, "\r\n", "\n"), "\n")
	var blocks []map[string]any

	for i := 0; i < len(lines); {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			i++
			continue
		}

		// Heading (#, ##, ###)
		if strings.HasPrefix(line, "#") {
			lvl := 0
			for lvl < len(line) && line[lvl] == '#' {
				lvl++
			}
			title := strings.TrimSpace(line[lvl:])
			blocks = append(blocks, map[string]any{
				"@type": "RichBlockSectionHeading",
				"level": lvl,
				"text":  title,
			})
			i++
			continue
		}

		// Fenced code block
		if strings.HasPrefix(line, "```") {
			lang := strings.TrimSpace(strings.TrimPrefix(line, "```"))
			i++
			var codeLines []string
			for i < len(lines) && !strings.HasPrefix(strings.TrimSpace(lines[i]), "```") {
				codeLines = append(codeLines, lines[i])
				i++
			}
			if i < len(lines) {
				i++
			}
			blocks = append(blocks, map[string]any{
				"@type":    "RichBlockPreformatted",
				"language": lang,
				"text":     strings.Join(codeLines, "\n"),
			})
			continue
		}

		// Markdown table (| a | b |)
		if strings.HasPrefix(line, "|") && strings.Contains(line[1:], "|") {
			var rows [][]string
			for i < len(lines) {
				tl := strings.TrimSpace(lines[i])
				if !strings.HasPrefix(tl, "|") {
					break
				}
				trimmed := strings.Trim(tl, "|")
				cells := strings.Split(trimmed, "|")
				isSep := true
				cleanRow := make([]string, 0, len(cells))
				for _, c := range cells {
					sc := strings.TrimSpace(c)
					if strings.Trim(sc, "-: ") != "" {
						isSep = false
					}
					cleanRow = append(cleanRow, sc)
				}
				if !isSep {
					rows = append(rows, cleanRow)
				}
				i++
			}
			blocks = append(blocks, map[string]any{
				"@type": "RichBlockTable",
				"rows":  rows,
			})
			continue
		}

		// Checklist item (- [ ] / - [x])
		if strings.HasPrefix(line, "- [ ] ") || strings.HasPrefix(line, "- [x] ") || strings.HasPrefix(line, "- [X] ") {
			var items []map[string]any
			for i < len(lines) {
				cl := strings.TrimSpace(lines[i])
				if strings.HasPrefix(cl, "- [ ] ") {
					items = append(items, map[string]any{"text": strings.TrimPrefix(cl, "- [ ] "), "done": false})
					i++
				} else if strings.HasPrefix(cl, "- [x] ") || strings.HasPrefix(cl, "- [X] ") {
					items = append(items, map[string]any{"text": cl[6:], "done": true})
					i++
				} else {
					break
				}
			}
			blocks = append(blocks, map[string]any{
				"@type": "RichBlockChecklist",
				"items": items,
			})
			continue
		}

		// Bullet list
		if strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
			var items []string
			for i < len(lines) {
				ll := strings.TrimSpace(lines[i])
				if strings.HasPrefix(ll, "- ") || strings.HasPrefix(ll, "* ") {
					items = append(items, strings.TrimSpace(ll[2:]))
					i++
				} else {
					break
				}
			}
			blocks = append(blocks, map[string]any{
				"@type": "RichBlockList",
				"items": items,
			})
			continue
		}

		// Display Math block $$...$$
		if strings.HasPrefix(line, "$$") {
			expr := strings.Trim(line, "$ ")
			blocks = append(blocks, map[string]any{
				"@type": "RichBlockMath",
				"text":  expr,
			})
			i++
			continue
		}

		// Blockquote
		if strings.HasPrefix(line, ">") {
			var qLines []string
			for i < len(lines) && strings.HasPrefix(strings.TrimSpace(lines[i]), ">") {
				qLines = append(qLines, strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(lines[i]), ">")))
				i++
			}
			blocks = append(blocks, map[string]any{
				"@type": "RichBlockBlockQuotation",
				"text":  strings.Join(qLines, "\n"),
			})
			continue
		}

		// Paragraph
		var para []string
		for i < len(lines) {
			pl := strings.TrimSpace(lines[i])
			if pl == "" || strings.HasPrefix(pl, "#") || strings.HasPrefix(pl, "|") || strings.HasPrefix(pl, "```") || strings.HasPrefix(pl, "- ") || strings.HasPrefix(pl, "* ") || strings.HasPrefix(pl, ">") || strings.HasPrefix(pl, "$$") {
				break
			}
			para = append(para, pl)
			i++
		}
		blocks = append(blocks, map[string]any{
			"@type": "RichBlockParagraph",
			"text":  strings.Join(para, "\n"),
		})
	}
	return blocks
}

func parseRichHTMLToBlocks(rawHTML string) []map[string]any {
	blocks := make([]map[string]any, 0, 2)
	lower := strings.ToLower(rawHTML)
	if strings.Contains(lower, "<table") {
		blocks = append(blocks, map[string]any{"@type": "RichBlockTable", "html": rawHTML})
	}
	if strings.Contains(lower, "<details") {
		blocks = append(blocks, map[string]any{"@type": "RichBlockExpandable", "html": rawHTML})
	}
	if len(blocks) == 0 {
		blocks = append(blocks, map[string]any{"@type": "RichBlockHTML", "html": rawHTML})
	}
	return blocks
}
