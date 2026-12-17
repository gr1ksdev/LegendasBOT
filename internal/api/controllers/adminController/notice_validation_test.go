package admincontroller

import (
	"context"
	"net"
	"strings"
	"testing"

	"github.com/leirbagxis/FreddyBot/internal/utils"
)

type fakeIPResolver struct{ ip string }

func (f fakeIPResolver) LookupIPAddr(_ context.Context, _ string) ([]net.IPAddr, error) {
	return []net.IPAddr{{IP: net.ParseIP(f.ip)}}, nil
}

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

func TestValidateNoticeImageRef(t *testing.T) {
	oldResolver := utils.ImageURLResolver
	utils.ImageURLResolver = fakeIPResolver{ip: "93.184.216.34"}
	defer func() { utils.ImageURLResolver = oldResolver }()
	for _, ok := range []string{"", "https://cdn.example.com/foto.jpg", "AgACAgEAAxkBAAI1234567890abcdef"} {
		if msg := validateNoticeImageRef(ok); msg != "" {
			t.Errorf("ref válida %q recusada: %s", ok, msg)
		}
	}
	// Hostname público resolvendo para IP interno (rebinding).
	utils.ImageURLResolver = fakeIPResolver{ip: "10.0.0.5"}
	if msg := validateNoticeImageRef("https://cdn.example.com/foto.jpg"); msg == "" {
		t.Error("imageUrl com DNS para IP interno aceita")
	}
	utils.ImageURLResolver = fakeIPResolver{ip: "93.184.216.34"}
	for _, bad := range []string{
		"http://cdn.example.com/foto.jpg",
		"https://127.0.0.1/foto.jpg",
		"https://192.168.1.10/foto.jpg",
		"https://localhost/foto.jpg",
		"https://cdn.example.com:8443/foto.jpg",
		"file_id com espaço",
		"../../etc/passwd",
	} {
		if msg := validateNoticeImageRef(bad); msg == "" {
			t.Errorf("ref inválida %q aceita", bad)
		}
	}
}

// A10: o teto conta o texto final (prefixo de suporte + parser),
// não a mensagem crua.
func TestValidateNoticeContaPrefixoEParser(t *testing.T) {
	// 4090 runes crus caberiam; com o prefixo de suporte (alvo
	// privado) estoura 4096.
	n := NoticeRequest{Message: strings.Repeat("a", 4090), Target: "single", TargetID: 42}
	if msg := validateNotice(n); msg == "" {
		t.Fatal("prefixo de suporte não entrou na conta")
	}
	// Mesmo texto para canais (sem prefixo) cabe.
	n.Target = "channels"
	n.TargetID = 0
	if msg := validateNotice(n); msg != "" {
		t.Fatalf("canais sem prefixo recusado: %s", msg)
	}
	// Parser: **bold** some do visível; HTML cru escapado conta
	// como texto visível, sem virar tag.
	n = NoticeRequest{Message: "**" + strings.Repeat("a", 4096) + "**", Target: "channels"}
	if msg := validateNotice(n); msg != "" {
		t.Fatalf("marcadores não deveriam contar: %s", msg)
	}
	n = NoticeRequest{Message: "<b>" + strings.Repeat("a", 4093) + "</b>", Target: "channels"}
	if msg := validateNotice(n); msg == "" {
		t.Fatal("HTML cru escapado deveria contar como visível")
	}
	// Com mídia, teto de legenda 1024 já com prefixo.
	n = NoticeRequest{Message: strings.Repeat("a", 1010), Target: "user_ids", TargetIDs: []int64{1}, ImageUrl: "https://example.com/x.jpg"}
	if msg := validateNotice(n); msg == "" {
		t.Fatal("legenda com prefixo acima de 1024 aceita")
	}
}

// Falha antes de enfileirar libera a Idempotency-Key: retry com a
// mesma chave não responde "duplicado" sem ter enviado.
func TestNoticeIdempotencyRelease(t *testing.T) {
	// Reusa o miniredis do setupAdminTest via noticeRedisClientFn.
	env := setupAdminTest(t)
	_ = env
	ctx := t.Context()
	dup, release := claimNoticeIdempotency(ctx, 42, "retry-1")
	if dup {
		t.Fatal("primeiro claim duplicado")
	}
	if dup, _ := claimNoticeIdempotency(ctx, 42, "retry-1"); !dup {
		t.Fatal("segundo claim deveria ser duplicado")
	}
	release()
	if dup, _ := claimNoticeIdempotency(ctx, 42, "retry-1"); dup {
		t.Fatal("release deveria liberar o retry")
	}
}
