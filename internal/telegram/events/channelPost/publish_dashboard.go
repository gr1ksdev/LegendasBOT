package channelpost

import (
	"context"
	"crypto/sha256"
	"encoding/base32"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"strings"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/pkg/errors"
	"github.com/mymmrac/telego"
)

// Ponte entre o payload da janela do "+" (PublishPostRequest) e os
// três destinos dele: publicar agora (publish.go), virar sessão do
// PostBuilder (código "@bot pb <id>") e virar snapshot agendado
// (executor do scheduler). A montagem é uma só para os três.

// PublishInputFromRequest converte o payload do compositor na
// entrada de montagem/envio. Row do extra vira PositionY; row
// ausente vira -1 (linha própria).
func PublishInputFromRequest(req coretypes.PublishPostRequest, media *PublishMedia) PublishInput {
	extras := make([]dbmodels.Button, 0, len(req.ExtraButtons))
	for _, b := range req.ExtraButtons {
		row := -1
		if b.Row != nil {
			row = *b.Row
		}
		extras = append(extras, dbmodels.Button{
			NameButton: strings.TrimSpace(b.NameButton),
			ButtonURL:  strings.TrimSpace(b.ButtonURL),
			Style:      b.Style,
			PositionY:  row,
		})
	}
	return PublishInput{
		Text:                     req.Text,
		UseChannelCaptionButtons: req.UseChannelCaptionButtons,
		UseChannelCaption:        req.UseChannelCaption,
		UseChannelButtons:        req.UseChannelButtons,
		ExtraButtons:             extras,
		ReactionsEnabled:         req.ReactionsEnabled,
		Reactions:                req.Reactions,
		Media:                    media,
	}
}

// NormalizedRequest valida o payload (mesmas regras da publicação)
// e devolve a forma canônica: URLs de extras normalizadas
// (@username -> t.me), espaços aparados, flags resolvidos. É a
// forma que entra no hash do código PostBuilder e no snapshot.
func NormalizedRequest(req coretypes.PublishPostRequest, media *PublishMedia) (coretypes.PublishPostRequest, error) {
	for _, b := range req.ExtraButtons {
		if b.Row != nil && *b.Row < 0 {
			return req, errors.BadRequest("Linha de botão extra inválida")
		}
	}
	input := PublishInputFromRequest(req, media)
	if err := ValidatePublishInput(input); err != nil {
		return req, err
	}
	// ValidatePublishInput normaliza as URLs no lugar.
	for i := range req.ExtraButtons {
		req.ExtraButtons[i].ButtonURL = input.ExtraButtons[i].ButtonURL
	}
	return req.Normalized(), nil
}

// BuildPostBuilderState congela o post do compositor numa sessão do
// PostBuilder: texto no Body, legenda do canal (se ligada) no
// Footer — a concatenação Título/Corpo/Rodapé do inline reproduz
// texto + linha em branco + legenda, igual à publicação direta —,
// botões do canal achatados da grade (linhas por Y, ordem X) seguidos
// dos extras nas linhas deles, e as reações escolhidas.
func BuildPostBuilderState(channel *dbmodels.Channel, req coretypes.PublishPostRequest, mediaType, mediaFileID string) cache.PostBuilderState {
	state := cache.PostBuilderState{
		MediaType:   mediaType,
		MediaFileID: mediaFileID,
		Body:        strings.TrimSpace(req.Text),
		Step:        "menu",
	}
	if req.EffectiveUseChannelCaption() && channel != nil && channel.DefaultCaption != nil {
		footer := channel.DefaultCaption.Caption
		if state.Body == "" {
			footer = strings.TrimLeft(footer, "\n")
		}
		state.Footer = footer
	}

	var buttons []cache.PostBuilderButton
	nextRow := 0
	channelRowYs := []int{}
	if req.EffectiveUseChannelButtons() && channel != nil {
		channelButtons := append([]dbmodels.Button(nil), channel.Buttons...)
		sort.SliceStable(channelButtons, func(i, j int) bool {
			if channelButtons[i].PositionY != channelButtons[j].PositionY {
				return channelButtons[i].PositionY < channelButtons[j].PositionY
			}
			return channelButtons[i].PositionX < channelButtons[j].PositionX
		})
		// Comprime os Y da grade em linhas 0,1,2... na ordem.
		rowByY := map[int]int{}
		for _, b := range channelButtons {
			row, ok := rowByY[b.PositionY]
			if !ok {
				row = nextRow
				rowByY[b.PositionY] = row
				channelRowYs = append(channelRowYs, b.PositionY)
				nextRow++
			}
			r := row
			buttons = append(buttons, cache.PostBuilderButton{
				Text: b.NameButton, URL: b.ButtonURL, Style: b.Style, Row: &r,
			})
		}
	}
	maxExtraRow := -1
	for _, b := range req.ExtraButtons {
		if b.Row != nil && *b.Row > maxExtraRow {
			maxExtraRow = *b.Row
		}
	}
	nextOwnRow := nextRow + maxExtraRow + 1
	for _, b := range req.ExtraButtons {
		row := nextOwnRow
		if b.Row != nil {
			row = nextRow + *b.Row
		} else {
			nextOwnRow++
		}
		r := row
		buttons = append(buttons, cache.PostBuilderButton{
			Text: strings.TrimSpace(b.NameButton), URL: b.ButtonURL, Style: b.Style, Row: &r,
		})
	}
	state.Buttons = buttons

	if req.ReactionsEnabled && len(req.Reactions) > 0 {
		reactions := make([]string, 0, len(req.Reactions))
		for _, reaction := range req.Reactions {
			if emoji := strings.TrimSpace(reaction); emoji != "" {
				reactions = append(reactions, emoji)
			}
		}
		state.Reactions = strings.Join(reactions, ",")
		// Com botões do canal, a tira entra na posição salva do
		// canal entre as linhas dele (índice comprimido: quantas
		// linhas do canal ficam acima da tira; extras depois).
		// Sem botões do canal, ReactionRow nil = embaixo de tudo.
		if req.EffectiveUseChannelButtons() && channel != nil && len(reactions) > 0 {
			pos := channel.ReactionPosition
			insert := 0
			for _, y := range channelRowYs {
				if y < pos {
					insert++
				}
			}
			state.ReactionRow = &insert
		}
	}
	return state
}

