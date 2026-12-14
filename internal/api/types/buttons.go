package types

import (
	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
	"github.com/leirbagxis/FreddyBot/internal/database/models"
)

// Tipos de entrada vivem em internal/core/types (os services os consomem);
// aqui ficam aliases para os controllers e o JSON nao mudarem.
type ButtonCreateRequest = coretypes.ButtonCreateRequest
type ButtonPosition = coretypes.ButtonPosition
type ButtonLayoutItem = coretypes.ButtonLayoutItem
type UpdateLayoutRequest = coretypes.UpdateLayoutRequest

type ButtonCreateResponse struct {
	Success bool           `json:"success"`
	Message string         `json:"message"`
	Data    *models.Button `json:"data,omitempty"`
}

type ButtonResponse struct {
	Success bool                   `json:"success"`
	Message string                 `json:"message"`
	Data    map[string]interface{} `json:"data,omitempty"`
}

type UpdateLayoutResponse struct {
	Success bool                   `json:"success"`
	Message string                 `json:"message"`
	Data    map[string]interface{} `json:"data"`
}
