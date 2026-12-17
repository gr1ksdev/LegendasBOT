package utils

import (
	"html"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Tetos do Telegram contados DEPOIS do parse de entidades: texto
// 4096, legenda de mídia 1024. A contagem do Telegram é em unidades
// UTF-16 (emoji fora do BMP conta 2), não em runes: contar rune
// deixava passar texto com emoji que o Telegram recusava. Contar o
// HTML cru (tags inclusas) recusava post válido; contar a mensagem
// crua sem o prefixo/expansão do parser deixava passar post que o
// Telegram recusa por destinatário até virar dead-letter (A9/A10).
const (
	TelegramTextMaxRunes    = 4096
	TelegramCaptionMaxRunes = 1024
)

// TelegramLimitRunes devolve o teto para texto com ou sem mídia
// (em unidades UTF-16, a contagem do Telegram).
func TelegramLimitRunes(hasMedia bool) int {
	if hasMedia {
		return TelegramCaptionMaxRunes
	}
	return TelegramTextMaxRunes
}

// utf16Units é quantas unidades UTF-16 um rune ocupa (par
// substituto fora do BMP = 2).
func utf16Units(r rune) int {
	if r > 0xFFFF {
		return 2
	}
	return 1
}

// VisibleRunes conta os caracteres visíveis de um HTML do
// Telegram em unidades UTF-16: tags fora, entidades (&amp; etc.)
// pelo texto que representam.
func VisibleRunes(telegramHTML string) int {
	total := 0
	for _, r := range VisibleText(telegramHTML) {
		total += utf16Units(r)
	}
	return total
}

// scanTagEnd devolve o índice logo após o '>' da tag que começa em
// s[i] (s[i] == '<'), respeitando aspas de atributo (href com '>'
// dentro não fecha a tag). -1 se não há tag fechada.
func scanTagEnd(s string, i int) int {
	var quote byte
	for j := i + 1; j < len(s); j++ {
		c := s[j]
		if quote != 0 {
			if c == quote {
				quote = 0
			}
			continue
		}
		switch c {
		case '"', '\'':
			quote = c
		case '>':
			return j + 1
		case '<':
			return -1
		}
	}
	return -1
}

// VisibleText extrai o texto visível de um HTML do Telegram.
func VisibleText(telegramHTML string) string {
	var b strings.Builder
	for i := 0; i < len(telegramHTML); {
		if telegramHTML[i] == '<' {
			if end := scanTagEnd(telegramHTML, i); end > 0 {
				i = end
				continue
			}
		}
		b.WriteByte(telegramHTML[i])
		i++
	}
	return html.UnescapeString(b.String())
}

// FitsTelegramLimit diz se o HTML final cabe no teto do Telegram.
func FitsTelegramLimit(telegramHTML string, hasMedia bool) bool {
	return VisibleRunes(telegramHTML) <= TelegramLimitRunes(hasMedia)
}

// allowedTelegramTags são as tags do parse_mode HTML do Telegram.
// Qualquer outra tag crua no texto (script, div, b com onclick)
// é escapada como texto literal na sanitização.
var allowedTelegramTags = map[string]bool{
	"b": true, "strong": true, "i": true, "em": true, "u": true,
	"ins": true, "s": true, "strike": true, "del": true,
	"code": true, "pre": true, "a": true, "blockquote": true,
	"tg-spoiler": true, "tg-emoji": true, "span": true,
}

// sanitizeTag valida e reescreve uma tag permitida sem atributos
// perigosos: <a> só com href http/https/tg, <tg-emoji> só com
// emoji-id numérico, <span> só class="tg-spoiler", <code> só
// class="language-*" (bloco com linguagem) e <blockquote> só
// expandable. Devolve a tag reescrita ou "" para escapar a crua.
func sanitizeTag(tag string) string {
	name, closing, selfClosing := parseTagName(tag)
	if !allowedTelegramTags[name] {
		return ""
	}
	if closing {
		return "</" + name + ">"
	}
	if selfClosing {
		return "" // Telegram não tem tag vazia; escapa como texto
	}
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(tag, "<"), ">"))
	attrs := strings.TrimSpace(inner[len(name):])
	switch name {
	case "a":
		href := tagAttr(attrs, "href")
		normalized := NormalizeTelegramURL(html.UnescapeString(href))
		if normalized == "" {
			return ""
		}
		return `<a href="` + html.EscapeString(normalized) + `">`
	case "tg-emoji":
		id := tagAttr(attrs, "emoji-id")
		if id == "" {
			return ""
		}
		for _, r := range id {
			if r < '0' || r > '9' {
				return ""
			}
		}
		return `<tg-emoji emoji-id="` + id + `">`
	case "span":
		if tagAttr(attrs, "class") != "tg-spoiler" {
			return ""
		}
		return `<span class="tg-spoiler">`
	case "code":
		class := tagAttr(attrs, "class")
		if class == "" {
			return "<code>"
		}
		if !strings.HasPrefix(class, "language-") {
			return "<code>"
		}
		for _, r := range class {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' || r == '+' || r == '.' || r == '#') {
				return "<code>"
			}
		}
		return `<code class="` + class + `">`
	case "blockquote":
		if attrs == "expandable" {
			return "<blockquote expandable>"
		}
		return "<blockquote>"
	default:
		return "<" + name + ">"
	}
}

