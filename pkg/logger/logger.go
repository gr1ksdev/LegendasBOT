package logger

import (
	"context"
	"fmt"
	"log"
	"os"
)

var (
	infoLog  = log.New(os.Stdout, "\033[34m[INFO]\033[0m ", log.LstdFlags|log.Lmsgprefix)
	warnLog  = log.New(os.Stdout, "\033[33m[WARN]\033[0m ", log.LstdFlags|log.Lmsgprefix)
	errorLog = log.New(os.Stderr, "\033[31m[ERROR]\033[0m ", log.LstdFlags|log.Lmsgprefix)
	botLog   = log.New(os.Stdout, "\033[32m[BOT]\033[0m ", log.LstdFlags|log.Lmsgprefix)
	apiLog   = log.New(os.Stdout, "\033[36m[API]\033[0m ", log.LstdFlags|log.Lmsgprefix)
	dbLog    = log.New(os.Stdout, "\033[35m[DB]\033[0m ", log.LstdFlags|log.Lmsgprefix)
)

// Correlation IDs (Camada 7): request HTTP e update do Telegram viajam
// no context.Context e as variantes *Ctx prefixam [req=<id>] /
// [upd=<update_id>] quando presentes.
type contextKey int

const (
	requestIDKey contextKey = iota
	updateIDKey
)

// WithRequestID devolve um ctx carregando o ID da request HTTP.
func WithRequestID(ctx context.Context, id string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, requestIDKey, id)
}

// WithUpdateID devolve um ctx carregando o update_id do Telegram.
func WithUpdateID(ctx context.Context, updateID int64) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, updateIDKey, updateID)
}

// RequestIDFromContext extrai o ID da request, se houver.
func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

// UpdateIDFromContext extrai o update_id, se houver (0 = ausente).
func UpdateIDFromContext(ctx context.Context) int64 {
	if ctx == nil {
		return 0
	}
	id, _ := ctx.Value(updateIDKey).(int64)
	return id
}

func correlationPrefix(ctx context.Context) string {
	prefix := ""
	if id := RequestIDFromContext(ctx); id != "" {
		prefix += "[req=" + id + "] "
	}
	if id := UpdateIDFromContext(ctx); id != 0 {
		prefix += fmt.Sprintf("[upd=%d] ", id)
	}
	return prefix
}

func Info(module string, format string, v ...interface{}) {
	infoLog.Printf("[%s] %s", module, fmt.Sprintf(format, v...))
}

func Warn(module string, format string, v ...interface{}) {
	warnLog.Printf("[%s] %s", module, fmt.Sprintf(format, v...))
}

func Error(module string, format string, v ...interface{}) {
	errorLog.Printf("[%s] %s", module, fmt.Sprintf(format, v...))
}

func Bot(format string, v ...interface{}) {
	botLog.Printf(format, v...)
}

func API(format string, v ...interface{}) {
	apiLog.Printf(format, v...)
}

func DB(format string, v ...interface{}) {
	dbLog.Printf(format, v...)
}

// Variantes com correlação: mesmo formato, prefixadas com os IDs do ctx.
func InfoCtx(ctx context.Context, module string, format string, v ...interface{}) {
	infoLog.Printf("%s[%s] %s", correlationPrefix(ctx), module, fmt.Sprintf(format, v...))
}

func WarnCtx(ctx context.Context, module string, format string, v ...interface{}) {
	warnLog.Printf("%s[%s] %s", correlationPrefix(ctx), module, fmt.Sprintf(format, v...))
}

func ErrorCtx(ctx context.Context, module string, format string, v ...interface{}) {
	errorLog.Printf("%s[%s] %s", correlationPrefix(ctx), module, fmt.Sprintf(format, v...))
}

func BotCtx(ctx context.Context, format string, v ...interface{}) {
	botLog.Printf("%s%s", correlationPrefix(ctx), fmt.Sprintf(format, v...))
}

func APICtx(ctx context.Context, format string, v ...interface{}) {
	apiLog.Printf("%s%s", correlationPrefix(ctx), fmt.Sprintf(format, v...))
}
