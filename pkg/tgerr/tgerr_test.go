package tgerr

import (
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/mymmrac/telego/telegoapi"
)

func rateLimitErr(retryAfter int) error {
	return &telegoapi.Error{
		ErrorCode:   429,
		Description: fmt.Sprintf("Too Many Requests: retry after %d", retryAfter),
		Parameters:  &telegoapi.ResponseParameters{RetryAfter: retryAfter},
	}
}

func TestRetryAfterTyped(t *testing.T) {
	d, ok := RetryAfter(rateLimitErr(7))
	if !ok || d != 7*time.Second {
		t.Fatalf("esperava 7s/true, veio %v/%v", d, ok)
	}
}

func TestRetryAfterTypedWrapped(t *testing.T) {
	err := fmt.Errorf("sendBroadcast: %w", rateLimitErr(3))
	d, ok := RetryAfter(err)
	if !ok || d != 3*time.Second {
		t.Fatalf("esperava 3s/true, veio %v/%v", d, ok)
	}
	if !IsRateLimit(err) {
		t.Fatal("IsRateLimit deveria reconhecer 429 embrulhado")
	}
}

// O valor tipado manda mesmo se a description disser outra coisa.
func TestRetryAfterTypedWinsOverMessage(t *testing.T) {
	err := &telegoapi.Error{
		ErrorCode:   429,
		Description: "Too Many Requests: retry after 99",
		Parameters:  &telegoapi.ResponseParameters{RetryAfter: 5},
	}
	d, ok := RetryAfter(err)
	if !ok || d != 5*time.Second {
		t.Fatalf("esperava 5s (tipado), veio %v/%v", d, ok)
	}
}

// 429 tipado sem Parameters: fallback pelo parse da mensagem
// (formato "retry after: N" do telegoapi.Error.Error()).
func TestRetryAfterTypedWithoutParametersFallsBackToMessage(t *testing.T) {
	err := &telegoapi.Error{ErrorCode: 429, Description: "Too Many Requests"}
	// Sem Parameters nem número na mensagem: sem retry_after utilizável.
	if _, ok := RetryAfter(err); ok {
		t.Fatal("não deveria extrair retry_after de 429 sem valor")
	}
	if !IsRateLimit(err) {
		t.Fatal("IsRateLimit deveria reconhecer 429 tipado")
	}
}

// Erro que perdeu o tipo (só string): fallback por regex nas duas formas.
func TestRetryAfterFromMessageOnly(t *testing.T) {
	for _, msg := range []string{
		`429 "Too Many Requests: retry after 12"`,
		`429 "Too Many Requests", migrate to chat ID: 0, retry after: 12`,
	} {
		d, ok := RetryAfter(errors.New(msg))
		if !ok || d != 12*time.Second {
			t.Fatalf("%q: esperava 12s/true, veio %v/%v", msg, d, ok)
		}
	}
}

func TestRetryAfterNonRateLimit(t *testing.T) {
	cases := []error{
		nil,
		errors.New("chat not found"),
		&telegoapi.Error{ErrorCode: 403, Description: "Forbidden: bot was blocked by the user"},
		// Número solto sem contexto de 429 não vira espera.
		errors.New("retry after 5"),
	}
	for _, err := range cases {
		if d, ok := RetryAfter(err); ok {
			t.Fatalf("%v: não deveria extrair retry_after, veio %v", err, d)
		}
		if IsRateLimit(err) {
			t.Fatalf("%v: não deveria ser rate limit", err)
		}
	}
}
