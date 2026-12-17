package admincontroller

import (
	"fmt"
	"net/http"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/leirbagxis/FreddyBot/internal/api/dto"
	"github.com/leirbagxis/FreddyBot/internal/api/types"
	userModes "github.com/leirbagxis/FreddyBot/internal/database/models"
	"github.com/leirbagxis/FreddyBot/pkg/config"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
	"github.com/mymmrac/telego"
)

type AuditController struct {
	container Deps
}

func NewAuditController(app Deps) *AuditController {
	return &AuditController{
		container: app,
	}
}

const maxBulkDeleteChannels = 100

type BulkDeleteRequest struct {
	UserID     int64   `json:"userId"`
	ChannelIDs []int64 `json:"channelIds"`
}

func (c *AuditController) GetCheckBotAudit(ctx *gin.Context) {
	bot := c.container.TelegoBot
	// Mesmo alvo do /checkbot no Telegram (config.AuditTargetBotID).
	targetBotID := config.AuditTargetBotID

	channels, err := c.container.ChannelService.GetAllChannels(ctx.Request.Context())
	if err != nil {
		ctx.Error(err)
		return
	}

	var foundChannels []userModes.Channel
	var mu sync.Mutex
	unknownCount := 0

	chQueue := make(chan *userModes.Channel, len(channels))
	for i := range channels {
		chQueue <- &channels[i]
	}
	close(chQueue)

	var wg sync.WaitGroup
	numWorkers := 4 // Controle suave para evitar 429 Flood Limits no Telegram
	if len(channels) < numWorkers {
		numWorkers = len(channels)
	}

	reqCtx := ctx.Request.Context()

	for i := 0; i < numWorkers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for ch := range chQueue {
				select {
				case <-reqCtx.Done():
					return
				default:
				}

				member, err := bot.GetChatMember(reqCtx, &telego.GetChatMemberParams{
					ChatID: telego.ChatID{ID: ch.ID},
					UserID: targetBotID,
				})

				if err != nil {
					// Inconclusivo não é "não é admin": conta e
					// expõe no header, sem mudar o JSON.
					mu.Lock()
					unknownCount++
					mu.Unlock()
				} else {
					status := member.MemberStatus()
					if status == telego.MemberStatusAdministrator || status == telego.MemberStatusCreator {
						mu.Lock()
						foundChannels = append(foundChannels, *ch)
						mu.Unlock()
					}
				}
				time.Sleep(30 * time.Millisecond)
			}
		}()
	}
	wg.Wait()

	// Agrupar por Usuário
	userGroups := make(map[int64]*dto.AuditResultDTO)
	var userOrder []int64

	for _, ch := range foundChannels {
		if _, ok := userGroups[ch.OwnerID]; !ok {
			owner, _ := c.container.UserService.GetUserByID(ctx.Request.Context(), ch.OwnerID)
			name := "Desconhecido"
			if owner != nil {
				name = owner.FirstName
			}
			userGroups[ch.OwnerID] = &dto.AuditResultDTO{
				UserID:    ch.OwnerID,
				FirstName: name,
				Channels:  []dto.ChannelFullDTO{},
			}
			userOrder = append(userOrder, ch.OwnerID)
		}
		userGroups[ch.OwnerID].Channels = append(userGroups[ch.OwnerID].Channels, dto.ToChannelFullDTO(&ch))
	}

	results := make([]*dto.AuditResultDTO, 0, len(userOrder))
	for _, id := range userOrder {
		results = append(results, userGroups[id])
	}

	if unknownCount > 0 {
		logger.WarnCtx(ctx.Request.Context(), "AUDIT", "checkbot: %d canais inconclusivos (erro no GetChatMember)", unknownCount)
	}
	// Header sempre presente (0 = todos conclusivos): o front não
	// precisa tratar ausência como caso separado.
	ctx.Header("X-Audit-Unknown-Count", fmt.Sprintf("%d", unknownCount))
	ctx.JSON(http.StatusOK, types.NewSuccessResponse(results))
}

func (c *AuditController) BulkDeleteUserChannels(ctx *gin.Context) {
	var req BulkDeleteRequest
	if err := ctx.ShouldBindJSON(&req); err != nil {
		ctx.JSON(http.StatusBadRequest, types.NewErrorResponse("Dados inválidos: "+err.Error()))
		return
	}

	if len(req.ChannelIDs) == 0 {
		ctx.JSON(http.StatusBadRequest, types.NewErrorResponse("Nenhum canal selecionado para exclusão"))
		return
	}
	// Teto por chamada (A12): bulk-delete sem limite desconectava
	// milhares de canais num POST só.
	if len(req.ChannelIDs) > maxBulkDeleteChannels {
		ctx.JSON(http.StatusBadRequest, types.NewErrorResponse(
			fmt.Sprintf("Máximo de %d canais por exclusão em lote", maxBulkDeleteChannels)))
		return
	}
	if req.UserID == 0 {
		ctx.JSON(http.StatusBadRequest, types.NewErrorResponse("userId é obrigatório"))
		return
	}
	// Dedupe: ID repetido não desconecta (nem conta) duas vezes.
	seen := make(map[int64]bool, len(req.ChannelIDs))
	unique := req.ChannelIDs[:0]
	for _, id := range req.ChannelIDs {
		if id != 0 && !seen[id] {
			seen[id] = true
			unique = append(unique, id)
		}
	}
	req.ChannelIDs = unique

	var failedIDs []int64
	deletedCount := 0

	for _, channelID := range req.ChannelIDs {
		err := c.container.ChannelService.DisconnectChannel(ctx.Request.Context(), req.UserID, channelID)
		if err != nil {
			failedIDs = append(failedIDs, channelID)
		} else {
			deletedCount++
		}
	}

	c.container.ChannelEventService.RecordAdminAudit(ctx.Request.Context(), actorID(ctx),
		"bulk_delete_channels", fmt.Sprintf("user:%d", req.UserID),
		map[string]any{"deleted": deletedCount, "failed": len(failedIDs), "requested": len(req.ChannelIDs)})

	if len(failedIDs) > 0 {
		ctx.JSON(http.StatusMultiStatus, types.NewSuccessResponse(dto.BulkDeleteResultDTO{
			DeletedCount: deletedCount,
			FailedIDs:    failedIDs,
		}, "Alguns canais não puderam ser excluídos"))
		return
	}

	ctx.JSON(http.StatusOK, types.NewSuccessResponse(dto.BulkDeleteResultDTO{
		DeletedCount: deletedCount,
	}, "Todos os canais foram excluídos com sucesso"))
}
