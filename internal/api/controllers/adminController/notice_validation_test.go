package admincontroller

import (
	"strings"
	"testing"
)

func validNotice() NoticeRequest {
	return NoticeRequest{Message: "oi", Target: "users"}
}

func TestValidateNotice(t *testing.T) {
	if msg := validateNotice(validNotice()); msg != "" {
		t.Fatalf("notice válida recusada: %s", msg)
	}

	n := validNotice()
	n.Target = "callback-injection"
	if msg := validateNotice(n); msg == "" {
		t.Fatal("target inválido aceito")
	}

	n = validNotice()
	n.Message = strings.Repeat("a", maxNoticeTextLen+1)
	if msg := validateNotice(n); msg == "" {
		t.Fatal("mensagem acima do teto aceita")
	}

	// Botão callback é o vetor de ação forçada: recusado.
	n = validNotice()
	n.Buttons = append(n.Buttons, struct {
		Text  string `json:"text"`
		Type  string `json:"type"`
		Value string `json:"value"`
	}{Text: "Clique", Type: "callback", Value: "accept-claim:xyz"})
	if msg := validateNotice(n); msg == "" {
		t.Fatal("botão callback aceito")
	}

	n = validNotice()
	for i := 0; i <= maxNoticeButtons; i++ {
		n.Buttons = append(n.Buttons, struct {
			Text  string `json:"text"`
			Type  string `json:"type"`
			Value string `json:"value"`
		}{Text: "Site", Type: "url", Value: "https://example.com"})
	}
	if msg := validateNotice(n); msg == "" {
		t.Fatal("botões acima do teto aceitos")
	}

	n = NoticeRequest{Message: "oi", Target: "user_ids", TargetIDs: make([]int64, maxNoticeTargetIDs+1)}
	if msg := validateNotice(n); msg == "" {
		t.Fatal("targetIds acima do teto aceitos")
	}
}
