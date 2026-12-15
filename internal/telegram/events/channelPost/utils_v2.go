package channelpost

import (
	"html"
	"regexp"
	"strconv"
	"strings"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/mymmrac/telego"
)

func GetMessageTypeTelego(post *telego.Message) MessageType {
	if post == nil {
		return ""
	}
	switch {
	case post.Text != "":
		return MessageTypeText
	case post.Audio != nil:
		return MessageTypeAudio
	case post.Sticker != nil:
		return MessageTypeSticker
	case post.Photo != nil:
		return MessageTypePhoto
	case post.Video != nil:
		return MessageTypeVideo
	case post.Animation != nil:
		return MessageTypeAnimation
	case post.Document != nil:
		return MessageTypeDocument
	default:
		return ""
	}
}

var (
	hashtagRegex = regexp.MustCompile(`#(\w+)`)
	prefixRegex  = regexp.MustCompile(`!(\w+)`)
)

func extractHashtag(text string) string {
	matches := hashtagRegex.FindStringSubmatch(text)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}

func extractPrefix(text string) string {
	matches := prefixRegex.FindStringSubmatch(text)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}

func removePrefix(text, prefix string) string {
	return strings.TrimSpace(strings.Replace(text, "!"+prefix, "", 1))
}

func removeHashtag(text, hashtag string) string {
	return strings.TrimSpace(strings.Replace(text, "#"+hashtag, "", 1))
}

func findCustomCaption(channel *dbmodels.Channel, hashtag string) *dbmodels.CustomCaption {
	if channel == nil || hashtag == "" {
		return nil
	}
	for _, cc := range channel.CustomCaptions {
		if strings.EqualFold(cc.Code, hashtag) {
			return &cc
		}
	}
	return nil
}

func composeMessage(o, d, sep, order string) string {
	if o == "" && d == "" {
		return ""
	}
	if o == "" {
		return d
	}
	if d == "" {
		return o
	}
	if sep == "" {
		sep = "\n\n"
	}
	if order == "prepend" {
		return d + sep + o
	}
	return o + sep + d
}

func IsMarkdown(text string) bool {
	// Marcadores que o editor da dashboard emite (barra de
	// formatação das legendas e da janela do "+").
	mdChars := []string{"*", "_", "`", "[", "~~", "||", "<u>", "<tg-emoji"}
	for _, char := range mdChars {
		if strings.Contains(text, char) {
			return true
		}
	}
	for _, line := range strings.Split(text, "\n") {
		if strings.HasPrefix(line, "> ") || line == ">" {
			return true
		}
	}
	return false
}

var (
	// Bloco de código cercado, com linguagem opcional na 1ª linha.
	codeBlockRegex = regexp.MustCompile("(?s)```(?:[A-Za-z0-9_+.-]*\\n)?(.*?)```")
	codeSpanRegex  = regexp.MustCompile("`([^`\\n]+)`")
	// snake_case não é itálico: identificadores com _ internos são
	// protegidos antes da regex de itálico.
	snakeCaseRegex = regexp.MustCompile(`[A-Za-z0-9]+(?:_[A-Za-z0-9]+)+`)
	boldRegex      = regexp.MustCompile(`\*([^\*\n]+)\*`)
	italicRegex    = regexp.MustCompile(`_([^_\n]+)_`)
	strikeRegex    = regexp.MustCompile(`~~([^~\n]+)~~`)
	spoilerRegex   = regexp.MustCompile(`(?s)\|\|(.+?)\|\|`)
	// Tags que o editor emite como HTML e que sobrevivem ao escape
	// só para serem restauradas validadas (id do emoji numérico).
	underlineEscapedRegex = regexp.MustCompile(`(?s)&lt;u&gt;(.+?)&lt;/u&gt;`)
	tgEmojiEscapedRegex   = regexp.MustCompile(`(?s)&lt;tg-emoji emoji-id=(?:&#34;|&quot;|")(\d+)(?:&#34;|&quot;|")&gt;(.+?)&lt;/tg-emoji&gt;`)
)

