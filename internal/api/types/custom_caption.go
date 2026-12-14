package types

import coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"

// Tipos de entrada vivem em internal/core/types; aliases mantem o JSON.
type CreateCustomCaptionRequest = coretypes.CreateCustomCaptionRequest
type CustomCaptionLayoutItem = coretypes.CustomCaptionLayoutItem
type UpdateCustomCaptionLayoutRequest = coretypes.UpdateCustomCaptionLayoutRequest

type CreateCustomCaptionResponse struct {
	Success bool                   `json:"success"`
	Message string                 `json:"message"`
	Data    map[string]interface{} `json:"data"`
}
