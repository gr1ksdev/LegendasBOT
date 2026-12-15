package types

import (
	"encoding/json"
	"strings"
)

// PublishPostRequest é o payload (campo "payload" do multipart) de
// POST /api/channel/:channelId/post — janela do "+" da dashboard —
// e dos irmãos /post/postbuilder e /post/schedule. A mídia opcional
// vai no campo "media" do mesmo multipart.
type PublishPostRequest struct {
	Text string `json:"text"`
	// UseChannelCaptionButtons é o liga/desliga combinado histórico
	// (legenda padrão + botões do canal).
	UseChannelCaptionButtons bool `json:"useChannelCaptionButtons"`
	// UseChannelCaption/UseChannelButtons, quando presentes,
	// refinam o combinado: legenda e botões do canal separados.
	UseChannelCaption *bool `json:"useChannelCaption,omitempty"`
	UseChannelButtons *bool `json:"useChannelButtons,omitempty"`
	// ExtraButtons são botões só desse post (nome, URL, cor e linha).
	ExtraButtons []ExtraButtonRequest `json:"extraButtons,omitempty"`
	// ReactionsEnabled/Reactions: linha de botões só de emoji.
	ReactionsEnabled bool     `json:"reactionsEnabled"`
	Reactions        []string `json:"reactions,omitempty"`
	// Schedule só é usado por POST /post/schedule.
	Schedule *PostScheduleRequest `json:"schedule,omitempty"`
}

// EffectiveUseChannelCaption resolve legenda do canal: o campo
// específico manda; ausente, vale o combinado.
func (r PublishPostRequest) EffectiveUseChannelCaption() bool {
	if r.UseChannelCaption != nil {
		return *r.UseChannelCaption
	}
	return r.UseChannelCaptionButtons
}

// EffectiveUseChannelButtons resolve botões do canal, idem.
func (r PublishPostRequest) EffectiveUseChannelButtons() bool {
	if r.UseChannelButtons != nil {
		return *r.UseChannelButtons
	}
	return r.UseChannelCaptionButtons
}

// PostScheduleRequest é o bloco "schedule" do payload de
// POST /api/channel/:channelId/post/schedule. once usa ScheduledAt
// (RFC3339); daily usa ScheduleTime ("HH:MM", America/Sao_Paulo);
// weekly usa ScheduleTime + Weekday (0=domingo ... 6=sábado).
type PostScheduleRequest struct {
	Type         string `json:"type"`
	ScheduledAt  string `json:"scheduledAt,omitempty"`
	ScheduleTime string `json:"scheduleTime,omitempty"`
	Weekday      *int   `json:"weekday,omitempty"`
}

// ExtraButtonRequest é um botão extra do post. Row é a linha do
// teclado (0-based) entre os extras: botões com o mesmo row ficam
// lado a lado, na ordem do array; row ausente = cada um na sua
// linha (compatível com o payload antigo). Os nomes canônicos são
// nameButton/buttonUrl (como os botões do canal); text/url são
// aceitos na leitura e emitidos junto na escrita, para o snapshot
// ser legível dos dois jeitos.
type ExtraButtonRequest struct {
	NameButton string `json:"nameButton"`
	ButtonURL  string `json:"buttonUrl,omitempty"`
	Style      string `json:"style,omitempty"`
	Row        *int   `json:"row,omitempty"`
}

func (b *ExtraButtonRequest) UnmarshalJSON(data []byte) error {
	var raw struct {
		NameButton string `json:"nameButton"`
		Text       string `json:"text"`
		ButtonURL  string `json:"buttonUrl"`
		URL        string `json:"url"`
		Style      string `json:"style"`
		Row        *int   `json:"row"`
	}
	if err := json.Unmarshal(data, &raw); err != nil {
		return err
	}
	b.NameButton = raw.NameButton
	if b.NameButton == "" {
		b.NameButton = raw.Text
	}
	b.ButtonURL = raw.ButtonURL
	if b.ButtonURL == "" {
		b.ButtonURL = raw.URL
	}
	b.Style = raw.Style
	b.Row = raw.Row
	return nil
}

func (b ExtraButtonRequest) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		NameButton string `json:"nameButton"`
		Text       string `json:"text"`
		ButtonURL  string `json:"buttonUrl,omitempty"`
		URL        string `json:"url,omitempty"`
		Style      string `json:"style,omitempty"`
		Row        *int   `json:"row,omitempty"`
	}{
		NameButton: b.NameButton,
		Text:       b.NameButton,
		ButtonURL:  b.ButtonURL,
		URL:        b.ButtonURL,
		Style:      b.Style,
		Row:        b.Row,
	})
}

// Normalized devolve o payload na forma canônica usada para hash
// (código PostBuilder determinístico) e snapshot: espaços aparados
// nas bordas, reações vazias fora. A normalização de URL dos extras
// (@username -> t.me) acontece na validação, antes daqui.
func (r PublishPostRequest) Normalized() PublishPostRequest {
	out := r
	out.Text = strings.TrimSpace(r.Text)
	// O combinado vira os dois específicos resolvidos, para o
	// mesmo post não gerar códigos diferentes conforme o cliente
	// mandou o campo combinado ou os separados.
	caption := r.EffectiveUseChannelCaption()
	buttons := r.EffectiveUseChannelButtons()
	out.UseChannelCaptionButtons = caption && buttons
	out.UseChannelCaption = &caption
	out.UseChannelButtons = &buttons
	if len(r.ExtraButtons) > 0 {
		out.ExtraButtons = make([]ExtraButtonRequest, len(r.ExtraButtons))
		for i, b := range r.ExtraButtons {
			b.NameButton = strings.TrimSpace(b.NameButton)
			b.ButtonURL = strings.TrimSpace(b.ButtonURL)
			b.Style = strings.TrimSpace(b.Style)
			out.ExtraButtons[i] = b
		}
	} else {
		out.ExtraButtons = nil
	}
	if r.ReactionsEnabled && len(r.Reactions) > 0 {
		reactions := make([]string, 0, len(r.Reactions))
		for _, reaction := range r.Reactions {
			if emoji := strings.TrimSpace(reaction); emoji != "" {
				reactions = append(reactions, emoji)
			}
		}
		out.Reactions = reactions
	} else {
		out.Reactions = nil
		out.ReactionsEnabled = false
	}
	return out
}

// DashboardPostSnapshot é o PostData versionado de um agendamento
// criado pela janela do "+": o payload do compositor congelado
// (texto, extras, reações, mídia por file_id) com legenda/botões do
// canal resolvidos na hora do envio pelos flags useChannel*.
type DashboardPostSnapshot struct {
	Kind    string `json:"kind"`
	Version int    `json:"version"`
	PublishPostRequest
	MediaFileID string `json:"mediaFileId,omitempty"`
	MediaType   string `json:"mediaType,omitempty"`
	// MediaName é o nome original do arquivo enviado, só para a
	// lista/preview de agendamentos mostrarem a mídia; o envio usa
	// o MediaFileID.
	MediaName string `json:"mediaName,omitempty"`
}

const (
	DashboardPostSnapshotKind    = "dashboard_post"
	DashboardPostSnapshotVersion = 1
)

// ParseDashboardPostSnapshot lê o PostData; ok=false para post
// antigo (PostBuilderState sem kind) ou JSON inválido.
func ParseDashboardPostSnapshot(postData string) (DashboardPostSnapshot, bool) {
	var snap DashboardPostSnapshot
	if err := json.Unmarshal([]byte(postData), &snap); err != nil {
		return snap, false
	}
	if snap.Kind != DashboardPostSnapshotKind {
		return snap, false
	}
	return snap, true
}