// DetectParseMode converte a formatação do editor da dashboard
// (*negrito*, _itálico_, `código`, ```bloco```, ~~tachado~~,
// ||spoiler||, <u>sublinhado</u>, > citação, <tg-emoji> e links
// [texto](url)) para o HTML do Telegram, escapando todo o resto.
// Código (bloco e inline) e links são protegidos antes: marcador
// dentro deles não vira formatação.
func DetectParseMode(text string) string {
	if text == "" {
		return ""
	}

	// Placeholders em área privada Unicode, com sufixo que não
	// aparece no texto, para restaurar código/snake_case no fim.
	prefix := "\uE000FB"
	for strings.Contains(text, prefix) {
		prefix += "X"
	}
	protected := map[string]string{}
	protect := func(rendered string) string {
		token := prefix + strconv.Itoa(len(protected)) + "\uE001"
		protected[token] = rendered
		return token
	}

	res := codeBlockRegex.ReplaceAllStringFunc(text, func(match string) string {
		content := codeBlockRegex.FindStringSubmatch(match)[1]
		content = strings.TrimPrefix(content, "\n")
		content = strings.TrimSuffix(content, "\n")
		return protect("<pre><code>" + html.EscapeString(content) + "</code></pre>")
	})
	res = codeSpanRegex.ReplaceAllStringFunc(res, func(match string) string {
		content := codeSpanRegex.FindStringSubmatch(match)[1]
		return protect("<code>" + html.EscapeString(content) + "</code>")
	})
	res = snakeCaseRegex.ReplaceAllStringFunc(res, func(match string) string {
		// Só protege quem tem _ de verdade (a regex já exige) e
		// não é só número; devolve o texto cru no fim.
		return protect(html.EscapeString(match))
	})

	// Escapar caracteres HTML ANTES de aplicar as regexes de Markdown
	// Isso garante que '&' vire '&amp;', mas as tags que inserirmos depois (<b>, <i>) fiquem intactas.
	res = html.EscapeString(res)
	res, protectedLinks := utils.ProtectMarkdownLinks(res, "channelpost.DetectParseMode")

	// Restaura as tags do editor (validadas) antes dos marcadores,
	// para formatação aninhada dentro delas continuar valendo.
	res = tgEmojiEscapedRegex.ReplaceAllString(res, `<tg-emoji emoji-id="$1">$2</tg-emoji>`)
	res = underlineEscapedRegex.ReplaceAllString(res, "<u>$1</u>")

	// Spoiler e tachado antes de negrito/itálico: o conteúdo deles
	// pode conter os outros marcadores.
	res = spoilerRegex.ReplaceAllString(res, "<tg-spoiler>$1</tg-spoiler>")
	res = strikeRegex.ReplaceAllString(res, "<s>$1</s>")
	res = boldRegex.ReplaceAllString(res, "<b>$1</b>")
	res = italicRegex.ReplaceAllString(res, "<i>$1</i>")

	res = applyBlockquotes(res)

	res = utils.RestoreProtectedMarkdownLinks(res, protectedLinks)
	for token, rendered := range protected {
		res = strings.ReplaceAll(res, token, rendered)
	}

	return res
}

// applyBlockquotes junta linhas consecutivas começando com "&gt; "
// (o "> " do editor já escapado) num <blockquote> só.
func applyBlockquotes(text string) string {
	lines := strings.Split(text, "\n")
	var out []string
	var quote []string
	flush := func() {
		if len(quote) > 0 {
			out = append(out, "<blockquote>"+strings.Join(quote, "\n")+"</blockquote>")
			quote = nil
		}
	}
	for _, line := range lines {
		if rest, ok := strings.CutPrefix(line, "&gt; "); ok {
			quote = append(quote, rest)
			continue
		}
		if line == "&gt;" {
			quote = append(quote, "")
			continue
		}
		flush()
		out = append(out, line)
	}
	flush()
	return strings.Join(out, "\n")
}

