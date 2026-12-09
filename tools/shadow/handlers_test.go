package main

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestRecordHandlerForwardsAndSaves(t *testing.T) {
	var received []byte
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received, _ = io.ReadAll(r.Body)
		w.WriteHeader(http.StatusOK)
	}))
	defer upstream.Close()

	dir := t.TempDir()
	u, err := url.Parse(upstream.URL)
	if err != nil {
		t.Fatal(err)
	}
	handler := newRecordHandler(u, dir)

	body := `{"update_id": 7, "message": {"text": "oi", "contact": {"phone_number": "+5581999999999"}}}`
	req := httptest.NewRequest(http.MethodPost, "/webhook", strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer 200", rec.Code)
	}
	if string(received) != body {
		t.Errorf("upstream recebeu body diferente do original")
	}

	files, err := filepath.Glob(filepath.Join(dir, "*.json"))
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != 1 {
		t.Fatalf("esperava 1 update gravado, encontrou %d", len(files))
	}

	saved, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(saved), "+5581999999999") {
		t.Error("telefone não foi redigido no arquivo gravado")
	}
	if !strings.Contains(string(saved), `"text":"oi"`) {
		t.Error("texto da mensagem deveria ser preservado")
	}
}

func TestMockAPIHandlerLogsAndResponds(t *testing.T) {
	var log bytes.Buffer
	var messageID atomic.Int64
	messageID.Store(1000)

	handler := newMockAPIHandler(&log, &messageID)
	req := httptest.NewRequest(http.MethodPost, "/bot123:ABC/sendMessage", strings.NewReader(`{"chat_id":"-100123","text":"oi"}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, quer 200", rec.Code)
	}

	var resp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatalf("resposta inválida: %v", err)
	}
	result := resp["result"].(map[string]any)
	if got := result["message_id"]; got != float64(1001) {
		t.Errorf("message_id = %v, quer 1001", got)
	}

	lines := strings.Split(strings.TrimSpace(log.String()), "\n")
	if len(lines) != 1 {
		t.Fatalf("esperava 1 linha de log, encontrou %d", len(lines))
	}
	var entry map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &entry); err != nil {
		t.Fatalf("log inválido: %v", err)
	}
	if entry["method"] != "sendMessage" {
		t.Errorf("method = %v, quer sendMessage", entry["method"])
	}
}
