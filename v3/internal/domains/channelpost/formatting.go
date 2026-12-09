package channelpost

import (
	"html"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf16"
)

// ProcessTextWithFormatting decide como renderizar o texto original: entities
// manuais (formatação feita no cliente), Markdown cru, entities automáticas
// (URLs detectadas) ou texto puro.
func ProcessTextWithFormatting(text string, entities []Entity) string {
	if text == "" {
		return ""
	}

	hasManualEntities := false
	for _, e := range entities {
		switch e.Type {
		case "url", "email", "phone_number", "hashtag", "cashtag", "bot_command":
			// entidades automáticas do Telegram
		default:
			hasManualEntities = true
		}
		if hasManualEntities {
			break
		}
	}

	switch {
	case hasManualEntities:
		return ProcessEntitiesOnly(text, entities)
	case IsMarkdown(text):
		return DetectParseMode(text)
	case len(entities) > 0:
		return ProcessEntitiesOnly(text, entities)
	default:
		return DetectParseMode(text)
	}
}

// ProcessEntitiesOnly converte texto + entities em HTML do Telegram,
// respeitando aninhamento e prioridade (portado da v2).
func ProcessEntitiesOnly(text string, entities []Entity) string {
	if text == "" {
		return ""
	}
	if len(entities) == 0 {
		return html.EscapeString(text)
	}

	u := utf16.Encode([]rune(text))

	type ent struct {
		t     string
		o     int
		end   int
		url   string
		lang  string
		emoji string
		uid   int64
	}

	es := make([]ent, 0, len(entities))
	for _, e := range entities {
		o, end := e.Offset, e.Offset+e.Length
		if o < 0 {
			o = 0
		}
		if end > len(u) {
			end = len(u)
		}
		if o >= end {
			continue
		}
		es = append(es, ent{t: e.Type, o: o, end: end, url: e.URL, lang: e.Language, emoji: e.CustomEmojiID, uid: e.UserID})
	}
	if len(es) == 0 {
		return html.EscapeString(text)
	}

	bset := map[int]struct{}{0: {}, len(u): {}}
	for _, e := range es {
		bset[e.o] = struct{}{}
		bset[e.end] = struct{}{}
	}
	bounds := make([]int, 0, len(bset))
	for b := range bset {
		bounds = append(bounds, b)
	}
	sort.Ints(bounds)

	pri := func(t string) int {
		switch t {
		case "code", "pre":
			return 0
		case "blockquote":
			return 1
		case "text_link", "text_mention", "url", "email", "phone_number":
			return 2
		case "bold":
			return 3
		case "italic":
			return 4
		case "underline":
			return 5
		case "strikethrough":
			return 6
		case "spoiler":
			return 7
		case "custom_emoji":
			return 8
		default:
			return 9
		}
	}

	spanHTML := func(seg string, active []ent) string {
		for _, a := range active {
			if a.t == "code" {
				return "<code>" + html.EscapeString(seg) + "</code>"
			}
			if a.t == "pre" {
				langClass := ""
				if a.lang != "" {
					langClass = ` class="language-` + html.EscapeString(a.lang) + `"`
				}
				return "<pre><code" + langClass + ">" + html.EscapeString(seg) + "</code></pre>"
			}
		}

		inner := html.EscapeString(seg)

		for _, a := range active {
			if a.t == "custom_emoji" && a.emoji != "" {
				inner = `<tg-emoji emoji-id="` + html.EscapeString(a.emoji) + `">` + inner + "</tg-emoji>"
				break
			}
		}

		wrapIf := func(t, open, close string) {
			for _, a := range active {
				if a.t == t {
					inner = open + inner + close
					break
				}
			}
		}
		wrapIf("bold", "<b>", "</b>")
		wrapIf("italic", "<i>", "</i>")
		wrapIf("underline", "<u>", "</u>")
		wrapIf("strikethrough", "<s>", "</s>")
		for _, a := range active {
			if a.t == "spoiler" {
				inner = "<tg-spoiler>" + inner + "</tg-spoiler>"
				break
			}
		}

		for _, a := range active {
			if a.t == "text_link" && a.url != "" {
				inner = `<a href="` + html.EscapeString(a.url) + `">` + inner + "</a>"
				break
			}
		}
		for _, a := range active {
			if a.t == "text_mention" && a.uid != 0 {
				inner = `<a href="tg://user?id=` + html.EscapeString(strconv.FormatInt(a.uid, 10)) + `">` + inner + "</a>"
				break
			}
		}
		for _, a := range active {
			switch a.t {
			case "url":
				inner = `<a href="` + inner + `">` + inner + "</a>"
			case "email":
				inner = `<a href="mailto:` + inner + `">` + inner + "</a>"
			case "phone_number":
				inner = `<a href="tel:` + inner + `">` + inner + "</a>"
			}
		}

		for _, a := range active {
			if a.t == "blockquote" {
				inner = "<blockquote>" + inner + "</blockquote>"
				break
			}
		}
		return inner
	}

	var b strings.Builder
	for i := 0; i < len(bounds)-1; i++ {
		s, e := bounds[i], bounds[i+1]
		if e <= s {
			continue
		}
		seg := string(utf16.Decode(u[s:e]))

		active := make([]ent, 0, 6)
		for _, en := range es {
			if en.o <= s && en.end >= e {
				active = append(active, en)
			}
		}
		if len(active) == 0 {
			b.WriteString(html.EscapeString(seg))
			continue
		}

		sort.SliceStable(active, func(i, j int) bool {
			pi, pj := pri(active[i].t), pri(active[j].t)
			if pi != pj {
				return pi < pj
			}
			di, dj := active[i].end-active[i].o, active[j].end-active[j].o
			if di != dj {
				return di > dj
			}
			if active[i].o != active[j].o {
				return active[i].o < active[j].o
			}
			return active[i].t < active[j].t
		})

		b.WriteString(spanHTML(seg, active))
	}
	return b.String()
}

// IsMarkdown detecta marcadores básicos de Markdown.
func IsMarkdown(text string) bool {
	for _, char := range []string{"*", "_", "`", "["} {
		if strings.Contains(text, char) {
			return true
		}
	}
	return false
}

var (
	boldRegex   = regexp.MustCompile(`\*([^\*\n]+)\*`)
	italicRegex = regexp.MustCompile(`_([^\_\n]+)_`)
	codeRegex   = regexp.MustCompile("`([^`\\n]+)`")
)

// DetectParseMode converte Markdown básico em HTML do Telegram, preservando
// links [texto](url).
func DetectParseMode(text string) string {
	if text == "" {
		return ""
	}

	res := html.EscapeString(text)
	res, protectedLinks := ProtectMarkdownLinks(res)
	res = boldRegex.ReplaceAllString(res, "<b>$1</b>")
	res = italicRegex.ReplaceAllString(res, "<i>$1</i>")
	res = codeRegex.ReplaceAllString(res, "<code>$1</code>")
	return RestoreMarkdownLinks(res, protectedLinks)
}