// tagAttr extrai o valor de um atributo (aspas simples/duplas ou
// sem aspas) da parte de atributos de uma tag.
func tagAttr(attrs, name string) string {
	lower := strings.ToLower(attrs)
	idx := strings.Index(lower, name)
	for idx >= 0 {
		rest := attrs[idx+len(name):]
		// Nome precisa ser o atributo inteiro (data-href não é href).
		if idx == 0 || attrs[idx-1] == ' ' || attrs[idx-1] == '\t' {
			rest = strings.TrimLeft(rest, " \t")
			if strings.HasPrefix(rest, "=") {
				rest = strings.TrimLeft(rest[1:], " \t")
				if len(rest) > 0 && (rest[0] == '"' || rest[0] == '\'') {
					if end := strings.IndexByte(rest[1:], rest[0]); end >= 0 {
						return rest[1 : 1+end]
					}
					return ""
				}
				if end := strings.IndexAny(rest, " \t"); end >= 0 {
					return rest[:end]
				}
				return rest
			}
		}
		next := strings.Index(lower[idx+len(name):], name)
		if next < 0 {
			return ""
		}
		idx += len(name) + next
	}
	return ""
}

// SanitizeTelegramHTML torna HTML cru seguro para o parse_mode
// HTML do Telegram: só tags permitidas sem atributos perigosos,
// aninhamento sempre válido (fechamento fora de ordem fecha as
// tags internas antes; fechamento órfão some; abertas fecham no
// fim; <a> dentro de <a> é escapado), texto com & < > crus
// escapado e entidades válidas preservadas. Sem isto, legenda
// com <b> em qualquer ponto passava crua inteira — script,
// href javascript: e tag sem fechar viravam parse error ou
// injeção no post.
func SanitizeTelegramHTML(s string) string {
	var b strings.Builder
	var open []string
	i := 0
	for i < len(s) {
		switch s[i] {
		case '<':
			if end := scanTagEnd(s, i); end > 0 {
				raw := s[i:end]
				clean := sanitizeTag(raw)
				if clean == "" {
					b.WriteString(html.EscapeString(raw))
					i = end
					continue
				}
				name, closing, _ := parseTagName(clean)
				if closing {
					// Fecha internas abertas depois dela antes,
					// para o aninhamento ficar válido; órfã some.
					for k := len(open) - 1; k >= 0; k-- {
						if open[k] == name {
							for j := len(open) - 1; j >= k; j-- {
								b.WriteString("</" + open[j] + ">")
							}
							open = open[:k]
							break
						}
					}
					i = end
					continue
				}
				if name == "a" {
					nested := false
					for _, o := range open {
						if o == "a" {
							nested = true
							break
						}
					}
					if nested {
						b.WriteString(html.EscapeString(raw))
						i = end
						continue
					}
				}
				b.WriteString(clean)
				open = append(open, name)
				i = end
				continue
			}
			b.WriteString("&lt;")
			i++
		case '>':
			b.WriteString("&gt;")
			i++
		case '&':
			if entity, size := scanEntity(s[i:]); size > 0 {
				b.WriteString(entity)
				i += size
				continue
			}
			b.WriteString("&amp;")
			i++
		default:
			_, size := utf8.DecodeRuneInString(s[i:])
			b.WriteString(s[i : i+size])
			i += size
		}
	}
	for k := len(open) - 1; k >= 0; k-- {
		b.WriteString("</" + open[k] + ">")
	}
	return b.String()
}

