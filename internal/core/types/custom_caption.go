package types

type CreateCustomCaptionRequest struct {
	Code        string `json:"code" binding:"required"`
	Caption     string `json:"caption" binding:"required"`
	LinkPreview bool   `json:"linkPreview"`
}

type CustomCaptionLayoutItem struct {
	ID string `json:"buttonId" binding:"required"`
	// Posição exata opcional, igual a ButtonLayoutItem.
	PositionX *int `json:"positionX,omitempty"`
	PositionY *int `json:"positionY,omitempty"`
}

type UpdateCustomCaptionLayoutRequest struct {
	Layout [][]CustomCaptionLayoutItem `json:"layout" binding:"required"`
}
