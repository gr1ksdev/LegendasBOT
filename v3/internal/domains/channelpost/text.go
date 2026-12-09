package channelpost

import (
	"fmt"
	"html"
	"net/url"
	"regexp"
	"strings"
)

var (
	htmlTagRegex      = regexp.MustCompile(`<[^>]*>`)
	markdownLinkRegex = regexp.MustCompile(`\[([^\]]+)\]\(([^)]+)\)`)
)

// RemoveHTMLTags remove tags HTML de um texto.
func RemoveHTMLTags(input string) string {
	return htmlTagRegex.ReplaceAllString(input, "")
}

// NormalizeTelegramURL normaliza @handles, t.me/... e domínios soltos.
func NormalizeTelegramURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" {
		return ""
	}

	lower := strings.ToLower(u)
	switch {
	case strings.HasPrefix(u, "@"):
		return "https://t.me/" + strings.TrimLeft(strings.TrimSpace(u[1:]), "/")
	case strings.HasPrefix(lower, "t.me/"):
		return "https://t.me/" + strings.TrimLeft(strings.TrimSpace(u[5:]), "/")
	case strings.HasPrefix(lower, "telegram.me/"):
		return "https://t.me/" + strings.TrimLeft(strings.TrimSpace(u[len("telegram.me/"):]), "/")
	case !strings.Contains(u, "://") && strings.Contains(u, "."):
		return "https://" + u
	default:
		return u
	}
}

// IsValidButtonURL aceita http(s) com host válido e links tg://.
func IsValidButtonURL(raw string) bool {
	u := NormalizeTelegramURL(raw)
	if u == "" {
		return false
	}

	parsed, err := url.Parse(u)
	if err != nil || parsed.Scheme == "" {
		return false
	}
	if parsed.Scheme == "tg" {
		return true
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return false
	}
	if parsed.Host == "" {
		return false
	}
	if (parsed.Host == "t.me" || parsed.Host == "telegram.me") && strings.Trim(parsed.Path, "/") == "" {
		return false
	}
	return true
}

func markdownLinkHTML(label, rawURL string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}
	return fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(NormalizeTelegramURL(rawURL)), label)
}

// ProtectMarkdownLinks troca [texto](url) por placeholders antes de aplicar
// regexes de formatação.
func ProtectMarkdownLinks(text string) (string, map[string]string) {
	links := map[string]string{}
	if text == "" {
		return text, links
	}

	idx := 0
	protected := markdownLinkRegex.ReplaceAllStringFunc(text, func(match string) string {
		matches := markdownLinkRegex.FindStringSubmatch(match)
		if len(matches) != 3 {
			return match
		}
		linkHTML := markdownLinkHTML(matches[1], matches[2])
		if linkHTML == "" {
			return match
		}
		placeholder := fmt.Sprintf("FBMDLINKTOKEN%dTOKEN", idx)
		idx++
		links[placeholder] = linkHTML
		return placeholder
	})
	return protected, links
}

// RestoreMarkdownLinks devolve os placeholders ao HTML de link.
func RestoreMarkdownLinks(text string, links map[string]string) string {
	for placeholder, linkHTML := range links {
		text = strings.ReplaceAll(text, placeholder, linkHTML)
	}
	return text
}
