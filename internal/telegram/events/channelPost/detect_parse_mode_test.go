package channelpost

import "testing"

func TestDetectParseMode(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{"negrito", "*oi*", "<b>oi</b>"},
		{"itálico", "_oi_", "<i>oi</i>"},
		{"mono", "`oi`", "<code>oi</code>"},
		{"link", "[site](https://example.com)", `<a href="https://example.com">site</a>`},
		{"lista pura", "• item", "• item"},
		{"sublinhado", "<u>oi</u>", "<u>oi</u>"},
		{"tachado", "~~oi~~", "<s>oi</s>"},
		{"spoiler", "||segredo||", "<tg-spoiler>segredo</tg-spoiler>"},
		{"bloco de código", "```\nlinha1\nlinha2\n```", "<pre><code>linha1\nlinha2</code></pre>"},
		{"bloco com linguagem", "```go\nfmt.Println()\n```", "<pre><code>fmt.Println()</code></pre>"},
		{"citação uma linha", "> citado", "<blockquote>citado</blockquote>"},
		{"citação várias linhas", "antes\n> um\n> dois\ndepois", "antes\n<blockquote>um\ndois</blockquote>\ndepois"},
		{"emoji recente", `<tg-emoji emoji-id="5368324170671202286">🔥</tg-emoji>`,
			`<tg-emoji emoji-id="5368324170671202286">🔥</tg-emoji>`},
		{"emoji id inválido fica literal", `<tg-emoji emoji-id="abc">🔥</tg-emoji>`,
			`&lt;tg-emoji emoji-id=&#34;abc&#34;&gt;🔥&lt;/tg-emoji&gt;`},
		// Aninhados.
		{"negrito dentro de spoiler", "||*oi*||", "<tg-spoiler><b>oi</b></tg-spoiler>"},
		{"itálico dentro de tachado", "~~_oi_~~", "<s><i>oi</i></s>"},
		{"negrito dentro de citação", "> *oi*", "<blockquote><b>oi</b></blockquote>"},
		// Proteção: marcador dentro de código/link não formata.
		{"asterisco dentro de código", "`*não*`", "<code>*não*</code>"},
		{"marcadores dentro de bloco", "```\n*x* _y_ ||z||\n```", "<pre><code>*x* _y_ ||z||</code></pre>"},
		{"html dentro de código escapado", "`<b>`", "<code>&lt;b&gt;</code>"},
		{"underscore em url de link", "[x](https://example.com/a_b_c)",
			`<a href="https://example.com/a_b_c">x</a>`},
		{"snake_case não vira itálico", "usa foo_bar_baz aqui", "usa foo_bar_baz aqui"},
		{"snake_case com itálico de verdade", "foo_bar e _oi_", "foo_bar e <i>oi</i>"},
		// HTML cru qualquer continua escapado.
		{"html cru escapado", "<script>alert(1)</script>", "&lt;script&gt;alert(1)&lt;/script&gt;"},
		{"e comercial", "peixe & sal", "peixe &amp; sal"},
		{"maior que no meio da linha", "a > b", "a &gt; b"},
		// Legenda antiga sem formatação sai byte-idêntica.
		{"legenda antiga", "🔥 Acompanhe a gente: @teste\nNovidades toda semana!",
			"🔥 Acompanhe a gente: @teste\nNovidades toda semana!"},
		{"vazio", "", ""},
	}
	for _, tc := range cases {
		if got := DetectParseMode(tc.in); got != tc.want {
			t.Errorf("%s: DetectParseMode(%q) = %q, quer %q", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestIsMarkdownFormatosDoEditor(t *testing.T) {
	for _, in := range []string{"~~x~~", "||x||", "<u>x</u>", "> x", "```\nx\n```",
		`<tg-emoji emoji-id="1">🔥</tg-emoji>`, "*x*"} {
		if !IsMarkdown(in) {
			t.Errorf("IsMarkdown(%q) deveria ser true", in)
		}
	}
	if IsMarkdown("texto comum sem marcador") {
		t.Error("texto comum não é markdown")
	}
}
