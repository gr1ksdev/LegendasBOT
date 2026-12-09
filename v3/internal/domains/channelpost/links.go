package channelpost

import (
	"regexp"
	"strings"
)

const linkPattern = `(?:https?://[^\s<>")]+|tg://[^\s<>")]+|@[^\s<>")]+|(?:t\.me|telegram\.me)/[^\s<>")]+)`

var (
	bangLinkRegex = regexp.MustCompile(`(?m)^!\s*(.+)\s*\n\s*!\s*(` + linkPattern + `)`)
	mdLinkRegex   = regexp.MustCompile(`\[(.*?)\]\((` + linkPattern + `)\)`)
	htmlLinkRegex = regexp.MustCompile(`<a\s+href="(` + linkPattern + `)">([^<]+)</a>`)
)

// ExtractDynamicLinks tira do texto pares nome+URL escritos como
// "!Nome\n!url", [Nome](url) ou <a href="url">Nome</a> e os devolve como
// botões. Retorna o texto limpo.
func ExtractDynamicLinks(text string) ([]Button, string) {
	var buttons []Button
	cleanText := text

	appendButton := func(name, rawURL, rawMatch string) {
		name = strings.TrimSpace(RemoveHTMLTags(name))
		buttonURL := NormalizeTelegramURL(rawURL)
		if name == "" || !IsValidButtonURL(buttonURL) {
			return
		}
		buttons = append(buttons, Button{Label: name, URL: buttonURL, Row: len(buttons)})
		cleanText = strings.Replace(cleanText, rawMatch, "", 1)
	}

	for _, match := range bangLinkRegex.FindAllStringSubmatch(cleanText, -1) {
		if len(match) == 3 {
			appendButton(match[1], match[2], match[0])
		}
	}
	for _, match := range mdLinkRegex.FindAllStringSubmatch(cleanText, -1) {
		if len(match) == 3 {
			appendButton(match[1], match[2], match[0])
		}
	}
	for _, match := range htmlLinkRegex.FindAllStringSubmatch(cleanText, -1) {
		if len(match) == 3 {
			appendButton(match[2], match[1], match[0])
		}
	}

	return buttons, strings.TrimSpace(cleanText)
}
