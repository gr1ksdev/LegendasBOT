package errors

import (
	"net/http"
)

// AppError é o erro de aplicação devolvido ao cliente da API.
// Message é a única parte que pode ir na resposta HTTP; Cause guarda
// o erro interno original (GORM/Postgres/Redis etc.) apenas para log
// — nunca é serializado (auditoria S3: detalhe interno não vaza).
type AppError struct {
	Code    int    `json:"-"`
	Message string `json:"message"`
	Type    string `json:"type,omitempty"`
	Cause   error  `json:"-"`
}

// Error inclui a causa para logs e depuração interna. Quem monta a
// resposta HTTP deve usar Message, não Error().
func (e *AppError) Error() string {
	if e.Cause != nil {
		return e.Message + ": " + e.Cause.Error()
	}
	return e.Message
}

// Unwrap expõe a causa para errors.Is/As.
func (e *AppError) Unwrap() error {
	return e.Cause
}

func New(code int, message string) *AppError {
	return &AppError{
		Code:    code,
		Message: message,
	}
}

// Erros comuns pré-definidos
var (
	ErrNotFound     = New(http.StatusNotFound, "Recurso não encontrado")
	ErrUnauthorized = New(http.StatusUnauthorized, "Não autorizado")
	ErrForbidden    = New(http.StatusForbidden, "Acesso negado")
	ErrBadRequest   = New(http.StatusBadRequest, "Dados inválidos")
	ErrConflict     = New(http.StatusConflict, "Conflito")
	ErrInternal     = New(http.StatusInternalServerError, "Erro interno do servidor")
)

func BadRequest(msg string) *AppError {
	return New(http.StatusBadRequest, msg)
}

// Internal monta um 500 com mensagem genérica ao cliente; o erro real
// fica em Cause, para o ErrorHandler logar com o request-id.
func Internal(err error) *AppError {
	return &AppError{
		Code:    http.StatusInternalServerError,
		Message: "Erro interno do servidor",
		Cause:   err,
	}
}
