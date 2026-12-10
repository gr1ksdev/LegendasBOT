// Package channels carrega a configuração de canais do banco.
package channels

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/leirbagxis/FreddyBot/v3/internal/domains/channelpost"
	channelsdb "github.com/leirbagxis/FreddyBot/v3/internal/domains/channels/db"
)

// Repository implementa channelpost.ChannelProvider sobre as queries sqlc.
type Repository struct {
	q *channelsdb.Queries
}

// New cria o repositório a partir de um pool/tx do pgx.
func New(dbtx channelsdb.DBTX) *Repository {
	return &Repository{q: channelsdb.New(dbtx)}
}

var _ channelpost.ChannelProvider = (*Repository)(nil)

// GetChannel monta o agregado do canal: settings, legenda padrão com
// permissões, legendas customizadas com botões, botões default, separador e
// blacklist do dono. Retorna nil quando o canal não existe.
func (r *Repository) GetChannel(ctx context.Context, id int64) (*channelpost.Channel, error) {
	row, err := r.q.GetChannel(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}

	ch := &channelpost.Channel{ID: row.ID, Title: row.Title, OwnerID: row.OwnerID}

	ch.NewPackButtons = true
	ch.NewPackStickerButtons = true
	ch.NewPackPosition = "above"

	settings, err := r.q.GetChannelSettings(ctx, id)
	switch {
	case err == nil:
		ch.DynamicLinks = settings.DynamicLinks
		ch.DLBotButtons = settings.DlBotButtons
		ch.DLBotCaptions = settings.DlBotCaptions
		ch.DLBotReactions = settings.DlBotReactions
		ch.Reactions = parseStringList(settings.BotReactions)
		ch.ReactionPosition = int(settings.BotReactionsPosition)
		ch.NativeReactionsEnabled = settings.NativeReactionsEnabled
		ch.NativeReactionMode = settings.NativeReactionMode
		ch.NativeReactions = parseStringList(settings.NativeReactions)
		ch.NewPackCaption = settings.NewPackCaption.String
		ch.NewPackButtons = settings.NewPackButtons
		ch.NewPackStickerButtons = settings.NewPackStickerButtons
		ch.NewPackPosition = settings.NewPackPosition
		ch.NewPackReplyToSticker = settings.NewPackReplySticker
	case !errors.Is(err, sql.ErrNoRows):
		return nil, err
	}

	if blacklisted, err := r.q.IsUserBlacklisted(ctx, row.OwnerID); err == nil {
		ch.OwnerBlacklisted = blacklisted
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	var (
		captionIDs       []uuid.UUID
		defaultCaptionID uuid.UUID
	)

	if caption, err := r.q.GetDefaultCaption(ctx, id); err == nil {
		defaultCaptionID = caption.ID
		captionIDs = append(captionIDs, caption.ID)
		ch.DefaultCaption = &channelpost.Caption{
			Text:         caption.Text,
			EntitiesJSON: string(caption.Entities),
			UseEntities:  caption.UseEntities,
			LinkPreview:  caption.LinkPreview,
		}

		if perm, err := r.q.GetMessagePermissions(ctx, caption.ID); err == nil {
			ch.MessagePermissions = &channelpost.MessagePermissions{
				LinkPreview: perm.LinkPreview, Message: perm.Message, Audio: perm.Audio,
				Video: perm.Video, Photo: perm.Photo, Document: perm.Document,
				Sticker: perm.Sticker, GIF: perm.Gif, Reactions: perm.Reactions,
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}

		if perm, err := r.q.GetButtonPermissions(ctx, caption.ID); err == nil {
			ch.ButtonPermissions = &channelpost.ButtonPermissions{
				Message: perm.Message, Audio: perm.Audio, Video: perm.Video,
				Photo: perm.Photo, Document: perm.Document, Sticker: perm.Sticker, GIF: perm.Gif,
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return nil, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	custom, err := r.q.ListCustomCaptions(ctx, id)
	if err != nil {
		return nil, err
	}
	customIndex := map[uuid.UUID]int{}
	for _, cc := range custom {
		ch.CustomCaptions = append(ch.CustomCaptions, channelpost.Caption{
			Code:         cc.Code.String,
			Text:         cc.Text,
			EntitiesJSON: string(cc.Entities),
			UseEntities:  cc.UseEntities,
			LinkPreview:  cc.LinkPreview,
		})
		customIndex[cc.ID] = len(ch.CustomCaptions) - 1
		captionIDs = append(captionIDs, cc.ID)
	}

	if len(captionIDs) > 0 {
		buttons, err := r.q.ListCaptionButtons(ctx, captionIDs)
		if err != nil {
			return nil, err
		}
		for _, b := range buttons {
			btn := channelpost.Button{
				ID:    b.ID.String(),
				Label: b.Label,
				URL:   b.Url,
				Style: b.Style.String,
				Row:   int(b.Row),
				Col:   int(b.Col),
			}
			if ch.DefaultCaption != nil && b.CaptionID == defaultCaptionID {
				ch.Buttons = append(ch.Buttons, btn)
				ch.DefaultCaption.Buttons = append(ch.DefaultCaption.Buttons, btn)
			}
			if idx, ok := customIndex[b.CaptionID]; ok {
				ch.CustomCaptions[idx].Buttons = append(ch.CustomCaptions[idx].Buttons, btn)
			}
		}
	}

	if sep, err := r.q.GetSeparator(ctx, id); err == nil {
		ch.Separator = &channelpost.Separator{
			Type:          sep.Type,
			StickerFileID: sep.StickerFileID.String,
			EmojiText:     sep.EmojiText.String,
			EmojiID:       sep.EmojiID.String,
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	return ch, nil
}

// GetOwnerID devolve o dono do canal (false quando não existe).
func (r *Repository) GetOwnerID(ctx context.Context, channelID int64) (int64, bool, error) {
	owner, err := r.q.GetChannelOwner(ctx, channelID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return 0, false, nil
		}
		return 0, false, err
	}
	return owner, true, nil
}

// ChannelSummary é a visão curta de um canal.
type ChannelSummary struct {
	ID    int64
	Title string
}

// ListByOwner lista id e título dos canais do usuário.
func (r *Repository) ListByOwner(ctx context.Context, ownerID int64) ([]ChannelSummary, error) {
	rows, err := r.q.ListChannelsByOwner(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	out := make([]ChannelSummary, 0, len(rows))
	for _, row := range rows {
		out = append(out, ChannelSummary{ID: row.ID, Title: row.Title})
	}
	return out, nil
}

// Summary é a visão rica de um canal para o dashboard.
type Summary struct {
	ID        int64     `json:"channelId"`
	Title     string    `json:"title"`
	Username  string    `json:"username"`
	InviteURL string    `json:"inviteUrl"`
	OwnerID   int64     `json:"ownerId"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// ListSummariesByOwner lista os canais do usuário com dados para o dashboard.
func (r *Repository) ListSummariesByOwner(ctx context.Context, ownerID int64) ([]Summary, error) {
	rows, err := r.q.ListChannelSummariesByOwner(ctx, ownerID)
	if err != nil {
		return nil, err
	}
	out := make([]Summary, 0, len(rows))
	for _, row := range rows {
		out = append(out, Summary{
			ID:        row.ID,
			Title:     row.Title,
			Username:  row.Username.String,
			InviteURL: row.InviteUrl.String,
			OwnerID:   row.OwnerID,
			CreatedAt: row.CreatedAt.Time,
			UpdatedAt: row.UpdatedAt.Time,
		})
	}
	return out, nil
}

// UpdateDefaultCaption atualiza texto/link preview da legenda padrão.
// Se não existir, cria uma.
func (r *Repository) UpdateDefaultCaption(ctx context.Context, channelID int64, text string, linkPreview bool) error {
	n, err := r.q.UpdateDefaultCaption(ctx, channelsdb.UpdateDefaultCaptionParams{
		ChannelID:   channelID,
		Text:        text,
		LinkPreview: linkPreview,
	})
	if err != nil {
		return err
	}
	if n > 0 {
		return nil
	}

	if _, err := r.q.InsertDefaultCaption(ctx, channelsdb.InsertDefaultCaptionParams{
		ChannelID: channelID,
		Text:      text,
	}); err != nil {
		return err
	}
	if !linkPreview {
		_, err = r.q.UpdateDefaultCaption(ctx, channelsdb.UpdateDefaultCaptionParams{
			ChannelID:   channelID,
			Text:        text,
			LinkPreview: linkPreview,
		})
	}
	return err
}

// parseStringList converte um JSONB de []string.
func parseStringList(raw json.RawMessage) []string {
	if len(raw) == 0 {
		return nil
	}
	var out []string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}
