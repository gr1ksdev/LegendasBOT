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
	// UseChannelCaption/UseChannelButtons, quando não-nil, refinam
	// o combinado acima (legenda e botões separados).
	UseChannelCaption *bool
	UseChannelButtons *bool
	// ExtraButtons são botões só desse post, depois das linhas dos
	// botões do canal. PositionY carrega a linha pedida (row do
	// payload, 0-based entre os extras); PositionY < 0 = sem linha
	// pedida, cada um na sua (compatível com o payload antigo).
	ExtraButtons []dbmodels.Button
	// ReactionsEnabled/Reactions: linha de botões só de emoji
	// (vote:), até MaxPublishReactions.
	ReactionsEnabled bool
	Reactions        []string
	Media            *PublishMedia
	// MediaFileID/MediaKind: mídia já no Telegram (snapshot
	// agendado), alternativa ao upload em Media. Kind é
	// "photo", "video" ou "document".
	MediaFileID string
	MediaKind   string
}

func (input PublishInput) useChannelCaption() bool {
	if input.UseChannelCaption != nil {
		return *input.UseChannelCaption
	}
	return input.UseChannelCaptionButtons
}

func (input PublishInput) useChannelButtons() bool {
	if input.UseChannelButtons != nil {
		return *input.UseChannelButtons
	}
	return input.UseChannelCaptionButtons
}

