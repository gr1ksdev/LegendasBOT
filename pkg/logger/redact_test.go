package logger

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

const fakeToken = "123456789:AAEfakefakefakefakefakefakefake12"

func TestRedactBotTokenInURL(t *testing.T) {
	in := `Get "https://api.telegram.org/file/bot` + fakeToken + `/photos/file_1.jpg": dial tcp: connection reset`
	out := Redact(in)
	if strings.Contains(out, fakeToken) || strings.Contains(out, "AAEfake") {
		t.Fatalf("token vazou: %q", out)
	}
	if !strings.Contains(out, "bot***") || !strings.Contains(out, "connection reset") {
		t.Fatalf("redação quebrou a mensagem: %q", out)
	}
}

func TestRedactBareTokenAndDSN(t *testing.T) {
	if out := Redact("token " + fakeToken); strings.Contains(out, "AAEfake") {
		t.Fatalf("token solto vazou: %q", out)
	}
	dsn := "postgres://user:senha-secreta@host:5432/db?sslmode=require"
	out := Redact(dsn)
	if strings.Contains(out, "senha-secreta") || !strings.Contains(out, "postgres://user:***@host") {
		t.Fatalf("DSN não redigida: %q", out)
	}
	if out := Redact("host=x password=abc123 dbname=y"); strings.Contains(out, "abc123") {
		t.Fatalf("password= vazou: %q", out)
	}
}

func TestEmitRedacts(t *testing.T) {
	var buf bytes.Buffer
	defer ConfigureFromEnv()
	Configure(LevelDebug, false, false, &buf, &buf)
	Error("API", "Erro ao baixar: %v", errors.New("Get https://api.telegram.org/bot"+fakeToken+"/getFile: timeout"))
	if strings.Contains(buf.String(), "AAEfake") {
		t.Fatalf("emit vazou token: %q", buf.String())
	}
	if got := RedactErr(nil); got != "" {
		t.Fatalf("RedactErr(nil) = %q", got)
	}
}
