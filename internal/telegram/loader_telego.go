package telegram

import (
	"context"
	"strings"

	"github.com/leirbagxis/FreddyBot/internal/cache"
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
	"github.com/leirbagxis/FreddyBot/internal/middleware"
	"github.com/leirbagxis/FreddyBot/internal/telegram/events/channelPost"
	callbackAbout "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/about"
	callbackClaim "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/claimChannel"
	callbackMyChannel "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/my_channel"
	callbackMyDrafts "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/my_drafts"
	callbackMySchedules "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/my_schedules"
	callbackProfile "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/profile_info"
	callbackStart "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/start"
	callbackVote "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/callbacks/vote"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/admin"
	commandCafe "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/cafe"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/help"
	commandStart "github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/start"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/suporte"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/commands/tutorial"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/events/addChannel"
	"github.com/leirbagxis/FreddyBot/internal/telegram/handlers/events/postBuilder"
	"github.com/leirbagxis/FreddyBot/internal/telegram/registry"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
	"github.com/mymmrac/telego/telegohandler"
)

// loaderDeps são as dependências dos predicates de roteamento (Camada 4).
type loaderDeps struct {
	UserService  *services.UserService
	CacheService *cache.Service
}

// handlerRegistrations junta o registro declarativo de cada pacote de
// handler. A ordem de matching NÃO é a ordem desta lista: é o campo
// Order de cada entrada (ver internal/telegram/registry). Pacote novo
// entra aqui com uma linha; handler novo entra no register.go do
// pacote, com Order entre os vizinhos certos.
func handlerRegistrations(c *container.AppContainer, session registry.SessionPredicates) []registry.Registration {
	var regs []registry.Registration
	for _, register := range []func(*container.AppContainer, registry.SessionPredicates) []registry.Registration{
		channelpost.Registrations,
		addchannel.Registrations,
		commandStart.Registrations,
		commandCafe.Registrations,
		help.Registrations,
		suporte.Registrations,
		tutorial.Registrations,
		admin.Registrations,
		callbackMyChannel.Registrations,
		postbuilder.Registrations,
		callbackStart.Registrations,
		callbackProfile.Registrations,
		callbackMySchedules.Registrations,
		callbackMyDrafts.Registrations,
		callbackVote.Registrations,
		callbackAbout.Registrations,
		callbackClaim.Registrations,
	} {
		regs = append(regs, register(c, session)...)
	}
	return regs
}

func LoadHandlersTelegoWithBH(bh *telegohandler.BotHandler, c *container.AppContainer) {
	deps := loaderDeps{UserService: c.UserService, CacheService: c.CacheService}
	// Middlewares (correlação primeiro: update_id no ctx pros demais)
	bh.Use(middleware.CorrelationMiddlewareTelego())
	bh.Use(middleware.SaveUserMiddlewareTelego(middleware.NewDeps(c)))
	bh.Use(middleware.CheckBlacklistMiddlewareTelego(middleware.NewDeps(c)))
	bh.Use(middleware.CheckMaintenanceMiddlewareTelego(middleware.NewDeps(c)))

	session := registry.SessionPredicates{
		AwaitingSeparator:      matchAwaitingSeparatorTelego(deps),
		AwaitingTransferAccess: matchAwaitingTransferAccessTelego(deps),
		AwaitingCaption:        matchAwaitingCaptionTelego(deps),
		PostBuilder:            matchPostBuilderTelego(deps),
	}

	regs, err := registry.ValidateSorted(handlerRegistrations(c, session))
	if err != nil {
		// Erro de programação no registro (Order duplicado, handler
		// nil): subir com matching errado é pior que não subir.
		panic("registro de handlers do Telegram inválido: " + err.Error())
	}

	// Grupos são criados preguiçosamente na posição do primeiro
	// handler do escopo: o telegohandler enfileira o grupo na
	// criação, então isso reproduz a ordem do loader manual.
	groups := map[registry.Scope]*telegohandler.HandlerGroup{}
	groupFor := func(scope registry.Scope) *telegohandler.HandlerGroup {
		if g, ok := groups[scope]; ok {
			return g
		}
		var g *telegohandler.HandlerGroup
		switch scope {
		case registry.ScopeAddChannel:
			g = bh.Group(telegohandler.AnyMyChatMember())
			g.Use(middleware.CheckAddBotMiddlewareTelego(middleware.NewDeps(c)))
		case registry.ScopeAdmin, registry.ScopeAdminInfo:
			g = bh.Group(matchAdminOrOwnerTelego(deps))
		default:
			panic("escopo de handler desconhecido")
		}
		groups[scope] = g
		return g
	}

	for _, r := range regs {
		switch r.Kind {
		case registry.KindInlineQuery:
			bh.HandleInlineQuery(r.Inline, r.Predicates...)
		case registry.KindChosenInlineResult:
			bh.HandleChosenInlineResult(r.Chosen, r.Predicates...)
		default:
			if r.Scope == registry.ScopeRoot {
				bh.Handle(r.Handler, r.Predicates...)
			} else {
				groupFor(r.Scope).Handle(r.Handler, r.Predicates...)
			}
		}
	}
}

