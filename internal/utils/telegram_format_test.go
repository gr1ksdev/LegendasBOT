package utils

import (
	"strings"
	"testing"
)

func TestFormatTelegramTextConsistente(t *testing.T) {
	cases := []struct{ name, in, want string }{
		{"bold duplo", "**oi**", "<b>oi</b>"},
		{"bold simples", "*oi*", "<b>oi</b>"},
		{"bold duplo não sobra asterisco", "a **b** c", "a <b>b</b> c"},
		{"itálico duplo", "__oi__", "<i>oi</i>"},
		{"itálico simples", "_oi_", "<i>oi</i>"},
		{"bold multiline", "**linha1\nlinha2**", "<b>linha1\nlinha2</b>"},
		{"itálico multiline", "_linha1\nlinha2_", "<i>linha1\nlinha2</i>"},
		{"tachado multiline", "~~linha1\nlinha2~~", "<s>linha1\nlinha2</s>"},
		{"código multiline", "`linha1\nlinha2`", "<code>linha1\nlinha2</code>"},
		{"html cru escapado", "<b>oi</b> & <script>x</script>", "&lt;b&gt;oi&lt;/b&gt; &amp; &lt;script&gt;x&lt;/script&gt;"},
		{"url com parênteses", "[site](https://example.com/a_(b))", `<a href="https://example.com/a_(b)">site</a>`},
		{"url com parênteses e texto depois", "[x](https://e.com/f_(1)) fim", `<a href="https://e.com/f_(1)">x</a> fim`},
		{"rótulo com formatação", "[**site**](https://example.com)", `<a href="https://example.com"><b>site</b></a>`},
		{"rótulo escapado", "[<b>x</b>](https://example.com)", `<a href="https://example.com">&lt;b&gt;x&lt;/b&gt;</a>`},
		{"multiplicação não vira bold", "2 * 3 * 4", "2 * 3 * 4"},
		{"snake_case", "usa foo_bar_baz aqui", "usa foo_bar_baz aqui"},
		{"placeholder forjado fica literal", "FBMDLINKTOKEN0TOKEN [x](https://example.com)",
			`FBMDLINKTOKEN0TOKEN <a href="https://example.com">x</a>`},
		{"sublinhado do editor", "<u>oi</u>", "<u>oi</u>"},
		{"citação", "> citado", "<blockquote>citado</blockquote>"},
	}
	for _, tc := range cases {
		if got := FormatTelegramText(tc.in); got != tc.want {
			t.Errorf("%s: FormatTelegramText(%q) = %q, quer %q", tc.name, tc.in, got, tc.want)
		}
		// Broadcast usa o mesmo parser.
		if got := MarkdownToTelegramHTML(tc.in); got != tc.want {
			t.Errorf("%s: MarkdownToTelegramHTML(%q) = %q, quer %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestProtectMarkdownLinksPlaceholderNaoForjavel(t *testing.T) {
	protected, links := ProtectMarkdownLinks("FBMDLINKTOKEN0TOKEN [x](https://example.com/a_(b))", "teste")
	if !strings.HasPrefix(protected, "FBMDLINKTOKEN0TOKEN ") {
		t.Fatalf("texto do usuário foi alterado: %q", protected)
	}
	restored := RestoreProtectedMarkdownLinks(protected, links)
	want := `FBMDLINKTOKEN0TOKEN <a href="https://example.com/a_(b)">x</a>`
	if restored != want {
		t.Fatalf("restored = %q, quer %q", restored, want)
	}
}

func TestVisibleRunesEFit(t *testing.T) {
	if got := VisibleRunes("<b>oi</b> &amp; tchau"); got != len([]rune("oi & tchau")) {
		t.Fatalf("VisibleRunes = %d", got)
	}
	long := "<b>" + strings.Repeat("a", 2000) + "</b>"
	fitted := FitTelegramHTML(long, TelegramCaptionMaxRunes)
	if VisibleRunes(fitted) != TelegramCaptionMaxRunes {
		t.Fatalf("fit visível = %d", VisibleRunes(fitted))
	}
	if !strings.HasSuffix(fitted, "</b>") {
		t.Fatalf("fit não fechou a tag: ...%q", fitted[len(fitted)-20:])
	}
	// Entidade não parte no corte.
	fitted = FitTelegramHTML("a&amp;b&amp;c", 2)
	if fitted != "a&amp;" {
		t.Fatalf("fit entidade = %q", fitted)
	}
	// Link aberto fecha no corte.
	fitted = FitTelegramHTML(`<a href="https://example.com">`+strings.Repeat("x", 50)+"</a>", 10)
	if !strings.HasSuffix(fitted, "</a>") || VisibleRunes(fitted) != 10 {
		t.Fatalf("fit link = %q", fitted)
	}
	if !FitsTelegramLimit(strings.Repeat("a", 1024), true) || FitsTelegramLimit(strings.Repeat("a", 1025), true) {
		t.Fatal("FitsTelegramLimit mídia errado")
	}
	// Tags não contam: HTML cru > 1024 mas visível dentro.
	if !FitsTelegramLimit("<b>"+strings.Repeat("a", 1024)+"</b>", true) {
		t.Fatal("tags não deveriam contar no teto")
	}
}

func TestReactionEmojisTetoECallback(t *testing.T) {
	many := strings.Join([]string{"🔥", "❤️", "👍", "😂", "🎉", "😮", "😢", "👏", "🚀", "💯"}, ",")
	if got := ReactionEmojis(many); len(got) != MaxReactionButtons {
		t.Fatalf("reações = %d, quer %d", len(got), MaxReactionButtons)
	}
	long := strings.Repeat("🔥", 30) // callback > 64 bytes
	if got := ReactionEmojis(long + ",🔥,🔥"); len(got) != 1 || got[0] != "🔥" {
		t.Fatalf("emoji longo/duplicado não filtrado: %v", got)
	}
}