func (input PublishInput) hasMedia() bool {
	return input.Media != nil || input.MediaFileID != ""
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
	if strings.TrimSpace(input.Text) == "" && !input.hasMedia() {
		return errors.BadRequest("Escreva um texto ou anexe uma mídia para publicar")
	}
	if len(input.ExtraButtons) > MaxPublishExtraButtons {
		return errors.BadRequest(fmt.Sprintf("Máximo de %d botões extras por post", MaxPublishExtraButtons))
	}
	perRow := map[int]int{}
	for i := range input.ExtraButtons {
		b := &input.ExtraButtons[i]
		if strings.TrimSpace(b.NameButton) == "" {
			return errors.BadRequest("Todo botão extra precisa de um nome")
		}
		if utf8.RuneCountInString(b.NameButton) > 64 {
			return errors.BadRequest("Nome de botão extra muito longo")
		}
		// @username válido vira https://t.me/username aqui, para o
		// teclado e o snapshot já saírem normalizados.
		normalizedURL, ok := utils.NormalizeButtonURL(b.ButtonURL)
		if !ok {
			return errors.BadRequest(fmt.Sprintf("URL inválida no botão extra %q", b.NameButton))
		}
		b.ButtonURL = normalizedURL
		switch b.Style {
		case "", "primary", "success", "danger":
		default:
			return errors.BadRequest("Cor de botão extra inválida")
		}
		if b.PositionY >= 0 {
			if b.PositionY > MaxPublishExtraButtons {
				return errors.BadRequest("Linha de botão extra inválida")
			}
			perRow[b.PositionY]++
			if perRow[b.PositionY] > 8 {
				return errors.BadRequest("Máximo de 8 botões extras por linha")
			}
		}
	}
	if input.ReactionsEnabled && len(input.Reactions) > MaxPublishReactions {
		return errors.BadRequest(fmt.Sprintf("Máximo de %d reações por post", MaxPublishReactions))
	}
	for _, r := range input.Reactions {
		emoji := strings.TrimSpace(r)
		// callback_data "vote:"+emoji tem teto de 64 bytes no Telegram.
		if emoji == "" || strings.Contains(emoji, ",") || utf8.RuneCountInString(emoji) > 16 || len("vote:"+emoji) > 64 {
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
	} else if input.MediaFileID != "" {
		switch input.MediaKind {
		case "photo", "video", "document":
		default:
			return errors.BadRequest("Tipo de mídia não suportado")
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
	if input.useChannelCaption() && channel != nil && channel.DefaultCaption != nil {
		dbCaption = DetectParseMode(channel.DefaultCaption.Caption)
	}
	if formattedBase == "" && dbCaption != "" {
		// Sem texto do usuário, a legenda não começa com \n solto
		// (mesmo cuidado do StageTransform).
		dbCaption = strings.TrimLeft(dbCaption, "\n")
	}
	text := composeMessage(formattedBase, dbCaption, "\n\n", "append")

	// Botões: os do canal na grade deles (ordenados y/x) + extras
	// depois da última linha ocupada, agrupados pela linha pedida
	// (PositionY = row do payload; < 0 = linha própria, depois das
	// linhas explícitas). Dentro da linha vale a ordem do array.
	var buttons []dbmodels.Button
	maxRow := -1
	if input.useChannelButtons() && channel != nil {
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
	extrasBase := maxRow + 1
	maxExtraRow := -1
	for _, extra := range input.ExtraButtons {
		if extra.PositionY > maxExtraRow {
			maxExtraRow = extra.PositionY
		}
	}
	nextOwnRow := maxExtraRow + 1
	perRowCount := map[int]int{}
	lastRow := maxRow
	for _, extra := range input.ExtraButtons {
		row := extra.PositionY
		if row < 0 {
			row = nextOwnRow
			nextOwnRow++
		}
		extra.PositionX = perRowCount[row]
		perRowCount[row]++
		extra.PositionY = extrasBase + row
		if extra.PositionY > lastRow {
			lastRow = extra.PositionY
		}
		buttons = append(buttons, extra)
	}
	// Teclado monta por linha crescente; ordenar os extras pela
	// linha final mantém a ordem do array dentro de cada linha.
	sort.SliceStable(buttons, func(i, j int) bool {
		return buttons[i].PositionY < buttons[j].PositionY
	})

	// Canal sintético para o CreateInlineKeyboardTelego: reações
	// escolhidas aqui (não as salvas) e permissões liberadas, pois
	// a escolha foi explícita na confirmação. Com os botões do
	// canal ligados, a tira de reações entra na posição salva do
	// canal (ReactionPosition) entre as linhas dele — extras vêm
	// depois das linhas do canal, então a posição é limitada ao
	// início dos extras. Sem botões do canal, reações embaixo de
	// tudo, como antes.
	synthetic := &dbmodels.Channel{ID: channelID(channel)}
	if input.ReactionsEnabled && len(input.Reactions) > 0 {
		reactions := make([]string, 0, len(input.Reactions))
		for _, r := range input.Reactions {
			if emoji := strings.TrimSpace(r); emoji != "" {
				reactions = append(reactions, emoji)
			}
		}
		synthetic.Reactions = strings.Join(reactions, ",")
		if input.useChannelButtons() && channel != nil {
			pos := channel.ReactionPosition
			if pos < 0 {
				pos = 0
			}
			if pos > extrasBase {
				pos = extrasBase
			}
			synthetic.ReactionPosition = pos
		} else {
			synthetic.ReactionPosition = lastRow + 1
		}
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
	kind := input.MediaKind
	if input.Media != nil {
		kind = input.Media.Kind
	}
	switch kind {
	case "photo":
		return MessageTypePhoto
	case "video":
		return MessageTypeVideo
	case "document":
		return MessageTypeDocument
	default:
		return MessageTypeText
	}
}

// ValidatePublishTextLength confere o teto do Telegram para o
// texto já montado (4096 sem mídia, 1024 de caption com mídia),
// contando caracteres VISÍVEIS (o Telegram conta depois do parse
// de entidades; contar tags recusava post válido). Usado também
// antes de agendar/salvar sessão, para não guardar post que nunca
// vai conseguir sair — inclusive snapshot do scheduler, cuja
// legenda do canal é resolvida na hora do envio.
func ValidatePublishTextLength(text string, hasMedia bool) error {
	limit := maxPublishTextRunes
	if hasMedia {
		limit = maxPublishCaptionRunes
	}
	if utils.VisibleRunes(text) > limit {
		if hasMedia {
			return errors.BadRequest(fmt.Sprintf("Texto + legenda passam de %d caracteres, o teto da legenda de mídia no Telegram", limit))
		}
		return errors.BadRequest(fmt.Sprintf("Texto + legenda passam de %d caracteres, o teto de mensagem do Telegram", limit))
	}
	return nil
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
	if err := ValidatePublishTextLength(text, input.hasMedia()); err != nil {
		return 0, err
	}

	chatID := telego.ChatID{ID: channel.ID}
	var msg *telego.Message
	var err error

	if !input.hasMedia() {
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
		kind := input.MediaKind
		file := telego.InputFile{FileID: input.MediaFileID}
		if input.Media != nil {
			kind = input.Media.Kind
			file = telego.InputFile{File: namedReader{name: input.Media.Filename, Reader: input.Media.Reader}}
		}
		switch kind {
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