func matchAwaitingSeparatorTelego(c loaderDeps) telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.From == nil {
			return false
		}
		id, _ := c.CacheService.GetAwaitingStickerSeparator(ctx, update.Message.From.ID)
		if id == 0 {
			return false
		}
		// Aceita sticker OU texto com entidade custom_emoji
		if update.Message.Sticker != nil {
			return true
		}
		if update.Message.Text != "" && len(update.Message.Entities) > 0 {
			for _, entity := range update.Message.Entities {
				if entity.Type == "custom_emoji" {
					return true
				}
			}
		}
		return false
	}
}

func matchAwaitingTransferAccessTelego(c loaderDeps) telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.From == nil {
			return false
		}
		id, err := c.CacheService.GetTransferChannel(ctx, update.Message.From.ID)
		return err == nil && id != 0 && update.Message.Text != ""
	}
}

func matchAwaitingCaptionTelego(c loaderDeps) telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.From == nil {
			return false
		}
		id, _ := c.CacheService.GetAwaitingCaption(ctx, update.Message.From.ID)
		return id != 0
	}
}

func matchOwnerTelego() telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.From == nil {
			return false
		}
		return update.Message.From.ID == config.OwnerID
	}
}

func matchAdminOrOwnerTelego(c loaderDeps) telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.From == nil {
			return false
		}

		userID := update.Message.From.ID
		if userID == config.OwnerID {
			return true
		}

		user, err := c.UserService.GetUserByID(ctx, userID)
		return err == nil && user != nil && user.IsAdmin
	}
}

func matchPostBuilderTelego(c loaderDeps) telegohandler.Predicate {
	return func(ctx context.Context, update telego.Update) bool {
		if update.Message == nil || update.Message.Chat.Type != telego.ChatTypePrivate {
			return false
		}
		// Se for comando, deixa os comandos tratarem
		if strings.HasPrefix(update.Message.Text, "/") {
			return false
		}

		// Prioridade para sessões ativas de outros fluxos
		userId := update.Message.From.ID
		if id, _ := c.CacheService.GetAwaitingStickerSeparator(ctx, userId); id != 0 {
			return false
		}
		if id, _ := c.CacheService.GetTransferChannel(ctx, userId); id != 0 {
			return false
		}
		if id, _ := c.CacheService.GetAwaitingCaption(ctx, userId); id != 0 {
			return false
		}

		// Match se o usuário estiver em uma etapa de entrada ativa do PostBuilder
		state, _ := c.CacheService.GetPostBuilderState(ctx, userId)
		if state != nil && state.Step != "" {
			logger.Bot("Predicate: matchPostBuilderTelego = true (etapa ativa %s) para UserID=%d", state.Step, userId)
			return true
		}

		// Match se o usuário estiver no fluxo de agendamento ativo
		scheduleState, _ := c.CacheService.GetScheduleState(ctx, userId)
		if scheduleState != nil && scheduleState.SessionID != "" {
			logger.Bot("Predicate: matchPostBuilderTelego = true (agendamento ativo) para UserID=%d", userId)
			return true
		}

		// Match se contiver mídia ou for encaminhada
		hasMedia := update.Message.Photo != nil ||
			update.Message.Video != nil ||
			update.Message.Animation != nil ||
			update.Message.Audio != nil ||
			update.Message.Document != nil ||
			update.Message.Sticker != nil

		isForwarded := update.Message.ForwardOrigin != nil

		if hasMedia || isForwarded {
			logger.Bot("Predicate: matchPostBuilderTelego = true (midia/encaminhamento) para UserID=%d", userId)
			return true
		}

		return false
	}
}
