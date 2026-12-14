package errors

import (
	"errors"
	"strings"
	"testing"
)

// S3: Internal não pode vazar o erro cru na mensagem ao cliente;
// a causa fica só para log (Error/Unwrap).
func TestInternalDoesNotLeakCause(t *testing.T) {
	cause := errors.New("pq: password authentication failed for user \"app\" host=db.internal")
	err := Internal(cause)

	if strings.Contains(err.Message, "pq:") || strings.Contains(err.Message, "db.internal") {
		t.Fatalf("Message vazou detalhe interno: %q", err.Message)
	}
	if err.Code != 500 {
		t.Fatalf("Code = %d, esperado 500", err.Code)
	}
	if !errors.Is(err, cause) {
		t.Fatal("Unwrap deveria expor a causa para log/errors.Is")
	}
	if !strings.Contains(err.Error(), "pq:") {
		t.Fatal("Error() (log) deveria conter a causa")
	}
}

func TestInternalNil(t *testing.T) {
	err := Internal(nil)
	if err.Message == "" || err.Code != 500 {
		t.Fatalf("Internal(nil) = %+v", err)
	}
}
