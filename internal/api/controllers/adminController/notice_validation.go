package admincontroller

import (
	"context"

	"github.com/leirbagxis/FreddyBot/pkg/logger"
)

// blacklistedUserIDs carrega o conjunto de usuários na blacklist.
// Erro = fail-closed: o dispatch aborta em vez de enviar para quem
// está bloqueado.
func (c *UsersAdminController) blacklistedUserIDs(ctx context.Context) (map[int64]bool, error) {
	users, err := c.container.UserService.GetAllUsersWithChannels(ctx)
	if err != nil {
		return nil, err
	}
	blocked := make(map[int64]bool)
	for _, user := range users {
		if user.IsBlacklisted {
			blocked[user.UserId] = true
		}
	}
	return blocked, nil
}

func logSkippedBlacklisted(ctx context.Context, target string, count int) {
	if count > 0 {
		logger.BotCtx(ctx, "Broadcast %s: %d alvo(s) na blacklist ignorados", target, count)
	}
}
