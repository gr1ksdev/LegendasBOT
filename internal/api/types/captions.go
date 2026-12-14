package types

import coretypes "github.com/leirbagxis/FreddyBot/internal/core/types"

// Tipos de entrada vivem em internal/core/types; aliases mantem o JSON.
type CaptionDefaultUpdateRequest = coretypes.CaptionDefaultUpdateRequest
type NewPackCaptionUpdateRequest = coretypes.NewPackCaptionUpdateRequest
type ReactionsUpdateRequest = coretypes.ReactionsUpdateRequest
type ReactionPositionUpdateRequest = coretypes.ReactionPositionUpdateRequest
type NativeReactionsUpdateRequest = coretypes.NativeReactionsUpdateRequest
type NativeReactionModeRequest = coretypes.NativeReactionModeRequest
type NativeReactionsEnabledRequest = coretypes.NativeReactionsEnabledRequest

type CaptionUpdateResponse struct {
	Success bool                   `json:"success"`
	Message string                 `json:"message"`
	Data    map[string]interface{} `json:"data,omitempty"`
}
