package start

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
)

// Deps são as dependências que este pacote realmente usa (Camada 4:
// handlers/controllers não recebem mais o AppContainer inteiro).
type Deps struct {
	UserService   *services.UserService
	ServerService *services.ServerService
}

// NewDeps monta as dependências do pacote a partir do container (composition root).
func NewDeps(c *container.AppContainer) Deps {
	return Deps{
		UserService:   c.UserService,
		ServerService: c.ServerService,
	}
}