// FormatPostBuilderText é o safeguard dos caminhos do PostBuilder
// (inline/envio final): texto que já é HTML do Telegram (<a href>,
// <b>) só ganha os links Markdown crus; o resto passa pelo
// DetectParseMode completo (que restaura <u>/<tg-emoji> do editor).
func FormatPostBuilderText(caption string) string {
	if caption == "" {
		return caption
	}
	if strings.Contains(caption, "<a href=") || strings.Contains(caption, "<b>") {
		if utils.HasMarkdownLink(caption) {
			return utils.NormalizeMarkdownLinks(caption, "postbuilder")
		}
		return caption
	}
	if IsMarkdown(caption) {
		return DetectParseMode(caption)
	}
	return caption
}
func int64ToStr(v int64) string {
	return strconv.FormatInt(v, 10)
}

func ExtractDynamicLinks(text string) ([]dbmodels.Button, string) {
	var buttons []dbmodels.Button
	cleanText := text
	linkPattern := `(?:https?://[^\s<>")]+|tg://[^\s<>")]+|@[^\s<>")]+|(?:t\.me|telegram\.me)/[^\s<>")]+)`

	appendButton := func(name, rawURL, rawMatch string) {
		name = strings.TrimSpace(utils.RemoveHTMLTags(name))
		buttonURL := utils.NormalizeTelegramURL(rawURL)
		if name == "" || !utils.IsValidButtonURL(buttonURL) {
			return
		}

		buttons = append(buttons, dbmodels.Button{
			NameButton: name,
			ButtonURL:  buttonURL,
			PositionY:  len(buttons),
		})
		cleanText = strings.Replace(cleanText, rawMatch, "", 1)
	}

	// 1. Bang style: !Name \n !URL (at the start of a line)
	bangRegex := regexp.MustCompile(`(?m)^!\s*(.+)\s*\n\s*!\s*(` + linkPattern + `)`)
	matchesBang := bangRegex.FindAllStringSubmatch(cleanText, -1)
	for _, match := range matchesBang {
		if len(match) == 3 {
			appendButton(match[1], match[2], match[0])
		}
	}

	// 2. Markdown style: [Name](URL)
	linkRegex := regexp.MustCompile(`\[(.*?)\]\((` + linkPattern + `)\)`)
	matchesLink := linkRegex.FindAllStringSubmatch(cleanText, -1)
	for _, match := range matchesLink {
		if len(match) == 3 {
			appendButton(match[1], match[2], match[0])
		}
	}

	// 3. HTML style: <a href="URL">Name</a> (often from processed entities)
	htmlRegex := regexp.MustCompile(`<a\s+href="(` + linkPattern + `)">([^<]+)</a>`)
	matchesHTML := htmlRegex.FindAllStringSubmatch(cleanText, -1)
	for _, match := range matchesHTML {
		if len(match) == 3 {
			appendButton(match[2], match[1], match[0])
		}
	}

	return buttons, strings.TrimSpace(cleanText)
}
func convertUserTemplateButtons(buttons []dbmodels.UserCaptionTemplateButton) []dbmodels.Button {
	btns := make([]dbmodels.Button, len(buttons))
	for i, b := range buttons {
		btns[i] = dbmodels.Button{
			ButtonID:   b.ButtonID,
			NameButton: b.NameButton,
			ButtonURL:  b.ButtonURL,
			Style:      b.Style,
			PositionX:  b.PositionX,
			PositionY:  b.PositionY,
		}
	}
	return btns
}

func convertCustomButtons(cbs []dbmodels.CustomCaptionButton) []dbmodels.Button {
	btns := make([]dbmodels.Button, len(cbs))
	for i, cb := range cbs {
		btns[i] = dbmodels.Button{
			ButtonID:   cb.ButtonID,
			NameButton: cb.NameButton,
			ButtonURL:  cb.ButtonURL,
			Style:      cb.Style,
			PositionX:  cb.PositionX,
			PositionY:  cb.PositionY,
		}
	}
	return btns
}
