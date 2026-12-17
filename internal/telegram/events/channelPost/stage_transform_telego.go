package channelpost

import (
	"strings"

	"github.com/leirbagxis/FreddyBot/internal/core/services"
	dbmodels "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

func StageTransformTelego(c Deps) StageTelego {
	return func(pCtx *ProcessingContextTelego) error {
		post := pCtx.Update.ChannelPost
		if post == nil {
			return nil
		}

		// 1. Determine original text and entities
		var baseText string
		var entities []telego.MessageEntity
		if pCtx.IsMediaGroup {
			for _, m := range pCtx.GroupMessages {
				if m.HasCaption {
					baseText = m.Caption
					entities = m.CaptionEntities
					break
				}
			}
		} else {
			if pCtx.MessageType == MessageTypeText {
				baseText = post.Text
				entities = post.Entities
			} else {
				baseText = post.Caption
				entities = post.CaptionEntities
			}
		}
		pCtx.OriginalCaption = baseText

		// 2. Format base text
		formattedBase := ProcessTextWithFormattingTelego(baseText, entities)

		// 2.1 Dynamic Links
		extractedDynLinks := false
		if pCtx.Channel.DynamicLinks {
			dynButtons, cleanBase := ExtractDynamicLinks(formattedBase)
			if len(dynButtons) > 0 {
				logger.BotCtx(pCtx.Ctx, "🔗 Extraídos %d botões dinâmicos do conteúdo original", len(dynButtons))
				recordChannelPostEvent(c, pCtx, "dynamic_links_extracted", services.ChannelEventStatusInfo, map[string]any{"count": len(dynButtons)}, nil)
				formattedBase = cleanBase
				extractedDynLinks = true
				pCtx.FinalButtons = append(pCtx.FinalButtons, dynButtons...)
			}
		}

		// 3. Extract user template prefix (!prefix) or channel custom caption (#hashtag)
		prefix := extractPrefix(formattedBase)
		hashtag := extractHashtag(formattedBase)
		var dbCaption string
		var finalButtons []dbmodels.Button = pCtx.Channel.Buttons
		var custom *dbmodels.CustomCaption

		if extractedDynLinks && !pCtx.Channel.DLBotButtons {
			finalButtons = []dbmodels.Button{}
		}

		// 3a. Try user-level template (!prefix) first
		userTplFound := false
		if prefix != "" {
			userTpl, _ := c.UserCaptionTemplateService.GetByUserAndCode(pCtx.Ctx, pCtx.Channel.OwnerID, prefix)
			if userTpl != nil {
				userTplFound = true
				formattedBase = removePrefix(formattedBase, prefix)
				dbCaption = DetectParseMode(userTpl.Caption)
				// Reações do template substituem a tira do canal
				// neste post (antes: gravadas e nunca aplicadas).
				if strings.TrimSpace(userTpl.Reactions) != "" {
					pCtx.TemplateReactions = userTpl.Reactions
				}

				if len(userTpl.Buttons) > 0 {
					finalButtons = convertUserTemplateButtons(userTpl.Buttons)
				}
			}
		}

		// 3b. Fallback to channel custom caption (#hashtag)
		if !userTplFound && hashtag != "" {
			custom = findCustomCaption(pCtx.Channel, hashtag)
			if custom != nil {
				formattedBase = removeHashtag(formattedBase, hashtag)
				dbCaption = DetectParseMode(custom.Caption)

				if len(custom.Buttons) > 0 {
					finalButtons = convertCustomButtons(custom.Buttons)
				}

				if pCtx.MessageType == MessageTypeText && !custom.LinkPreview {
					pCtx.DisableLinkPreview = true
				}
			}
		}

		// 4. Fallback to Default
		if !userTplFound && custom == nil && pCtx.Channel.DefaultCaption != nil {
			dbCaption = DetectParseMode(pCtx.Channel.DefaultCaption.Caption)
		}

		if extractedDynLinks && !pCtx.Channel.DLBotCaptions {
			dbCaption = ""
		}

		// Se o post original nao tem texto/legenda, remover \n iniciais da dbCaption
		// (o usuario colocou \n\n para separar da legenda original, mas sem ela fica feio)
		if pCtx.OriginalCaption == "" && dbCaption != "" {
			dbCaption = strings.TrimLeft(dbCaption, "\n")
		}

		// 5. Final Assembly
		assemble := func(caption string) string {
			if pCtx.MessageType == MessageTypeAudio {
				if caption != "" {
					return caption
				}
				return formattedBase
			}
			return composeMessage(formattedBase, caption, "\n\n", "append")
		}
		pCtx.FormattedText = assemble(dbCaption)

		// 5.1 Teto do Telegram no texto composto FINAL (A9): legenda
		// de até 4096 aplicada em mídia (teto 1024) fazia toda edição
		// ser recusada até dead-letter. Fallback seguro, nesta ordem:
		// sem a legenda do canal/template (post original preservado);
		// ainda acima (legenda sozinha em áudio/mídia sem texto),
		// truncamento que preserva as tags.
		hasMedia := pCtx.MessageType != MessageTypeText
		if !utils.FitsTelegramLimit(pCtx.FormattedText, hasMedia) {
			limit := utils.TelegramLimitRunes(hasMedia)
			logger.BotCtx(pCtx.Ctx, "⚠️ Texto composto com %d caracteres visíveis acima do teto %d (%s); aplicando fallback sem legenda",
				utils.VisibleRunes(pCtx.FormattedText), limit, pCtx.MessageType)
			recordChannelPostEvent(c, pCtx, "caption_over_limit", services.ChannelEventStatusInfo,
				map[string]any{"visible_runes": utils.VisibleRunes(pCtx.FormattedText), "limit": limit, "message_type": pCtx.MessageType}, nil)
			if formattedBase == "" && dbCaption != "" {
				// Sem texto original, a legenda truncada é melhor
				// que caption vazia.
				pCtx.FormattedText = utils.FitTelegramHTML(dbCaption, limit)
			} else {
				pCtx.FormattedText = assemble("")
				if !utils.FitsTelegramLimit(pCtx.FormattedText, hasMedia) {
					pCtx.FormattedText = utils.FitTelegramHTML(pCtx.FormattedText, limit)
				}
			}
			dbCaption = ""
		}

		pCtx.FinalButtons = append(finalButtons, pCtx.FinalButtons...)

		if dbCaption != "" {
			recordChannelPostEvent(c, pCtx, "caption_applied", services.ChannelEventStatusInfo, map[string]any{"custom_caption": custom != nil, "user_template": userTplFound, "message_type": pCtx.MessageType}, nil)
		}

		if extractedDynLinks && !pCtx.Channel.DLBotReactions {
			pCtx.Permissions.CanAddReactions = false
			pCtx.DisableReactions = true
		}

		if !pCtx.Permissions.CanUseLinkPreview {
			pCtx.DisableLinkPreview = true
		}

		return nil
	}
}
