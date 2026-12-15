package utils

import (
	"net/url"
	"regexp"
	"strings"
)

// Validação central de destino de botão (botões do canal, extras do
// post, templates): aceita URL http/https, link t.me/telegram.me,
// tg:// e @username do Telegram (mínimo de 5 caracteres depois do @,
// começando por letra), convertendo o @username para
// https://t.me/username. Qualquer outra coisa é inválida e quem
// salva deve responder 400 em vez de gravar um botão que quebra o
// envio no Telegram.

var telegramUsernameRegex = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{4,}$`)

// IsValidTelegramUsername confere o username sem o @: letra inicial
// e pelo menos 5 caracteres no total ([A-Za-z][A-Za-z0-9_]{4,}).
func IsValidTelegramUsername(username string) bool {
	return telegramUsernameRegex.MatchString(username)
}

// NormalizeButtonURL valida e normaliza o destino de um botão.
// Devolve a URL pronta para salvar/enviar e true, ou "" e false se
// o destino é inválido.
func NormalizeButtonURL(raw string) (string, bool) {
	u := strings.TrimSpace(raw)
	if u == "" || strings.ContainsAny(u, " \t\r\n") {
		return "", false
	}

	// @username -> https://t.me/username (com a regra de tamanho).
	if strings.HasPrefix(u, "@") {
		username := u[1:]
		if !IsValidTelegramUsername(username) {
			return "", false
		}
		return "https://t.me/" + username, true
	}

	normalized := NormalizeTelegramURL(u)
	parsed, err := url.Parse(normalized)
	if err != nil || parsed.Scheme == "" {
		return "", false
	}
	if parsed.Scheme == "tg" {
		if parsed.Host == "" && parsed.Path == "" {
			return "", false
		}
		return normalized, true
	}
	if parsed.Scheme != "http" && parsed.Scheme != "https" {
		return "", false
	}
	if parsed.Host == "" {
		return "", false
	}

	host := strings.ToLower(parsed.Hostname())
	if host == "t.me" || host == "telegram.me" {
		segments := strings.Split(strings.Trim(parsed.Path, "/"), "/")
		if len(segments) == 1 && segments[0] == "" {
			return "", false
		}
		// Link de um segmento só é username (ou convite "+hash"):
		// username curto/inválido não existe no Telegram. Caminhos
		// com mais segmentos (t.me/c/..., t.me/joinchat/...,
		// t.me/username/123) seguem aceitos como antes.
		if len(segments) == 1 && !strings.HasPrefix(segments[0], "+") &&
			!IsValidTelegramUsername(segments[0]) {
			return "", false
		}
		return "https://t.me" + parsed.EscapedPath() + querySuffix(parsed), true
	}

	return normalized, true
}

func querySuffix(u *url.URL) string {
	if u.RawQuery == "" {
		return ""
	}
	return "?" + u.RawQuery
}
