package logger

import (
	"regexp"
	"strings"
)

// Redação de segredos em log (auditoria A11): erro de transporte do
// Go inclui a URL completa — e a URL da Bot API carrega o token do
// bot no path (api.telegram.org/file/bot<token>/... e
// api.telegram.org/bot<token>/metodo). Qualquer log de erro de rede
// nesses caminhos vazava o token. A redação roda em emit() (toda
// linha, texto e JSON) como última linha de defesa, e Redact é
// exportada para quem monta mensagem de erro fora do logger.
var (
	// bot<id>:<segredo> em qualquer posição (path de URL ou solto).
	botTokenRe = regexp.MustCompile(`bot\d{5,}:[A-Za-z0-9_-]{20,}`)
	// Token solto no formato <id>:<segredo> (sem o prefixo bot).
	bareTokenRe = regexp.MustCompile(`\b\d{8,}:[A-Za-z0-9_-]{30,}\b`)
	// Credencial em URL/DSN: scheme://usuario:senha@host.
	urlCredRe = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://[^/\s:@]+):[^/\s@]+@`)
	// password=... / PGPASSWORD style em DSN chave=valor.
	kvSecretRe = regexp.MustCompile(`(?i)\b(password|passwd|pwd|secret|token)=([^\s&;]+)`)
)

// Redact substitui segredos conhecidos por "***" numa string.
func Redact(s string) string {
	if s == "" {
		return s
	}
	s = botTokenRe.ReplaceAllString(s, "bot***")
	s = bareTokenRe.ReplaceAllString(s, "***")
	s = urlCredRe.ReplaceAllString(s, "$1:***@")
	s = kvSecretRe.ReplaceAllString(s, "$1=***")
	return s
}

// RedactErr devolve o erro como string já redigida ("" para nil),
// para logar erro de rede/DSN sem vazar credencial.
func RedactErr(err error) string {
	if err == nil {
		return ""
	}
	return Redact(err.Error())
}

// containsSecretHint evita rodar regex em toda linha sem indício.
func containsSecretHint(s string) bool {
	return strings.Contains(s, "bot") || strings.Contains(s, "://") ||
		strings.Contains(s, "=") || strings.Contains(s, ":")
}

func redactLine(s string) string {
	if !containsSecretHint(s) {
		return s
	}
	return Redact(s)
}
