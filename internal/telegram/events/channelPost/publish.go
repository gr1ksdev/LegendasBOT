package channelpost

import (
	"context"
	"fmt"
	"io"
	"sort"
	"strings"
	"unicode/utf8"

	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/mymmrac/telego"
)

// Publicação direta no canal a partir da dashboard (janela do "+").
// Monta a mensagem com as mesmas regras do pipeline de channelPost:
// legenda padrão via DetectParseMode + composeMessage e teclado via
// CreateInlineKeyboardTelego (grade x/y, cores e linha de reações
// vote:). A diferença é que aqui as escolhas são explícitas do dono
// no compositor — legenda/botões do canal ligáveis, botões extras só
// desse post e reações editáveis — então as permissões por tipo de
// mensagem (que existem para posts que chegam no canal) não barram
// o que o dono acabou de confirmar na tela.

const (
	// Tetos do Telegram: mensagem de texto e caption de mídia.
	maxPublishTextRunes    = 4096
	maxPublishCaptionRunes = 1024
	// Limites do compositor: generosos para uso legítimo, baixos o
	// bastante para o teclado não virar paredão nem quebrar o envio.
	MaxPublishExtraButtons = 20
	MaxPublishReactions    = 5
)

// PublishMedia é a mídia enviada por upload (um arquivo por post).
type PublishMedia struct {
	// Kind: "photo", "video" ou "document".
	Kind     string
	Filename string
	Reader   io.Reader
}

// PublishInput são as escolhas do compositor da dashboard.
type PublishInput struct {
	Text string
	// UseChannelCaptionButtons liga a legenda padrão e os botões
	// configurados do canal. Desligado, o post sai cru (só texto/
	// mídia + extras/reações escolhidos aqui).
	UseChannelCaptionButtons bool
	// ExtraButtons são botões só desse post, um por linha, depois
	// das linhas dos botões do canal.
	ExtraButtons []dbmodels.Button
	// ReactionsEnabled/Reactions: linha de botões só de emoji
	// (vote:), até MaxPublishReactions.
	ReactionsEnabled bool
	Reactions        []string
	Media            *PublishMedia
}

// PostSender é o subconjunto do bot usado para publicar; o
// *telego.Bot real satisfaz e os testes usam um fake.
type PostSender interface {
	SendMessage(ctx context.Context, params *telego.SendMessageParams) (*telego.Message, error)
	SendPhoto(ctx context.Context, params *telego.SendPhotoParams) (*telego.Message, error)
	SendVideo(ctx context.Context, params *telego.SendVideoParams) (*telego.Message, error)
	SendDocument(ctx context.Context, params *telego.SendDocumentParams) (*telego.Message, error)
}

// EnsureCanPublish barra quem não é dono do canal (admin/owner do
// sistema têm passe livre, mesma regra do AuthorizeChannel).
func EnsureCanPublish(channel *dbmodels.Channel, userID int64, privileged bool) error {
	if channel == nil {
		return errors.ErrNotFound
	}
	if !privileged && channel.OwnerID != userID {
		return errors.ErrForbidden
	}
	return nil
}

// ValidatePublishInput confere as escolhas antes de montar/enviar,
// com mensagens claras para a dashboard mostrar no toast.
func ValidatePublishInput(input PublishInput) error {
	if strings.TrimSpace(input.Text) == "" && input.Media == nil {
		return errors.BadRequest("Escreva um texto ou anexe uma mídia para publicar")
	}
	if len(input.ExtraButtons) > MaxPublishExtraButtons {
		return errors.BadRequest(fmt.Sprintf("Máximo de %d botões extras por post", MaxPublishExtraButtons))
	}
	for _, b := range input.ExtraButtons {
		if strings.TrimSpace(b.NameButton) == "" {
			return errors.BadRequest("Todo botão extra precisa de um nome")
		}
		if utf8.RuneCountInString(b.NameButton) > 64 {
			return errors.BadRequest("Nome de botão extra muito longo")
		}
		if !utils.IsValidButtonURL(utils.NormalizeTelegramURL(b.ButtonURL)) {
			return errors.BadRequest(fmt.Sprintf("URL inválida no botão extra %q", b.NameButton))
		}
		switch b.Style {
		case "", "primary", "success", "danger":
		default:
			return errors.BadRequest("Cor de botão extra inválida")
		}
	}
	if input.ReactionsEnabled && len(input.Reactions) > MaxPublishReactions {
		return errors.BadRequest(fmt.Sprintf("Máximo de %d reações por post", MaxPublishReactions))
	}
	for _, r := range input.Reactions {
		emoji := strings.TrimSpace(r)
		if emoji == "" || strings.Contains(emoji, ",") || utf8.RuneCountInString(emoji) > 16 {
			return errors.BadRequest("Reação inválida: use um emoji por botão")
		}
	}
	if input.Media != nil {
		switch input.Media.Kind {
		case "photo", "video", "document":
		default:
			return errors.BadRequest("Tipo de mídia não suportado")
		}
		if input.Media.Reader == nil {
			return errors.BadRequest("Arquivo de mídia vazio")
		}
	}
	return nil
}

