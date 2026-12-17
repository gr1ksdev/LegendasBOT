package channelpost

import (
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

// Código de template/custom caption: letras (com acento), dígitos,
// hífen e underscore, começando por letra/dígito. A regex ASCII
// antiga aceitava salvar "!meu-código" mas nunca disparava.
const triggerCodePattern = `[\p{L}\p{N}](?:[\p{L}\p{N}_-]*[\p{L}\p{N}])?`

var (
	hashtagRegex = regexp.MustCompile(`#(` + triggerCodePattern + `)`)
	// Gatilho do template só no INÍCIO do post (tags HTML de
	// formatação antes dele são toleradas): "!codigo" no meio da
	// frase é texto comum, não dispara nem some do post.
	prefixRegex = regexp.MustCompile(`^(?:<[^>]+>)*!(` + triggerCodePattern + `)(?:</[^>]+>)*(?:\s|$)`)
)

func extractHashtag(text string) string {
	matches := hashtagRegex.FindStringSubmatch(text)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}

// extractPrefix devolve o código do template no início do texto
// já formatado (HTML), ou "" se não houver gatilho válido.
func extractPrefix(text string) string {
	matches := prefixRegex.FindStringSubmatch(text)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}

// removeTriggerToken tira "!codigo"/"#codigo" do início (ou da
// primeira ocorrência, p/ hashtag) e limpa tags que ficaram vazias
// (ex.: <b>!codigo</b> texto -> texto).
func removeTriggerToken(text, token string) string {
	out := strings.Replace(text, token, "", 1)
	for _, tag := range []string{"b", "i", "u", "s", "code", "tg-spoiler"} {
		empty := "<" + tag + "></" + tag + ">"
		for strings.Contains(out, empty) {
			out = strings.ReplaceAll(out, empty, "")
		}
	}
	return strings.TrimSpace(out)
}

func removePrefix(text, prefix string) string {
	return removeTriggerToken(text, "!"+prefix)
}

func removeHashtag(text, hashtag string) string {
	return removeTriggerToken(text, "#"+hashtag)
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

// DetectParseMode converte a formatação do editor da dashboard
// para o HTML do Telegram pelo parser único (utils.FormatTelegramText,
// o mesmo do broadcast): *negrito*/**negrito**, _itálico_/__itálico__,
// `código`, ```bloco```, ~~tachado~~, ||spoiler||, <u>sublinhado</u>,
// > citação, <tg-emoji> e links [texto](url), escapando todo o resto.
func DetectParseMode(text string) string {
	return utils.FormatTelegramText(text)
}

// FormatPostBuilderText delega ao safeguard único em utils.
func FormatPostBuilderText(caption string) string {
	return utils.FormatPostBuilderText(caption)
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
