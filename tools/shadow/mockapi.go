package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// newMockAPIHandler emulates the Telegram Bot API, logging every outgoing
// request to logWriter so two bot versions can be compared.
func newMockAPIHandler(logWriter io.Writer, messageID *atomic.Int64) http.Handler {
	var mu sync.Mutex
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method := path.Base(r.URL.Path)
		payload := readPayload(r)

		entry := map[string]any{"method": method, "payload": payload}
		if line, err := json.Marshal(entry); err == nil {
			mu.Lock()
			_, _ = logWriter.Write(append(line, '\n'))
			mu.Unlock()
		}

		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(cannedResponse(method, payload, messageID))
	})
}

func readPayload(r *http.Request) any {
	contentType := r.Header.Get("Content-Type")
	switch {
	case strings.HasPrefix(contentType, "application/json"):
		var v any
		body, _ := io.ReadAll(io.LimitReader(r.Body, 4<<20))
		if err := json.Unmarshal(body, &v); err == nil {
			return v
		}
		return string(body)
	case strings.HasPrefix(contentType, "multipart/form-data"):
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			return "<multipart inválido>"
		}
		out := map[string]any{}
		for k, v := range r.MultipartForm.Value {
			out[k] = v
		}
		for k := range r.MultipartForm.File {
			out[k] = "<file>"
		}
		return out
	default:
		if err := r.ParseForm(); err != nil {
			return "<form inválido>"
		}
		out := map[string]any{}
		for k, v := range r.PostForm {
			out[k] = v
		}
		return out
	}
}

func chatIDFrom(payload any) int64 {
	m, ok := payload.(map[string]any)
	if !ok {
		return 0
	}
	switch v := m["chat_id"].(type) {
	case string:
		var id int64
		_, _ = fmt.Sscanf(v, "%d", &id)
		return id
	case float64:
		return int64(v)
	}
	return 0
}

func cannedResponse(method string, payload any, messageID *atomic.Int64) map[string]any {
	ok := func(result any) map[string]any { return map[string]any{"ok": true, "result": result} }

	switch method {
	case "getUpdates":
		return ok([]any{})
	case "getMe":
		return ok(map[string]any{"id": 999000111, "is_bot": true, "first_name": "Shadow", "username": "shadow_bot"})
	case "getChat":
		return ok(map[string]any{"id": chatIDFrom(payload), "type": "channel", "title": "Shadow Channel"})
	case "getChatMember":
		return ok(map[string]any{
			"status":              "administrator",
			"user":                map[string]any{"id": 999000111, "is_bot": true, "first_name": "Shadow"},
			"can_post_messages":   true,
			"can_edit_messages":   true,
			"can_delete_messages": true,
		})
	case "sendMessage", "sendPhoto", "sendVideo", "sendAnimation", "sendAudio", "sendDocument",
		"sendSticker", "editMessageText", "editMessageCaption", "copyMessage":
		id := messageID.Add(1)
		return ok(map[string]any{
			"message_id": id,
			"date":       time.Now().Unix(),
			"chat":       map[string]any{"id": chatIDFrom(payload), "type": "channel", "title": "Shadow Channel"},
		})
	default:
		return ok(true)
	}
}

func runMockAPI(args []string) error {
	fs := flag.NewFlagSet("mockapi", flag.ContinueOnError)
	listen := fs.String("listen", ":7003", "endereço local do mock da Bot API")
	logPath := fs.String("log", "./shadow-data/botapi.jsonl", "arquivo de log das chamadas de saída")
	if err := fs.Parse(args); err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(*logPath), 0o755); err != nil {
		return err
	}
	f, err := os.OpenFile(*logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	defer f.Close()

	var messageID atomic.Int64
	messageID.Store(1000)

	fmt.Printf("mock da Bot API em %s, log em %s\n", *listen, *logPath)
	return http.ListenAndServe(*listen, newMockAPIHandler(f, &messageID))
}