// BuildPublishMessage monta texto final (HTML) e teclado do post,
// sem enviar. É a mesma composição que a confirmação da dashboard
// representa: texto, linha em branco, conteúdo da legenda do canal.
func BuildPublishMessage(channel *dbmodels.Channel, input PublishInput) (string, *telego.InlineKeyboardMarkup) {
	formattedBase := DetectParseMode(strings.TrimSpace(input.Text))

	dbCaption := ""
	if input.UseChannelCaptionButtons && channel != nil && channel.DefaultCaption != nil {
		dbCaption = DetectParseMode(channel.DefaultCaption.Caption)
	}
	if formattedBase == "" && dbCaption != "" {
		// Sem texto do usuário, a legenda não começa com \n solto
		// (mesmo cuidado do StageTransform).
		dbCaption = strings.TrimLeft(dbCaption, "\n")
	}
	text := composeMessage(formattedBase, dbCaption, "\n\n", "append")

	// Botões: os do canal na grade deles (ordenados y/x) + extras
	// um por linha depois da última linha ocupada.
	var buttons []dbmodels.Button
	maxRow := -1
	if input.UseChannelCaptionButtons && channel != nil {
		buttons = append(buttons, channel.Buttons...)
		sort.SliceStable(buttons, func(i, j int) bool {
			if buttons[i].PositionY != buttons[j].PositionY {
				return buttons[i].PositionY < buttons[j].PositionY
			}
			return buttons[i].PositionX < buttons[j].PositionX
		})
		for _, b := range buttons {
			if b.PositionY > maxRow {
				maxRow = b.PositionY
			}
		}
	}
	for i, extra := range input.ExtraButtons {
		extra.PositionX = 0
		extra.PositionY = maxRow + 1 + i
		buttons = append(buttons, extra)
	}
	lastRow := maxRow + len(input.ExtraButtons)

	// Canal sintético para o CreateInlineKeyboardTelego: reações
	// escolhidas aqui (não as salvas) e permissões liberadas, pois
	// a escolha foi explícita na confirmação. A linha de reações
	// vai depois de todas as linhas de botões.
	synthetic := &dbmodels.Channel{ID: channelID(channel)}
	if input.ReactionsEnabled && len(input.Reactions) > 0 {
		reactions := make([]string, 0, len(input.Reactions))
		for _, r := range input.Reactions {
			if emoji := strings.TrimSpace(r); emoji != "" {
				reactions = append(reactions, emoji)
			}
		}
		synthetic.Reactions = strings.Join(reactions, ",")
		synthetic.ReactionPosition = lastRow + 1
	}
	synthetic.DefaultCaption = &dbmodels.DefaultCaption{
		MessagePermission: &dbmodels.MessagePermission{
			LinkPreview: true, Message: true, Audio: true, Video: true,
			Photo: true, Document: true, Sticker: true, GIF: true, Reactions: true,
		},
		ButtonsPermission: &dbmodels.ButtonsPermission{
			Message: true, Audio: true, Video: true, Photo: true,
			Document: true, Sticker: true, GIF: true,
		},
	}

	keyboard := CreateInlineKeyboardTelego(buttons, nil, synthetic, messageTypeFor(input))
	return text, keyboard
}

func channelID(channel *dbmodels.Channel) int64 {
	if channel == nil {
		return 0
	}
	return channel.ID
}

func messageTypeFor(input PublishInput) MessageType {
	if input.Media == nil {
		return MessageTypeText
	}
	switch input.Media.Kind {
	case "photo":
		return MessageTypePhoto
	case "video":
		return MessageTypeVideo
	default:
		return MessageTypeDocument
	}
}

// Publish valida, monta e envia o post pelo bot. Devolve o
// message_id criado no canal.
func Publish(ctx context.Context, sender PostSender, channel *dbmodels.Channel, input PublishInput) (int, error) {
	if channel == nil {
		return 0, errors.ErrNotFound
	}
	if err := ValidatePublishInput(input); err != nil {
		return 0, err
	}

	text, keyboard := BuildPublishMessage(channel, input)

	limit := maxPublishTextRunes
	if input.Media != nil {
		limit = maxPublishCaptionRunes
	}
	if utf8.RuneCountInString(text) > limit {
		if input.Media != nil {
			return 0, errors.BadRequest(fmt.Sprintf("Texto + legenda passam de %d caracteres, o teto da legenda de mídia no Telegram", limit))
		}
		return 0, errors.BadRequest(fmt.Sprintf("Texto + legenda passam de %d caracteres, o teto de mensagem do Telegram", limit))
	}

	chatID := telego.ChatID{ID: channel.ID}
	var msg *telego.Message
	var err error

	if input.Media == nil {
		params := &telego.SendMessageParams{
			ChatID:    chatID,
			Text:      text,
			ParseMode: telego.ModeHTML,
		}
		if keyboard != nil {
			params.ReplyMarkup = keyboard
		}
		msg, err = sender.SendMessage(ctx, params)
	} else {
		file := telego.InputFile{File: namedReader{name: input.Media.Filename, Reader: input.Media.Reader}}
		switch input.Media.Kind {
		case "photo":
			params := &telego.SendPhotoParams{
				ChatID: chatID, Photo: file, Caption: text, ParseMode: telego.ModeHTML,
			}
			if keyboard != nil {
				params.ReplyMarkup = keyboard
			}
			msg, err = sender.SendPhoto(ctx, params)
		case "video":
			params := &telego.SendVideoParams{
				ChatID: chatID, Video: file, Caption: text, ParseMode: telego.ModeHTML,
			}
			if keyboard != nil {
				params.ReplyMarkup = keyboard
			}
			msg, err = sender.SendVideo(ctx, params)
		default:
			params := &telego.SendDocumentParams{
				ChatID: chatID, Document: file, Caption: text, ParseMode: telego.ModeHTML,
			}
			if keyboard != nil {
				params.ReplyMarkup = keyboard
			}
			msg, err = sender.SendDocument(ctx, params)
		}
	}
	if err != nil {
		return 0, err
	}
	if msg == nil {
		return 0, fmt.Errorf("telegram não devolveu a mensagem publicada")
	}
	return msg.MessageID, nil
}

// namedReader adapta o upload (multipart) ao telegoapi.NamedReader.
type namedReader struct {
	name string
	io.Reader
}

func (n namedReader) Name() string {
	if n.name == "" {
		return "arquivo"
	}
	return n.name
}
