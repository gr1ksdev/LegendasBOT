package utils

import (
	"html"
	"regexp"
	"strconv"
	"strings"
)

// Parser único de formatação para o HTML do Telegram. Antes havia
// três caminhos divergentes (DetectParseMode do canal/dashboard,
// MarkdownToTelegramHTML do broadcast e o safeguard do PostBuilder):
// **bold** virava *<b>bold</b>* num deles, broadcast não escapava
// HTML nem aceitava multiline, URL com parênteses truncava e o
// placeholder de link era forjável pelo texto do usuário. Agora os
// três chamam FormatTelegramText (o PostBuilder mantém o desvio de
// HTML já pronto em FormatPostBuilderText, mas links Markdown crus
// passam pelo mesmo scanner/escape).
//
// Sintaxe aceita (editor da dashboard + broadcast):
// *negrito* e **negrito**, _itálico_ e __itálico__, `código`,
// ```bloco```, ~~tachado~~, ||spoiler||, <u>sublinhado</u>,
// > citação, <tg-emoji emoji-id="N">…</tg-emoji> e [texto](url).
// Todo o resto é escapado. Marcadores podem atravessar linhas.

var (
	tgCodeBlockRegex = regexp.MustCompile("(?s)```(?:[A-Za-z0-9_+.-]*\\n)?(.*?)```")
	tgCodeSpanRegex  = regexp.MustCompile("`([^`]+)`")
	// snake_case não é itálico: identificadores com _ internos são
	// protegidos antes da regex de itálico.
	tgSnakeCaseRegex = regexp.MustCompile(`[A-Za-z0-9]+(?:_[A-Za-z0-9]+)+`)
	// Conteúdo não pode começar/terminar com espaço: "2 * 3 * 4"
	// não vira negrito. [^*] inclui \n (multiline).
	tgBoldDoubleRegex   = regexp.MustCompile(`\*\*([^\s*](?:[^*]*?[^\s*])?)\*\*`)
	tgBoldSingleRegex   = regexp.MustCompile(`\*([^\s*](?:[^*]*?[^\s*])?)\*`)
	tgItalicDoubleRegex = regexp.MustCompile(`__([^\s_](?:[^_]*?[^\s_])?)__`)
	tgItalicSingleRegex = regexp.MustCompile(`_([^\s_](?:[^_]*?[^\s_])?)_`)
	tgStrikeRegex       = regexp.MustCompile(`~~([^\s~](?:[^~]*?[^\s~])?)~~`)
	tgSpoilerRegex      = regexp.MustCompile(`(?s)\|\|([^\s|](?:.*?[^\s|])?)\|\|`)
	// Tags que o editor emite como HTML e que sobrevivem ao escape
	// só para serem restauradas validadas (id do emoji numérico).
	tgUnderlineEscapedRegex = regexp.MustCompile(`(?s)&lt;u&gt;(.+?)&lt;/u&gt;`)
	tgEmojiEscapedRegex     = regexp.MustCompile(`(?s)&lt;tg-emoji emoji-id=(?:&#34;|&quot;|")(\d+)(?:&#34;|&quot;|")&gt;(.+?)&lt;/tg-emoji&gt;`)
)

// applyInlineMarkers aplica spoiler/tachado/negrito/itálico sobre
// texto JÁ escapado (ou rótulo de link escapado).
func applyInlineMarkers(res string) string {
	// Spoiler e tachado antes de negrito/itálico: o conteúdo deles
	// pode conter os outros marcadores. ** antes de * e __ antes
	// de _: senão o marcador simples consome metade do duplo.
	res = tgSpoilerRegex.ReplaceAllString(res, "<tg-spoiler>$1</tg-spoiler>")
	res = tgStrikeRegex.ReplaceAllString(res, "<s>$1</s>")
	res = tgBoldDoubleRegex.ReplaceAllString(res, "<b>$1</b>")
	res = tgBoldSingleRegex.ReplaceAllString(res, "<b>$1</b>")
	res = tgItalicDoubleRegex.ReplaceAllString(res, "<i>$1</i>")
	res = tgItalicSingleRegex.ReplaceAllString(res, "<i>$1</i>")
	return res
}

