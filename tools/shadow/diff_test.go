package main

import "testing"

func TestNormalizeEntryDropsVolatileKeys(t *testing.T) {
	entry := map[string]any{
		"method": "sendMessage",
		"payload": map[string]any{
			"chat_id":    "-100123",
			"text":       "oi",
			"message_id": float64(42),
			"date":       float64(1700000000),
		},
	}
	norm := normalizeEntry(entry)
	payload := norm["payload"].(map[string]any)

	if _, ok := payload["message_id"]; ok {
		t.Error("message_id deveria ter sido removido")
	}
	if _, ok := payload["date"]; ok {
		t.Error("date deveria ter sido removido")
	}
	if payload["text"] != "oi" {
		t.Errorf("text = %v, quer oi", payload["text"])
	}
}

func TestDiffEntries(t *testing.T) {
	base := func(text string) map[string]any {
		return normalizeEntry(map[string]any{
			"method":  "sendMessage",
			"payload": map[string]any{"chat_id": "-100123", "text": text},
		})
	}

	t.Run("iguais", func(t *testing.T) {
		a := []map[string]any{base("oi"), base("tchau")}
		b := []map[string]any{base("oi"), base("tchau")}
		if diffs := diffEntries(a, b, 10); len(diffs) != 0 {
			t.Fatalf("esperava 0 divergências, obteve %v", diffs)
		}
	})

	t.Run("texto diferente", func(t *testing.T) {
		a := []map[string]any{base("oi")}
		b := []map[string]any{base("olá")}
		diffs := diffEntries(a, b, 10)
		if len(diffs) != 1 {
			t.Fatalf("esperava 1 divergência, obteve %d", len(diffs))
		}
	})

	t.Run("tamanhos diferentes", func(t *testing.T) {
		a := []map[string]any{base("oi"), base("tchau")}
		b := []map[string]any{base("oi")}
		diffs := diffEntries(a, b, 10)
		if len(diffs) != 1 {
			t.Fatalf("esperava 1 divergência, obteve %v", diffs)
		}
	})

	t.Run("respeita maxReport", func(t *testing.T) {
		a := []map[string]any{base("a"), base("b"), base("c")}
		b := []map[string]any{base("x"), base("y"), base("z")}
		if diffs := diffEntries(a, b, 2); len(diffs) != 2 {
			t.Fatalf("esperava 2 divergências, obteve %d", len(diffs))
		}
	})
}
