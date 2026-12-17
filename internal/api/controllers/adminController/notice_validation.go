package admincontroller

import (
	"context"
	"errors"
	"strings"

	"github.com/leirbagxis/FreddyBot/internal/utils"
	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// blacklistedUserIDs carrega blacklist + conjunto de usuários
// registrados (mesma leitura). Erro = fail-closed: o dispatch
// aborta em vez de enviar para quem está bloqueado — e ID de
// usuário não registrado não recebe broadcast (single/user_ids
// aceitavam qualquer ID arbitrário).
func (c *UsersAdminController) blacklistedUserIDs(ctx context.Context) (blocked, known map[int64]bool, err error) {
	users, err := c.container.UserService.GetAllUsersWithChannels(ctx)
	if err != nil {
		return nil, nil, err
	}
	blocked = make(map[int64]bool)
	known = make(map[int64]bool, len(users))
	for _, user := range users {
		known[user.UserId] = true
		if user.IsBlacklisted {
			blocked[user.UserId] = true
		}
	}
	return blocked, known, nil
}

func logSkippedBlacklisted(ctx context.Context, target string, count int) {
	if count > 0 {
		logger.BotCtx(ctx, "Broadcast %s: %d alvo(s) na blacklist ignorados", target, count)
	}
}

// validateNoticeImageRef valida imageUrl do broadcast: ou URL
// https pública (o Telegram busca; http, host interno e hostname
// resolvendo para IP interno são recusados — ver
// utils.ValidatePublicHTTPSImageURL) ou file_id do Telegram
// (charset fechado, sem espaço/barra).
func validateNoticeImageRef(ref string) string {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return ""
	}
	if strings.Contains(ref, "://") {
		if err := utils.ValidatePublicHTTPSImageURL(context.Background(), ref); err != nil {
			if errors.Is(err, utils.ErrImageURLInvalid) {
				return "imageUrl deve ser uma URL https pública válida ou um file_id"
			}
			return "imageUrl: não foi possível resolver o host, tente de novo"
		}
		return ""
	}
	// file_id: base64url-ish do Telegram, sem separadores.
	if len(ref) < 4 || len(ref) > 512 {
		return "imageUrl/file_id inválido"
	}
	for _, r := range ref {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_') {
			return "imageUrl/file_id inválido"
		}
	}
	return ""
}