// DeterministicPostBuilderSessionID deriva o id da sessão do
// conteúdo: mesmo post (payload normalizado + usuário + canal +
// mídia) gera o mesmo código; qualquer alteração gera código novo.
// O prefixo "d" + 16 chars base32 (80 bits; os 10 antigos eram 50
// e o código é bearer no inline). mediaKey é
// o hash do arquivo enviado (upload) ou o file_id, nunca o
// file_id de um upload novo — ele muda a cada envio e quebraria a
// estabilidade do código.
func DeterministicPostBuilderSessionID(userID, channelID int64, req coretypes.PublishPostRequest, mediaType, mediaKey, channelMaterial string) string {
	canonical, _ := json.Marshal(struct {
		UserID    int64                        `json:"userId"`
		ChannelID int64                        `json:"channelId"`
		Payload   coretypes.PublishPostRequest `json:"payload"`
		MediaType string                       `json:"mediaType,omitempty"`
		MediaKey  string                       `json:"mediaKey,omitempty"`
		Channel   string                       `json:"channel,omitempty"`
	}{userID, channelID, req.Normalized(), mediaType, mediaKey, channelMaterial})
	sum := sha256.Sum256(canonical)
	encoded := base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:])
	return "d" + strings.ToLower(encoded[:16])
}

// ChannelMaterialForPostBuilder é a parte do canal que entra
// congelada na sessão (legenda e/ou botões, conforme os flags):
// entra no hash para mudar a legenda/botões do canal gerar código
// novo, já que o post resultante mudou.
func ChannelMaterialForPostBuilder(channel *dbmodels.Channel, req coretypes.PublishPostRequest) string {
	if channel == nil {
		return ""
	}
	var sb strings.Builder
	if req.EffectiveUseChannelCaption() && channel.DefaultCaption != nil {
		sb.WriteString("caption:")
		sb.WriteString(channel.DefaultCaption.Caption)
		sb.WriteString("\n")
	}
	if req.EffectiveUseChannelButtons() {
		buttons := append([]dbmodels.Button(nil), channel.Buttons...)
		sort.SliceStable(buttons, func(i, j int) bool {
			if buttons[i].PositionY != buttons[j].PositionY {
				return buttons[i].PositionY < buttons[j].PositionY
			}
			return buttons[i].PositionX < buttons[j].PositionX
		})
		for _, b := range buttons {
			fmt.Fprintf(&sb, "button:%d,%d,%s,%s,%s\n", b.PositionY, b.PositionX, b.NameButton, b.ButtonURL, b.Style)
		}
		if req.ReactionsEnabled && len(req.Reactions) > 0 {
			fmt.Fprintf(&sb, "reactionPosition:%d\n", channel.ReactionPosition)
		}
	}
	return sb.String()
}

// MediaStager é o subconjunto do bot para obter file_id de upload.
type MediaStager interface {
	SendPhoto(ctx context.Context, params *telego.SendPhotoParams) (*telego.Message, error)
	SendVideo(ctx context.Context, params *telego.SendVideoParams) (*telego.Message, error)
	SendDocument(ctx context.Context, params *telego.SendDocumentParams) (*telego.Message, error)
	DeleteMessage(ctx context.Context, params *telego.DeleteMessageParams) error
}

