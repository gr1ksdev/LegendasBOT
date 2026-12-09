// Package postbuilder monta posts interativos: mídia, texto, botões e
// reações, num fluxo de sessão por usuário.
package postbuilder

import "time"

// Step é a etapa atual do fluxo do builder.
type Step string

const (
	StepMenu         Step = "menu"
	StepMedia        Step = "media"
	StepTitle        Step = "title"
	StepBody         Step = "body"
	StepFooter       Step = "footer"
	StepReactions    Step = "reactions"
	StepButton       Step = "button_text"
	StepButtonURL    Step = "button_url"
	StepTemplateName Step = "template_name"
	StepScheduleTime Step = "schedule_time"
)

// Field identifica um campo textual do post.
type Field string

const (
	FieldTitle  Field = "title"
	FieldBody   Field = "body"
	FieldFooter Field = "footer"
)

// Button é um botão inline do post.
type Button struct {
	Text string `json:"text"`
	URL  string `json:"url"`
}

// Post é o conteúdo montado.
type Post struct {
	MediaType   string   `json:"mediaType,omitempty"`
	MediaFileID string   `json:"mediaFileId,omitempty"`
	Title       string   `json:"title,omitempty"`
	Body        string   `json:"body,omitempty"`
	Footer      string   `json:"footer,omitempty"`
	Reactions   []string `json:"reactions,omitempty"`
	Buttons     []Button `json:"buttons,omitempty"`
}

// Session é o estado do builder de um usuário.
type Session struct {
	UserID            int64     `json:"userId"`
	Step              Step      `json:"step"`
	Post              Post      `json:"post"`
	Draft             Button    `json:"draftButton,omitempty"`
	ScheduleChannelID int64     `json:"scheduleChannelId,omitempty"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

// Preview é o post pronto para renderizar/enviar.
type Preview struct {
	Text        string
	MediaType   string
	MediaFileID string
	Buttons     []Button
	Reactions   []string
}
