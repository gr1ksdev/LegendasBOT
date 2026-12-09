package channelpost

import (
	"context"
	"fmt"
	"html"
	"regexp"
	"strings"
	"sync"
)

// StickerSet é o resumo necessário de um pack de stickers.
type StickerSet struct {
	Name  string
	Title string
	Count int
}

// MessageRequest é o envio de uma mensagem de texto simples.
type MessageRequest struct {
	ChatID             int64
	Text               string
	ParseMode          string
	Keyboard           *Keyboard
	DisableLinkPreview bool
	ReplyToMessageID   int
}

// NewPackSender são as operações de saída extras do fluxo de novo pack.
type NewPackSender interface {
	Sender
	SendMessage(ctx context.Context, req MessageRequest) (int, error)
	DeleteMessage(ctx context.Context, chatID int64, messageID int) error
	GetStickerSet(ctx context.Context, name string) (*StickerSet, error)
}

// NewPackState guarda, por canal, a mensagem de espera do fluxo !newpack.
type NewPackState struct {
	mu      sync.Mutex
	waiting map[int64]int
}

// NewNewPackState cria o estado do fluxo.
func NewNewPackState() *NewPackState {
	return &NewPackState{waiting: map[int64]int{}}
}

func (s *NewPackState) set(channelID int64, messageID int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.waiting[channelID] = messageID
}

func (s *NewPackState) take(channelID int64) (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	id, ok := s.waiting[channelID]
	delete(s.waiting, channelID)
	return id, ok
}

var cmdNewPackRegex = regexp.MustCompile(`^[!/]newpack(?:\s|$)`)

// SpecialFlowsStage trata os fluxos especiais do canal (hoje: novo pack).
func SpecialFlowsStage(sender NewPackSender, state *NewPackState) Stage {
	return func(ctx *Context) error {
		handled, err := handleNewPack(ctx, sender, state)
		if err != nil {
			return err
		}
		if handled {
			ctx.Stop = true
			ctx.StopReason = "newpack"
		}
		return nil
	}
}

func handleNewPack(ctx *Context, sender NewPackSender, state *NewPackState) (bool, error) {
	ch := ctx.Channel
	if ch == nil {
		return false, nil
	}
	channelID := ctx.Post.ChatID

	// 1. Comando !newpack: pede o sticker e guarda a mensagem de espera.
	if ctx.Post.Text != "" && cmdNewPackRegex.MatchString(strings.TrimSpace(ctx.Post.Text)) {
		state.set(channelID, ctx.Post.MessageID)
		if err := sender.EditMessage(ctx.context(), EditMessageRequest{
			ChatID:    channelID,
			MessageID: ctx.Post.MessageID,
			Text:      "Envie-me um sticker do seu pack...",
		}); err != nil {
			return true, err
		}
		return true, nil
	}

	// 2. Sticker recebido: monta a mensagem do pack.
	if ctx.Post.Type != MessageTypeSticker {
		return false, nil
	}
	waitingID, ok := state.take(channelID)
	if !ok {
		return false, nil
	}

	setName := strings.TrimSpace(ctx.Post.StickerSetName)
	if setName == "" {
		_, err := sender.SendMessage(ctx.context(), MessageRequest{
			ChatID: channelID,
			Text:   "Sticker não faz parte de um pack público.",
		})
		return true, err
	}

	set, err := sender.GetStickerSet(ctx.context(), setName)
	if err != nil {
		return true, err
	}

	title := strings.TrimSpace(set.Title)
	if title == "" {
		title = "Meu Pack"
	}
	link := "https://t.me/addstickers/" + setName

	tpl := ch.NewPackCaption
	if strings.TrimSpace(tpl) == "" {
		tpl = "$titulo\n$link"
	}
	captionHTML := RenderNewPackHTML(renderNewPackTemplate(tpl, title, link, set.Count))

	disableLP := !ComputePermissions(ch, MessageTypeText).CanUseLinkPreview
	kb := &Keyboard{Rows: [][]KeyboardButton{{{Label: title, URL: link}}}}

	position := ch.NewPackPosition
	if position != "below" {
		position = "above"
	}

	if position == "below" {
		req := MessageRequest{ChatID: channelID, Text: captionHTML, DisableLinkPreview: disableLP}
		if ch.NewPackButtons {
			req.Keyboard = kb
		}
		if ch.NewPackReplyToSticker {
			req.ReplyToMessageID = ctx.Post.MessageID
		}
		if _, err := sender.SendMessage(ctx.context(), req); err != nil {
			return true, err
		}
		_ = sender.DeleteMessage(ctx.context(), channelID, waitingID)
	} else {
		req := EditMessageRequest{ChatID: channelID, MessageID: waitingID, Text: captionHTML, DisableLinkPreview: disableLP}
		if ch.NewPackButtons {
			req.Keyboard = kb
		}
		if err := sender.EditMessage(ctx.context(), req); err != nil {
			return true, err
		}
	}

	if ch.NewPackStickerButtons {
		_ = sender.EditReplyMarkup(ctx.context(), EditMarkupRequest{
			ChatID:    channelID,
			MessageID: ctx.Post.MessageID,
			Keyboard:  kb,
		})
	}

	if ch.Separator != nil {
		_ = sender.SendSeparator(ctx.context(), SeparatorRequest{ChatID: channelID, Separator: *ch.Separator})
	}
	return true, nil
}

func renderNewPackTemplate(tpl, title, link string, stickerCount int) string {
	count := fmt.Sprintf("%d", stickerCount)
	res := strings.ReplaceAll(tpl, "$titulo", title)
	res = strings.ReplaceAll(res, "$title", title)
	res = strings.ReplaceAll(res, "$name", title)
	res = strings.ReplaceAll(res, "$link", link)
	res = strings.ReplaceAll(res, "$count", count)
	res = strings.ReplaceAll(res, "$total", count)
	res = strings.ReplaceAll(res, "$stickers", count)
	return res
}

var (
	newPackLinkRegex   = regexp.MustCompile(`\[(.*?)\]\((.*?)\)`)
	newPackBoldRegex   = regexp.MustCompile(`\*([^\*\n]+)\*`)
	newPackItalicRegex = regexp.MustCompile(`_([^_\n]+)_`)
	newPackCodeRegex   = regexp.MustCompile("`([^`\\n]+)`")
)

// RenderNewPackHTML converte o template do pack em HTML do Telegram.
func RenderNewPackHTML(text string) string {
	if text == "" {
		return ""
	}

	res := html.EscapeString(text)
	var links []string
	res = newPackLinkRegex.ReplaceAllStringFunc(res, func(m string) string {
		matches := newPackLinkRegex.FindStringSubmatch(m)
		if len(matches) != 3 {
			return m
		}
		label := matches[1]
		url := strings.TrimSpace(matches[2])
		if url == "" {
			return m
		}
		if !strings.HasPrefix(url, "http://") && !strings.HasPrefix(url, "https://") && !strings.HasPrefix(url, "tg://") {
			url = "https://" + url
		}
		token := fmt.Sprintf("NEWPACKLINKTOKEN%d", len(links))
		links = append(links, fmt.Sprintf(`<a href="%s">%s</a>`, url, label))
		return token
	})

	res = newPackBoldRegex.ReplaceAllString(res, "<b>$1</b>")
	res = newPackItalicRegex.ReplaceAllString(res, "<i>$1</i>")
	res = newPackCodeRegex.ReplaceAllString(res, "<code>$1</code>")

	for i, link := range links {
		res = strings.ReplaceAll(res, fmt.Sprintf("NEWPACKLINKTOKEN%d", i), link)
	}
	return res
}
