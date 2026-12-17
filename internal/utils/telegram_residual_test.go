package utils

import (
	"strings"
	"testing"
)

// Contagem do Telegram é UTF-16: emoji fora do BMP conta 2.
func TestVisibleRunesUTF16(t *testing.T) {
	if got := VisibleRunes("a😀b"); got != 4 {
		t.Fatalf("VisibleRunes = %d, quer 4 (😀 = par substituto)", got)
	}
	if got := VisibleRunes("<b>😀</b>&amp;"); got != 3 {
		t.Fatalf("VisibleRunes HTML = %d, quer 3", got)
	}
	if FitsTelegramLimit(strings.Repeat("😀", 2049), false) {
		t.Fatal("2049 emojis = 4098 unidades UTF-16, não cabe em 4096")
	}
}

// Fit não parte par substituto nem entidade e fecha nesting válido.
func TestFitTelegramHTMLUTF16ENesting(t *testing.T) {
	if got := FitTelegramHTML("a😀b", 2); got != "a" {
		t.Fatalf("fit = %q, quer %q (emoji não cabe em 1 unidade restante)", got, "a")
	}
	if got := FitTelegramHTML("a😀b", 3); got != "a😀" {
		t.Fatalf("fit = %q, quer %q", got, "a😀")
	}
	// Fechamento fora de ordem vira nesting válido.
	got := FitTelegramHTML("<b><i>abcdef</b>ghij</i>", 4)
	if got != "<b><i>abcd</i></b>" {
		t.Fatalf("fit nesting = %q", got)
	}
	// Entidade de emoji conta 2 e não é partida.
	if got := FitTelegramHTML("a&#128512;b", 2); got != "a" {
		t.Fatalf("fit entidade = %q, quer %q", got, "a")
	}
}

// HTML cru do PostBuilder é sanitizado: tag fora da lista,
// atributo perigoso, href javascript: e nesting inválido.
func TestFormatPostBuilderTextSanitizaHTMLCru(t *testing.T) {
	got := FormatPostBuilderText(`<b onclick="x()">oi</b> <script>alert(1)</script> <a href="javascript:alert(1)">clique</a>`)
	if strings.Contains(got, `onclick="`) || strings.Contains(got, "<script>") || strings.Contains(got, `<a href="javascript:`) {
		t.Fatalf("HTML perigoso vazou: %q", got)
	}
	if !strings.Contains(got, "<b>oi</b>") {
		t.Fatalf("tag válida sumiu: %q", got)
	}
	got = FormatPostBuilderText("<b>sem fechar <i>aninhado</b> depois")
	if got != "<b>sem fechar <i>aninhado</i></b> depois" {
		t.Fatalf("nesting = %q", got)
	}
	got = FormatPostBuilderText(`<a href="https://example.com">ok</a> e <a href="tg://resolve?domain=canal">tg</a>`)
	if !strings.Contains(got, `href="https://example.com"`) || !strings.Contains(got, `href="tg://resolve?domain=canal"`) {
		t.Fatalf("href válido barrado: %q", got)
	}
}

// Só http/https/tg sobrevivem à normalização.
func TestNormalizeTelegramURLSchemes(t *testing.T) {
	for _, raw := range []string{
		"javascript:alert(1)", "data:text/html;base64,PHNjcmlwdD4=",
		"ftp://example.com/x", "vbscript:msgbox", "file:///etc/passwd",
		"http:example.com", "tg:resolve",
	} {
		if got := NormalizeTelegramURL(raw); got != "" {
			t.Fatalf("NormalizeTelegramURL(%q) = %q, quer vazio", raw, got)
		}
	}
	for raw, want := range map[string]string{
		"@canaloficial":          "https://t.me/canaloficial",
		"t.me/canaloficial":      "https://t.me/canaloficial",
		"example.com/pagina":     "https://example.com/pagina",
		"https://example.com/x":  "https://example.com/x",
		"tg://resolve?domain=ab": "tg://resolve?domain=ab",
	} {
		if got := NormalizeTelegramURL(raw); got != want {
			t.Fatalf("NormalizeTelegramURL(%q) = %q, quer %q", raw, got, want)
		}
	}
	// Link markdown com esquema perigoso fica literal, sem <a>.
	got := FormatTelegramText("[clique](javascript:alert(1)) e *negrito*")
	if strings.Contains(got, "<a ") || !strings.Contains(got, "<b>negrito</b>") {
		t.Fatalf("parser = %q", got)
	}
}
