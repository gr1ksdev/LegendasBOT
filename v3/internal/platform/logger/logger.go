// Package logger fornece o logger estruturado (zap) e o transporte de
// campos de contexto (request_id, update_id, user_id, channel_id).
package logger

import (
	"context"

	"go.uber.org/zap"

	"github.com/leirbagxis/FreddyBot/v3/internal/platform/config"
)

type ctxKey struct{}

// Fields são os campos de contexto propagados por uma requisição/update.
type Fields struct {
	RequestID string
	UpdateID  int64
	UserID    int64
	ChannelID int64
	SessionID string
}

// New cria o logger conforme o ambiente: console legível em dev, JSON em prod.
func New(appEnv string) (*zap.Logger, error) {
	if appEnv == config.EnvProd {
		return zap.NewProduction()
	}
	return zap.NewDevelopment()
}

// WithFields devolve um logger com os campos de contexto preenchidos.
func WithFields(l *zap.Logger, f Fields) *zap.Logger {
	fields := make([]zap.Field, 0, 5)
	if f.RequestID != "" {
		fields = append(fields, zap.String("request_id", f.RequestID))
	}
	if f.UpdateID != 0 {
		fields = append(fields, zap.Int64("update_id", f.UpdateID))
	}
	if f.UserID != 0 {
		fields = append(fields, zap.Int64("user_id", f.UserID))
	}
	if f.ChannelID != 0 {
		fields = append(fields, zap.Int64("channel_id", f.ChannelID))
	}
	if f.SessionID != "" {
		fields = append(fields, zap.String("session_id", f.SessionID))
	}
	return l.With(fields...)
}

// WithContext anexa o logger ao contexto para ser recuperado em camadas
// abaixo sem passar o logger por toda assinatura.
func WithContext(ctx context.Context, l *zap.Logger) context.Context {
	return context.WithValue(ctx, ctxKey{}, l)
}

// FromContext devolve o logger do contexto ou um no-op se ausente.
func FromContext(ctx context.Context) *zap.Logger {
	if l, ok := ctx.Value(ctxKey{}).(*zap.Logger); ok {
		return l
	}
	return zap.NewNop()
}
