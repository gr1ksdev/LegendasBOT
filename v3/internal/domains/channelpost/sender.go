package channelpost

import "context"

// EditMessageRequest edita o texto de um post existente.
type EditMessageRequest struct {
	ChatID             int64
	MessageID          int
	Text               string
	EntitiesJSON       string
	Keyboard           *Keyboard
	DisableLinkPreview bool
}

// EditCaptionRequest edita a legenda (mídia) de um post existente.
type EditCaptionRequest struct {
	ChatID       int64
	MessageID    int
	Caption      string
	EntitiesJSON string
	Keyboard     *Keyboard
}

// EditMarkupRequest atualiza apenas os botões (ex.: sticker).
type EditMarkupRequest struct {
	ChatID    int64
	MessageID int
	Keyboard  *Keyboard
}

// ReactionRequest define a reação nativa de um post.
type ReactionRequest struct {
	ChatID    int64
	MessageID int
	Emoji     string
}

// SeparatorRequest envia o separador após o post.
type SeparatorRequest struct {
	ChatID    int64
	Separator Separator
}

// MediaMessageRequest envia uma mídia com legenda e teclado.
type MediaMessageRequest struct {
	ChatID      int64
	MediaType   string
	MediaFileID string
	Caption     string
	ParseMode   string
	Keyboard    *Keyboard
}

// Sender é o executor de saída da v3 (Bot API hoje, MTProto depois).
type Sender interface {
	EditMessage(ctx context.Context, req EditMessageRequest) error
	EditCaption(ctx context.Context, req EditCaptionRequest) error
	EditReplyMarkup(ctx context.Context, req EditMarkupRequest) error
	SetReaction(ctx context.Context, req ReactionRequest) error
	SendSeparator(ctx context.Context, req SeparatorRequest) error
	SendMedia(ctx context.Context, req MediaMessageRequest) (int, error)
}

// SendStage aplica a edição final no post do canal.
func SendStage(sender Sender) Stage {
	return func(ctx *Context) error {
		if sender == nil || ctx.Permissions == nil {
			return nil
		}
		if !ctx.Permissions.CanEdit && !ctx.Permissions.CanAddButtons {
			return nil
		}

		switch ctx.Post.Type {
		case MessageTypeText:
			return sender.EditMessage(ctx.context(), EditMessageRequest{
				ChatID:             ctx.Post.ChatID,
				MessageID:          ctx.Post.MessageID,
				Text:               ctx.FormattedText,
				EntitiesJSON:       ctx.FinalEntities,
				Keyboard:           ctx.Keyboard,
				DisableLinkPreview: ctx.DisableLinkPreview,
			})
		case MessageTypeSticker:
			return sender.EditReplyMarkup(ctx.context(), EditMarkupRequest{
				ChatID:    ctx.Post.ChatID,
				MessageID: ctx.Post.MessageID,
				Keyboard:  ctx.Keyboard,
			})
		default:
			return sender.EditCaption(ctx.context(), EditCaptionRequest{
				ChatID:       ctx.Post.ChatID,
				MessageID:    ctx.Post.MessageID,
				Caption:      ctx.FormattedText,
				EntitiesJSON: ctx.FinalEntities,
				Keyboard:     ctx.Keyboard,
			})
		}
	}
}

// SeparatorStage envia o separador configurado após o post.
func SeparatorStage(sender Sender) Stage {
	return func(ctx *Context) error {
		if sender == nil || ctx.Channel == nil || ctx.Channel.Separator == nil {
			return nil
		}
		return sender.SendSeparator(ctx.context(), SeparatorRequest{
			ChatID:    ctx.Post.ChatID,
			Separator: *ctx.Channel.Separator,
		})
	}
}

// NativeReactionStage reage ao post quando habilitado no canal.
// pick escolhe uma reação; se nil, usa a primeira disponível.
func NativeReactionStage(sender Sender, pick func([]string) string) Stage {
	return func(ctx *Context) error {
		ch := ctx.Channel
		if sender == nil || ch == nil || ctx.Permissions == nil {
			return nil
		}
		if !ctx.Permissions.CanAddReactions || !ch.NativeReactionsEnabled || len(ch.NativeReactions) == 0 {
			return nil
		}
		emoji := ch.NativeReactions[0]
		if pick != nil {
			emoji = pick(ch.NativeReactions)
		}
		return sender.SetReaction(ctx.context(), ReactionRequest{
			ChatID:    ctx.Post.ChatID,
			MessageID: ctx.Post.MessageID,
			Emoji:     emoji,
		})
	}
}