// FormatTelegramText converte a formatação do editor/broadcast
// para o HTML do Telegram, escapando todo o resto. Código (bloco
// e inline), links e snake_case são protegidos antes: marcador
// dentro deles não vira formatação.
func FormatTelegramText(text string) string {
	if text == "" {
		return ""
	}

	// Placeholders em área privada Unicode, com prefixo que não
	// aparece no texto: o usuário não consegue forjar um token
	// para ser substituído pelo HTML protegido na restauração.
	prefix := "\uE000FB"
	for strings.Contains(text, prefix) {
		prefix += "X"
	}
	protected := map[string]string{}
	protect := func(rendered string) string {
		token := prefix + strconv.Itoa(len(protected)) + "\uE001"
		protected[token] = rendered
		return token
	}

	res := tgCodeBlockRegex.ReplaceAllStringFunc(text, func(match string) string {
		content := tgCodeBlockRegex.FindStringSubmatch(match)[1]
		content = strings.TrimPrefix(content, "\n")
		content = strings.TrimSuffix(content, "\n")
		return protect("<pre><code>" + html.EscapeString(content) + "</code></pre>")
	})
	res = tgCodeSpanRegex.ReplaceAllStringFunc(res, func(match string) string {
		content := tgCodeSpanRegex.FindStringSubmatch(match)[1]
		return protect("<code>" + html.EscapeString(content) + "</code>")
	})
	// Links antes do escape e do snake_case: URL com _ ou
	// parênteses balanceados sai inteira; o rótulo é escapado e
	// aceita marcadores inline.
	res = replaceMarkdownLinks(res, func(label, rawURL string) (string, bool) {
		normalized := NormalizeTelegramURL(strings.TrimSpace(rawURL))
		if normalized == "" {
			return "", false
		}
		rendered := `<a href="` + html.EscapeString(normalized) + `">` +
			applyInlineMarkers(html.EscapeString(label)) + "</a>"
		return protect(rendered), true
	})
	res = tgSnakeCaseRegex.ReplaceAllStringFunc(res, func(match string) string {
		return protect(html.EscapeString(match))
	})

	// Escapar HTML antes dos marcadores: '&' vira '&amp;' e HTML
	// cru do usuário fica literal; as tags inseridas depois ficam.
	res = html.EscapeString(res)

	// Restaura as tags do editor (validadas) antes dos marcadores,
	// para formatação aninhada dentro delas continuar valendo.
	res = tgEmojiEscapedRegex.ReplaceAllString(res, `<tg-emoji emoji-id="$1">$2</tg-emoji>`)
	res = tgUnderlineEscapedRegex.ReplaceAllString(res, "<u>$1</u>")

	res = applyInlineMarkers(res)
	res = applyTelegramBlockquotes(res)

	for token, rendered := range protected {
		res = strings.ReplaceAll(res, token, rendered)
	}
	// Marcador cruzando tag do editor (<u>*x</u>*) gerava nesting
	// inválido que o Telegram recusa; a sanitização fecha na ordem.
	return SanitizeTelegramHTML(res)
}

// applyTelegramBlockquotes junta linhas consecutivas começando com
// "&gt; " (o "> " do editor já escapado) num <blockquote> só.
func applyTelegramBlockquotes(text string) string {
	lines := strings.Split(text, "\n")
	var out []string
	var quote []string
	flush := func() {
		if len(quote) > 0 {
			out = append(out, "<blockquote>"+strings.Join(quote, "\n")+"</blockquote>")
			quote = nil
		}
	}
	for _, line := range lines {
		if rest, ok := strings.CutPrefix(line, "&gt; "); ok {
			quote = append(quote, rest)
			continue
		}
		if line == "&gt;" {
			quote = append(quote, "")
			continue
		}
		flush()
		out = append(out, line)
	}
	flush()
	return strings.Join(out, "\n")
}

