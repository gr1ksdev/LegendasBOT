// Package tgerr centraliza a leitura de erros da Bot API do Telegram
// (telego), em especial o flood control (429 + retry_after).
//
// Antes cada chamador (broadcast, pipeline channelPost, executor) tinha
// seu próprio parse por regex da mensagem; o problema é que a string do
// telegoapi.Error usa "retry after: N" (com dois-pontos) e o valor
// confiável vem tipado em Parameters.RetryAfter. Aqui a extração é
// tipada via errors.As, com fallback por regex só para erros que já
// perderam o tipo (ex.: embrulhados só com %v ou vindos de outro cliente).
package tgerr

import (
	"context"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/mymmrac/telego/telegoapi"
)

// retryAfterRegex cobre as duas formas vistas na prática:
// "Too Many Requests: retry after 5" (description do Telegram) e
// "retry after: 5" (formato do telegoapi.Error.Error()).
var retryAfterRegex = regexp.MustCompile(`(?i)retry after:?\s+(\d+)`)

// IsRateLimit diz se o erro é flood control do Telegram (429).
func IsRateLimit(err error) bool {
	if err == nil {
		return false
	}
	var apiErr *telegoapi.Error
	if errors.As(err, &apiErr) {
		return apiErr.ErrorCode == 429
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "too many requests") || strings.Contains(msg, "429")
}

// RetryAfter extrai quanto esperar antes de repetir a chamada que tomou
// 429. O segundo retorno é false quando o erro não é rate limit ou não
// traz retry_after utilizável — nesse caso quem chama decide o backoff.
func RetryAfter(err error) (time.Duration, bool) {
	if err == nil {
		return 0, false
	}
	var apiErr *telegoapi.Error
	if errors.As(err, &apiErr) {
		if apiErr.ErrorCode != 429 {
			return 0, false
		}
		if apiErr.Parameters != nil && apiErr.Parameters.RetryAfter > 0 {
			return time.Duration(apiErr.Parameters.RetryAfter) * time.Second, true
		}
		// 429 tipado sem Parameters: cai pro parse da mensagem abaixo.
	} else if !IsRateLimit(err) {
		return 0, false
	}
	if m := retryAfterRegex.FindStringSubmatch(err.Error()); len(m) > 1 {
		if secs, convErr := strconv.Atoi(m[1]); convErr == nil && secs > 0 {
			return time.Duration(secs) * time.Second, true
		}
	}
	return 0, false
}

// Wait dorme d ou até o ctx cancelar, o que vier primeiro.
// Retorna false se o ctx cancelou antes de completar a espera.
func Wait(ctx context.Context, d time.Duration) bool {
	if d <= 0 {
		return ctx.Err() == nil
	}
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}

// Class é a classificação de um erro da Bot API para métricas/alertas.
// Labels são de lista fechada: nunca a descrição crua do Telegram.
type Class struct {
	// Code é o error_code tipado (0 = sem código: rede/timeout/contexto).
	Code int
	// Label é "429" | "403" | "400" | "other" (outros códigos) |
	// "network" (sem código da API).
	Label string
	// Blocked separa o 403 de bloqueio ("bot was blocked by the user",
	// "user is deactivated", "bot was kicked...") do 403 genérico:
	// bloqueio é permanente e não adianta retry nem dead-letter.
	Blocked bool
}

var blockedPhrases = []string{
	"bot was blocked",
	"user is deactivated",
	"bot was kicked",
	"chat not found", // destino sumiu: permanente como bloqueio
	"have no rights to send",
	"not enough rights",
}

// Classify classifica err (tipado via errors.As, com fallback textual
// para erros que perderam o tipo). err nil devolve Label "ok".
func Classify(err error) Class {
	if err == nil {
		return Class{Label: "ok"}
	}
	var apiErr *telegoapi.Error
	if errors.As(err, &apiErr) && apiErr.ErrorCode != 0 {
		return classFrom(apiErr.ErrorCode, apiErr.Description)
	}
	msg := strings.ToLower(err.Error())
	switch {
	case IsRateLimit(err):
		return Class{Code: 429, Label: "429"}
	case strings.Contains(msg, "403") || strings.Contains(msg, "forbidden"):
		return classFrom(403, msg)
	case strings.Contains(msg, "400") || strings.Contains(msg, "bad request"):
		return classFrom(400, msg)
	}
	return Class{Label: "network"}
}

func classFrom(code int, description string) Class {
	c := Class{Code: code, Label: "other"}
	switch code {
	case 429:
		c.Label = "429"
	case 403:
		c.Label = "403"
	case 400:
		c.Label = "400"
	}
	desc := strings.ToLower(description)
	for _, phrase := range blockedPhrases {
		if strings.Contains(desc, phrase) {
			c.Blocked = true
			break
		}
	}
	return c
}
