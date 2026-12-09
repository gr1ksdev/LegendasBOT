package main

import (
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// uuidNS é o namespace estável usado para derivar UUIDs de IDs textuais da v2.
var uuidNS = uuid.NameSpaceOID

// mapUUID converte um ID da v2 em UUID: se já for UUID, preserva; senão gera
// um UUID determinístico (mesmo ID → mesmo UUID em toda execução).
func mapUUID(raw string) string {
	if id, err := uuid.Parse(raw); err == nil {
		return id.String()
	}
	return uuid.NewSHA1(uuidNS, []byte(raw)).String()
}

// mapUUIDOrNull devolve nil para strings vazias.
func mapUUIDOrNull(raw string) any {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	return mapUUID(raw)
}

func str(v any) string {
	switch t := v.(type) {
	case nil:
		return ""
	case string:
		return t
	case []byte:
		return string(t)
	default:
		return fmt.Sprint(t)
	}
}

func i64(v any) int64 {
	switch t := v.(type) {
	case int64:
		return t
	case int:
		return int64(t)
	case float64:
		return int64(t)
	case string:
		n, _ := strconv.ParseInt(t, 10, 64)
		return n
	case []byte:
		n, _ := strconv.ParseInt(string(t), 10, 64)
		return n
	default:
		return 0
	}
}

func boolVal(v any) bool {
	switch t := v.(type) {
	case bool:
		return t
	case int64:
		return t != 0
	case int:
		return t != 0
	case string:
		b, _ := strconv.ParseBool(t)
		return b
	case []byte:
		b, _ := strconv.ParseBool(string(t))
		return b
	default:
		return false
	}
}

var timeLayouts = []string{
	time.RFC3339Nano,
	"2006-01-02 15:04:05.999999999-07:00",
	"2006-01-02 15:04:05-07:00",
	"2006-01-02 15:04:05.999999999",
	"2006-01-02 15:04:05",
	"2006-01-02",
}

func parseTime(s string) time.Time {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}
	}
	for _, layout := range timeLayouts {
		if ts, err := time.Parse(layout, s); err == nil {
			return ts
		}
	}
	return time.Time{}
}

func timeVal(v any) time.Time {
	switch t := v.(type) {
	case time.Time:
		return t
	case nil:
		return time.Time{}
	case []byte:
		return parseTime(string(t))
	case string:
		return parseTime(t)
	default:
		return time.Time{}
	}
}

// timeOrNow garante um timestamp não nulo para colunas NOT NULL.
func timeOrNow(v time.Time) time.Time {
	if v.IsZero() {
		return time.Now().UTC()
	}
	return v
}

// nullableTime devolve nil para zero (colunas anuláveis).
func nullableTime(v time.Time) any {
	if v.IsZero() {
		return nil
	}
	return v
}

// validJSON devolve o JSON cru se for válido.
func validJSON(raw string) ([]byte, bool) {
	raw = strings.TrimSpace(raw)
	if raw == "" || !json.Valid([]byte(raw)) {
		return nil, false
	}
	return []byte(raw), true
}

// jsonOrNull para colunas JSONB anuláveis.
func jsonOrNull(raw string) any {
	if b, ok := validJSON(raw); ok {
		return string(b)
	}
	return nil
}

// jsonOrEmptyArray para colunas JSONB NOT NULL com default [].
func jsonOrEmptyArray(raw string) string {
	if b, ok := validJSON(raw); ok {
		return string(b)
	}
	return "[]"
}

// jsonStringOrValue: se o conteúdo não for JSON, salva como string JSON.
func jsonStringOrValue(raw string) string {
	if b, ok := validJSON(raw); ok {
		return string(b)
	}
	b, _ := json.Marshal(raw)
	return string(b)
}

// nullableString devolve nil para string vazia.
func nullableString(s string) any {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	return s
}