// replaceMarkdownLinks varre [rótulo](url) com parênteses
// balanceados na URL (https://ex.com/a_(b) não trunca no primeiro
// ')'). fn devolve o substituto e ok=false para manter o trecho
// literal. Rótulo não pode conter ']' nem quebra de linha; URL não
// pode conter espaço.
func replaceMarkdownLinks(text string, fn func(label, rawURL string) (string, bool)) string {
	var b strings.Builder
	i := 0
	for i < len(text) {
		if text[i] != '[' {
			b.WriteByte(text[i])
			i++
			continue
		}
		closeBracket := strings.IndexByte(text[i:], ']')
		if closeBracket <= 1 { // '[]' ou sem ']'
			b.WriteByte(text[i])
			i++
			continue
		}
		labelEnd := i + closeBracket
		label := text[i+1 : labelEnd]
		if strings.ContainsAny(label, "\n[") || labelEnd+1 >= len(text) || text[labelEnd+1] != '(' {
			b.WriteByte(text[i])
			i++
			continue
		}
		// URL: balanceia parênteses a partir do '('.
		depth := 0
		j := labelEnd + 1
		valid := false
		for j < len(text) {
			c := text[j]
			if c == ' ' || c == '\t' || c == '\n' || c == '<' || c == '>' || c == '"' {
				break
			}
			if c == '(' {
				depth++
			} else if c == ')' {
				depth--
				if depth == 0 {
					valid = true
					break
				}
			}
			j++
		}
		if !valid {
			b.WriteByte(text[i])
			i++
			continue
		}
		rawURL := text[labelEnd+2 : j]
		if strings.TrimSpace(rawURL) == "" {
			b.WriteByte(text[i])
			i++
			continue
		}
		replacement, ok := fn(label, rawURL)
		if !ok {
			b.WriteString(text[i : j+1])
			i = j + 1
			continue
		}
		b.WriteString(replacement)
		i = j + 1
	}
	return b.String()
}

// FormatPostBuilderText é o safeguard dos caminhos do PostBuilder
// (inline/envio/scheduler): texto que já é HTML do Telegram só
// ganha os links Markdown crus e passa pela sanitização (tag
// crua fora da lista, atributo perigoso, href javascript: e
// nesting inválido não saem no post); o resto — inclusive texto
// puro sem marcador — passa pelo parser único, que escapa HTML cru.
func FormatPostBuilderText(caption string) string {
	if caption == "" {
		return caption
	}
	for _, tag := range []string{"<a href=", "<b>", "<i>", "<s>", "<u>", "<code>", "<pre>", "<blockquote>", "<tg-spoiler>", "<tg-emoji"} {
		if strings.Contains(caption, tag) {
			if HasMarkdownLink(caption) {
				caption = NormalizeMarkdownLinks(caption, "postbuilder")
			}
			return SanitizeTelegramHTML(caption)
		}
	}
	return FormatTelegramText(caption)
}

// MaxReactionButtons é o teto da tira de Reações/Vote numa linha.
const MaxReactionButtons = 8

// ReactionEmojis filtra a lista de reações separada por vírgula:
// sem duplicar, teto de botões e callback_data "vote:"+emoji
// dentro dos 64 bytes do Telegram.
func ReactionEmojis(reactions string) []string {
	var out []string
	seen := map[string]bool{}
	for _, r := range strings.Split(reactions, ",") {
		emoji := strings.TrimSpace(r)
		if emoji == "" || seen[emoji] || len("vote:"+emoji) > 64 {
			continue
		}
		seen[emoji] = true
		out = append(out, emoji)
		if len(out) >= MaxReactionButtons {
			break
		}
	}
	return out
}
