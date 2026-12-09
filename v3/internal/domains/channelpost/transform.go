package channelpost

import (
	"context"
	"regexp"
	"strings"
)

var (
	hashtagRegex = regexp.MustCompile(`#(\w+)`)
	prefixRegex  = regexp.MustCompile(`!(\w+)`)
)

// UserTemplateProvider busca templates de legenda do usuário (!prefixo).
type UserTemplateProvider interface {
	GetByUserAndCode(ctx context.Context, userID int64, code string) (*Caption, error)
}

// AccountChecker informa se o dono tem conta Telegram conectada (habilita o
// caminho de entities).
type AccountChecker interface {
	HasActiveAccount(ctx context.Context, userID int64) bool
}

// TransformDeps são as dependências externas do estágio de transformação.
type TransformDeps struct {
	UserTemplates UserTemplateProvider
	Accounts      AccountChecker
}

// TransformStage monta o texto final do post: formata o original, aplica links
// dinâmicos, escolhe a legenda (template do usuário > customizada > padrão) e
// compõe tudo.
func TransformStage(deps TransformDeps) Stage {
	return func(ctx *Context) error {
		post := ctx.Post
		ch := ctx.Channel
		if ch == nil {
			return nil
		}

		baseText, entities := post.BaseText()
		ctx.OriginalCaption = baseText
		ctx.PostEntitiesJSON = EntitiesToJSON(entities)

		formattedBase := ProcessTextWithFormatting(baseText, entities)

		extractedDynLinks := false
		if ch.DynamicLinks {
			dynButtons, clean := ExtractDynamicLinks(formattedBase)
			if len(dynButtons) > 0 {
				formattedBase = clean
				extractedDynLinks = true
				ctx.FinalButtons = append(ctx.FinalButtons, dynButtons...)
			}
		}

		prefix := extractHashtagOrPrefix(formattedBase, prefixRegex, "!")
		hashtag := extractHashtagOrPrefix(formattedBase, hashtagRegex, "#")

		dbCaption := ""
		finalButtons := ch.Buttons
		var custom *Caption

		if extractedDynLinks && !ch.DLBotButtons {
			finalButtons = nil
		}

		// 1. Template do usuário (!prefixo)
		userTplFound := false
		if prefix != "" && deps.UserTemplates != nil {
			tpl, _ := deps.UserTemplates.GetByUserAndCode(ctx.context(), ch.OwnerID, prefix)
			if tpl != nil {
				userTplFound = true
				formattedBase = removeMarker(formattedBase, "!"+prefix)
				dbCaption = DetectParseMode(tpl.Text)
				if len(tpl.Buttons) > 0 {
					finalButtons = tpl.Buttons
					ctx.CustomButtonsApplied = true
				}
			}
		}

		// 2. Legenda customizada do canal (#hashtag)
		if !userTplFound && hashtag != "" {
			if cc := ch.FindCustomCaption(hashtag); cc != nil {
				custom = cc
				formattedBase = removeMarker(formattedBase, "#"+hashtag)
				dbCaption = DetectParseMode(cc.Text)
				if len(cc.Buttons) > 0 {
					finalButtons = cc.Buttons
					ctx.CustomButtonsApplied = true
				}
				if post.Type == MessageTypeText && !cc.LinkPreview {
					ctx.DisableLinkPreview = true
				}
			}
		}

		// 3. Legenda padrão
		useEntities := false
		if !userTplFound && custom == nil && ch.DefaultCaption != nil {
			dc := ch.DefaultCaption
			if dc.UseEntities && dc.EntitiesJSON != "" && deps.Accounts != nil && deps.Accounts.HasActiveAccount(ctx.context(), ch.OwnerID) {
				useEntities = true
				dbCaption = dc.Text
			} else {
				dbCaption = DetectParseMode(dc.Text)
			}
		}

		if extractedDynLinks && !ch.DLBotCaptions {
			dbCaption = ""
			useEntities = false
		}

		// Sem texto original, evita que a legenda comece com quebras de linha.
		if ctx.OriginalCaption == "" && dbCaption != "" {
			dbCaption = strings.TrimLeft(dbCaption, "\n")
		}

		// 4. Montagem final
		switch {
		case useEntities && dbCaption != "":
			dc := ch.DefaultCaption
			if post.Type == MessageTypeAudio {
				ctx.FormattedText = dbCaption
				ctx.FinalEntities = dc.EntitiesJSON
			} else {
				raw := ctx.OriginalCaption
				var shift int
				var combined string
				if raw != "" {
					combined = raw + "\n\n" + dbCaption
					shift = UTF16Len(raw) + UTF16Len("\n\n")
				} else {
					combined = dbCaption
				}
				ctx.FinalEntities = CombineEntityJSON(entities, dc.EntitiesJSON, shift)
				ctx.FormattedText = combined
			}
		case post.Type == MessageTypeText:
			ctx.FormattedText = Compose(formattedBase, dbCaption, "\n\n", "append")
		case post.Type == MessageTypeAudio:
			if dbCaption != "" {
				ctx.FormattedText = dbCaption
			} else {
				ctx.FormattedText = formattedBase
			}
		default:
			if dbCaption != "" {
				ctx.FormattedText = Compose(formattedBase, dbCaption, "\n\n", "append")
			} else {
				ctx.FormattedText = formattedBase
			}
		}

		ctx.FinalButtons = append(finalButtons, ctx.FinalButtons...)

		if extractedDynLinks && !ch.DLBotReactions {
			ctx.Permissions.CanAddReactions = false
		}
		if !ctx.Permissions.CanUseLinkPreview {
			ctx.DisableLinkPreview = true
		}
		return nil
	}
}

func extractHashtagOrPrefix(text string, re *regexp.Regexp, marker string) string {
	matches := re.FindStringSubmatch(text)
	if len(matches) > 1 {
		return matches[1]
	}
	return ""
}

func removeMarker(text, marker string) string {
	return strings.TrimSpace(strings.Replace(text, marker, "", 1))
}

// Compose junta dois textos com separador, respeitando vazios.
func Compose(original, dynamic, sep, order string) string {
	if original == "" && dynamic == "" {
		return ""
	}
	if original == "" {
		return dynamic
	}
	if dynamic == "" {
		return original
	}
	if sep == "" {
		sep = "\n\n"
	}
	if order == "prepend" {
		return dynamic + sep + original
	}
	return original + sep + dynamic
}
