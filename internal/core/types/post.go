package types

// PublishPostRequest é o payload (campo "payload" do multipart) de
// POST /api/channel/:channelId/post — janela do "+" da dashboard.
// A mídia opcional vai no campo "media" do mesmo multipart.
type PublishPostRequest struct {
	Text string `json:"text"`
	// UseChannelCaptionButtons liga legenda padrão + botões do canal.
	UseChannelCaptionButtons bool `json:"useChannelCaptionButtons"`
	// ExtraButtons são botões só desse post (nome, URL e cor).
	ExtraButtons []ButtonCreateRequest `json:"extraButtons,omitempty"`
	// ReactionsEnabled/Reactions: linha de botões só de emoji.
	ReactionsEnabled bool     `json:"reactionsEnabled"`
	Reactions        []string `json:"reactions,omitempty"`
}
