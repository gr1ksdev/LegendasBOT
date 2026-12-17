package types

type CaptionButtonSnapshot struct {
	NameButton string `json:"nameButton"`
	ButtonURL  string `json:"buttonUrl"`
	Style      string `json:"style,omitempty"`
	// PositionX/Y preservam a grade (linhas/colunas) no snapshot;
	// ponteiro porque 0 é célula válida e snapshot legado sem os
	// campos cai na ordem sequencial.
	PositionX *int `json:"positionX,omitempty"`
	PositionY *int `json:"positionY,omitempty"`
}

type CustomCaptionSnapshot struct {
	Code        string                  `json:"code"`
	Caption     string                  `json:"caption"`
	LinkPreview bool                    `json:"linkPreview"`
	Buttons     []CaptionButtonSnapshot `json:"buttons,omitempty"`
}

type CaptionTemplateData struct {
	DefaultCaption string                  `json:"defaultCaption"`
	CustomCaptions []CustomCaptionSnapshot `json:"customCaptions,omitempty"`
}
