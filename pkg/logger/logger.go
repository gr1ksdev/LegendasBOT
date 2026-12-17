// Package logger é o log do processo: texto (com cor só em terminal
// de dev) ou JSON de uma linha, nível mínimo por env.
//
// Envs:
//   - LOG_LEVEL=debug|info|warn|error (default info)
//   - LOG_FORMAT=text|json (default text; em APP_ENV=prod o texto sai
//     SEM códigos ANSI — cor em arquivo/container só polui o coletor)
//   - LOG_COLOR=auto|always|never (default auto: cor só se stdout é
//     terminal e APP_ENV != prod; always força, never desliga)
package logger

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"sync"
	"time"
)

type Level int

const (
	LevelDebug Level = iota
	LevelInfo
	LevelWarn
	LevelError
)

func (l Level) String() string {
	switch l {
	case LevelDebug:
		return "DEBUG"
	case LevelWarn:
		return "WARN"
	case LevelError:
		return "ERROR"
	default:
		return "INFO"
	}
}

func parseLevel(raw string) Level {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "debug":
		return LevelDebug
	case "warn", "warning":
		return LevelWarn
	case "error":
		return LevelError
	default:
		return LevelInfo
	}
}

type config struct {
	minLevel Level
	json     bool
	color    bool
	out      io.Writer
	errOut   io.Writer
}

var (
	mu  sync.Mutex
	cfg = configFromEnv()
)

func configFromEnv() config {
	c := config{
		minLevel: parseLevel(os.Getenv("LOG_LEVEL")),
		json:     strings.EqualFold(strings.TrimSpace(os.Getenv("LOG_FORMAT")), "json"),
		out:      os.Stdout,
		errOut:   os.Stderr,
	}
	switch strings.ToLower(strings.TrimSpace(os.Getenv("LOG_COLOR"))) {
	case "always":
		c.color = true
	case "never":
		c.color = false
	default:
		c.color = os.Getenv("APP_ENV") != "prod" && isTerminal(os.Stdout)
	}
	if c.json {
		c.color = false
	}
	return c
}

func isTerminal(f *os.File) bool {
	info, err := f.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

// ConfigureFromEnv relê LOG_LEVEL/LOG_FORMAT/LOG_COLOR/APP_ENV.
// Chamado pelo config.Load (o .env pode definir essas variáveis depois
// do init deste pacote).
func ConfigureFromEnv() {
	mu.Lock()
	defer mu.Unlock()
	cfg = configFromEnv()
}

// Configure ajusta o logger programaticamente (testes).
func Configure(minLevel Level, jsonFormat, color bool, out, errOut io.Writer) {
	mu.Lock()
	defer mu.Unlock()
	cfg.minLevel = minLevel
	cfg.json = jsonFormat
	cfg.color = color && !jsonFormat
	if out != nil {
		cfg.out = out
		cfg.errOut = out
	}
	if errOut != nil {
		cfg.errOut = errOut
	}
}

// Correlation IDs (Camada 7): request HTTP e update do Telegram viajam
// no context.Context e as variantes *Ctx prefixam [req=<id>] /
// [upd=<update_id>] quando presentes (no JSON viram campos req/upd).
type contextKey int

const (
	requestIDKey contextKey = iota
	updateIDKey
)

func WithRequestID(ctx context.Context, id string) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, requestIDKey, id)
}

func WithUpdateID(ctx context.Context, updateID int64) context.Context {
	if ctx == nil {
		ctx = context.Background()
	}
	return context.WithValue(ctx, updateIDKey, updateID)
}

func RequestIDFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	id, _ := ctx.Value(requestIDKey).(string)
	return id
}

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

var levelColors = map[Level]string{
	LevelDebug: "\033[37m",
	LevelInfo:  "\033[34m",
	LevelWarn:  "\033[33m",
	LevelError: "\033[31m",
}

var moduleColors = map[string]string{
	"BOT": "\033[32m",
	"API": "\033[36m",
	"DB":  "\033[35m",
}

func emit(ctx context.Context, level Level, module, msg string) {
	// A11: nenhuma linha sai com token do bot/credencial de DSN,
	// mesmo se o chamador logar o erro de rede cru.
	msg = redactLine(msg)
	mu.Lock()
	defer mu.Unlock()
	if level < cfg.minLevel {
		return
	}
	w := cfg.out
	if level == LevelError {
		w = cfg.errOut
	}
	now := time.Now()
	if cfg.json {
		entry := map[string]any{
			"ts":     now.Format(time.RFC3339Nano),
			"level":  strings.ToLower(level.String()),
			"module": module,
			"msg":    msg,
		}
		if id := RequestIDFromContext(ctx); id != "" {
			entry["req"] = id
		}
		if id := UpdateIDFromContext(ctx); id != 0 {
			entry["upd"] = id
		}
		if raw, err := json.Marshal(entry); err == nil {
			fmt.Fprintln(w, string(raw))
			return
		}
	}
	tag := "[" + level.String() + "]"
	if module == "BOT" || module == "API" || module == "DB" {
		tag = "[" + module + "]"
		module = ""
	}
	if cfg.color {
		color := levelColors[level]
		if c, ok := moduleColors[strings.Trim(tag, "[]")]; ok {
			color = c
		}
		tag = color + tag + "\033[0m"
	}
	parts := []string{now.Format("2006/01/02 15:04:05"), tag}
	if p := correlationPrefix(ctx); p != "" {
		parts = append(parts, strings.TrimSpace(p))
	}
	if module != "" {
		parts = append(parts, "["+module+"]")
	}
	parts = append(parts, msg)
	fmt.Fprintln(w, strings.Join(parts, " "))
}

func logf(ctx context.Context, level Level, module, format string, v ...interface{}) {
	emit(ctx, level, module, fmt.Sprintf(format, v...))
}

func Debug(module string, format string, v ...interface{}) {
	logf(nil, LevelDebug, module, format, v...)
}
func Info(module string, format string, v ...interface{}) {
	logf(nil, LevelInfo, module, format, v...)
}
func Warn(module string, format string, v ...interface{}) {
	logf(nil, LevelWarn, module, format, v...)
}
func Error(module string, format string, v ...interface{}) {
	logf(nil, LevelError, module, format, v...)
}
func Bot(format string, v ...interface{}) { logf(nil, LevelInfo, "BOT", format, v...) }
func API(format string, v ...interface{}) { logf(nil, LevelInfo, "API", format, v...) }
func DB(format string, v ...interface{})  { logf(nil, LevelInfo, "DB", format, v...) }

func DebugCtx(ctx context.Context, module string, format string, v ...interface{}) {
	logf(ctx, LevelDebug, module, format, v...)
}
func InfoCtx(ctx context.Context, module string, format string, v ...interface{}) {
	logf(ctx, LevelInfo, module, format, v...)
}
func WarnCtx(ctx context.Context, module string, format string, v ...interface{}) {
	logf(ctx, LevelWarn, module, format, v...)
}
func ErrorCtx(ctx context.Context, module string, format string, v ...interface{}) {
	logf(ctx, LevelError, module, format, v...)
}
func BotCtx(ctx context.Context, format string, v ...interface{}) {
	logf(ctx, LevelInfo, "BOT", format, v...)
}
func APICtx(ctx context.Context, format string, v ...interface{}) {
	logf(ctx, LevelInfo, "API", format, v...)
}
func DBCtx(ctx context.Context, format string, v ...interface{}) {
	logf(ctx, LevelInfo, "DB", format, v...)
}
