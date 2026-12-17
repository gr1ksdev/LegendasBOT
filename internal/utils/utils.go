package utils

import (
	"crypto/rand"
	"crypto/rsa"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
)

// BrazilTZ returns the Brazil timezone (America/Sao_Paulo).
// Brazil has not observed DST since 2019, so this is effectively fixed UTC-3.
func BrazilTZ() *time.Location {
	loc, err := time.LoadLocation("America/Sao_Paulo")
	if err != nil {
		// Fallback: fixed UTC-3
		return time.FixedZone("BRT", -3*60*60)
	}
	return loc
}

func GenerateRSAKey() (*rsa.PrivateKey, error) {
	return rsa.GenerateKey(rand.Reader, 2048)
}

// urlSchemeRegex reconhece esquema explícito no início da URL.
var urlSchemeRegex = regexp.MustCompile(`^([A-Za-z][A-Za-z0-9+.-]*):`)

// NormalizeTelegramURL normaliza destino de link/botão: @username,
// t.me/telegram.me e domínio pelado viram https://t.me ou https.
// Só http/https/tg sobrevivem — javascript:, data:, ftp: etc.
// devolvem "" (antes passavam crus para o href do post/botão).
func NormalizeTelegramURL(raw string) string {
	u := strings.TrimSpace(raw)
	if u == "" || strings.ContainsAny(u, " \t\r\n<>\"") {
		return ""
	}

	lower := strings.ToLower(u)
	switch {
	case strings.HasPrefix(u, "@"):
		username := strings.TrimLeft(strings.TrimSpace(u[1:]), "/")
		if username == "" {
			return ""
		}
		return "https://t.me/" + username
	case strings.HasPrefix(lower, "t.me/"):
		return "https://t.me/" + strings.TrimLeft(strings.TrimSpace(u[5:]), "/")
	case strings.HasPrefix(lower, "telegram.me/"):
		return "https://t.me/" + strings.TrimLeft(strings.TrimSpace(u[len("telegram.me/"):]), "/")
	}
	if m := urlSchemeRegex.FindStringSubmatch(u); m != nil {
		switch strings.ToLower(m[1]) {
		case "http", "https":
			// http://host / https://host: sem // não é URL web.
			if !strings.HasPrefix(lower, strings.ToLower(m[1])+"://") || len(u) <= len(m[1])+3 {
				return ""
			}
			return u
		case "tg":
			if !strings.HasPrefix(lower, "tg://") || len(u) <= len("tg://") {
				return ""
			}
			return u
		default:
			return ""
		}
	}
	if strings.Contains(u, ".") {
		return "https://" + u
	}
	return ""
}

// IsValidButtonURL é a checagem booleana de NormalizeButtonURL
// (button_url.go), a validação central de destino de botão.
func IsValidButtonURL(raw string) bool {
	_, ok := NormalizeButtonURL(raw)
	return ok
}

var htmlTagRegex = regexp.MustCompile(`<[^>]*>`)

func RemoveHTMLTags(input string) string {
	return htmlTagRegex.ReplaceAllString(input, "")
}

func HasMarkdownLink(text string) bool {
	found := false
	replaceMarkdownLinks(text, func(label, rawURL string) (string, bool) {
		found = true
		return "", false
	})
	return found
}

func markdownLinkHTML(label, rawURL, source string) string {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ""
	}

	normalizedURL := NormalizeTelegramURL(rawURL)
	// Rótulo escapado: link Markdown cru dentro de texto já HTML
	// (PostBuilder) não injeta tag pelo rótulo.
	return fmt.Sprintf(`<a href="%s">%s</a>`, html.EscapeString(normalizedURL), html.EscapeString(label))
}

// NormalizeMarkdownLinks converte [texto](url) em <a href>,
// inclusive URL com parênteses balanceados (scanner em
// telegram_format.go; a regex antiga truncava no primeiro ')').
func NormalizeMarkdownLinks(text, source string) string {
	if text == "" {
		return ""
	}
	return replaceMarkdownLinks(text, func(label, rawURL string) (string, bool) {
		linkHTML := markdownLinkHTML(label, rawURL, source)
		if linkHTML == "" {
			return "", false
		}
		return linkHTML, true
	})
}

// ProtectMarkdownLinks troca links por placeholders que o texto do
// usuário não consegue forjar (área privada Unicode + prefixo
// ausente do texto; o token previsível antigo permitia digitar o
// placeholder e receber o HTML do link na restauração).
func ProtectMarkdownLinks(text, source string) (string, map[string]string) {
	links := make(map[string]string)
	if text == "" {
		return text, links
	}

	prefix := "\uE000FBLINK"
	for strings.Contains(text, prefix) {
		prefix += "X"
	}
	idx := 0
	protected := replaceMarkdownLinks(text, func(label, rawURL string) (string, bool) {
		linkHTML := markdownLinkHTML(label, rawURL, source)
		if linkHTML == "" {
			return "", false
		}
		placeholder := fmt.Sprintf("%s%d\uE001", prefix, idx)
		idx++
		links[placeholder] = linkHTML
		return placeholder, true
	})

	return protected, links
}

func RestoreProtectedMarkdownLinks(text string, links map[string]string) string {
	for placeholder, linkHTML := range links {
		text = strings.ReplaceAll(text, placeholder, linkHTML)
	}
	return text
}

func NormalizePort(p string) string {
	if p == "" {
		return ":7000"
	}
	if !strings.HasPrefix(p, ":") {
		return ":" + p
	}
	return p
}

func MinInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// MarkdownToTelegramHTML é o caminho do broadcast: mesmo parser
// do canal/dashboard (FormatTelegramText) — escapa HTML cru,
// aceita **bold**/*bold*, __itálico__/_itálico_, multiline e URL
// com parênteses. Antes era uma regex própria sem escape: '<' no
// texto virava parse error por destinatário até dead-letter.
func MarkdownToTelegramHTML(text string) string {
	return FormatTelegramText(text)
}

func MaskPhone(phone string) string {
	if len(phone) <= 4 {
		return "****"
	}
	return phone[:3] + "****" + phone[len(phone)-2:]
}

func TruncateString(s string, maxLen int) string {
	if len(s) <= maxLen {
		return s
	}
	return s[:maxLen] + "..."
}