// scanEntity reconhece entidade HTML válida (&amp;, &#123;,
// &#x1F600;) no início de s. Devolve a entidade e seu tamanho.
func scanEntity(s string) (string, int) {
	semi := strings.IndexByte(s, ';')
	if semi <= 1 || semi > 12 {
		return "", 0
	}
	entity := s[:semi+1]
	body := entity[1 : len(entity)-1]
	if strings.HasPrefix(body, "#x") || strings.HasPrefix(body, "#X") {
		if _, err := strconv.ParseInt(body[2:], 16, 32); err != nil {
			return "", 0
		}
		return entity, semi + 1
	}
	if strings.HasPrefix(body, "#") {
		if _, err := strconv.ParseInt(body[1:], 10, 32); err != nil {
			return "", 0
		}
		return entity, semi + 1
	}
	if html.UnescapeString(entity) != entity {
		return entity, semi + 1
	}
	return "", 0
}

// FitTelegramHTML trunca o HTML para no máximo limit unidades
// UTF-16 visíveis preservando aninhamento válido (fecha as
// abertas no corte e corrige fechamento fora de ordem) e sem
// partir entidade HTML nem rune/par substituto. É o fallback
// seguro do pipeline de canal: melhor post truncado que edição
// recusada em loop até dead-letter. Quem pode recusar com erro
// claro (dashboard/broadcast) valida antes e não trunca.
func FitTelegramHTML(telegramHTML string, limit int) string {
	if limit < 0 {
		limit = 0
	}
	// Sanitiza antes: nesting inválido ou tag crua no meio não
	// pode sair no truncado (o Telegram recusa o parse inteiro).
	telegramHTML = SanitizeTelegramHTML(telegramHTML)
	if VisibleRunes(telegramHTML) <= limit {
		return telegramHTML
	}
	var b strings.Builder
	var open []string
	visible := 0
	i := 0
	for i < len(telegramHTML) && visible < limit {
		if telegramHTML[i] == '<' {
			if end := scanTagEnd(telegramHTML, i); end > 0 {
				tag := telegramHTML[i:end]
				name, closing, _ := parseTagName(tag)
				if closing {
					for k := len(open) - 1; k >= 0; k-- {
						if open[k] == name {
							for j := len(open) - 1; j >= k; j-- {
								b.WriteString("</" + open[j] + ">")
							}
							open = open[:k]
							break
						}
					}
				} else if name != "" {
					b.WriteString(tag)
					open = append(open, name)
				}
				i = end
				continue
			}
		}
		if telegramHTML[i] == '&' {
			if entity, size := scanEntity(telegramHTML[i:]); size > 0 {
				units := 0
				for _, r := range html.UnescapeString(entity) {
					units += utf16Units(r)
				}
				if visible+units > limit {
					break
				}
				b.WriteString(entity)
				visible += units
				i += size
				continue
			}
		}
		r, size := utf8.DecodeRuneInString(telegramHTML[i:])
		if visible+utf16Units(r) > limit {
			break
		}
		b.WriteString(telegramHTML[i : i+size])
		visible += utf16Units(r)
		i += size
	}
	for k := len(open) - 1; k >= 0; k-- {
		b.WriteString("</" + open[k] + ">")
	}
	return b.String()
}

func parseTagName(tag string) (name string, closing, selfClosing bool) {
	inner := strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(tag, "<"), ">"))
	if strings.HasSuffix(inner, "/") {
		selfClosing = true
		inner = strings.TrimSpace(strings.TrimSuffix(inner, "/"))
	}
	if strings.HasPrefix(inner, "/") {
		closing = true
		inner = strings.TrimSpace(inner[1:])
	}
	if idx := strings.IndexAny(inner, " \t"); idx >= 0 {
		inner = inner[:idx]
	}
	return strings.ToLower(inner), closing, selfClosing
}
