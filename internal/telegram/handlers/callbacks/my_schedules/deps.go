package myschedules

import (
	"github.com/leirbagxis/FreddyBot/internal/container"
	"github.com/leirbagxis/FreddyBot/internal/core/services"
)

// Deps são as dependências que este pacote realmente usa (Camada 4:
// handlers/controllers não recebem mais o AppContainer inteiro).
type Deps struct {
	SchedulerService *services.SchedulerService
}

// NewDeps monta as dependências do pacote a partir do container (composition root).
func NewDeps(c *container.AppContainer) Deps {
	return Deps{
		SchedulerService: c.SchedulerService,
	}
}
