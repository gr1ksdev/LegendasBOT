package types

import (
	coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"
)

// Tipos de entrada vivem em internal/core/types (os services os consomem);
// aqui ficam aliases para os controllers e o JSON nao mudarem.
type ButtonCreateRequest = coretypes.ButtonCreateRequest
type ButtonPosition = coretypes.ButtonPosition
type ButtonLayoutItem = coretypes.ButtonLayoutItem
type UpdateLayoutRequest = coretypes.UpdateLayoutRequest
