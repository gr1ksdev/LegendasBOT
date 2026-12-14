package parser

import "testing"

// Variável de usuário no texto do template é escapada (HTML do
// Telegram); o template em si continua HTML confiável.
func TestParseTextEscapesVariables(t *testing.T) {
	got := ParseText("<b>Olá {name}</b> {msg}", map[string]string{
		"name": `<a href="x">Ana</a>`,
		"msg":  "1 < 2 & 3 > 2",
	}, []string{"name", "msg"})
	want := "<b>Olá &lt;a href=&#34;x&#34;&gt;Ana&lt;/a&gt;</b> 1 &lt; 2 &amp; 3 &gt; 2"
	if got != want {
		t.Fatalf("ParseText = %q, want %q", got, want)
	}
}

// Botões não são HTML: URL com & não pode ser escapada.
func TestParseVarsRawKeepsURL(t *testing.T) {
	got := parseVarsRaw("{url}", map[string]string{"url": "https://x.example/?a=1&b=2"}, []string{"url"})
	if got != "https://x.example/?a=1&b=2" {
		t.Fatalf("parseVarsRaw = %q", got)
	}
}