// ErrMediaStagingFailed é o erro legível quando não dá para obter
// o file_id da mídia (tipicamente o usuário nunca abriu o bot).
var ErrMediaStagingFailed = errors.BadRequest(
	"Não consegui preparar a mídia: abra o bot no Telegram, envie /start e tente de novo")

// StageMediaFileID obtém o file_id de um upload enviando o arquivo
// ao chat privado do próprio usuário e apagando a mensagem em
// seguida. Não há canal de storage configurado no sistema, e
// enviar ao canal de destino publicaria antes da hora; o chat do
// dono é o único destino seguro (a mensagem some logo depois, mas
// pode gerar notificação). Se o usuário nunca iniciou o bot, o
// Telegram recusa e devolvemos ErrMediaStagingFailed.
func StageMediaFileID(ctx context.Context, bot MediaStager, userID int64, media *PublishMedia) (string, error) {
	if media == nil || media.Reader == nil {
		return "", errors.BadRequest("Arquivo de mídia vazio")
	}
	chatID := telego.ChatID{ID: userID}
	file := telego.InputFile{File: namedReader{name: media.Filename, Reader: media.Reader}}

	var msg *telego.Message
	var err error
	switch media.Kind {
	case "photo":
		msg, err = bot.SendPhoto(ctx, &telego.SendPhotoParams{ChatID: chatID, Photo: file})
	case "video":
		msg, err = bot.SendVideo(ctx, &telego.SendVideoParams{ChatID: chatID, Video: file})
	case "document":
		msg, err = bot.SendDocument(ctx, &telego.SendDocumentParams{ChatID: chatID, Document: file})
	default:
		return "", errors.BadRequest("Tipo de mídia não suportado")
	}
	if err != nil || msg == nil {
		return "", &errors.AppError{
			Code:    ErrMediaStagingFailed.Code,
			Message: ErrMediaStagingFailed.Message,
			Cause:   err,
		}
	}

	fileID := MessageMediaFileID(msg, media.Kind)
	// Apaga a mensagem de staging; se falhar, ela fica no chat do
	// próprio usuário (não vaza para terceiros) e só logamos fora.
	_ = bot.DeleteMessage(ctx, &telego.DeleteMessageParams{ChatID: chatID, MessageID: msg.MessageID})
	if fileID == "" {
		return "", ErrMediaStagingFailed
	}
	return fileID, nil
}

// MessageMediaFileID extrai o file_id da mídia de uma mensagem
// enviada (foto: o maior tamanho, último da lista).
func MessageMediaFileID(msg *telego.Message, kind string) string {
	if msg == nil {
		return ""
	}
	switch kind {
	case "photo":
		if len(msg.Photo) > 0 {
			return msg.Photo[len(msg.Photo)-1].FileID
		}
	case "video":
		if msg.Video != nil {
			return msg.Video.FileID
		}
	case "document":
		if msg.Document != nil {
			return msg.Document.FileID
		}
	}
	return ""
}

// PublishDashboardSnapshot publica um snapshot agendado pela mesma
// montagem da janela do "+": legenda/botões do canal são lidos do
// canal na hora do envio (flags do snapshot), extras/reações/
// texto/mídia são os congelados.
func PublishDashboardSnapshot(ctx context.Context, sender PostSender, channel *dbmodels.Channel, snap coretypes.DashboardPostSnapshot) (int, error) {
	input := PublishInputFromRequest(snap.PublishPostRequest, nil)
	input.MediaFileID = snap.MediaFileID
	input.MediaKind = snap.MediaType
	return Publish(ctx, sender, channel, input)
}

// PostBuilderStateMatches confere se a sessão existente é mesmo o
// post esperado antes de renovar o TTL e devolver o código: sem
// isso, colisão/adulteração da chave fazia o código apontar para
// outro post. MediaFileID é ignorado quando há mídia (o file_id
// do staging anterior é reaproveitado), mas precisa existir.
func PostBuilderStateMatches(existing *cache.PostBuilderState, expected cache.PostBuilderState) bool {
	if existing == nil {
		return false
	}
	if expected.OwnerID != 0 && existing.OwnerID != expected.OwnerID {
		return false
	}
	if expected.ChannelID != 0 && existing.ChannelID != expected.ChannelID {
		return false
	}
	if existing.MediaType != expected.MediaType {
		return false
	}
	if expected.MediaType != "" && existing.MediaFileID == "" {
		return false
	}
	if expected.MediaType == "" && existing.MediaFileID != "" {
		return false
	}
	if existing.Title != expected.Title || existing.Body != expected.Body ||
		existing.Footer != expected.Footer || existing.Reactions != expected.Reactions {
		return false
	}
	if (existing.ReactionRow == nil) != (expected.ReactionRow == nil) {
		return false
	}
	if existing.ReactionRow != nil && *existing.ReactionRow != *expected.ReactionRow {
		return false
	}
	return reflect.DeepEqual(existing.Buttons, expected.Buttons)
}
