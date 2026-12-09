package main

import (
	"encoding/json"
	"testing"
)

func TestRedactJSON(t *testing.T) {
	in := []byte(`{
		"update_id": 1,
		"message": {
			"text": "oi",
			"contact": {"phone_number": "+5581999999999", "first_name": "Ana"},
			"successful_payment": {"telegram_payment_charge_id": "abc", "total_amount": 80},
			"from": {"id": 123, "username": "aninha"}
		}
	}`)

	out, err := RedactJSON(in)
	if err != nil {
		t.Fatalf("RedactJSON: %v", err)
	}

	var v map[string]any
	if err := json.Unmarshal(out, &v); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}
	msg := v["message"].(map[string]any)

	if got := msg["contact"].(map[string]any)["phone_number"]; got != "<redacted>" {
		t.Errorf("phone_number = %v, quer <redacted>", got)
	}
	if got := msg["successful_payment"].(map[string]any)["telegram_payment_charge_id"]; got != "<redacted>" {
		t.Errorf("charge_id = %v, quer <redacted>", got)
	}
	if got := msg["successful_payment"].(map[string]any)["total_amount"]; got != float64(80) {
		t.Errorf("total_amount = %v, quer 80", got)
	}
	if got := msg["text"]; got != "oi" {
		t.Errorf("text = %v, quer oi", got)
	}
	if got := msg["from"].(map[string]any)["username"]; got != "aninha" {
		t.Errorf("username = %v, quer aninha", got)
	}
}

func TestRedactJSONInvalid(t *testing.T) {
	if _, err := RedactJSON([]byte("não é json")); err == nil {
		t.Fatal("esperava erro para JSON inválido")
	}
}
